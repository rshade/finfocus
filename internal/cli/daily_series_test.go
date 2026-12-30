package cli

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

func TestDailySeriesTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		stack          string
		loadedProject  string
		explicitPulumi bool
		wantOk         bool
		wantPath       string
		wantOwner      historyTarget
		wantErr        bool
	}{
		{
			name:     "a bare stack names the legacy daily file",
			stack:    "prod",
			wantOk:   true,
			wantPath: "prod.daily.db",
			wantOwner: historyTarget{
				Project: "",
				Stack:   "prod",
			},
		},
		{
			name:          "a bare stack falls back to the loaded rows' project",
			stack:         "dev",
			loadedProject: "myproj",
			wantOk:        true,
			wantPath:      "myproj@dev.daily.db",
			wantOwner: historyTarget{
				Project: "myproj",
				Stack:   "dev",
			},
		},
		{
			name:          "a qualified stack keeps the project it names",
			stack:         "myorg/other/prod",
			loadedProject: "myproj",
			wantOk:        true,
			wantPath:      "other@prod.daily.db",
			wantOwner: historyTarget{
				Project: "other",
				Stack:   "prod",
			},
		},
		{
			name:     "a qualified stack names the project's daily file",
			stack:    "myorg/myproj/dev",
			wantOk:   true,
			wantPath: "myproj@dev.daily.db",
			wantOwner: historyTarget{
				Project: "myproj",
				Stack:   "dev",
			},
		},
		{
			name:   "no stack at all is no series",
			stack:  "  ",
			wantOk: false,
		},
		{
			name:    "a malformed stack name is an error",
			stack:   "with space",
			wantErr: true,
		},
		{
			name:           "an explicit Pulumi input names the stack the caller asked for",
			stack:          "myorg/myproj/dev",
			explicitPulumi: true,
			wantOk:         true,
			wantPath:       "myproj@dev.daily.db",
			wantOwner: historyTarget{
				Project: "myproj",
				Stack:   "dev",
			},
		},
		{
			name:           "an explicit Pulumi input falls back to the loaded rows' project",
			stack:          "dev",
			loadedProject:  "myproj",
			explicitPulumi: true,
			wantOk:         true,
			wantPath:       "myproj@dev.daily.db",
			wantOwner: historyTarget{
				Project: "myproj",
				Stack:   "dev",
			},
		},
		{
			name:           "an explicit Pulumi input with no stack is no series",
			stack:          "  ",
			explicitPulumi: true,
			wantOk:         false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			target, ok, err := dailySeriesTarget(
				t.Context(),
				"testdata/daily-series-none",
				tt.stack,
				tt.loadedProject,
				tt.explicitPulumi,
			)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantOk, ok)
			if !tt.wantOk {
				assert.Empty(t, target.Path)
				return
			}
			assert.Equal(t, tt.wantPath, filepath.Base(target.Path))
			assert.Equal(t, tt.wantOwner.Project, target.Project)
			assert.Equal(t, tt.wantOwner.Stack, target.Stack)
			assert.Empty(t, target.Label)
		})
	}
}

// onePoint is a shorthand stored day.
func onePoint(offset int, amount float64) history.DailyPoint {
	return history.DailyPoint{
		CloudIdentity: "i-1", ResourceID: "urn:one",
		Day:      time.Date(2026, 10, 1+offset, 0, 0, 0, 0, time.UTC),
		Currency: "USD",
		Amount:   amount,
	}
}

func TestReadDailySeries_MissingFileIsEmpty(t *testing.T) {
	t.Parallel()

	target := historyTarget{Path: filepath.Join(t.TempDir(), "absent.daily.db")}
	points, err := readDailySeries(target)
	require.NoError(t, err)
	assert.Nil(t, points, "a stack that has never been collected is no series")
}

// TestReadDailySeries_AnUnformattedStoreIsNotAdopted keeps the read a read: a
// file that holds no daily store fails validation and is left untouched, so a
// stray or truncated file is never silently initialized into a store.
func TestReadDailySeries_AnUnformattedStoreIsNotAdopted(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "myproj@dev.daily.db")
	require.NoError(t, os.WriteFile(path, nil, 0o600))

	_, err := readDailySeries(historyTarget{Path: path, Project: "myproj", Stack: "dev"})
	require.Error(t, err, "a daily read validates the store, it never initializes one")
	body, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	assert.Empty(t, body, "the read left the file untouched")
}

func TestReadDailySeries_ReturnsStoredPoints(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	name, err := history.DailyFileNameFor("myproj", "dev")
	require.NoError(t, err)
	seedDailyStore(t, dir, name, []history.DailyPoint{onePoint(0, 90)})

	target := historyTarget{
		Path:    filepath.Join(dir, name),
		Project: "myproj",
		Stack:   "dev",
	}
	points, err := readDailySeries(target)
	require.NoError(t, err)
	require.Len(t, points, 1)
	assert.Equal(t, "urn:one", points[0].ResourceID)
	assert.InDelta(t, 90, points[0].Amount, 1e-9)
}

func TestTrimDailySeries(t *testing.T) {
	t.Parallel()

	points := []history.DailyPoint{
		onePoint(0, 80),  // Oct 1, inside
		onePoint(1, 85),  // Oct 2, the observation
		onePoint(2, 90),  // today: partial
		onePoint(3, 95),  // tomorrow: partial
		onePoint(-1, 75), // before the window
	}
	from := engine.DateRange{
		Start: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 11, 2, 18, 0, 0, 0, time.UTC),
	}
	// now is anchored to UTC so the day cut is identical on every machine: a
	// local-timestamped fixture would flip the partial-day boundary on a
	// UTC+13 box even though the reader only ever reads UTC days.
	now := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)

	t.Run("the window and the partial day are both applied", func(t *testing.T) {
		t.Parallel()
		kept := trimDailySeries(points, from, now)
		require.Len(t, kept, 2)
		assert.Equal(t, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), kept[0].Day)
		assert.Equal(t, time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), kept[1].Day)
	})

	t.Run("a zero window filters nothing but the partial day", func(t *testing.T) {
		t.Parallel()
		kept := trimDailySeries(points, engine.DateRange{}, now)
		require.Len(t, kept, 3, "the local timezone day never touches the UTC day cut")
		assert.Equal(t, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), kept[0].Day)
		assert.Equal(t, time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), kept[1].Day)
		assert.Equal(t, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), kept[2].Day)
	})

	t.Run("no point is zero-filled for a missing day", func(t *testing.T) {
		t.Parallel()
		kept := trimDailySeries([]history.DailyPoint{onePoint(0, 80), onePoint(2, 90)}, engine.DateRange{}, now)
		require.Len(t, kept, 1, "day one is absent and stays absent, not zero at midnight")
		assert.Equal(t, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), kept[0].Day)
	})
}

//nolint:paralleltest // loadDailyAnomalySeries reads the process-wide config singleton
func TestLoadDailyAnomalySeries_TrimmedEndToEnd(t *testing.T) {
	dir := t.TempDir()
	name, err := history.DailyFileNameFor("myproj", "dev")
	require.NoError(t, err)
	seedDailyStore(t, dir, name, []history.DailyPoint{
		onePoint(0, 80),
		onePoint(2, 90), // today: dropped
	})

	now := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
	points, err := loadDailyAnomalySeries(t.Context(), dir, "myorg/myproj/dev", "", engine.DateRange{}, now, false)
	require.NoError(t, err)
	require.Len(t, points, 1)
	assert.Equal(t, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), points[0].Day)
}

// writeVersion1Store writes points the way FinFocus v0.5.19 stored them, with no
// cloud identity in the key.
func writeVersion1Store(t *testing.T, path string, points []history.DailyPoint) {
	t.Helper()
	db, err := bolt.Open(path, 0o600, nil)
	require.NoError(t, err)
	require.NoError(t, db.Update(func(tx *bolt.Tx) error {
		meta, bucketErr := tx.CreateBucket([]byte("meta"))
		require.NoError(t, bucketErr)
		require.NoError(t, meta.Put([]byte("daily_schema"), binary.BigEndian.AppendUint64(nil, 1)))
		require.NoError(t, meta.Put([]byte("project"), []byte("myproj")))
		require.NoError(t, meta.Put([]byte("stack"), []byte("dev")))
		records, bucketErr := tx.CreateBucket([]byte("daily_points"))
		require.NoError(t, bucketErr)
		for _, point := range points {
			value, jsonErr := json.Marshal(map[string]any{"amount": point.Amount, "written_at": point.Day})
			require.NoError(t, jsonErr)
			key := point.ResourceID + "\x00" + point.Day.Format(time.DateOnly) + "\x00" + point.Currency
			require.NoError(t, records.Put([]byte(key), value))
		}
		return nil
	}))
	require.NoError(t, db.Close())
}

func TestReadDailySeries_AnomaliesAreTheSameAfterTheUpgrade(t *testing.T) {
	t.Parallel()

	target := historyTarget{Path: filepath.Join(t.TempDir(), "myproj@dev.daily.db"), Project: "myproj", Stack: "dev"}
	writeVersion1Store(t, target.Path, dailySpikeAmounts())
	anomalies := func() engine.AnomalyReport {
		series, err := readDailySeries(target)
		require.NoError(t, err)
		return engine.SelectAnomalies(dailySpikeRow(), series, nil)
	}

	before := anomalies()
	require.Len(t, before.Anomalies, 1)
	db, err := history.OpenDailyDB(target.Path, target.Project, target.Stack)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	assert.Equal(t, before, anomalies())
}
