package blame

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

func provenOn(day time.Time, kind lifecycleKind) lifecycleProof {
	return func(_, at time.Time, asked lifecycleKind) bool { return asked == kind && at.Equal(day) }
}

func TestChangeDuringADayIsOneShift(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		points             []history.DailyPoint
		proof              lifecycleProof
		day                int
		baseline, observed float64
	}{
		"increase": {billed(15, 24, 24, 24, 24, 24, 30, 48, 48, 48), noProof, 20, 24, 48},
		"decrease": {billed(15, 48, 48, 48, 48, 48, 42, 24, 24, 24), noProof, 20, 48, 24},
		"create":   {billed(21, 6, 24, 24, 24), provenOn(dec(21), lifecycleCreated), 21, 0, 24},
		"delete":   {billed(16, 48, 48, 48, 48, 48, 12), provenOn(dec(22), lifecycleDeleted), 21, 48, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := score(testQuery(nil), tc.points, tc.proof)
			require.Equal(t, []int{tc.day}, shiftDays(got))
			assert.InDelta(t, tc.baseline, got[0].baseline, 0)
			assert.InDelta(t, tc.observed, got[0].observed, 0)
		})
	}
}

func TestSecondDayStaysASeparateShift(t *testing.T) {
	t.Parallel()
	points := billed(15, 24, 24, 24, 24, 24, 30, 48, 48, 48)
	busy := seriesEvidence{proof: noProof, mayChangeOn: func(day time.Time) bool { return day.Equal(dec(21)) }}
	got := scoreSeries(testQuery(nil), scoreNow(), points, busy).shifts
	assert.Equal(t, []int{20, 21}, shiftDays(got), "an update on the second day can be a second cause")

	back := score(testQuery(nil), billed(15, 10, 10, 10, 10, 10, 40, 10, 10), noProof)
	assert.Equal(t, []int{20, 21}, shiftDays(back), "a spike that ends is two shifts")
	gap := score(testQuery(nil), billed(15, 24, 24, 24, 24, 24, 30, -1, 48, 48), noProof)
	assert.Equal(t, []int{20, 22}, shiftDays(gap), "only the very next day completes a day")
	climb := score(testQuery(nil), billed(15, 10, 10, 10, 10, 10, 20, 30, 40, 40), noProof)
	assert.Equal(t, []int{20, 22}, shiftDays(climb), "a day is completed once")
}

func TestUpdateOnTheSecondDayComesFromTheHistory(t *testing.T) {
	t.Parallel()
	points := pointsFor("db", 15, 24, 24, 24, 24, 24, 30, 48, 48, 48)
	first := update(4, dec(20).Add(18*time.Hour), changes{"db": skuChange("db")})
	unread := update(5, dec(21).Add(time.Hour), nil)
	unread.Verified = false
	for name, tc := range map[string]struct {
		second Deployment
		want   int
	}{
		"changed it":          {update(5, dec(21).Add(time.Hour), changes{"db": skuChange("db")}), 2},
		"changed another":     {update(5, dec(21).Add(time.Hour), changes{"web": skuChange("web")}), 1},
		"not verified":        {unread, 2},
		"on a later day":      {update(5, dec(22).Add(time.Hour), changes{"db": skuChange("db")}), 1},
		"changed it silently": {update(5, dec(21), changes{"db": {Operation: OperationUpdate, Undisclosed: true}}), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := input(points, "db")
			in.Deployments = []Deployment{first, tc.second}
			report := Analyze(in)
			require.Len(t, report.Inflections, tc.want)
			assert.Equal(t, "2026-12-20", report.Inflections[tc.want-1].Date)
			if tc.want == 1 {
				cause := report.Inflections[0].Causes[0]
				assert.InDelta(t, 730, cause.MonthlyDelta, 1e-9)
				assert.Equal(t, 4, cause.PrimaryUpdate.Version)
			}
		})
	}
}

func TestWarmUpForgetsOldDays(t *testing.T) {
	t.Parallel()
	query := testQuery(func(q *Query) { q.From = dec(1) })
	points := append(billed(1, 20, 20, 20, 20, 20, 40), billed(26, 60)...)
	assert.Equal(t, []int{6}, shiftDays(score(query, points, noProof)), "December 6 is 20 days old")
	near := append(billed(1, 20, 20, 20, 20, 20, 40), billed(20, 60)...)
	assert.Equal(t, []int{6, 20}, shiftDays(score(query, near, noProof)), "14 days is still inside")
}

func TestCreditsAreScoredBySize(t *testing.T) {
	t.Parallel()
	credits := func(amounts ...float64) []history.DailyPoint {
		points := make([]history.DailyPoint, 0, len(amounts))
		for i, amount := range amounts {
			points = append(points, history.DailyPoint{
				ResourceID: "db", Day: dec(15 + i), Currency: "USD", Amount: amount,
				Provenance: history.DailyProvenanceBilled,
			})
		}
		return points
	}
	small := credits(-100, -100, -100, -100, -100, -101.5, -101.5)
	assert.Empty(t, score(testQuery(nil), small, noProof), "1.5% is noise for a credit too")
	report := Analyze(input(credits(-10, -10, -10, -10, -10, -5, -5), "db"))
	require.Len(t, report.Inflections, 1)
	cause := report.Inflections[0].Causes[0]
	assert.InDelta(t, 5, cause.DailyDelta, 0)
	assert.InDelta(t, 50, *cause.PercentChange, 0, "the sign follows the change")
}

func TestDeletionExtendsAnEstimatedWindow(t *testing.T) {
	t.Parallel()
	in := input(estimated(24, 24, 24, 24, 24), testURN)
	in.Query = testQuery(func(q *Query) { q.Direction = DirectionDecrease })
	in.Deployments = []Deployment{update(9, dec(28).Add(time.Hour), changes{testURN: {Operation: OperationDelete}})}
	report := Analyze(in)
	require.Len(t, report.Inflections, 1)
	assert.Equal(t, "2026-12-28", report.Inflections[0].Date)
	assert.Equal(t, dec(29).Add(-time.Second), report.Window.End)
}

func TestHiddenAndNewerUpdatesAreListed(t *testing.T) {
	t.Parallel()
	hidden := changes{testURN: {Operation: OperationUpdate, Undisclosed: true}}
	got := correlate(dec(20), update(4, dec(20), hidden))
	assert.Equal(t, Unattributed, got.classification)
	assert.Equal(t, ReasonUnverifiedUpdate, got.reason)
	assert.Equal(t, []int{4}, versions(got.candidates))

	unread := func(version int, at time.Time) Deployment {
		deployment := update(version, at, nil)
		deployment.Verified = false
		return deployment
	}
	got = correlate(dec(20), unread(3, dec(19)), update(4, dec(20), changes{testURN: skuChange(testURN)}),
		unread(5, dec(20).Add(time.Hour)))
	assert.Equal(t, Direct, got.classification)
	assert.Equal(t, 4, got.primary.Version)
	assert.Equal(t, []int{5}, versions(got.candidates), "an older one did not have the last word")
}

func TestParseQueryLimitsTheRange(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		raw  RawQuery
		want string
	}{
		"366 days, both ends included": {RawQuery{From: "2025-12-20", To: "2026-12-20"}, ""},
		"exactly 366 days":             {RawQuery{From: "2025-12-19T00:00:00Z", To: "2026-12-20T00:00:00Z"}, ""},
		"half a day over":              {RawQuery{From: "2025-12-19T00:00:00Z", To: "2026-12-20T12:00:00Z"}, "367 days"},
		"a day over":                   {RawQuery{From: "2025-12-19", To: "2026-12-20"}, "367 days"},
		"no end":                       {RawQuery{From: "2022-01-15"}, "max 366 days"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseQuery(tc.raw, scoreNow())
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
}
