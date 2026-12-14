package stackload

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/sourcepos"
)

func TestSnapshotLocateRecommendations_StateFixtures(t *testing.T) {
	t.Parallel()

	for _, runtime := range sourceposRuntimes() {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(sourceposFixtures, runtime)
			expected := loadExpected(t, runtime)
			snapshot, err := LoadState(context.Background(), Source{
				ProjectDir: filepath.Join(dir, "program"),
				StatePath:  filepath.Join(dir, "state.json"),
			})
			require.NoError(t, err)

			var recs []engine.Recommendation
			var urns []string
			for _, res := range snapshot.State {
				if !res.Custom {
					continue
				}
				urns = append(urns, res.URN)
				recs = append(recs, engine.Recommendation{ResourceID: res.URN})
				if res.ID != "" {
					urns = append(urns, res.URN)
					recs = append(recs, engine.Recommendation{ResourceID: res.ID})
				}
			}
			require.NotEmpty(t, recs)

			require.NoError(t, snapshot.LocateRecommendations(context.Background(), recs))
			for i, rec := range recs {
				assert.Equal(t, urns[i], rec.URN, rec.ResourceID)
				assert.Equal(t, expected.State.Resources[resourceName(urns[i])], rec.Location, rec.ResourceID)
			}
		})
	}
}

func TestSnapshotLocateRecommendations_PreviewLocationWins(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(sourceposFixtures, "go")
	src := Source{ProjectDir: filepath.Join(dir, "program-edited"), StatePath: filepath.Join(dir, "state.json")}
	state, err := LoadState(context.Background(), src)
	require.NoError(t, err)
	plan, err := LoadPlan(
		context.Background(),
		Source{ProjectDir: src.ProjectDir, PlanPath: filepath.Join(dir, "preview.json")},
	)
	require.NoError(t, err)
	snapshot := state.WithPlan(plan.Plan)

	urnFor := map[string]string{}
	for _, step := range snapshot.Steps {
		urnFor[resourceName(step.URN)] = step.URN
	}
	recs := []engine.Recommendation{{ResourceID: urnFor["web"]}, {ResourceID: urnFor["extra"]}}
	require.NoError(t, snapshot.LocateRecommendations(context.Background(), recs))

	assert.Equal(t, &sourcepos.Location{File: "main.go", Line: 14}, recs[0].Location, "web moved to line 14")
	assert.Equal(
		t,
		&sourcepos.Location{File: "main.go", Line: 21},
		recs[1].Location,
		"a create takes its preview location",
	)
}

func TestSnapshotLocateRecommendations_WithoutProjectDir(t *testing.T) {
	t.Parallel()

	snapshot, err := LoadState(context.Background(), Source{
		StatePath: filepath.Join(sourceposFixtures, "nodejs", "state.json"),
	})
	require.NoError(t, err)
	var urn string
	for _, res := range snapshot.State {
		if res.Custom {
			urn = res.URN
			break
		}
	}
	require.NotEmpty(t, urn)

	recs := []engine.Recommendation{{ResourceID: urn}}
	require.NoError(t, snapshot.LocateRecommendations(context.Background(), recs))
	assert.Equal(t, urn, recs[0].URN)
	assert.Nil(t, recs[0].Location)
}

func TestSnapshotLocateRecommendations_NilSnapshot(t *testing.T) {
	t.Parallel()

	var snapshot *Snapshot
	recs := []engine.Recommendation{{ResourceID: "urn:pulumi:dev::p::t::n"}}
	require.NoError(t, snapshot.LocateRecommendations(context.Background(), recs))
	assert.Empty(t, recs[0].URN)
}
