package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectHistoryReadsTheOverlay(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"), []byte(
		`{"cost":{"history":{"retention_days":12,"retention":{"auto_prune":true,"max_snapshots":3}}}}`,
	), 0o600))

	got := ProjectHistory(projectDir)
	require.NotNil(t, got.RetentionDays)
	assert.Equal(t, 12, *got.RetentionDays)
	assert.True(t, got.Retention.AutoPrune)
	assert.Equal(t, 3, got.Retention.MaxSnapshots)
	fields := ProjectHistoryRetentionFields(projectDir)
	assert.True(t, fields.AutoPrune)
	assert.True(t, fields.MaxSnapshots)
	assert.False(t, fields.MaxAgeDays)
	assert.Equal(t, HistoryConfig{}, ProjectHistory(""))
	assert.Equal(t, HistoryConfig{}, ProjectHistory(t.TempDir()))
	assert.Equal(t, HistoryRetentionFields{}, ProjectHistoryRetentionFields(""))
	assert.Equal(t, HistoryRetentionFields{}, ProjectHistoryRetentionFields(t.TempDir()))
}
