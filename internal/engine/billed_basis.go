// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	// billedWindowDays is how many days before today a billed rate starts.
	// Resource-level billing data covers the 14 days before now, so the last
	// midnight a plugin is sure to accept is 13 days before today's.
	billedWindowDays = 13
	// minBilledDays is the fewest complete billed days a billed rate needs.
	minBilledDays = 2
	// commitmentWarningHorizon is how far ahead a commitment end is a warning.
	commitmentWarningHorizon = 90 * hoursPerDay * time.Hour
	// basisPriceTolerance is how far apart two list prices may be and still
	// be the same price. It absorbs float noise, not a price change.
	basisPriceTolerance = 1e-9
)

// Basis labels written on projected costs.
const (
	basisList   = string(config.ProjectedBasisList)
	basisBilled = string(config.ProjectedBasisBilled)
)

// WithProjectedBasis sets what the projected comparison and Overview take an
// existing resource's projection from. GetProjectedCost always prices list,
// so estimates, history, the policy pack, and the projected cache never see a
// billed amount.
func (e *Engine) WithProjectedBasis(basis config.ProjectedBasis) *Engine {
	e.projectedBasis = basis
	return e
}

// ProjectedBasis reports the basis this engine projects with. Unset is list.
func (e *Engine) ProjectedBasis() config.ProjectedBasis {
	if e == nil || e.projectedBasis == "" {
		return config.ProjectedBasisList
	}
	return e.projectedBasis
}

func (e *Engine) now() time.Time {
	if e != nil && e.clock != nil {
		return e.clock()
	}
	return time.Now()
}

// actualCostLookup is the actual-cost call a billed rate reads.
type actualCostLookup interface {
	GetActualCostWithOptionsAndErrors(ctx context.Context, request ActualCostRequest) (*CostResultWithErrors, error)
}

// billedRate is a resource's complete billed days scaled to a 730-hour month.
type billedRate struct {
	monthly       float64
	currency      string
	adapter       string
	window        BilledWindow
	commitmentIDs []string
}

// billedWindowFor returns the billed window for now. It ends at the settled
// cutoff: a later day may be partly posted, which reads as a lower rate.
func billedWindowFor(now time.Time) (time.Time, time.Time) {
	return utcMidnight(now).AddDate(0, 0, -billedWindowDays), SettledCutoff(now)
}

// billedEligibleFrom is the first UTC day a resource's bill may count. A
// resource created after midnight has a partial first day, which would
// understate a month's run rate; one created at midnight keeps its first day.
func billedEligibleFrom(from, created time.Time) time.Time {
	created = created.UTC()
	if created.IsZero() || !created.After(from) {
		return from
	}
	day := created.Truncate(hoursPerDay * time.Hour)
	if created.After(day) {
		return day.AddDate(0, 0, 1)
	}
	return day
}

// billedRateFromObservations computes a billed rate from plugin day buckets.
// A UTC day is complete only when the plugin marked all of its buckets BILLED
// (the plugin's per-day provenance is the completeness signal), so one estimated
// or unmarked bucket drops every bucket of that day. Days outside
// [from, end) do not count. Buckets on one complete day add up. It needs
// minBilledDays distinct days in one currency; otherwise ok is false.
func billedRateFromObservations(observations []DailyObservation, from, end time.Time) (billedRate, bool) {
	daily := make(map[time.Time]float64)
	currency := ""
	var ids []string
	incomplete := make(map[time.Time]bool)
	for _, observation := range observations {
		if !observation.Billed {
			incomplete[observation.Timestamp.UTC().Truncate(hoursPerDay*time.Hour)] = true
		}
	}
	for _, observation := range observations {
		day := observation.Timestamp.UTC().Truncate(hoursPerDay * time.Hour)
		if incomplete[day] || day.Before(from) || !day.Before(end) {
			continue
		}
		bucketCurrency := observation.Currency
		if bucketCurrency == "" {
			bucketCurrency = defaultCurrency
		}
		if currency == "" {
			currency = bucketCurrency
		} else if currency != bucketCurrency {
			return billedRate{}, false
		}
		daily[day] += observation.Cost
		ids = append(ids, observation.CommitmentIDs...)
	}
	if len(daily) < minBilledDays {
		return billedRate{}, false
	}
	days := slices.SortedFunc(maps.Keys(daily), func(a, b time.Time) int { return a.Compare(b) })
	total := 0.0
	for _, day := range days {
		total += daily[day]
	}
	slices.Sort(ids)
	return billedRate{
		monthly:  total / float64(len(days)) * hoursPerMonth / hoursPerDay,
		currency: currency,
		window: BilledWindow{
			From: days[0],
			To:   days[len(days)-1],
			Days: len(days),
		},
		commitmentIDs: slices.Compact(ids),
	}, true
}

// lookupBilledRate reads resource's bill over the billed window. A nil rate
// with a nil error means there is no usable bill: the plugin returned nothing,
// fewer than minBilledDays complete days, or mixed currencies. The request
// keeps the plugin's day buckets and skips the state estimate, so a computed
// figure never becomes a billed rate.
func lookupBilledRate(
	ctx context.Context, lookup actualCostLookup, resource ResourceDescriptor, now time.Time,
) (*billedRate, *ErrorDetail) {
	from, end := billedWindowFor(now)
	ctx, cancel := context.WithTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	result, err := lookup.GetActualCostWithOptionsAndErrors(ctx, ActualCostRequest{
		Resources:               []ResourceDescriptor{resource},
		From:                    from,
		To:                      end,
		SkipStateEstimate:       true,
		RetainDailyObservations: true,
		// The bill is the plugin window. A calculated tail must not become a rate.
		ExactWindow: true,
	})
	if err != nil {
		return nil, billedLookupError(resource, err, now)
	}
	// A plugin's bill stands even when another plugin failed, as in
	// cost actual; the failure matters only when no bill was found.
	eligible := from
	if !IsExternalResource(resource) {
		created, _ := ExtractCreatedTimestamp(resource)
		eligible = billedEligibleFrom(from, created)
	}
	for i := range result.Results {
		rate, ok := billedRateFromObservations(result.Results[i].DailyObservations, eligible, end)
		if ok {
			rate.adapter = result.Results[i].Adapter
			return &rate, nil
		}
	}
	for _, detail := range result.Errors {
		if detail.Error == nil || isNoActualCostData(detail.Error) {
			continue
		}
		return nil, billedLookupError(resource, detail.Error, now)
	}
	return nil, nil
}

func billedLookupError(resource ResourceDescriptor, err error, now time.Time) *ErrorDetail {
	return &ErrorDetail{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		Error:        fmt.Errorf("billed rate unavailable, kept list price: %w", err),
		Timestamp:    now,
	}
}

// billedIdentity is the cloud id or ARN a bill lookup finds a resource by. It
// is empty for a resource that does not exist yet.
func billedIdentity(props map[string]any) string {
	for _, key := range []string{PropertyPulumiCloudID, propertyTerraformCloudID, PropertyPulumiARN, propertyTerraformARN} {
		value, ok := props[key].(string)
		value = strings.TrimSpace(value)
		if ok && value != "" && value != proto.UnknownPulumiValue {
			return value
		}
	}
	return ""
}

// billedSide is which projected side of a row may take a billed rate.
type billedSide int

const (
	billedNone billedSide = iota
	// billedBoth is an unchanged row, or an update whose list price holds.
	billedBoth
	// billedBefore is a delete: the removed resource's bill is its baseline.
	billedBefore
)

// diffBilledSide applies the billed rule to one diff row. A create never has
// a bill. A replacement keeps list price whatever ids it names: the new
// resource is a new shape that the old bill does not describe. An update takes the bill only when both list
// prices exist, have no error, and are equal, because the discount may not
// apply to a new shape. An unchanged row can take the bill without a list
// price, but not when a resource it references changes that price.
func diffBilledSide(op string, resource ResourceDescriptor, before, after *CostResult) billedSide {
	switch op {
	case DiffOperationSame:
		// It has a before price only when a resource it references changes.
		repriced := before != nil && !costResultHasError(*before)
		if billedIdentity(resource.Properties) != "" && (!repriced || listPriceHolds(before, after)) {
			return billedBoth
		}
	case DiffOperationUpdate:
		if resource.isReplacement() {
			return billedNone
		}
		forward := billedIdentity(resource.Properties)
		if forward != "" && forward == billedIdentity(resource.OldProperties) && listPriceHolds(before, after) {
			return billedBoth
		}
	case DiffOperationDelete:
		if billedIdentity(deleteBaseline(resource)) != "" {
			return billedBefore
		}
	}
	return billedNone
}

// listPriceHolds reports whether an update's two list prices are both priced
// and equal.
func listPriceHolds(before, after *CostResult) bool {
	if before == nil || after == nil || costResultHasError(*before) || costResultHasError(*after) {
		return false
	}
	if firstCurrency(before) != firstCurrency(after) {
		return false
	}
	return math.Abs(before.Monthly-after.Monthly) <= basisPriceTolerance*math.Max(1, math.Abs(after.Monthly))
}

// billedCost is the projected cost of resource at its billed rate. It copies
// list when one exists, keeping the row's identity and recommendations, and
// drops what described the list price: its notes, components, and spot
// comparison.
func billedCost(
	list *CostResult,
	resource ResourceDescriptor,
	rate billedRate,
	commitments []BilledCommitment,
) *CostResult {
	out := CostResult{ResourceType: resource.Type, ResourceID: resource.ID, Adapter: rate.adapter}
	if list != nil && !costResultHasError(*list) {
		out = *list
		out.Notes = ""
		out.Breakdown = nil
		out.BreakdownReported = false
		out.OnDemandEquivalentMonthly = nil
		out.SpotSavingsPercent = nil
	}
	out.Adapter = rate.adapter
	out.Currency = rate.currency
	out.Monthly = rate.monthly
	out.Hourly = rate.monthly / hoursPerMonth
	out.Error = nil
	out.ProjectedBasis = basisBilled
	window := rate.window
	out.BilledWindow = &window
	out.Commitments = commitments
	return &out
}

// markBilledRateFailed flags a list-price copy whose bill could not be read.
func markBilledRateFailed(cost *CostResult) {
	if cost != nil {
		cost.BilledRateFailed = true
	}
}

// listCost labels a copy of cost as list price.
func listCost(cost *CostResult) *CostResult {
	if cost == nil {
		return nil
	}
	out := *cost
	out.ProjectedBasis = basisList
	return &out
}

// billedCandidate is one resource whose bill a projection may use.
type billedCandidate struct {
	index    int
	side     billedSide
	identity ResourceDescriptor
	list     *CostResult
}

// billedSelection is the bill found for each candidate, by candidate index.
type billedSelection struct {
	rates  map[int]*billedRate
	failed map[int]bool
	errors []ErrorDetail
}

// lookupBilledRates reads each candidate's bill, at most jobs at a time.
func lookupBilledRates(
	ctx context.Context, lookup actualCostLookup, candidates []billedCandidate, jobs int, now time.Time,
) billedSelection {
	selection := billedSelection{rates: make(map[int]*billedRate, len(candidates)), failed: make(map[int]bool)}
	if len(candidates) == 0 {
		return selection
	}
	jobs = max(1, min(jobs, len(candidates)))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, jobs)
	for _, candidate := range candidates {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			rate, detail := lookupBilledRate(ctx, lookup, candidate.identity, now)
			mu.Lock()
			defer mu.Unlock()
			if detail != nil {
				selection.errors = append(selection.errors, *detail)
				selection.failed[candidate.index] = true
			}
			if rate != nil {
				if candidate.list != nil && !costResultHasError(*candidate.list) &&
					firstCurrency(candidate.list) != rate.currency {
					return
				}
				selection.rates[candidate.index] = rate
			}
		})
	}
	wg.Wait()
	slices.SortFunc(selection.errors, func(a, b ErrorDetail) int {
		return strings.Compare(a.ResourceID, b.ResourceID)
	})
	return selection
}

// applyDiffBasis labels every priced side of the diff with its basis and, when
// the engine projects billed, replaces eligible sides with the billed rate.
// before and after are indexed like resources and are replaced with copies.
// A failed billed lookup keeps the list price and is returned, never added to
// the pricing errors. A canceled or expired caller context is the caller's
// error, not a billed-lookup failure.
//
// A row whose list-price lookup failed keeps that failure and its list basis:
// Overview cannot tell a failed lookup from one with no price either, and both
// must show the same amounts.
func (e *Engine) applyDiffBasis(
	ctx context.Context, resources []ResourceDescriptor, ops []string, before, after []*CostResult,
	pricingErrs []ErrorDetail,
) ([]ErrorDetail, error) {
	var selection billedSelection
	var candidates []billedCandidate
	if e.ProjectedBasis() == config.ProjectedBasisBilled {
		candidates = diffBilledCandidates(resources, ops, before, after, pricingErrs)
		selection = lookupBilledRates(ctx, e, candidates, e.getWorkerCount(len(candidates)), e.now())
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	sides := make(map[int]billedSide, len(candidates))
	for _, candidate := range candidates {
		sides[candidate.index] = candidate.side
	}
	var commitmentEnds map[string]time.Time
	for i, resource := range resources {
		rate, billed := selection.rates[i]
		if !billed {
			before[i], after[i] = listCost(before[i]), listCost(after[i])
			if selection.failed[i] {
				markBilledRateFailed(before[i])
				if sides[i] == billedBoth {
					markBilledRateFailed(after[i])
				}
			}
			continue
		}
		if commitmentEnds == nil && len(rate.commitmentIDs) > 0 {
			commitmentEnds = e.commitmentEnds(ctx)
		}
		commitments := billedCommitments(rate.commitmentIDs, commitmentEnds, e.now())
		switch sides[i] {
		case billedBoth:
			after[i] = billedCost(after[i], resource, *rate, commitments)
			before[i] = billedCost(before[i], resource, *rate, commitments)
		case billedBefore:
			before[i] = billedCost(before[i], resource, *rate, commitments)
			after[i] = listCost(after[i])
		case billedNone:
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return selection.errors, nil
}

// diffBilledCandidates lists the diff rows whose bill a billed projection may
// use. A row whose list lookup failed is skipped: it keeps its failure.
func diffBilledCandidates(
	resources []ResourceDescriptor, ops []string, before, after []*CostResult, pricingErrs []ErrorDetail,
) []billedCandidate {
	errsByResource := errorsByResource(pricingErrs)
	var candidates []billedCandidate
	for i, resource := range resources {
		errs := errsByResource[resourceKey{resource.Type, resource.ID}]
		switch side := diffBilledSide(ops[i], resource, before[i], after[i]); side {
		case billedBoth:
			if listPriceFailed(after[i], errs) || (before[i] != nil && listPriceFailed(before[i], errs)) {
				continue
			}
			candidates = append(candidates, billedCandidate{
				index: i, side: side, identity: identityDescriptor(resource, resource.Properties), list: after[i],
			})
		case billedBefore:
			if listPriceFailed(before[i], errs) {
				continue
			}
			candidates = append(candidates, billedCandidate{
				index: i, side: side, identity: identityDescriptor(resource, deleteBaseline(resource)), list: before[i],
			})
		case billedNone:
		}
	}
	return candidates
}

// identityDescriptor is the descriptor a bill lookup sends: the resource with
// the properties that name the side being looked up.
func identityDescriptor(resource ResourceDescriptor, props map[string]any) ResourceDescriptor {
	out := resource
	out.Properties = props
	out.OldProperties = nil
	out.Refs = nil
	out.Resolved = nil
	return out
}

// billedCommitments lists the commitments a billed rate depends on, with each
// end date a plugin returned. A commitment ending inside the warning horizon
// is EndsSoon. No end date is invented.
func billedCommitments(ids []string, ends map[string]time.Time, now time.Time) []BilledCommitment {
	if len(ids) == 0 {
		return nil
	}
	out := make([]BilledCommitment, 0, len(ids))
	for _, id := range ids {
		commitment := BilledCommitment{ID: id}
		if end, ok := ends[id]; ok {
			endsAt := end
			commitment.EndsAt = &endsAt
			commitment.EndsSoon = !end.Before(now) && end.Sub(now) <= commitmentWarningHorizon
		}
		out = append(out, commitment)
	}
	return out
}

func isBilled(cost *CostResult) bool {
	return cost != nil && cost.ProjectedBasis == basisBilled
}

type resourceKey struct{ typ, id string }

func errorsByResource(errs []ErrorDetail) map[resourceKey][]ErrorDetail {
	byResource := make(map[resourceKey][]ErrorDetail, len(errs))
	for _, detail := range errs {
		key := resourceKey{detail.ResourceType, detail.ResourceID}
		byResource[key] = append(byResource[key], detail)
	}
	return byResource
}

// listPriceFailed is the one rule for a list price whose lookup failed, shared
// by the projected comparison and Overview: an error other than NO_COST_DATA,
// or a NO_COST_DATA placeholder or missing result left by a plugin call that
// failed. cost is a side that was priced; errs are the resource's own pricing
// errors. A priced result never failed, even when a fallback plugin errored
// before another priced it, and an empty plugin answer (ErrNoCostData) is not
// a failure.
func listPriceFailed(cost *CostResult, errs []ErrorDetail) bool {
	if listLookupFailed(cost) {
		return true
	}
	return (cost == nil || costResultHasError(*cost)) && firstPluginFailure(errs) != nil
}

// listLookupFailed reports a list price whose lookup failed. NO_COST_DATA is
// not a failure: no plugin prices the type, and the bill can stand alone.
func listLookupFailed(cost *CostResult) bool {
	if cost == nil || !costResultHasError(*cost) {
		return false
	}
	return cost.Error == nil || cost.Error.Code != ErrCodeNoCostData
}
