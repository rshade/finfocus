package history_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

func TestNewBoltStoreLogsCleanupAtInfo(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	dir := t.TempDir()
	store, err := history.NewBoltStore(context.Background(), dir, true, 10000)
	require.NoError(t, err)
	seen := time.Now().Add(-400 * 24 * time.Hour).Unix()
	require.NoError(t, store.Upsert("other", newTestEntryWithTime("urn:ancient", "i-ancient", seen)))
	require.NoError(t, store.Close())

	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.InfoLevel)
	reopened, err := history.NewBoltStore(logger.WithContext(context.Background()), dir, true, 90)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })

	left, err := reopened.GetAllForStack("other", 0, time.Now().Unix())
	require.NoError(t, err)
	assert.Empty(t, left)
	assert.Contains(t, logs.String(), "startup history cleanup completed")
	assert.NotContains(t, logs.String(), "retention_days")
}
