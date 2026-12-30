package engine

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
)

// ActualCostRecorder receives actual costs as they are fetched, with the day
// amounts that the caller's own results usually leave out. It cannot change or
// fail a fetch, and it can be called from several goroutines at once.
type ActualCostRecorder interface {
	RecordActualCosts(fetch ActualCostFetch)
}

// ActualCostFetch is one answer from the plugins. A cached answer is not one: it
// holds no day amounts, and the fetch that filled the cache was recorded.
type ActualCostFetch struct {
	From time.Time
	To   time.Time
	// Cutoff is the settled cutoff at the time of the fetch.
	Cutoff time.Time
	Rows   []FetchedActualCost
}

// FetchedActualCost is one requested resource. Result is nil when no plugin
// priced it.
type FetchedActualCost struct {
	Resource ResourceDescriptor
	Result   *CostResult
}

type actualCostRecorderKey struct{}

// WithActualCostRecorder returns a context whose actual-cost fetches are handed
// to recorder. A context without one records nothing.
func WithActualCostRecorder(ctx context.Context, recorder ActualCostRecorder) context.Context {
	return context.WithValue(ctx, actualCostRecorderKey{}, recorder)
}

// recordActualCosts hands a finished fetch to the context's recorder. results
// holds one entry for each requested resource, and nil for an unpriced one.
func (e *Engine) recordActualCosts(ctx context.Context, request ActualCostRequest, results []*CostResult) {
	recorder, ok := ctx.Value(actualCostRecorderKey{}).(ActualCostRecorder)
	if !ok {
		return
	}
	fetch := ActualCostFetch{
		From: request.From, To: request.To, Cutoff: request.SettledCutoff,
		Rows: make([]FetchedActualCost, len(results)),
	}
	if fetch.Cutoff.IsZero() {
		fetch.Cutoff = SettledCutoff(e.now())
	}
	for i, result := range results {
		fetch.Rows[i].Resource = request.Resources[i]
		if result != nil {
			fetch.Rows[i].Result = copyActualResult(result)
		}
	}
	recorder.RecordActualCosts(fetch)
}

// BilledDays are the final daily bills of one cloud resource.
type BilledDays struct {
	ResourceID    string
	CloudIdentity string
	CloudARN      string
	Observations  []DailyObservation
}

// SettledBilledDays picks the days that are safe to keep as a bill from every
// fetch of one operation. A day is picked when the plugin sent one amount for
// each day and no cost beside them, marked all of that day's amounts billed, the
// fetch covers the whole UTC day, and the day is before the settled cutoff.
//
// Resources can share an ID, as a replacement and the resource it replaced do. A
// day is left out for all of them when one existed on it and has no bill that can
// be stored: keeping the others would make the stored day look complete. A bill
// can't be stored without a cloud identity. When two fetches have the same day, the later one wins.
func SettledBilledDays(fetches []ActualCostFetch) []BilledDays {
	picks := newBillPicks(fetches)
	var out []BilledDays
	for owner, days := range picks.days {
		kept := BilledDays{ResourceID: owner.resourceID, CloudIdentity: owner.identity, CloudARN: picks.arns[owner]}
		for day, observations := range days {
			if !picks.hidesAnother(owner, day) {
				kept.Observations = append(kept.Observations, observations...)
			}
		}
		if len(kept.Observations) == 0 {
			continue
		}
		slices.SortStableFunc(kept.Observations, func(a, b DailyObservation) int {
			return a.Timestamp.Compare(b.Timestamp)
		})
		out = append(out, kept)
	}
	slices.SortFunc(out, func(a, b BilledDays) int {
		return cmp.Or(cmp.Compare(a.ResourceID, b.ResourceID), cmp.Compare(a.CloudIdentity, b.CloudIdentity))
	})
	return out
}

type billOwner struct{ resourceID, identity string }

// billPicks are the final daily bills in some fetches, and the times when a
// resource had none.
type billPicks struct {
	days     map[billOwner]map[time.Time][]DailyObservation
	arns     map[billOwner]string
	created  map[billOwner]time.Time
	unbilled map[string][]unbilledTime
}

func newBillPicks(fetches []ActualCostFetch) billPicks {
	picks := billPicks{
		days:     map[billOwner]map[time.Time][]DailyObservation{},
		arns:     map[billOwner]string{},
		created:  map[billOwner]time.Time{},
		unbilled: map[string][]unbilledTime{},
	}
	for _, fetch := range fetches {
		for _, row := range fetch.Rows {
			picks.add(fetch, row)
		}
	}
	return picks
}

func (p billPicks) add(fetch ActualCostFetch, row FetchedActualCost) {
	owner := billOwner{row.Resource.ID, cloudIdentity(row.Resource.Properties)}
	billed, gaps := fetch.billedDays(row)
	for _, gap := range gaps {
		gap.identity, gap.lastSeen = owner.identity, resourceLastSeen(row.Resource)
		p.unbilled[owner.resourceID] = append(p.unbilled[owner.resourceID], gap)
	}
	if owner.identity == "" {
		for day := range billed {
			p.unbilled[owner.resourceID] = append(p.unbilled[owner.resourceID], unbilledTime{
				from: day, to: day.AddDate(0, 0, 1), lastSeen: resourceLastSeen(row.Resource),
			})
		}
		return
	}
	if len(billed) == 0 {
		return
	}
	if p.days[owner] == nil {
		p.days[owner] = map[time.Time][]DailyObservation{}
	}
	maps.Copy(p.days[owner], billed)
	p.arns[owner] = cloudARN(row.Resource.Properties)
	if created, err := ExtractCreatedTimestamp(row.Resource); err == nil && !IsExternalResource(row.Resource) {
		p.created[owner] = created
	}
}

// hidesAnother reports whether a stored bill of owner for day would hide a
// resource of the same ID that existed then and has no bill in any fetch.
func (p billPicks) hidesAnother(owner billOwner, day time.Time) bool {
	return slices.ContainsFunc(p.unbilled[owner.resourceID], func(gap unbilledTime) bool {
		_, billed := p.days[billOwner{owner.resourceID, gap.identity}][day]
		return !billed && gap.includes(day) && !gap.replacedBefore(day, p.created[owner])
	})
}

// unbilledTime is a time when a resource existed and had no bill to store.
type unbilledTime struct {
	identity string
	from, to time.Time
	// lastSeen is set for a resource that has left the stack.
	lastSeen time.Time
}

// replacedBefore reports whether the resource was gone by day, because one
// created at successor took its place. Nothing records the deletion itself: it
// follows both the last sighting and the creation, and can cross midnight, so
// the day after them still counts. Without this, a replaced resource whose bills
// the provider no longer returns would block its successor's for a whole window.
func (u unbilledTime) replacedBefore(day, successor time.Time) bool {
	if u.lastSeen.IsZero() || successor.IsZero() {
		return false
	}
	gone := u.lastSeen
	if successor.After(gone) {
		gone = successor
	}
	return day.After(utcMidnight(gone).AddDate(0, 0, 1))
}

func (u unbilledTime) includes(day time.Time) bool {
	return day.Before(u.to) && day.AddDate(0, 0, 1).After(u.from)
}

// billedDays splits row into its final daily bills and the time that has none.
// A day the plugin left out is neither: it says nothing about that day.
func (f ActualCostFetch) billedDays(row FetchedActualCost) (map[time.Time][]DailyObservation, []unbilledTime) {
	start, existed := resourceActualStart(row.Resource, f.From, f.To)
	if !existed {
		return nil, nil
	}
	if row.Result == nil || row.Result.Error != nil || row.Result.marked.HasUndated ||
		!realDailySeries(row.Result.DailyObservations, start, f.To) {
		return nil, []unbilledTime{{from: start, to: f.To}}
	}
	days := map[time.Time][]DailyObservation{}
	for _, observation := range row.Result.DailyObservations {
		day := utcMidnight(observation.Timestamp)
		days[day] = append(days[day], observation)
	}
	if len(days) == 1 && !utcMidnight(start).Equal(lastCoveredDay(f.To)) {
		// One amount for a short window that crosses midnight can cover both days.
		return nil, []unbilledTime{{from: start, to: f.To}}
	}
	var gaps []unbilledTime
	first := f.firstCompleteDay(row.Resource)
	for day, observations := range days {
		next := day.AddDate(0, 0, 1)
		if slices.ContainsFunc(observations, func(o DailyObservation) bool { return !o.Billed }) {
			gaps = append(gaps, unbilledTime{from: day, to: next})
			delete(days, day)
			continue
		}
		if day.Before(first) || next.After(f.To) || !day.Before(f.Cutoff) {
			delete(days, day)
		}
	}
	return days, gaps
}

// firstCompleteDay is the first UTC day the fetch covers from its beginning. A
// day that the fetch starts partway through is complete when the resource did
// not exist earlier that day. An imported resource did: its creation time is
// when it was imported. Creation times can be cut to the second.
func (f ActualCostFetch) firstCompleteDay(resource ResourceDescriptor) time.Time {
	first := utcMidnight(f.From)
	if first.Equal(f.From) {
		return first
	}
	created, err := ExtractCreatedTimestamp(resource)
	if err == nil && !created.IsZero() && !IsExternalResource(resource) &&
		!created.Before(f.From.Truncate(time.Second)) {
		return first
	}
	return first.AddDate(0, 0, 1)
}
