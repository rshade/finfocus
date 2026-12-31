package blame

import (
	"time"

	"github.com/rshade/finfocus/internal/history"
)

const testURN = "urn:pulumi:dev::demo::aws:rds/instance:Instance::db"

// scoreNow has the settled cutoff 2026-12-27T00:00:00Z.
func scoreNow() time.Time { return time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC) }

func dec(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func ptr(value float64) *float64 { return &value }

func testQuery(change func(*Query)) Query {
	query, err := ParseQuery(RawQuery{Direction: "all"}, scoreNow())
	if err != nil {
		panic(err)
	}
	if change != nil {
		change(&query)
	}
	return query
}

// series is one point per day from the given December day; a negative amount is
// a day with no data.
func series(from int, provenance history.DailyProvenance, amounts ...float64) []history.DailyPoint {
	var points []history.DailyPoint
	for i, amount := range amounts {
		if amount < 0 {
			continue
		}
		points = append(points, history.DailyPoint{
			ResourceID: testURN, Day: dec(from + i), Currency: "USD", Amount: amount, Provenance: provenance,
		})
	}
	return points
}

func billed(from int, amounts ...float64) []history.DailyPoint {
	return series(from, history.DailyProvenanceBilled, amounts...)
}

func noProof(_, _ time.Time, _ lifecycleKind) bool { return false }

func quiet(proof lifecycleProof) seriesEvidence {
	return seriesEvidence{proof: proof, mayChangeOn: func(time.Time) bool { return false }}
}

func score(query Query, points []history.DailyPoint, proof lifecycleProof) []shift {
	return scoreSeries(query, scoreNow(), points, quiet(proof)).shifts
}

func shiftDays(shifts []shift) []int {
	days := make([]int, 0, len(shifts))
	for _, found := range shifts {
		days = append(days, found.day.Day())
	}
	return days
}
