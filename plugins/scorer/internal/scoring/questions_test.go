package scoring

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/plugins/scorer/internal/backends/jev"
)

func questionsJSON(t *testing.T, req jev.Request) string {
	t.Helper()
	b, err := json.Marshal(req.Questions)
	require.NoError(t, err)
	return string(b)
}

func TestQuestionName_UsesPositionOnly(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "risk:#7", questionName("risk", 7))
	assert.Equal(t, "priority:#0", questionName("priority", 0))
}

func TestQuestions_WordingCoversRiskKinds(t *testing.T) {
	t.Parallel()

	risk := riskQuestion(0, nil)
	for _, want := range []string{"downtime", "data loss", "performance regression", "financial commitment"} {
		assert.Contains(t, risk.Instructions, want)
	}
}

func TestQuestions_PriorityIsPlainFourLevelScale(t *testing.T) {
	t.Parallel()

	q := priorityQuestion(0, nil)
	assert.Equal(t, "score", q.Type)
	assert.Equal(t, []string{"Ignore", "Low", "Medium", "High"}, q.Criteria)
	b, err := json.Marshal(q)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "$")
	assert.NotRegexp(t, `(?i)dollar|usd|\$`, q.Instructions)
}

func TestQuestions_NoQuestionPositionsOverlapAcrossSignals(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	for _, sig := range perRecordSignals() {
		q := sig.build(3, nil)
		assert.Contains(t, q.Instructions, "position is 3")
		assert.False(t, seen[q.Instructions])
		seen[q.Instructions] = true
	}
	assert.Contains(t, duplicateQuestion(3).Instructions, "position is 3")
}

func TestQuestions_SupportHintRaisesUrgencyAndLeavesRiskAlone(t *testing.T) {
	t.Parallel()

	plain := makeRec("a", "res-a")
	aging := makeRec("b", "res-b")
	aging.Resource.SupportLifecycle = &pbc.SupportLifecycle{CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE}
	vulnerable := makeRec("c", "res-c")
	vulnerable.Resource.Vulnerabilities = &pbc.VulnerabilitySummary{}

	hinted := map[string]bool{signalWorth: true, signalPriority: true}
	for _, sig := range perRecordSignals() {
		base := sig.build(0, nil)
		assert.Equal(t, base, sig.build(0, plain), sig.name)
		for _, rec := range []*pbc.Recommendation{aging, vulnerable} {
			want := base
			if hinted[sig.name] {
				want.Instructions += supportHint
			}
			assert.Equal(t, want, sig.build(0, rec), sig.name)
		}
	}
}

func TestScore_SupportHintFollowsItsRecordInAMixedBatch(t *testing.T) {
	t.Parallel()

	recs := makeRecs(3)
	recs[1].Resource.SupportLifecycle = &pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
	}
	fb := &fakeBackend{}
	score(t, newScorer(fb, nil), &pbc.ScoreRecommendationsRequest{Recommendations: recs})

	asked := map[string]bool{}
	for _, req := range fb.recorded() {
		for _, rec := range recs {
			if key, ok := questionKey(req, signalPriority, rec.GetId()); ok {
				asked[rec.GetId()] = strings.Contains(req.Questions[key].Instructions, supportHint)
			}
		}
	}
	assert.Equal(t, map[string]bool{recs[0].GetId(): false, recs[1].GetId(): true, recs[2].GetId(): false}, asked)
}
