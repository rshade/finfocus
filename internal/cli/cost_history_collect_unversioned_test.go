package cli

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

// selfManagedPulumi answers like Pulumi on a self-managed backend (S3 or local
// files): every update has version 0, and only the current state can be exported.
func selfManagedPulumi(
	t *testing.T,
	rows ...map[string]any,
) func(context.Context, string, ...string) ([]byte, error) {
	t.Helper()
	scripted := scriptedHistoryPulumi(historyBody(t, rows...), nil, []byte(`[{"name":"dev"}]`))
	return func(ctx context.Context, bin string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "history" && flagInt(args, "--page") > 1 {
			return []byte(`[]`), nil
		}
		if len(args) > 1 && args[1] == "export" && slices.Contains(args, "--version") {
			return nil, errors.New(
				"error: the current backend (host) does not provide the ability to export previous deployments",
			)
		}
		return scripted(ctx, bin, args...)
	}
}

func destroyRow(start string) map[string]any {
	row := histRow(0, start, "")
	row["kind"] = "destroy"
	return row
}

// The version number is the only key to an older checkpoint, so a stack that has
// none is refused, and nothing that is already stored changes.
func TestCollect_RefusesASelfManagedBackend(t *testing.T) {
	t.Parallel()
	for name, rows := range map[string][]map[string]any{
		"updates": {histRow(0, "2025-03-01T00:00:00Z", "two"), histRow(0, "2025-02-01T00:00:00Z", "one")},
		"destroy": {destroyRow("2025-03-01T00:00:00Z"), histRow(0, "2025-02-01T00:00:00Z", "one")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			seedCollect(t, dir)
			cmd, stdout := preparedHistoryCmd(t, NewCostHistoryCollectCmd(), "--stack", "dev")
			err := runCollect(cmd, collectDeps{
				dir: dir, look: pulumiLook, run: selfManagedPulumi(t, rows...), price: fixedPrice(5, "aws-public"),
				confirm: func(string) bool {
					assert.Fail(t, "asked to reset the stored history")
					return true
				},
			})
			require.ErrorIs(t, err, history.ErrUnversionedHistory)
			require.ErrorContains(t, err, "stack 'dev'")
			require.ErrorContains(t, err, "cost history collect-daily")
			assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
			assert.NotContains(t, stdout.String(), "No new versions")
			assert.Len(t, storedSnapshots(t, dir), 1)
		})
	}
}

func TestCollect_AcceptsAStackWithNoUpdates(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cmd, stdout := preparedHistoryCmd(t, NewCostHistoryCollectCmd(), "--stack", "dev")
	require.NoError(t, runCollect(cmd, collectDeps{
		dir: dir, look: pulumiLook, run: selfManagedPulumi(t),
		openPrice: func(context.Context) (history.Pricer, func(), error) {
			assert.Fail(t, "started the plugins")
			return nil, func() {}, nil
		},
	}))
	assert.Contains(t, stdout.String(), "No new versions to collect.")
	assert.Empty(t, storedSnapshots(t, dir))
}

// seedCollect stores one checkpoint, as if the stack had been on Pulumi Cloud.
func seedCollect(t *testing.T, dir string) {
	t.Helper()
	cmd, _ := preparedHistoryCmd(t, NewCostHistoryCollectCmd(), "--stack", "dev")
	row := destroyRow("2025-01-01T00:00:00Z")
	row["version"] = 7
	require.NoError(t, runCollect(cmd, collectDeps{
		dir: dir, look: pulumiLook, price: fixedPrice(5, "aws-public"),
		run: scriptedHistoryPulumi(historyBody(t, row), nil, []byte(`[{"name":"dev"}]`)),
	}))
}

func storedSnapshots(t *testing.T, dir string) []history.CostSnapshot {
	t.Helper()
	snaps, err := openHistory(t, dir).Snapshots(time.Time{}, time.Time{})
	require.NoError(t, err)
	return snaps
}
