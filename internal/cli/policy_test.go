package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestPolicyCheckWebFilter(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	source := &pluginhost.Client{
		Name:     "policy",
		API:      &noPriceAPI{},
		Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
	}
	legacy := &pluginhost.Client{Name: "legacy", API: &noPriceAPI{}}
	clients := []*pluginhost.Client{legacy, source}
	assert.Equal(t, []*pluginhost.Client{source}, policySources(clients))
	data := newWebData(&cobra.Command{}, overviewParams{filter: []string{"status=active"}}, engine.DateRange{}, nil)
	data.eng = engine.New(nil, nil)
	data.clients = clients
	data.hasInput = true
	data.inputPlanned = []engine.ResourceDescriptor{
		{ID: "kept", Type: "aws:ec2/instance:Instance", Provider: "aws", Operation: engine.DiffOperationSame},
		{ID: "new", Type: "aws:ec2/instance:Instance", Provider: "aws", Operation: engine.DiffOperationCreate},
	}
	report, err := data.policyCheck(t.Context())
	require.NoError(t, err)
	require.Len(t, report.Errors, 1)
	assert.Equal(t, 1, report.Errors[0].Unknown)
}

func TestPolicyCheckTable(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	report := engine.PolicyReport{
		Errors: []engine.PolicyError{{Source: "missing", Error: "policy results unavailable", Unknown: 2}},
		Rules: []engine.PolicyRule{
			{RuleID: "owner", Fail: 1, Unpriced: 1, MandatoryFailure: true, FailedResources: []string{"db"}},
		},
	}
	require.NoError(t, writePolicyReport(&out, outputFormatTable, report))
	assert.True(
		t,
		strings.HasSuffix(out.String(), "\"missing\": policy results unavailable (2 unknown)\n"),
		out.String(),
	)
	for _, cell := range []string{"MANDATORY FAILURE", "true", "owner", "n/a", "db"} {
		assert.Contains(t, out.String(), cell)
	}
}

func TestPolicyCheckTableBasisNotes(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	report := engine.PolicyReport{BasisErrors: []engine.PolicyBasisError{
		{ResourceType: "aws:ec2/instance:Instance", ResourceID: "db", Message: "billed rate unavailable"},
	}}
	require.NoError(t, policyGate(t.Context(), report, 1, false))
	require.NoError(t, writePolicyReport(&out, outputFormatTable, report))
	assert.True(t, strings.HasSuffix(out.String(),
		"\nBILLED RATE NOTES\n\"aws:ec2/instance:Instance\" \"db\": \"billed rate unavailable\"\n"), out.String())
}

func TestPolicyWebResolvesTerraform(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	data := newWebData(&cobra.Command{}, overviewParams{}, engine.DateRange{}, nil)
	data.eng = engine.New(nil, nil)
	stub := &stubResolverClient{CostSourceClient: &noPriceAPI{}}
	data.clients = []*pluginhost.Client{
		newResolverTestClient(true, stub),
		{
			Name:     "policy",
			API:      &noPriceAPI{},
			Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
		},
	}
	data.hasInput = true
	data.inputPlanned = tfDescriptors()
	_, err := data.policyCheck(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, stub.calls)
}

type policyPassConn struct {
	grpc.ClientConnInterface

	t *testing.T
}

func (c policyPassConn) Invoke(_ context.Context, _ string, in, out any, _ ...grpc.CallOption) error {
	req := in.(*pbc.EvaluatePoliciesRequest)
	resp := out.(*pbc.EvaluatePoliciesResponse)
	for _, resource := range req.GetResources() {
		refs := resource.GetAttributes().GetFields()["ref"].GetStructValue()
		template := refs.GetFields()["launchTemplate"].GetStructValue()
		assert.Equal(c.t, "m5.large", template.GetFields()["instanceType"].GetStringValue())
		assert.NotContains(c.t, template.GetFields(), "password")
		assert.NotContains(c.t, resource.GetTags(), "__ref.launchTemplate")
		rule := &pbc.PolicyRuleOutcome{RuleId: "test", Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_PASS}
		evaluation := &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{rule}}
		resp.Results = append(
			resp.Results,
			&pbc.PolicyResult{Result: &pbc.PolicyResult_Evaluation{Evaluation: evaluation}},
		)
	}
	return nil
}

func policyPricingClients(t *testing.T) []*pluginhost.Client {
	return []*pluginhost.Client{
		{Name: "pricing", API: &skuPreviewClient{}},
		{
			Name:     "policy",
			API:      &noPriceAPI{},
			Conn:     policyPassConn{t: t},
			Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
		},
	}
}

func TestPolicyReferencePrice(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	clients := policyPricingClients(t)
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	report, err := runPolicyCheck(cmd, costProjectedParams{
		pulumiJSONPath: "testdata/policy/deleted-template.json",
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return clients, func() {}, nil
		},
	})
	require.NoError(t, err)
	require.Len(t, report.Rules, 1)
	assert.Equal(t, 1, report.Rules[0].Pass)
	assert.InDelta(t, 40, report.Rules[0].ApplicableMonthly, 0.001)
}

func TestPolicyReferencePriceWeb(t *testing.T) {
	t.Parallel()
	const group = "aws:autoscaling/group:Group"
	const template = "urn:pulumi:dev::proj::aws:ec2/launchTemplate:LaunchTemplate::lt"

	for _, tc := range []struct {
		name, op string
		filters  []string
	}{
		{"deleted target", engine.DiffOperationDelete, nil},
		{"filtered target", engine.DiffOperationSame, []string{"type=" + group}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clients := policyPricingClients(t)
			data := newWebData(&cobra.Command{}, overviewParams{filter: tc.filters}, engine.DateRange{}, nil)
			data.eng = engine.New(clients[:1], nil)
			data.clients = clients
			data.hasInput = true
			data.inputPlanned = []engine.ResourceDescriptor{
				{
					ID:         "asg",
					Type:       group,
					Provider:   "aws",
					Properties: map[string]any{"region": "us-east-1"},
					Refs:       map[string][]string{"launchTemplate": {template}},
				},
				{
					ID:         template,
					Type:       "aws:ec2/launchTemplate:LaunchTemplate",
					Provider:   "aws",
					Operation:  tc.op,
					Properties: map[string]any{"instanceType": "m5.large", "password": "must-be-redacted"},
				},
			}
			report, err := data.policyCheck(t.Context())
			require.NoError(t, err)
			require.Len(t, report.Rules, 1)
			assert.Equal(t, 1, report.Rules[0].Pass)
			assert.InDelta(t, 40, report.Rules[0].ApplicableMonthly, 0.001)
		})
	}
}
