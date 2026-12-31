package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// A Terraform plan that changes nothing still lists its resources, so a policy
// source answers for them as it does for an unchanged Pulumi stack.
func TestCostProjectedTerraformNoChangesShowsPolicy(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_HISTORY_ENABLED", "false")
	t.Chdir(t.TempDir())
	plan := filepath.Join(t.TempDir(), "plan.json")
	require.NoError(t, os.WriteFile(plan, []byte(`{"format_version":"1.2","resource_changes":[{
		"address":"aws_instance.web","mode":"managed","type":"aws_instance","name":"web",
		"provider_name":"registry.terraform.io/hashicorp/aws",
		"change":{"actions":["no-op"],
			"before":{"instance_type":"t3.micro","availability_zone":"us-east-1a"},
			"after":{"instance_type":"t3.micro","availability_zone":"us-east-1a"},"after_unknown":{}}}]}`), 0o600))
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
			terraformPlan: plan, output: output, utilization: 1,
			openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
				return clients, func() {}, nil
			},
		}))
		return out.String()
	}

	table := run("table", pricing, policy)
	assert.Equal(t, 1, conn.calls)
	assert.True(t, strings.HasPrefix(table, noChangesMessage+"\n\nPOLICY\n"), table)
	assert.Contains(t, table, `aws_instance.web: "policy" "owner" mandatory: "missing tag owner"`)
	assert.NotContains(t, table, "COST DIFF")

	without := run("table", pricing)
	assert.Equal(t, noChangesMessage+"\n", without)

	withJSON := run("json", pricing, policy)
	plainJSON := run("json", pricing)
	var with, plain map[string]map[string]any
	require.NoError(t, json.Unmarshal([]byte(withJSON), &with))
	require.NoError(t, json.Unmarshal([]byte(plainJSON), &plain))
	assert.Equal(t, true, with["finfocus"]["policy"].(map[string]any)["mandatoryFailure"])
	delete(with["finfocus"], "policy")
	assert.Equal(t, plain, with, "policy results must not change the empty plan")
}

const unchangedTerraformPlan = `{"format_version":"1.2","resource_changes":[{
	"address":"aws_instance.web","mode":"managed","type":"aws_instance","name":"web",
	"provider_name":"registry.terraform.io/hashicorp/aws",
	"change":{"actions":["no-op"],
		"before":{"id":"i-1","instance_type":"t3.micro","availability_zone":"us-east-1a"},
		"after":{"id":"i-1","instance_type":"t3.micro","availability_zone":"us-east-1a"},"after_unknown":{}}}]}`

// runUnchangedTerraform runs cost projected --basis billed on a plan that
// changes nothing and returns stdout and stderr.
func runUnchangedTerraform(t *testing.T, output string, open projectedPluginOpener, filter ...string) (string, string) {
	t.Helper()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_HISTORY_ENABLED", "false")
	t.Chdir(t.TempDir())
	plan := filepath.Join(t.TempDir(), "plan.json")
	require.NoError(t, os.WriteFile(plan, []byte(unchangedTerraformPlan), 0o600))
	var out, errOut bytes.Buffer
	cmd := &cobra.Command{}
	cmd.Flags().String(projectedBasisFlag, "", "")
	require.NoError(t, cmd.Flags().Set(projectedBasisFlag, "billed"))
	cmd.SetContext(t.Context())
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	require.NoError(t, executeCostProjected(cmd, costProjectedParams{
		terraformPlan: plan, output: output, utilization: 1, openPlugins: open, filter: filter,
	}))
	return out.String(), errOut.String()
}

// The cost report of such a plan needs no plugin, so a broken plugin folder
// must not fail it.
//
//nolint:paralleltest // runUnchangedTerraform sets the environment and changes directory.
func TestCostProjectedTerraformNoChangesSurvivesPluginError(t *testing.T) {
	out, errOut := runUnchangedTerraform(t, "table",
		func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return nil, nil, errors.New("plugin folder unreadable")
		})
	assert.Equal(t, noChangesMessage+"\n", out)
	assert.Contains(t, errOut, "Policy results are not available: plugin folder unreadable")
}

// A command canceled while its plugins start must not report success.
func TestCostProjectedTerraformNoChangesStopsWhenCanceled(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_HISTORY_ENABLED", "false")
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("plan.json", []byte(unchangedTerraformPlan), 0o600))
	ctx, cancel := context.WithCancel(t.Context())
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	err := executeCostProjected(cmd, costProjectedParams{
		terraformPlan: "plan.json", output: "table", utilization: 1,
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			cancel()
			return nil, func() {}, nil
		},
	})
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, out.String())
}

type failingBillClient struct{ skuPreviewClient }

func (*failingBillClient) GetActualCost(
	context.Context, *proto.GetActualCostRequest, ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	return nil, errors.New("cost explorer throttled")
}

//nolint:paralleltest // runUnchangedTerraform sets the environment and changes directory.
func TestCostProjectedTerraformNoChangesKeepsBilledRateNotes(t *testing.T) {
	for _, output := range []string{"table", "json"} {
		out, _ := runUnchangedTerraform(t, output,
			func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
				return []*pluginhost.Client{
					{Name: "pricing", API: &failingBillClient{}},
					{
						Name: "policy", API: &noPriceAPI{}, Conn: &mandatoryFailConn{},
						Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
					},
				}, func() {}, nil
			})
		assert.Contains(t, out, "cost explorer throttled", output)
	}
}

//nolint:paralleltest // runUnchangedTerraform sets the environment and changes directory.
func TestCostProjectedTerraformNoChangesFiltersPolicy(t *testing.T) {
	for filter, want := range map[string]struct {
		calls int
		note  string
	}{
		"type=aws_instance": {calls: 1},
		"type=aws_vpc":      {},
		"broken":            {note: "Policy results are not available: "},
	} {
		conn := &mandatoryFailConn{}
		out, errOut := runUnchangedTerraform(t, "table",
			func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
				return []*pluginhost.Client{{
					Name: "policy", API: &noPriceAPI{}, Conn: conn,
					Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
				}}, func() {}, nil
			}, filter)
		assert.Equal(t, want.calls, conn.calls, filter)
		assert.Equal(t, want.calls > 0, strings.Contains(out, "\nPOLICY\n"), filter)
		assert.Contains(t, errOut, want.note, filter)
	}
}
