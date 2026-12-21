package conformance_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/conformance"
)

func TestCertification_Pass(t *testing.T) {
	t.Parallel()

	// Create a report with all tests passing
	suiteReport := &conformance.SuiteReport{
		Summary: conformance.Summary{
			Total:   10,
			Passed:  10,
			Failed:  0,
			Skipped: 0,
		},
		Results: []conformance.TestResult{
			{TestName: "Protocol.Name", Status: conformance.StatusPass},
			{TestName: "Protocol.Version", Status: conformance.StatusPass},
		},
	}

	certReport := conformance.Certify(suiteReport, "test-plugin", "v1.0.0")

	assert.True(t, certReport.Certified)
	assert.Equal(t, "test-plugin", certReport.PluginName)
	assert.Equal(t, "v1.0.0", certReport.PluginVersion)
	assert.Empty(t, certReport.Issues)
}

func TestCertification_Fail(t *testing.T) {
	t.Parallel()

	// Create a report with failures
	suiteReport := &conformance.SuiteReport{
		Summary: conformance.Summary{
			Total:   10,
			Passed:  9,
			Failed:  1,
			Skipped: 0,
		},
		Results: []conformance.TestResult{
			{TestName: "Protocol.Name", Status: conformance.StatusPass},
			{TestName: "Protocol.Version", Status: conformance.StatusFail, Error: "version mismatch"},
		},
	}

	certReport := conformance.Certify(suiteReport, "test-plugin", "v1.0.0")

	assert.False(t, certReport.Certified)
	assert.NotEmpty(t, certReport.Issues)
	assert.Contains(t, certReport.Issues[0], "Protocol.Version")
}

func TestCertification_SkippedProbeBlocksCertification(t *testing.T) {
	t.Parallel()

	suiteReport := &conformance.SuiteReport{
		Summary: conformance.Summary{Total: 2, Passed: 1, Skipped: 1},
		Results: []conformance.TestResult{
			{TestName: "Protocol.Name", Status: conformance.StatusPass},
			{TestName: "Batch_Handling", Status: conformance.StatusSkip, Error: "plugin lists providers [kubernetes]"},
		},
	}

	certReport := conformance.Certify(suiteReport, "test-plugin", "v1.0.0")

	assert.False(t, certReport.Certified)
	require.Len(t, certReport.Issues, 1)
	assert.Contains(t, certReport.Issues[0], "Batch_Handling: skipped: plugin lists providers")
}

func TestCertification_RecordsSpecLevel(t *testing.T) {
	t.Parallel()

	suiteReport := &conformance.SuiteReport{
		SpecLevel: "Standard",
		Summary:   conformance.Summary{Total: 2, Passed: 2},
		Results: []conformance.TestResult{
			{TestName: "spec/rpc_correctness/Name", Category: conformance.CategorySpec, Status: conformance.StatusPass},
			{
				TestName: "spec/rpc_correctness/Supports",
				Category: conformance.CategorySpec,
				Status:   conformance.StatusPass,
			},
		},
	}

	certReport := conformance.Certify(suiteReport, "test-plugin", "v1.0.0")

	assert.True(t, certReport.Certified)
	assert.Equal(t, "Standard", certReport.SpecLevel)
	assert.Contains(t, certReport.GenerateMarkdown(), "**Spec Level**: Standard")
}

func TestCertification_SkippedOptionalServiceDoesNotBlock(t *testing.T) {
	t.Parallel()

	suiteReport := &conformance.SuiteReport{
		SpecLevel: "Basic",
		Summary:   conformance.Summary{Total: 2, Passed: 1, Skipped: 1},
		Results: []conformance.TestResult{
			{
				TestName: "spec/RPCCorrectness_NameRPC",
				Category: conformance.CategorySpec,
				Status:   conformance.StatusPass,
			},
			{
				TestName: "spec/optional/allocator",
				Category: conformance.CategorySpec,
				Status:   conformance.StatusSkip,
				Error:    "capability PLUGIN_CAPABILITY_ALLOCATION not advertised",
			},
		},
	}

	certReport := conformance.Certify(suiteReport, "test-plugin", "v1.0.0")

	assert.True(t, certReport.Certified)
	assert.Empty(t, certReport.Issues)
}
