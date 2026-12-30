package blame

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlateauFiresOnceAtOnset(t *testing.T) {
	t.Parallel()
	got := score(testQuery(nil), billed(13, 10, 10, 10, 10, 10, 10, 10, 40, 40, 41, 40, 40, 40, 40), noProof)
	assert.Equal(t, []int{20}, shiftDays(got))
}

func TestWarmUpReportsASecondJump(t *testing.T) {
	t.Parallel()
	got := score(testQuery(nil), billed(13, 10, 10, 10, 10, 10, 10, 10, 40, 40, 60, 60), noProof)
	require.Equal(t, []int{20, 22}, shiftDays(got))
	assert.InDelta(t, 40, got[1].baseline, 0, "the second jump is measured from the new level")
	assert.Equal(t, dec(20), got[1].window.Start)
	assert.Equal(t, dec(21), got[1].window.End)

	small := score(testQuery(nil), billed(13, 10, 10, 10, 10, 10, 10, 10, 40, 40, 43.9), noProof)
	assert.Equal(t, []int{20}, shiftDays(small), "under 10%")
	cents := score(testQuery(nil), billed(13, 1, 1, 1, 1, 1, 1, 1, 3, 3, 3.9), noProof)
	assert.Equal(t, []int{20}, shiftDays(cents), "over 10% but under --min-delta")
}

func TestRollingRuleResumesAfterFivePostOnsetDays(t *testing.T) {
	t.Parallel()
	got := score(testQuery(nil), billed(12, 10, 10, 10, 10, 10, 10, 10, 10, 40, 40, 40, 40, 40, 43), noProof)
	require.Equal(t, []int{20, 25}, shiftDays(got), "7% is under the warm-up rule and over the 5% flat rule")
	assert.InDelta(t, 40, got[1].baseline, 0)
	assert.Equal(t, dec(20), got[1].window.Start, "days before the onset are not in the baseline")
}
