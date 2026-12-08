package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rshade/ax-go"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
)

type configRunner struct {
	out string
	err error
	ran bool
}

func (r *configRunner) Run(_ context.Context, _, _ string, _ []string, _ ...string) ([]byte, []byte, error) {
	r.ran = true
	return []byte(r.out), nil, r.err
}

func awsParams() CostEstimateParams {
	return CostEstimateParams{Provider: "aws", ResourceType: "aws:ec2/instance:Instance"}
}

func inPulumiProject(t *testing.T, runner *configRunner) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Pulumi.yaml"), []byte("name: demo\nruntime: yaml\n"), 0o600))
	t.Chdir(dir)
	t.Cleanup(pulumidetect.SetRunnerForTest(runner))
}

func TestResolveEstimateRegion_Order(t *testing.T) {
	t.Setenv("AWS_REGION", "env-region")
	t.Setenv("AWS_DEFAULT_REGION", "env-default")
	runner := &configRunner{out: `{"aws:region":{"value":"project-region","secret":false}}`}
	inPulumiProject(t, runner)

	params := awsParams()
	params.Region = "flag-region"
	assert.Equal(t, "flag-region", mustResolve(t, params))
	assert.False(t, runner.ran, "--region wins without asking Pulumi")

	params.Region = ""
	assert.Equal(t, "project-region", mustResolve(t, params))

	runner.out = `{}`
	assert.Equal(t, "env-region", mustResolve(t, params))

	t.Setenv("AWS_REGION", "")
	assert.Equal(t, "env-default", mustResolve(t, params))

	t.Setenv("AWS_DEFAULT_REGION", "")
	assert.Empty(t, mustResolve(t, params))
}

func TestResolveEstimateRegion_ConfigFailureWarnsAndFallsToEnvironment(t *testing.T) {
	t.Setenv("AWS_REGION", "env-region")
	inPulumiProject(t, &configRunner{err: errors.New("exit status 255")})

	var warnings bytes.Buffer
	region, err := resolveEstimateRegion(context.Background(), &warnings, "", awsParams())
	require.NoError(t, err)
	assert.Equal(t, "env-region", region.Value)
	assert.Contains(t, warnings.String(), "warning: could not read aws:region")
}

func TestResolveEstimateRegion_ExplicitStackFailureIsAValidationError(t *testing.T) {
	t.Setenv("AWS_REGION", "env-region")
	inPulumiProject(t, &configRunner{err: errors.New("exit status 255")})

	var warnings bytes.Buffer
	_, err := resolveEstimateRegion(context.Background(), &warnings, "nope", awsParams())
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
	assert.Contains(t, err.Error(), `stack "nope"`)
	assert.Empty(t, warnings.String())
}

func TestResolveEstimateRegion_SecretProjectRegionIsReported(t *testing.T) {
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	inPulumiProject(t, &configRunner{out: `{"aws:region":{"value":"eu-west-1","secret":true}}`})

	region, err := resolveEstimateRegion(context.Background(), &bytes.Buffer{}, "", awsParams())
	require.NoError(t, err)
	assert.Empty(t, region.Value)
	assert.True(t, region.Secret)
}

func mustResolve(t *testing.T, params CostEstimateParams) string {
	t.Helper()
	region, err := resolveEstimateRegion(context.Background(), &bytes.Buffer{}, "", params)
	require.NoError(t, err)
	return region.Value
}

func TestResolveEstimateRegion_OutsideProject(
	t *testing.T,
) {
	t.Setenv("AWS_REGION", "env-region")
	runner := &configRunner{}
	t.Cleanup(pulumidetect.SetRunnerForTest(runner))
	t.Chdir(t.TempDir())

	assert.Equal(t, "env-region", mustResolve(t, awsParams()))
	assert.False(t, runner.ran)
}

func TestResolveEstimateRegion_NonAWSIgnoresAWSSources(
	t *testing.T,
) {
	t.Setenv("AWS_REGION", "env-region")
	runner := &configRunner{out: `{"aws:region":{"value":"project-region"}}`}
	inPulumiProject(t, runner)

	params := CostEstimateParams{Provider: "azure", ResourceType: "azure:compute/virtualMachine:VirtualMachine"}
	assert.Empty(t, mustResolve(t, params))
	assert.False(t, runner.ran)

	params.Region = "eastus"
	assert.Equal(t, "eastus", mustResolve(t, params))
}

func unpricedResult(message string) *engine.EstimateResult {
	return &engine.EstimateResult{
		Baseline: &engine.CostResult{},
		Modified: &engine.CostResult{Error: &engine.StructuredError{Code: "NO_COST_DATA", Message: message}},
	}
}

func envelope(t *testing.T, err error) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, ax.WriteError(&buf, err))
	var out map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
	return out
}

func TestUnpricedEstimateError(t *testing.T) {
	t.Parallel()

	declined := "No pricing information available (declined by aws-public: region required)"

	t.Run("priced result is not an error", func(t *testing.T) {
		t.Parallel()
		result := &engine.EstimateResult{Modified: &engine.CostResult{Monthly: 60}}
		require.NoError(t, unpricedEstimateError(context.Background(), result, awsParams(), estimateRegion{}))
	})

	t.Run("missing AWS region exits 2 and names the sources", func(t *testing.T) {
		t.Parallel()
		err := unpricedEstimateError(context.Background(), unpricedResult(declined), awsParams(), estimateRegion{})
		require.Error(t, err)
		assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
		out := envelope(t, err)
		assert.Equal(t, "region_required", out["error_code"])
		for _, source := range []string{"--region", "aws:region", "AWS_REGION", "AWS_DEFAULT_REGION"} {
			assert.Contains(t, out["message"], source)
		}
		assert.NotContains(t, out["message"], "plugin response", "the plugin text is a field, not message text")
		assert.Equal(t, map[string]any{"plugin_response": declined}, out["context"])
	})

	t.Run("a secret project region says so instead of asking for it", func(t *testing.T) {
		t.Parallel()
		err := unpricedEstimateError(
			context.Background(), unpricedResult(declined), awsParams(), estimateRegion{Secret: true},
		)
		require.Error(t, err)
		assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
		message, _ := envelope(t, err)["message"].(string)
		assert.Contains(t, message, "Pulumi secret")
		assert.Contains(t, message, "--region")
		assert.NotContains(t, message, "set aws:region in the Pulumi project config")
	})

	t.Run("a plugin that cannot price with a region exits 1", func(t *testing.T) {
		t.Parallel()
		err := unpricedEstimateError(
			context.Background(), unpricedResult("unsupported type"), awsParams(), estimateRegion{Value: "us-east-1"},
		)
		require.Error(t, err)
		assert.Equal(t, ax.ExitInternal, ax.ErrorExitCode(err))
		out := envelope(t, err)
		assert.Equal(t, "estimate_unpriced", out["error_code"])
		assert.Equal(t, map[string]any{"plugin_response": "unsupported type"}, out["context"])
	})

	t.Run("a non-AWS estimate without a region is the plugin's failure", func(t *testing.T) {
		t.Parallel()
		params := CostEstimateParams{Provider: "azure", ResourceType: "azure:compute/vm:VM"}
		err := unpricedEstimateError(
			context.Background(),
			unpricedResult("location required"),
			params,
			estimateRegion{},
		)
		require.Error(t, err)
		assert.Equal(t, ax.ExitInternal, ax.ErrorExitCode(err))
	})
}

func TestRenderEstimateResultTable_UnpricedAndFallbackReason(t *testing.T) {
	t.Parallel()

	result := unpricedResult("declined: region required")
	result.Resource = &engine.ResourceDescriptor{Provider: "aws", Type: "aws:ec2/instance:Instance", ID: "i-1"}
	result.UsedFallback = true
	result.FallbackReason = "plugin EstimateCost failed: aws-public: region is required for EstimateCost"

	var out bytes.Buffer
	require.NoError(t, renderEstimateResultTable(&out, result))
	text := out.String()
	assert.Contains(t, text, "Unpriced: declined: region required\n")
	assert.Contains(
		t,
		text,
		"Note: Cost estimated using fallback strategy (plugin EstimateCost failed: aws-public: region is required for EstimateCost)",
	)
	assert.NotContains(t, text, "not available")
}

func TestRenderEstimateResultTable_UnimplementedKeepsNotAvailableNote(t *testing.T) {
	t.Parallel()

	result := spotEstimateResult()
	result.UsedFallback = true
	result.FallbackReason = "plugin EstimateCost not available"

	var out bytes.Buffer
	require.NoError(t, renderEstimateResultTable(&out, result))
	assert.Contains(t, out.String(), "fallback strategy (plugin EstimateCost not available)")
}

func TestRenderMultipleEstimateResultsTable_ShowsReasonUnderRow(t *testing.T) {
	t.Parallel()

	result := unpricedResult("declined: region required")
	result.Resource = &engine.ResourceDescriptor{Provider: "aws", Type: "aws:ec2/instance:Instance", ID: "web"}
	result.Deltas = []engine.CostDelta{{Property: "instanceType", OriginalValue: "a", NewValue: "b"}}
	priced := spotEstimateResult()

	var out bytes.Buffer
	require.NoError(t, renderMultipleEstimateResultsTable(&out, []*engine.EstimateResult{result, priced}))
	assert.Contains(t, out.String(), "  web: $0.00/mo\n    declined: region required\n    instanceType: a -> b")
	assert.Equal(t, 1, bytes.Count(out.Bytes(), []byte("declined")))
}
