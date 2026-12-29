package history

import (
	"cmp"
	"slices"
	"time"
)

// SeriesByResource folds points into one per resource id, UTC day, and currency,
// for a reader that wants what a URN cost each day rather than one cloud
// resource's bill. The returned points have no CloudIdentity and no ARN.
//
// Different cloud resources under one URN, such as an instance and its
// replacement, are added, with two exceptions. An estimate from an earlier write
// gives way to a later write for the same day, because it covers a resource that
// was no longer collected. Two resources with the same ARN share one bill, so
// only one of them is counted.
//
// A migrated record is never added to them: it can be the same bill, stored
// before the owner was recorded. It is used when it is the day's only record, or
// when the keep rule protects it from the others.
func SeriesByResource(points []DailyPoint) []DailyPoint {
	type resourceDay struct{ resourceID, day string }
	days := make(map[resourceDay][]DailyPoint, len(points))
	for _, point := range points {
		id := resourceDay{resourceID: point.ResourceID, day: point.Day.UTC().Format(time.DateOnly)}
		days[id] = append(days[id], point)
	}
	series := make([]DailyPoint, 0, len(points))
	for _, day := range days {
		series = append(series, foldResourceDay(day)...)
	}
	slices.SortFunc(series, compareDailyPoints)
	return series
}

// UniqueDailyPoints keeps one point per key. A state can list one cloud resource
// twice under its URN, and a plugin then returns the same bill for both rows.
func UniqueDailyPoints(points []DailyPoint) []DailyPoint {
	return countOnce(points, func(point DailyPoint) string {
		return dailyDayKey(point) + normalizeDailyCurrency(point.Currency)
	})
}

func foldResourceDay(points []DailyPoint) []DailyPoint {
	var owned, migrated []DailyPoint
	for _, point := range points {
		if point.CloudIdentity == "" {
			migrated = append(migrated, point)
		} else {
			owned = append(owned, point)
		}
	}
	owned = countOnce(dropOlderEstimates(owned), func(point DailyPoint) string {
		if point.ARN == "" {
			return ""
		}
		return point.ARN + dailyKeySeparator + point.Currency
	})
	provenance := FoldDailyProvenance(provenances(owned))
	if len(owned) == 0 || keepDailyDay(provenances(migrated), provenance) {
		return migrated
	}
	byCurrency := make(map[string]int, 1)
	var folded []DailyPoint
	for _, point := range owned {
		at, seen := byCurrency[point.Currency]
		if !seen {
			byCurrency[point.Currency] = len(folded)
			point.CloudIdentity, point.ARN = "", ""
			point.Provenance = provenance
			folded = append(folded, point)
			continue
		}
		folded[at].Amount += point.Amount
		if point.WrittenAt.After(folded[at].WrittenAt) {
			folded[at].WrittenAt = point.WrittenAt
		}
	}
	return folded
}

func dropOlderEstimates(points []DailyPoint) []DailyPoint {
	var newest time.Time
	for _, point := range points {
		if point.WrittenAt.After(newest) {
			newest = point.WrittenAt
		}
	}
	return slices.DeleteFunc(slices.Clone(points), func(point DailyPoint) bool {
		return NormalizeDailyProvenance(point.Provenance) == DailyProvenanceEstimated && point.WrittenAt.Before(newest)
	})
}

// countOnce keeps the best point of those with the same non-empty key, and every
// point whose key is empty. A bill is better than an unknown amount, which is
// better than an estimate. Then the later write is better, and within one write
// the larger amount, because the smaller one covers part of the day.
func countOnce(points []DailyPoint, key func(DailyPoint) string) []DailyPoint {
	index := make(map[string]int, len(points))
	counted := make([]DailyPoint, 0, len(points))
	for _, point := range points {
		id := key(point)
		at, seen := index[id]
		switch {
		case id == "" || !seen:
			index[id] = len(counted)
			counted = append(counted, point)
		case compareDailyEvidence(point, counted[at]) > 0:
			counted[at] = point
		}
	}
	return counted
}

func compareDailyEvidence(a, b DailyPoint) int {
	return cmp.Or(
		cmp.Compare(dailyEvidenceRank(a.Provenance), dailyEvidenceRank(b.Provenance)),
		a.WrittenAt.Compare(b.WrittenAt),
		cmp.Compare(a.Amount, b.Amount),
	)
}

func dailyEvidenceRank(provenance DailyProvenance) int {
	return slices.Index([]DailyProvenance{
		DailyProvenanceEstimated, DailyProvenanceUnknown, DailyProvenanceBilled,
	}, NormalizeDailyProvenance(provenance))
}

func provenances(points []DailyPoint) []DailyProvenance {
	values := make([]DailyProvenance, len(points))
	for i, point := range points {
		values[i] = point.Provenance
	}
	return values
}
