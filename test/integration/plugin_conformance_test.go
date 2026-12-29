package integration_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/conformance"
	"github.com/rshade/finfocus/test/integration/helpers"
)

func buildConformancePlugin(t *testing.T, name string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), name)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./testdata/conformanceplugin")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	return binary
}

//nolint:paralleltest // CLIHelper builds a root command, which sets process-wide state
func TestPluginCertify_LevelEnforcesSpecChecks(t *testing.T) {
	binary := buildConformancePlugin(t, "allocator.exe")

	certify := func(args ...string) string {
		cli := helpers.NewCLIHelper(t)
		cli.ExecuteExpectError(append([]string{"plugin", "certify", binary}, args...)...)
		return cli.Stdout()
	}

	assert.NotContains(t, certify(), "spec/")

	report := certify("--level", "basic")
	assert.Contains(t, report, "NOT CERTIFIED")
	assert.Contains(t, report, "- spec/allocator/", "an advertised service that is not served must block certification")
	assert.NotContains(t, report, "Spec Level")
}

//nolint:paralleltest // CLIHelper builds a root command, which sets process-wide state
func TestPluginConformance_SpecResultsReachExitCode(t *testing.T) {
	binary := buildConformancePlugin(t, "allocator.exe")
	args := []string{"plugin", "conformance", binary, "--level", "basic", "--output", "json", "--filter"}

	cli := helpers.NewCLIHelper(t)
	cli.ExecuteExpectError(append(args, "^spec/allocator/")...)
	assert.Contains(t, cli.Stdout(), `"spec/allocator/`)
	assert.Contains(t, cli.Stdout(), `"status": "fail"`)

	passing := helpers.NewCLIHelper(t).ExecuteOrFail(append(args, "^spec/RPCCorrectness_NameRPC$")...)
	assert.Contains(t, passing, `"spec/RPCCorrectness_NameRPC"`)
	assert.Contains(t, passing, `"passed": 1`)
}

//nolint:paralleltest // CLIHelper builds a root command, which sets process-wide state
func TestPluginConformance_HangingDiscoveryStillReports(t *testing.T) {
	binary := buildConformancePlugin(t, "hang.exe")

	cli := helpers.NewCLIHelper(t)
	cli.ExecuteExpectError("plugin", "conformance", binary, "--level", "basic", "--timeout", "5s")
	assert.Contains(t, cli.Stdout(), "CONFORMANCE TEST RESULTS")
	assert.Contains(t, cli.Stdout(), "the run was stopped before the spec suite finished")
}

//nolint:paralleltest // CLIHelper builds a root command, which sets process-wide state
func TestPluginConformance_RefusedDiscoveryKeepsCoreChecks(t *testing.T) {
	binary := buildConformancePlugin(t, "refuse.exe")

	cli := helpers.NewCLIHelper(t)
	cli.ExecuteExpectError(
		"plugin", "conformance", binary, "--level", "basic", "--filter", "^Name_ReturnsPluginIdentifier$",
	)
	assert.Contains(t, cli.Stdout(), "✓ Name_ReturnsPluginIdentifier")
	assert.Contains(t, cli.Stdout(), "! spec/Suite")
	assert.Contains(t, cli.Stdout(), "discovery refused")
}

func TestSpecConformanceTransports(t *testing.T) {
	t.Parallel()
	binary := buildConformancePlugin(t, "conformanceplugin.exe")

	levels := []conformance.SpecLevel{
		conformance.SpecLevelBasic,
		conformance.SpecLevelStandard,
		conformance.SpecLevelAdvanced,
	}
	for _, mode := range []conformance.CommMode{conformance.CommModeTCP, conformance.CommModeStdio} {
		for _, level := range levels {
			t.Run(string(mode)+"/"+string(level), func(t *testing.T) {
				t.Parallel()
				suite, err := conformance.NewSuite(conformance.SuiteConfig{
					PluginPath: binary, CommMode: mode, SpecLevel: level,
					Categories: []conformance.Category{conformance.CategorySpec},
					Probe: conformance.ProbeResource{
						Provider: "aws", ResourceType: "ec2", SKU: "t3.micro", Region: "us-east-1",
					},
				})
				require.NoError(t, err)
				report, err := suite.Run(t.Context())
				require.NoError(t, err)
				assert.Equal(t, string(mode), report.Plugin.Name)
				for _, result := range report.Results {
					assert.NotContains(t, []conformance.Status{conformance.StatusFail, conformance.StatusError},
						result.Status, "%s: %s", result.TestName, result.Error)
				}
				assert.Positive(t, report.Summary.Passed)
				assert.Equal(t, string(level), strings.ToLower(report.SpecLevel))
			})
		}
	}
}
