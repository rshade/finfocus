package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// mandatoryFailConn fails every resource and counts the calls.
type mandatoryFailConn struct {
	grpc.ClientConnInterface

	calls int
}

func (c *mandatoryFailConn) Invoke(_ context.Context, _ string, in, out any, _ ...grpc.CallOption) error {
	c.calls++
	resp := out.(*pbc.EvaluatePoliciesResponse)
	for range in.(*pbc.EvaluatePoliciesRequest).GetResources() {
		resp.Results = append(resp.Results, &pbc.PolicyResult{Result: &pbc.PolicyResult_Evaluation{
			Evaluation: &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{{
				RuleId: "owner", Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_FAIL,
				Severity: pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY, Message: "missing tag owner",
			}}},
		}})
	}
	return nil
}

// A mandatory failure shows in the report but never fails the command: that is
// what policy check is for.
func TestCostProjectedShowsPolicyWithoutGating(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_HISTORY_ENABLED", "false")
	conn := &mandatoryFailConn{}
	pricing := &pluginhost.Client{Name: "pricing", API: &skuPreviewClient{}}
	policy := &pluginhost.Client{
		Name: "policy", API: &noPriceAPI{}, Conn: conn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
	}
	run := func(output string, clients ...*pluginhost.Client) string {
		t.Helper()
		var out bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetContext(t.Context())
		cmd.SetOut(&out)
		cmd.SetErr(&bytes.Buffer{})
		require.NoError(t, executeCostProjected(cmd, costProjectedParams{
			pulumiJSONPath: "testdata/policy/deleted-template.json",
			output:         output,
			utilization:    1,
			openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
				return clients, func() {}, nil
			},
		}))
		return out.String()
	}

	table := run("table", pricing, policy)
	assert.Equal(t, 1, conn.calls)
	assert.Contains(t, table, "mandatory fail")
	assert.Contains(t, table, `"policy" "owner" mandatory: "missing tag owner"`)

	decode := func(text string) map[string]any {
		t.Helper()
		var doc map[string]map[string]any
		require.NoError(t, json.Unmarshal([]byte(text), &doc))
		return doc["finfocus"]
	}
	with, without := decode(run("json", pricing, policy)), decode(run("json", pricing))
	assert.Equal(t, true, with["policy"].(map[string]any)["mandatoryFailure"])
	delete(with, "policy")
	for _, resource := range with["resources"].([]any) {
		delete(resource.(map[string]any), "policy")
	}
	assert.Equal(t, without, with, "policy results must not change any cost")
}
