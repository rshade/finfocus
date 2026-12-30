package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// noPriceAPI is a plugin that supports every resource and prices none. Every
// plugin client has a pricing API, a policy source included.
type noPriceAPI struct{ includeDismissedClient }

func (*noPriceAPI) GetProjectedCost(
	context.Context, *proto.GetProjectedCostRequest, ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	return &proto.GetProjectedCostResponse{}, nil
}

type policyPartialConn struct{ grpc.ClientConnInterface }

func (policyPartialConn) Invoke(_ context.Context, _ string, in, out any, _ ...grpc.CallOption) error {
	resp := out.(*pbc.EvaluatePoliciesResponse)
	for range in.(*pbc.EvaluatePoliciesRequest).GetResources() {
		evaluation := &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{
			{
				RuleId:   "owner",
				Outcome:  pbc.PolicyOutcome_POLICY_OUTCOME_FAIL,
				Severity: pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY,
			},
			{RuleId: "tags", Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_FAIL},
		}}
		resp.Results = append(
			resp.Results,
			&pbc.PolicyResult{Result: &pbc.PolicyResult_Evaluation{Evaluation: evaluation}},
		)
	}
	return nil
}

type policyFailConn struct{ grpc.ClientConnInterface }

func (policyFailConn) Invoke(_ context.Context, _ string, in, out any, _ ...grpc.CallOption) error {
	resp := out.(*pbc.EvaluatePoliciesResponse)
	for range in.(*pbc.EvaluatePoliciesRequest).GetResources() {
		evaluation := &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{{
			RuleId:   "owner",
			Outcome:  pbc.PolicyOutcome_POLICY_OUTCOME_FAIL,
			Severity: pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY,
		}}}
		resp.Results = append(
			resp.Results,
			&pbc.PolicyResult{Result: &pbc.PolicyResult_Evaluation{Evaluation: evaluation}},
		)
	}
	return nil
}

func policyWebData(t *testing.T) *webData {
	t.Helper()
	data := newWebData(&cobra.Command{}, overviewParams{}, engine.DateRange{}, nil)
	data.eng = engine.New(nil, nil)
	data.clients = []*pluginhost.Client{{
		Name:     "policy",
		API:      &noPriceAPI{},
		Conn:     policyFailConn{},
		Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
	}}
	data.hasInput = true
	data.inputPlanned = []engine.ResourceDescriptor{{
		ID: "web", Type: "aws:ec2/instance:Instance", Provider: "aws",
		Properties: map[string]any{"instanceType": "t3.micro"},
	}}
	return data
}

func isolatePolicyHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("FINFOCUS_CACHE_ENABLED", "false")
	config.ResetGlobalConfigForTest()
	t.Cleanup(config.ResetGlobalConfigForTest)
	return home
}

func installBrokenPlugin(t *testing.T, home string) {
	t.Helper()
	name := "finfocus-plugin-broken"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := filepath.Join(home, "plugins", "broken", "0.1.0")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("not a program"), 0o750))
}

//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyWebListsStartupFailures(t *testing.T) {
	home := isolatePolicyHome(t)
	installBrokenPlugin(t, home)

	data := policyWebData(t)
	_, cleanup, err := data.openPlugins(t.Context(), "", nil)
	require.NoError(t, err)
	defer cleanup()
	report, err := data.policyCheck(t.Context())
	require.NoError(t, err)
	assert.Contains(t, report.Errors, engine.PolicyError{Source: "broken", Error: "plugin failed to start"})

	require.NoError(t, os.RemoveAll(filepath.Join(home, "plugins", "broken")))
	_, again, err := data.openPlugins(t.Context(), "", nil)
	require.NoError(t, err)
	defer again()
	report, err = data.policyCheck(t.Context())
	require.NoError(t, err)
	assert.Empty(t, report.Errors, "a later plugin set replaces the failures")
}

// The pipeline opens the session's first plugin set, so it must record failures.
//
//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyWebStackPipelineRecordsStartupFailures(t *testing.T) {
	installBrokenPlugin(t, isolatePolicyHome(t))
	stack := newWebStack(t.Context(), &cobra.Command{}, overviewParams{}, engine.DateRange{}, nil, nil, false)
	t.Cleanup(stack.stop)

	_, cleanup, err := stack.pipe.openPlugins(t.Context())
	require.NoError(t, err)
	defer cleanup()
	failures := stack.data.pluginStartupFailures()
	require.Len(t, failures, 1)
	assert.Equal(t, "broken", failures[0].Name)
}

//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyWebUsesLocalPricingSpecs(t *testing.T) {
	home := isolatePolicyHome(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, "specs"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(home, "specs", "aws-ec2-default.yaml"), []byte(
		"provider: aws\nservice: ec2\nsku: default\ncurrency: USD\npricing:\n  monthlyEstimate: 12.5\n"), 0o600))

	report, err := policyWebData(t).policyCheck(t.Context())
	require.NoError(t, err)
	require.Len(t, report.Rules, 1)
	assert.Zero(t, report.Rules[0].Unpriced)
	assert.InDelta(t, 12.5, report.Rules[0].ApplicableMonthly, 0.001)
}

//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyWebMissingSourceNamesStartupFailure(t *testing.T) {
	installBrokenPlugin(t, isolatePolicyHome(t))
	data := policyWebData(t)
	_, cleanup, err := data.openPlugins(t.Context(), "", nil)
	require.NoError(t, err)
	defer cleanup()
	data.clients = nil

	_, err = data.policyCheck(t.Context())
	require.ErrorContains(t, err, "failed to start: broken")
}

type specCountingAPI struct {
	noPriceAPI

	calls atomic.Int32
}

func (a *specCountingAPI) GetPricingSpec(
	context.Context, *pbc.GetPricingSpecRequest, ...grpc.CallOption,
) (*pbc.GetPricingSpecResponse, error) {
	a.calls.Add(1)
	return &pbc.GetPricingSpecResponse{}, nil
}

// The command prices with the project-merged config, which params.cfg is not.
//
//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyWebUsesProjectPricingSettings(t *testing.T) {
	isolatePolicyHome(t)
	data := policyWebData(t)
	merged := config.New()
	merged.Cost.PricingSpecFallback = true
	config.SetGlobalConfig(merged)
	api := &specCountingAPI{}
	data.clients = append(data.clients, &pluginhost.Client{
		Name:     "specs",
		API:      api,
		Metadata: &proto.PluginMetadata{Capabilities: []string{"pricing_spec"}},
	})

	_, err := data.policyCheck(t.Context())
	require.NoError(t, err)
	assert.Positive(t, api.calls.Load())
}

// The session engine shares its cache with every page and prices with other
// settings and no specs, and the cache key records neither.
//
//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyWebStaysOffTheSessionCache(t *testing.T) {
	home := isolatePolicyHome(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, "specs"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(home, "specs", "aws-ec2-default.yaml"), []byte(
		"provider: aws\nservice: ec2\nsku: default\ncurrency: USD\npricing:\n  monthlyEstimate: 12.5\n"), 0o600))
	store, err := cache.NewBoltStore(t.Context(), t.TempDir(), true, 3600, 10)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	data := policyWebData(t)
	data.cache = store
	data.eng = engine.New(nil, nil).WithCache(store)

	_, err = data.policyCheck(t.Context())
	require.NoError(t, err)
	priced, err := data.eng.GetProjectedCost(t.Context(), data.inputPlanned)
	require.NoError(t, err)
	assert.Zero(t, priced[0].Monthly)
}

// One rule is invalid beside a mandatory failure, and one plugin never started.
//
//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyPartialResultRendering(t *testing.T) {
	installBrokenPlugin(t, isolatePolicyHome(t))
	data := policyWebData(t)
	_, cleanup, err := data.openPlugins(t.Context(), "", nil)
	require.NoError(t, err)
	defer cleanup()
	data.clients[0].Conn = policyPartialConn{}
	report, err := data.policyCheck(t.Context())
	require.NoError(t, err)

	var table, encoded bytes.Buffer
	require.NoError(t, writePolicyReport(&table, outputFormatTable, report))
	lines := strings.Split(strings.TrimSpace(table.String()), "\n")
	require.Len(t, lines, 4, table.String())
	assert.Equal(t, []string{`"policy"`, `"owner"`, "0", "1", "0", "0", "1"}, strings.Fields(lines[1])[:7])
	assert.Equal(t, `"policy": policy results unavailable (1 unknown)`, lines[2])
	assert.Equal(t, `"broken": plugin failed to start`, lines[3])

	require.NoError(t, writePolicyReport(&encoded, outputFormatJSON, report))
	var out struct {
		MandatoryFailure bool             `json:"mandatoryFailure"`
		Errors           []map[string]any `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(encoded.Bytes(), &out))
	assert.True(t, out.MandatoryFailure)
	require.Len(t, out.Errors, 2)
	assert.Equal(t, "broken", out.Errors[1]["source"])
}

type priceCountingAPI struct {
	noPriceAPI

	calls atomic.Int32
}

func (a *priceCountingAPI) GetProjectedCost(
	context.Context, *proto.GetProjectedCostRequest, ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	a.calls.Add(1)
	return &proto.GetProjectedCostResponse{}, nil
}

// A scorer opened past --adapter is added to the session for scoring only.
//
//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestPolicyWebDoesNotPriceWithAnAddedScorer(t *testing.T) {
	isolatePolicyHome(t)
	data := policyWebData(t)
	data.params.cfg.Scoring = &config.ScoringConfig{Enabled: true, Plugin: "scorer"}
	api := &priceCountingAPI{}
	data.resolveScorer = func(context.Context, string, config.ResolvedScoring,
		[]*pluginhost.Client, *auditContext,
	) (*pluginhost.Client, string, func()) {
		return &pluginhost.Client{Name: "scorer", API: api}, "", func() {}
	}
	_, release := data.newEngine(t.Context(), &cobra.Command{}, data.clients)
	defer release()

	_, err := data.policyCheck(t.Context())
	require.NoError(t, err)
	assert.Zero(t, api.calls.Load())
}
