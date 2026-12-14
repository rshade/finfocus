package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
)

const (
	locateFixtureWebURN = "urn:pulumi:dev::shop::pulumi-nodejs:dynamic:Resource::web"
	locateFixturePacked = "urn:pulumi:dev::shop::pulumi-nodejs:dynamic:Resource::packed"
)

// locatingRecommendationClient returns a fixed set of recommendations: one
// keyed by URN, one by cloud ID, and one that names nothing in the stack.
type locatingRecommendationClient struct {
	proto.CostSourceClient

	mu    sync.Mutex
	calls int
}

func (c *locatingRecommendationClient) GetRecommendations(
	_ context.Context,
	_ *proto.GetRecommendationsRequest,
	_ ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return &proto.GetRecommendationsResponse{Recommendations: []*proto.Recommendation{
		{
			ID: "rec-urn", ResourceID: locateFixtureWebURN, ActionType: "RIGHTSIZE", Description: "Downsize web",
			ActionDetail: &proto.RecommendationActionDetail{Rightsize: &proto.RightsizeActionDetail{
				CurrentInstanceType: "t3.medium", RecommendedInstanceType: "t3.small",
			}},
		},
		{ID: "rec-cloud", ResourceID: "p", ActionType: "MODIFY", Description: "Modify packed"},
		{ID: "rec-unknown", ResourceID: "i-not-in-stack", ActionType: "TERMINATE", Description: "Idle"},
	}}, nil
}

func (c *locatingRecommendationClient) Supports(
	_ context.Context, _ *pbc.SupportsRequest, _ ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (c *locatingRecommendationClient) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// setupLocateProject copies the recorded nodejs program into a temporary
// project, so dismissal state written by the test stays out of testdata. It
// returns the saved preview; `stack export` answers with the recorded state.
func setupLocateProject(t *testing.T) (string, *locatingRecommendationClient) {
	t.Helper()
	fixture := filepath.Join("..", "..", "testdata", "sourcepos", "nodejs")
	state, err := os.ReadFile(filepath.Join(fixture, "state.json"))
	require.NoError(t, err)
	preview, err := filepath.Abs(filepath.Join(fixture, "preview.json"))
	require.NoError(t, err)
	project := filepath.Join(t.TempDir(), "program")
	require.NoError(t, os.CopyFS(project, os.DirFS(filepath.Join(fixture, "program-edited"))))

	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Setenv(config.CacheEnvEnabled, "true")
	t.Setenv(config.CacheEnvDir, t.TempDir())
	t.Cleanup(config.ResetGlobalConfigForTest)
	t.Chdir(project)
	installFakePulumi(t)
	t.Cleanup(pulumidetect.SetRunnerForTest(scriptedPulumi{export: state}))

	client := &locatingRecommendationClient{}
	original := openRecommendationPlugins
	openRecommendationPlugins = func(
		context.Context, string, *auditContext,
	) ([]*pluginhost.Client, func(), error) {
		return []*pluginhost.Client{{Name: "fake", API: client}}, func() {}, nil
	}
	t.Cleanup(func() { openRecommendationPlugins = original })
	return preview, client
}

type locatedOutput struct {
	Recommendations []struct {
		ID           string         `json:"id"`
		ResourceID   string         `json:"resource_id"`
		Status       string         `json:"status"`
		URN          string         `json:"urn"`
		Location     map[string]any `json:"location"`
		ActionDetail map[string]any `json:"action_detail"`
	} `json:"recommendations"`
}

func runLocatedRecommendations(t *testing.T, args ...string) (locatedOutput, string) {
	t.Helper()
	result := axtest.Run(context.Background(), t, NewRootCmd("v1.2.3"),
		append([]string{"cost", "recommendations", "--stack", "dev", "--output", "json"}, args...))
	require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
	var out locatedOutput
	require.NoError(t, json.Unmarshal(result.Stdout, &out), string(result.Stdout))
	return out, string(result.Stdout)
}

//nolint:paralleltest // Swaps the plugin opener and builds root commands, which set process-wide state.
func TestCostRecommendations_LocatesResources(t *testing.T) {
	preview, client := setupLocateProject(t)

	out, first := runLocatedRecommendations(t, "--pulumi-json", preview)
	byID := map[string]int{}
	for i, rec := range out.Recommendations {
		byID[rec.ID] = i
	}
	require.Len(t, byID, 3)

	web := out.Recommendations[byID["rec-urn"]]
	assert.Equal(t, locateFixtureWebURN, web.URN)
	assert.Equal(t, map[string]any{"file": "lib/box.js", "line": float64(14), "column": float64(5)}, web.Location)
	assert.Equal(t, map[string]any{"rightsize": map[string]any{
		"current_instance_type": "t3.medium", "recommended_instance_type": "t3.small",
	}}, web.ActionDetail)

	packed := out.Recommendations[byID["rec-cloud"]]
	assert.Equal(t, locateFixturePacked, packed.URN, "a unique cloud ID names its resource")
	assert.Equal(t, map[string]any{"file": "index.js", "line": float64(12), "column": float64(16)}, packed.Location,
		"the preview's current location wins over the deployed one (index.js:10)")

	unknown := out.Recommendations[byID["rec-unknown"]]
	assert.Empty(t, unknown.URN)
	assert.Nil(t, unknown.Location)

	_, second := runLocatedRecommendations(t, "--pulumi-json", preview)
	assert.Equal(t, 1, client.callCount(), "the second run is served from the cache")
	assert.JSONEq(t, first, second, "cached recommendations are located like fresh ones")

	// The cache holds what the plugin said, never the locator's additions: a
	// cached location could outlive an edit to the program.
	stored := readCacheFiles(t, os.Getenv(config.CacheEnvDir))
	require.Contains(t, stored, "Downsize web", "the scan reads the cached recommendations")
	assert.NotContains(t, stored, "lib/box.js")
	assert.NotContains(t, stored, `"urn"`)
	assert.NotContains(t, stored, `"location"`)
}

// readCacheFiles returns every file under the cache directory as one string.
// The bbolt store keeps entries as plain JSON, so a substring check sees them.
func readCacheFiles(t *testing.T, dir string) string {
	t.Helper()
	require.NotEmpty(t, dir)
	var b strings.Builder
	require.NoError(t, filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, readErr := os.ReadFile(path)
		b.Write(body)
		return readErr
	}))
	return b.String()
}

//nolint:paralleltest // Swaps the plugin opener and builds root commands, which set process-wide state.
func TestCostRecommendations_LocatesIncludedDismissals(t *testing.T) {
	preview, _ := setupLocateProject(t)
	runLocatedRecommendations(t, "--pulumi-json", preview)

	store, err := config.NewDismissalStore("")
	require.NoError(t, err)
	require.NoError(t, store.Load())
	require.NoError(t, store.Set(&config.DismissalRecord{
		RecommendationID: "rec-dismissed",
		Status:           config.StatusDismissed,
		DismissedAt:      time.Now(),
		LastKnown: &config.LastKnownRecommendation{
			ResourceID: locateFixtureWebURN, Type: "TERMINATE", Description: "Old advice",
		},
	}))

	require.NoError(t, store.Save())

	out, _ := runLocatedRecommendations(t, "--pulumi-json", preview, "--include-dismissed")
	var found bool
	for _, rec := range out.Recommendations {
		if rec.ID != "rec-dismissed" {
			continue
		}
		found = true
		assert.Equal(t, "Dismissed", rec.Status)
		assert.Equal(t, locateFixtureWebURN, rec.URN)
		assert.Equal(t, "lib/box.js", rec.Location["file"])
	}
	assert.True(t, found, "the dismissed entry is listed")
}

//nolint:paralleltest // Swaps the plugin opener and builds root commands, which set process-wide state.
func TestCostRecommendations_TerraformInputIsNotLocated(t *testing.T) {
	setupLocateProject(t)
	plan := filepath.Join(t.TempDir(), "plan.json")
	require.NoError(t, os.WriteFile(plan, []byte(`{"format_version":"1.2","resource_changes":[{
		"address":"aws_instance.web","mode":"managed","type":"aws_instance","name":"web",
		"provider_name":"registry.terraform.io/hashicorp/aws",
		"change":{"actions":["create"],"after":{"instance_type":"t3.micro"}}}]}`), 0o600))

	out, _ := runLocatedRecommendations(t, "--terraform-plan", plan)
	require.NotEmpty(t, out.Recommendations)
	for _, rec := range out.Recommendations {
		assert.Empty(t, rec.URN, rec.ID)
		assert.Nil(t, rec.Location, rec.ID)
	}
}
