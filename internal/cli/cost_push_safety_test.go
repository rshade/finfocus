package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/writers"
	pulumiwriter "github.com/rshade/finfocus/internal/writers/pulumi"
)

func TestCostPushDryRunZeroWrites(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 42, map[string]string{"owner": "platform"})
	cloud.inProgress = true // dry-run still inspects version and writes nothing
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	period := utcMTDWindow(now)

	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
			return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
			return costPushGatherResult{
				rows:   sampleDeployedRows(period),
				labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
			}, nil
		},
	}

	code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push", "--dry-run"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Equal(t, 0, cloud.writeCount())
	assert.Contains(t, stdout, "currency USD, dry-run)")
	assert.Contains(t, stdout, "Coverage: projected 1/2 priced (1 unpriced), mtd 1/2 priced, annotation ")
	assert.Contains(t, stdout, "finfocus:projected")
	assert.Contains(t, stdout, "173.61 USD")
	assert.Contains(t, stdout, "skipped")

	code, stdout, stderr = runCostPushForTest(t, []string{"cost", "push", "--dry-run", "--output", "json"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Equal(t, 0, cloud.writeCount())

	var res writers.WriteResult
	require.NoError(t, json.Unmarshal([]byte(stdout), &res))
	assert.True(t, res.DryRun)
	assert.Positive(t, res.AnnotationBytes)
	assert.Equal(t, 42, res.StackVersion)
	for _, o := range res.Outcomes {
		assert.Equal(t, writers.OutcomeSkipped, o.Status)
	}
}

func TestCostPushPartialPricingAndFailuresSucceed(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 11, nil)
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	period := utcMTDWindow(now)

	rows := []engine.OverviewRow{
		{
			URN:           "urn:pulumi:dev::myproj::aws:ec2/instance:Instance::web",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 50.0, Currency: "USD"},
			ActualCost:    &engine.ActualCostData{MTDCost: 1.25, Currency: "USD", Period: period},
		},
		{
			URN:                    "urn:pulumi:dev::myproj::aws:ec2/routeTable:RouteTable::rt",
			Type:                   "aws:ec2/routeTable:RouteTable",
			Status:                 engine.StatusActive,
			ProjectedPricingFailed: true,
		},
		{
			URN:    "urn:pulumi:dev::myproj::aws:s3/bucket:Bucket::unpriced",
			Type:   "aws:s3/bucket:Bucket",
			Status: engine.StatusActive,
		},
		{
			URN:    "urn:pulumi:dev::myproj::aws:ec2/eip:Eip::err-row",
			Type:   "aws:ec2/eip:Eip",
			Status: engine.StatusActive,
			Error: &engine.OverviewRowError{
				URN:     "urn:pulumi:dev::myproj::aws:ec2/eip:Eip::err-row",
				Message: "SECRET_LOOKUP_ERR",
			},
		},
	}

	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
			return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
			return costPushGatherResult{
				rows:   rows,
				labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
			}, nil
		},
	}

	code, _, stderr := runCostPushForTest(t, []string{"cost", "push", "--output", "json"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Equal(t, "50.00 USD", cloud.tags["finfocus:projected"])
	assert.Equal(t, "1.25 USD as of 2026-12-01", cloud.tags["finfocus:mtd"])
	assert.Equal(t, "3", cloud.tags["finfocus:unpriced"])

	rawAnnot, err := json.Marshal(cloud.annotation)
	require.NoError(t, err)
	assert.NotContains(t, string(rawAnnot), "SECRET_LOOKUP_ERR")
	assert.Contains(t, string(rawAnnot), `"no_cost_data:error"`)
	assert.Contains(t, string(rawAnnot), `"no_cost_data"`)
}

//nolint:paralleltest // Parent sets FINFOCUS_HOME and Chdir.
func TestCostPushOverviewAndCurrencyFailuresAbortZeroWrites(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	t.Run("overview pipeline error", func(t *testing.T) {
		cloud := newFakePulumiCloudServer(t, 5, nil)
		deps := costPushDeps{
			httpClient: cloud.server.Client(),
			resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
				return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
					pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
			},
			gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
				return costPushGatherResult{}, errors.New("overview failed")
			},
		}
		code, _, stderr := runCostPushForTest(t, []string{"cost", "push"}, deps)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr, "overview failed")
		assert.Equal(t, 0, cloud.writeCount())
	})

	t.Run("mixed currencies", func(t *testing.T) {
		cloud := newFakePulumiCloudServer(t, 5, nil)
		now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
		rows := []engine.OverviewRow{
			{
				URN:           "urn:a",
				Type:          "aws:ec2/instance:Instance",
				Status:        engine.StatusActive,
				ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD"},
			},
			{
				URN:           "urn:b",
				Type:          "aws:ec2/instance:Instance",
				Status:        engine.StatusActive,
				ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10, Currency: "EUR"},
			},
		}
		deps := costPushDeps{
			now:        func() time.Time { return now },
			httpClient: cloud.server.Client(),
			resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
				return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
					pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
			},
			gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
				return costPushGatherResult{
					rows:   rows,
					labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
				}, nil
			},
		}
		code, _, stderr := runCostPushForTest(t, []string{"cost", "push"}, deps)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr, "mixed currencies")
		assert.Equal(t, 0, cloud.writeCount())
	})
}

//nolint:paralleltest // Parent sets FINFOCUS_HOME and Chdir.
func TestCostPushVersionDriftAndInFlightDeploymentAbortZeroWrites(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	t.Run("deployment finishes during gather (version drift)", func(t *testing.T) {
		cloud := newFakePulumiCloudServer(t, 42, nil)
		now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
		period := utcMTDWindow(now)
		deps := costPushDeps{
			now:        func() time.Time { return now },
			httpClient: cloud.server.Client(),
			resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
				return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
					pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
			},
			gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
				cloud.mu.Lock()
				cloud.stackVersion = 43
				cloud.mu.Unlock()
				return costPushGatherResult{
					rows:   sampleDeployedRows(period),
					labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
				}, nil
			},
		}

		code, _, stderr := runCostPushForTest(t, []string{"cost", "push"}, deps)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr, "version")
		assert.Equal(t, 0, cloud.writeCount())
	})

	t.Run("deployment already in progress", func(t *testing.T) {
		cloud := newFakePulumiCloudServer(t, 42, nil)
		cloud.inProgress = true
		deps := costPushDeps{
			httpClient: cloud.server.Client(),
			resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
				return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
					pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
			},
			gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
				assert.Fail(t, "gatherState must not run when deployment is already in progress")
				return costPushGatherResult{}, nil
			},
		}

		code, _, stderr := runCostPushForTest(t, []string{"cost", "push"}, deps)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr, "deployment")
		assert.Equal(t, 0, cloud.writeCount())
	})
}

func TestCostPushUnavailableTotalsTagRemovalAnd404NoOp(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 9, map[string]string{
		"finfocus:projected": "99.00 USD",
		"owner":              "team-a",
	})
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	rows := []engine.OverviewRow{
		{URN: "urn:a", Type: "aws:s3/bucket:Bucket", Status: engine.StatusActive},
	}
	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
			return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
			return costPushGatherResult{
				rows:   rows,
				labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
			}, nil
		},
	}

	code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push", "--output", "json"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.NotContains(t, cloud.tags, "finfocus:projected")
	assert.NotContains(t, cloud.tags, "finfocus:mtd")
	assert.Equal(t, "1", cloud.tags["finfocus:unpriced"])
	assert.Equal(t, "team-a", cloud.tags["owner"])

	var res writers.WriteResult
	require.NoError(t, json.Unmarshal([]byte(stdout), &res))
	assert.Equal(t, writers.OutcomeRemoved, res.Outcomes[0].Status)
	assert.Equal(t, writers.OutcomeAlreadyAbsent, res.Outcomes[1].Status)
}

//nolint:paralleltest // Parent sets FINFOCUS_HOME and Chdir.
func TestCostPushPartialWriteAnd403PermissionErrors(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	t.Run("partial write emits all outcomes before exit 1", func(t *testing.T) {
		cloud := newFakePulumiCloudServer(t, 12, nil)
		cloud.failTag["finfocus:mtd"] = http.StatusInternalServerError
		now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
		period := utcMTDWindow(now)
		deps := costPushDeps{
			now:        func() time.Time { return now },
			httpClient: cloud.server.Client(),
			resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
				return esc.Session{Backend: cloud.server.URL, Token: "SECRET-TOKEN", Org: "myorg"},
					pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
			},
			gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
				return costPushGatherResult{
					rows:   sampleDeployedRows(period),
					labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
				}, nil
			},
		}

		code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push", "--output", "json"}, deps)
		assert.Equal(t, 1, code)
		assert.NotContains(t, stdout+stderr, "SECRET_BACKEND_ERROR_BODY")
		assert.NotContains(t, stdout+stderr, "SECRET-TOKEN")

		var res writers.WriteResult
		require.NoError(t, json.Unmarshal([]byte(stdout), &res))
		require.Len(t, res.Outcomes, 5)
		assert.Equal(t, writers.OutcomeWritten, res.Outcomes[0].Status)
		assert.Equal(t, writers.OutcomeFailed, res.Outcomes[1].Status)
		assert.Equal(t, writers.OutcomeWritten, res.Outcomes[2].Status)
		assert.Equal(t, "finfocus:basis", res.Outcomes[3].Target)
		assert.Equal(t, writers.OutcomeWritten, res.Outcomes[3].Status)
		assert.Equal(t, writers.OutcomeWritten, res.Outcomes[4].Status)
	})

	t.Run("403 returns deterministic permission error without leaking body", func(t *testing.T) {
		cloud := newFakePulumiCloudServer(t, 12, nil)
		cloud.failTag["finfocus:projected"] = http.StatusForbidden
		cloud.failTag["finfocus:mtd"] = http.StatusForbidden
		cloud.failTag["finfocus:unpriced"] = http.StatusForbidden
		cloud.failAnnot = http.StatusForbidden
		now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
		period := utcMTDWindow(now)
		deps := costPushDeps{
			now:        func() time.Time { return now },
			httpClient: cloud.server.Client(),
			resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
				return esc.Session{Backend: cloud.server.URL, Token: "SECRET-TOKEN", Org: "myorg"},
					pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
			},
			gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
				return costPushGatherResult{
					rows:   sampleDeployedRows(period),
					labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
				}, nil
			},
		}

		code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push"}, deps)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr, "stack write permission")
		assert.NotContains(t, stdout+stderr, "SECRET_BACKEND_ERROR_BODY")
		assert.NotContains(t, stdout+stderr, "SECRET-TOKEN")
	})
}

func TestCostPushNonCloudBackendExitsValidationBeforePricing(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)
	require.NoError(t, os.WriteFile(
		filepath.Join(project, "Pulumi.yaml"),
		[]byte("name: myproj\nruntime: yaml\nbackend:\n  url: file:///tmp/pulumi-state\n"),
		0o600,
	))
	require.NoError(t, os.WriteFile(filepath.Join(project, "Pulumi.dev.yaml"), []byte("{}\n"), 0o600))
	t.Setenv("PULUMI_BACKEND_URL", "file:///tmp/pulumi-state")
	t.Setenv("PULUMI_ACCESS_TOKEN", "")

	res := axtest.Run(context.Background(), t, NewRootCmd("0.5.11"), []string{"cost", "push", "--stack", "dev"})
	assert.Equal(t, ax.ExitValidation, res.ExitCode, "stderr: %s", res.Stderr)
	assert.Contains(t, string(res.Stderr), "Pulumi Cloud")
}

func TestCostPushEmptyDestroyedStackPublishesZeroUSD(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 15, nil)
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:dev::myproj::pulumi:pulumi:Stack::myproj-dev",
			Type:   "pulumi:pulumi:Stack",
			Status: engine.StatusActive,
		},
	}
	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
			return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
			return costPushGatherResult{
				rows:   rows,
				labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
			}, nil
		},
	}

	code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push", "--output", "json"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Equal(t, "0.00 USD", cloud.tags["finfocus:projected"])
	assert.Equal(t, "0.00 USD as of 2026-12-01", cloud.tags["finfocus:mtd"])
	assert.Equal(t, "0", cloud.tags["finfocus:unpriced"])

	var res writers.WriteResult
	require.NoError(t, json.Unmarshal([]byte(stdout), &res))
	assert.Equal(t, 0, res.ProjectedCoverage.Priced)
	assert.Equal(t, 0, res.ProjectedCoverage.Unpriced)
}

func TestCostPushParseStackRefAndErrorHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, pulumicloud.StackRef{Org: "o", Project: "p", Stack: "dev"},
		parseStackRef("o", "p", "dev"))
	assert.Equal(t, pulumicloud.StackRef{Org: "o", Project: "p", Stack: "dev"},
		parseStackRef("", "p", "o/dev"))
	assert.Equal(t, pulumicloud.StackRef{Org: "o", Project: "p", Stack: "dev"},
		parseStackRef("", "", "o/p/dev"))

	ref := pulumicloud.StackRef{Org: "o", Project: "p", Stack: "dev"}
	require.ErrorIs(t, pulumiwriter.MapMetadataError(pulumicloud.ErrPayloadTooLarge, ref), writers.ErrPayloadTooLarge)
	require.ErrorIs(t, pulumiwriter.MapMetadataError(pulumicloud.ErrForbidden, ref), writers.ErrPermissionDenied)
}

func TestCostPushResolveDefaultTargetErrors(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)

	// Missing project marker -> exit 2.
	_, _, err := resolveDefaultCostPushTarget(context.Background(), "", "", nil)
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))

	// Terraform project -> exit 2.
	require.NoError(t, os.WriteFile(filepath.Join(project, "main.tf"), []byte("terraform {}\n"), 0o600))
	_, _, err = resolveDefaultCostPushTarget(context.Background(), "", "", nil)
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))

	// Cloud backend with missing token -> exit 2.
	require.NoError(t, os.Remove(filepath.Join(project, "main.tf")))
	require.NoError(t, os.WriteFile(filepath.Join(project, "Pulumi.yaml"), []byte("name: p\nruntime: yaml\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(project, "Pulumi.dev.yaml"), []byte("{}\n"), 0o600))
	t.Setenv("PULUMI_HOME", t.TempDir())
	t.Setenv("PULUMI_BACKEND_URL", "https://api.pulumi.com")
	t.Setenv("PULUMI_ACCESS_TOKEN", "")
	_, _, err = resolveDefaultCostPushTarget(context.Background(), "dev", "", nil)
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
	assert.Contains(t, err.Error(), "requires a Pulumi Cloud login and organization (not_logged_in)")
}
