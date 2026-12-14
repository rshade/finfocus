package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/sourcepos"
	"github.com/rshade/finfocus/internal/stackload"
)

// locateFixtureDir is absolute, because the CLI parity test changes directory.
func locateFixtureDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "sourcepos", "nodejs")
}

// locateFixtureSnapshot loads the recorded nodejs state and preview against
// projectDir, as the CLI's stack load does for the locate fixture.
func locateFixtureSnapshot(t *testing.T, projectDir string) *stackload.Snapshot {
	t.Helper()
	ctx := context.Background()
	state, err := stackload.LoadState(ctx, stackload.Source{
		ProjectDir: projectDir,
		StatePath:  filepath.Join(locateFixtureDir(t), "state.json"),
	})
	require.NoError(t, err)
	plan, err := stackload.LoadPlan(ctx, stackload.Source{
		ProjectDir: projectDir,
		PlanPath:   filepath.Join(locateFixtureDir(t), "preview.json"),
	})
	require.NoError(t, err)
	return state.WithPlan(plan.Plan)
}

// locateWebData is a dashboard data source whose engine asks the locating
// fake plugin, publishing result as the pipeline source.
func locateWebData(t *testing.T, result OverviewPipelineResult) *webData {
	t.Helper()
	ctx := context.Background()
	data := newWebData(
		&cobra.Command{},
		overviewParams{cfg: &config.Config{}},
		engine.DateRange{},
		newAuditContext(ctx, "test", nil),
	)
	data.eng = engine.New(
		[]*pluginhost.Client{{Name: "fake", API: &locatingRecommendationClient{}}},
		nil,
	)
	require.NoError(t, data.setPipelineSource(ctx, result))
	return data
}

func webRecommendationsByID(t *testing.T, data *webData, include bool) map[string]engine.Recommendation {
	t.Helper()
	result, err := data.recommendations(context.Background(), include)
	require.NoError(t, err)
	require.NotNil(t, result)
	byID := map[string]engine.Recommendation{}
	for _, rec := range result.Recommendations {
		byID[rec.ID] = rec
	}
	return byID
}

func TestWebRecommendationsLocatePulumiSource(t *testing.T) {
	t.Parallel()
	program := filepath.Join(locateFixtureDir(t), "program-edited")
	data := locateWebData(t, OverviewPipelineResult{Snapshot: locateFixtureSnapshot(t, program)})
	// The stub stands in for the dismissal store (never the real home) and adds
	// an entry only the merge knows, which must be located after the merge.
	data.mergeDismissed = func(_ context.Context, result *engine.RecommendationsResult) error {
		result.Recommendations = append(result.Recommendations, engine.Recommendation{
			ID: "rec-dismissed", ResourceID: locateFixtureWebURN, Type: "TERMINATE",
			Status: engine.RecommendationStatusDismissed,
		})
		return nil
	}

	for _, include := range []bool{false, true} {
		byID := webRecommendationsByID(t, data, include)
		if include {
			require.Len(t, byID, 4)
			dismissed := byID["rec-dismissed"]
			assert.Equal(t, locateFixtureWebURN, dismissed.URN, "a merged dismissal is located")
			assert.Equal(t, &sourcepos.Location{File: "lib/box.js", Line: 14, Column: 5}, dismissed.Location)
		} else {
			require.Len(t, byID, 3)
		}

		assert.Equal(t, locateFixtureWebURN, byID["rec-urn"].URN)
		assert.Equal(t, &sourcepos.Location{File: "lib/box.js", Line: 14, Column: 5}, byID["rec-urn"].Location)
		assert.Equal(t, locateFixturePacked, byID["rec-cloud"].URN, "a unique cloud ID names its resource")
		assert.Equal(t, &sourcepos.Location{File: "index.js", Line: 12, Column: 16}, byID["rec-cloud"].Location)
		assert.Empty(t, byID["rec-unknown"].URN)
		assert.Nil(t, byID["rec-unknown"].Location)
	}
}

func TestWebRecommendationsLocateSkipsTerraformSource(t *testing.T) {
	t.Parallel()
	program := filepath.Join(locateFixtureDir(t), "program-edited")
	data := locateWebData(t, OverviewPipelineResult{
		// A snapshot whose URNs would match is present, so only the
		// Terraform guard keeps the entries unlocated, as in the CLI.
		Snapshot: locateFixtureSnapshot(t, program),
		TerraformResources: []engine.ResourceDescriptor{{
			ID:         "aws_instance.web",
			Type:       "aws:ec2/instance:Instance",
			Provider:   "aws",
			Properties: map[string]any{"instanceType": "t3.micro"},
		}},
	})

	byID := webRecommendationsByID(t, data, false)
	require.Len(t, byID, 3)
	for id, rec := range byID {
		assert.Emptyf(t, rec.URN, "%s has no urn for Terraform input", id)
		assert.Nilf(t, rec.Location, "%s has no location for Terraform input", id)
	}
}

// TestWebRecommendationsLocateMatchesCLI runs the CLI and the dashboard over
// the same stack and plugin; every recommendation names the same URN and
// declaration in both (constitution Principle VII).
//
//nolint:paralleltest // Swaps the plugin opener and builds root commands, which set process-wide state.
func TestWebRecommendationsLocateMatchesCLI(t *testing.T) {
	preview, _ := setupLocateProject(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	cli, _ := runLocatedRecommendations(t, "--pulumi-json", preview)
	require.Len(t, cli.Recommendations, 3)

	web := webRecommendationsByID(t, locateWebData(t, OverviewPipelineResult{
		Snapshot: locateFixtureSnapshot(t, project),
	}), false)
	require.Len(t, web, len(cli.Recommendations))
	for _, want := range cli.Recommendations {
		got, ok := web[want.ID]
		require.Truef(t, ok, "the dashboard lists %s", want.ID)
		assert.Equal(t, want.URN, got.URN, want.ID)
		if want.Location == nil {
			assert.Nil(t, got.Location, want.ID)
			continue
		}
		encoded, marshalErr := json.Marshal(got.Location)
		require.NoError(t, marshalErr)
		var location map[string]any
		require.NoError(t, json.Unmarshal(encoded, &location))
		assert.Equal(t, want.Location, location, want.ID)
	}
}
