package cli

import (
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine/cache"
)

// TestOverviewPipelineEngineUsesTheSharedStores checks that a pipeline given the
// process-wide stores opens nothing itself: a second open of the cache file in
// one process times out and leaves the engine without a cache.
func TestOverviewPipelineEngineUsesTheSharedStores(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	cmd := &cobra.Command{}
	cfg := config.New()
	stores := openSharedStores(t.Context(), cmd, cfg)
	t.Cleanup(func() { stores.Close(t.Context()) })
	require.NotNil(t, stores.cacheStore())

	otherHome := t.TempDir()
	t.Setenv("FINFOCUS_HOME", otherHome)
	pipe := newOverviewPipeline(overviewPipelineConfig{cmd: cmd, params: overviewParams{cfg: cfg}, stores: stores})
	eng, cleanup := pipe.newEngine(t.Context(), nil)
	require.NotNil(t, eng)
	cleanup()

	assert.NoDirExists(t, config.New().Cost.Cache.Directory, "the pipeline must not open a cache of its own")
	assert.NoError(t, stores.cacheStore().Set(cache.BucketProjected+"/k", json.RawMessage(`"v"`)),
		"the pipeline must not close stores it does not own")
}
