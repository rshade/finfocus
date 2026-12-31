package blame

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

func BenchmarkAnalyze200Resources(b *testing.B) {
	in := Input{Query: testQuery(nil), Now: scoreNow(), Stack: "dev"}
	changes := make(map[string]ResourceChangeSummary)
	for i := range 200 {
		urn := fmt.Sprintf("%s-%d", testURN, i)
		in.Targets = append(in.Targets, Target{URN: urn, Type: "aws:rds/instance:Instance"})
		for day := range 14 {
			amount := 10 + float64(day%3)
			if i%4 == 0 && day >= 10 {
				amount *= 3
			}
			in.Daily = append(in.Daily, history.DailyPoint{
				ResourceID: urn, Day: dec(13 + day), Currency: "USD", Amount: amount,
				Provenance: history.DailyProvenanceBilled,
			})
		}
		if i%8 == 0 {
			changes[urn] = ResourceChangeSummary{Operation: OperationUpdate}
		}
	}
	in.Deployments = []Deployment{{
		DeploymentEvent: DeploymentEvent{Version: 6, Timestamp: dec(23)}, Changes: changes, Verified: true,
	}}
	for b.Loop() {
		require.NotEmpty(b, Analyze(in).Inflections)
	}
}
