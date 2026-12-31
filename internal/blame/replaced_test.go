package blame

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplacementIsNoCreationProof(t *testing.T) {
	t.Parallel()
	at := func(day int) time.Time { return dec(day).Add(10 * time.Hour) }
	did := func(version, day int, operation string) Deployment {
		return update(version, at(day), changes{testURN: {Operation: operation}})
	}
	for name, tc := range map[string]struct {
		created     time.Time
		deployments []Deployment
		day         int
		kind        lifecycleKind
		want        bool
	}{
		"creation time of the replacement": {
			at(22).Add(-time.Minute), []Deployment{did(5, 22, OperationReplace)}, 22, lifecycleCreated, false,
		},
		"creation time in the update's last second": {
			at(22).Add(500 * time.Millisecond), []Deployment{did(5, 22, OperationReplace)}, 22, lifecycleCreated, false,
		},
		"the update finished the next day": {
			at(21), []Deployment{did(5, 22, OperationReplace)}, 21, lifecycleCreated, false,
		},
		"creation time after the replacement": {
			at(22), []Deployment{did(5, 21, OperationReplace)}, 22, lifecycleCreated, true,
		},
		"created, and replaced after the state was read": {
			at(21).Add(-time.Minute), []Deployment{did(5, 21, OperationCreate), did(6, 22, OperationReplace)},
			21, lifecycleCreated, true,
		},
		"created and replaced within the window": {
			at(22).Add(-time.Minute), []Deployment{did(5, 21, OperationCreate), did(6, 22, OperationReplace)},
			22, lifecycleCreated, true,
		},
		"created and replaced the day before the first cost": {
			time.Time{}, []Deployment{did(5, 21, OperationCreate), did(6, 21, OperationReplace)},
			22, lifecycleCreated, true,
		},
		"a replacement shows that a deleted resource was back": {
			time.Time{}, []Deployment{did(5, 21, OperationDelete), did(6, 22, OperationReplace)},
			22, lifecycleDeleted, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			past := newCorrelator(DefaultCorrelationWindow, SourcePulumiCloud, tc.deployments)
			target := Target{URN: testURN, Created: tc.created}
			assert.Equal(t, tc.want, past.proof(target)(time.Time{}, dec(tc.day), tc.kind))
		})
	}
}

func TestReplacedWithoutEarlierCostIsNoted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		amounts []float64
		from    int
		want    bool
	}{
		"first cost at the replacement": {[]float64{6, 12, 12, 12}, 22, true},
		"never reaches the minimum":     {[]float64{.2, .4, .4, .4}, 22, false},
		"earlier cost is known":         {[]float64{12, 12, 12, 12, 12, 12, 12, 12}, 15, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := input(billed(tc.from, tc.amounts...), testURN)
			in.Deployments = []Deployment{
				update(5, dec(22).Add(time.Hour), changes{testURN: {Operation: OperationReplace}}),
			}
			report := Analyze(in)
			assert.Empty(t, report.Inflections)
			noted := strings.Contains(strings.Join(report.Availability.Notes, "\n"), "before the replacement")
			assert.Equal(t, tc.want, noted)

			in.Query.From = dec(24)
			assert.Empty(t, Analyze(in).Availability.Notes, "the replacement is outside the window")
		})
	}
}

func TestReplacementAcrossMidnightIsNoted(t *testing.T) {
	t.Parallel()
	for _, window := range []time.Duration{24 * time.Hour, DefaultCorrelationWindow} {
		t.Run(window.String(), func(t *testing.T) {
			t.Parallel()
			in := input(billed(21, 2, 12, 12, 12), testURN)
			in.Query.CorrelationWindow = window
			in.Targets[0].Created = dec(22).Add(-10 * time.Minute)
			in.Deployments = []Deployment{
				update(5, dec(22).Add(10*time.Minute), changes{testURN: {Operation: OperationReplace}}),
			}
			report := Analyze(in)
			assert.Empty(t, report.Inflections)
			assert.Contains(t, strings.Join(report.Availability.Notes, "\n"), "before the replacement")
		})
	}
}

// A replacement is not a hidden shift, so it is noted once and not counted.
func TestReplacedAndHiddenShiftsAreNotedApart(t *testing.T) {
	t.Parallel()
	points := join(step(testURN, 2, 2.5), pointsFor("replaced", 22, 12, 12, 12))
	in := input(points, testURN, "replaced")
	in.Deployments = []Deployment{
		update(5, dec(22).Add(time.Hour), changes{"replaced": {Operation: OperationReplace}}),
	}
	report := Analyze(in)
	assert.Empty(t, report.Inflections)
	require.Len(t, report.Availability.Notes, 2)
	assert.Contains(t, report.Availability.Notes[0], "1 shift below the minimum")
	assert.Contains(t, report.Availability.Notes[1], "found for replaced, so")
}

func TestReplacedNoteStaysShort(t *testing.T) {
	t.Parallel()
	require.Contains(t, replacedNote([]string{"a"}), "found for a, so")
	assert.Contains(t, replacedNote([]string{"a", "b", "c"}), "found for a and 2 more, so")
}
