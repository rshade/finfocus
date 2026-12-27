package history

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"
)

func TestFoldDailyProvenance(t *testing.T) {
	t.Parallel()

	billed := DailyProvenanceBilled
	estimated := DailyProvenanceEstimated
	assert.Equal(t, DailyProvenanceUnknown, FoldDailyProvenance(nil))
	assert.Equal(t, billed, FoldDailyProvenance([]DailyProvenance{billed, billed}))
	assert.Equal(t, estimated, FoldDailyProvenance([]DailyProvenance{billed, estimated}))
	assert.Equal(t, DailyProvenanceUnknown, FoldDailyProvenance([]DailyProvenance{billed, DailyProvenanceUnknown}))
	assert.Equal(t, DailyProvenanceUnknown, FoldDailyProvenance([]DailyProvenance{DailyProvenance("nope")}))
	assert.Equal(t, DailyProvenanceUnknown, NormalizeDailyProvenance(DailyProvenance("nope")))
}

func TestPointsFromObservations_FoldsProvenanceAcrossCurrencies(t *testing.T) {
	t.Parallel()

	written := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	next := day.AddDate(0, 0, 1)
	points, err := PointsFromObservations("urn:web", []ObservedCost{
		{At: day, Amount: 1, Currency: "USD", Provenance: DailyProvenanceBilled},
		{At: day.Add(time.Hour), Amount: 2, Currency: "USD", Provenance: DailyProvenanceBilled},
		{At: day, Amount: 4, Currency: "EUR", Provenance: DailyProvenanceEstimated},
		{At: next, Amount: 7, Currency: "USD", Provenance: DailyProvenanceBilled},
	}, written)
	require.NoError(t, err)
	require.Len(t, points, 3)
	assert.InDelta(t, 3, points[0].Amount, 0)
	assert.Equal(t, "USD", points[0].Currency)
	assert.Equal(t, DailyProvenanceEstimated, points[0].Provenance)
	assert.InDelta(t, 4, points[1].Amount, 0)
	assert.Equal(t, "EUR", points[1].Currency)
	assert.Equal(t, DailyProvenanceEstimated, points[1].Provenance)
	assert.InDelta(t, 7, points[2].Amount, 0)
	assert.Equal(t, DailyProvenanceBilled, points[2].Provenance)
}

func TestDailyDB_ReplaceAppliesTheKeepRule(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	storedAt := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	incomingAt := storedAt.Add(time.Hour)
	billed := DailyProvenanceBilled
	estimated := DailyProvenanceEstimated
	unknown := DailyProvenanceUnknown
	point := func(currency string, amount float64, provenance DailyProvenance, at time.Time) DailyPoint {
		return DailyPoint{
			ResourceID: "urn:web", Day: day, Currency: currency,
			Amount: amount, WrittenAt: at, Provenance: provenance,
		}
	}
	row := func(currency string, amount float64, provenance DailyProvenance, at time.Time) keptPoint {
		return keptPoint{currency: currency, amount: amount, provenance: provenance, written: at}
	}

	tests := []struct {
		name     string
		stored   []DailyPoint
		incoming []DailyPoint
		kept     int
		want     []keptPoint
	}{
		{
			name: "nothing then billed writes", stored: nil,
			incoming: []DailyPoint{point("USD", 10, billed, incomingAt)},
			want:     []keptPoint{row("USD", 10, billed, incomingAt)},
		},
		{
			name:     "nothing then unknown writes",
			incoming: []DailyPoint{point("USD", 4, unknown, incomingAt)},
			want:     []keptPoint{row("USD", 4, unknown, incomingAt)},
		},
		{
			name:     "nothing then estimated writes",
			incoming: []DailyPoint{point("USD", 2.5, estimated, incomingAt)},
			want:     []keptPoint{row("USD", 2.5, estimated, incomingAt)},
		},
		{
			name:     "billed then billed writes the revision",
			stored:   []DailyPoint{point("USD", 10, billed, storedAt)},
			incoming: []DailyPoint{point("USD", 12, billed, incomingAt)},
			want:     []keptPoint{row("USD", 12, billed, incomingAt)},
		},
		{
			name:     "billed then unknown keeps",
			stored:   []DailyPoint{point("USD", 10, billed, storedAt)},
			incoming: []DailyPoint{point("USD", 4, unknown, incomingAt)},
			kept:     1,
			want:     []keptPoint{row("USD", 10, billed, storedAt)},
		},
		{
			name:     "billed then estimated keeps",
			stored:   []DailyPoint{point("USD", 10, billed, storedAt)},
			incoming: []DailyPoint{point("USD", 2.5, estimated, incomingAt)},
			kept:     1,
			want:     []keptPoint{row("USD", 10, billed, storedAt)},
		},
		{
			name:     "billed then estimated in another currency keeps",
			stored:   []DailyPoint{point("USD", 10, billed, storedAt)},
			incoming: []DailyPoint{point("EUR", 2.5, estimated, incomingAt)},
			kept:     1,
			want:     []keptPoint{row("USD", 10, billed, storedAt)},
		},
		{
			name:     "unknown then billed writes",
			stored:   []DailyPoint{point("USD", 10, unknown, storedAt)},
			incoming: []DailyPoint{point("USD", 12, billed, incomingAt)},
			want:     []keptPoint{row("USD", 12, billed, incomingAt)},
		},
		{
			name:     "unknown then unknown writes",
			stored:   []DailyPoint{point("USD", 10, unknown, storedAt)},
			incoming: []DailyPoint{point("USD", 4, unknown, incomingAt)},
			want:     []keptPoint{row("USD", 4, unknown, incomingAt)},
		},
		{
			name:     "unknown then estimated keeps",
			stored:   []DailyPoint{point("USD", 10, unknown, storedAt)},
			incoming: []DailyPoint{point("USD", 2.5, estimated, incomingAt)},
			kept:     1,
			want:     []keptPoint{row("USD", 10, unknown, storedAt)},
		},
		{
			name:     "estimated then billed writes",
			stored:   []DailyPoint{point("USD", 2.5, estimated, storedAt)},
			incoming: []DailyPoint{point("USD", 10, billed, incomingAt)},
			want:     []keptPoint{row("USD", 10, billed, incomingAt)},
		},
		{
			name:     "estimated then unknown writes",
			stored:   []DailyPoint{point("USD", 2.5, estimated, storedAt)},
			incoming: []DailyPoint{point("USD", 4, unknown, incomingAt)},
			want:     []keptPoint{row("USD", 4, unknown, incomingAt)},
		},
		{
			name:     "estimated then estimated writes",
			stored:   []DailyPoint{point("USD", 2.5, estimated, storedAt)},
			incoming: []DailyPoint{point("USD", 3, estimated, incomingAt)},
			want:     []keptPoint{row("USD", 3, estimated, incomingAt)},
		},
		{
			name: "a mixed day is not stored as billed",
			incoming: []DailyPoint{
				point("EUR", 1, estimated, incomingAt),
				point("USD", 10, billed, incomingAt),
			},
			want: []keptPoint{
				row("EUR", 1, estimated, incomingAt),
				row("USD", 10, estimated, incomingAt),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
			if len(tc.stored) > 0 {
				_, err := db.Replace(tc.stored)
				require.NoError(t, err)
			}
			caller := append([]DailyPoint(nil), tc.incoming...)
			kept, err := db.Replace(tc.incoming)
			require.NoError(t, err)
			assert.Equal(t, tc.kept, kept)
			assert.Equal(t, caller, tc.incoming)
			points, err := db.Points()
			require.NoError(t, err)
			require.Len(t, points, len(tc.want))
			for i, want := range tc.want {
				assert.Equal(t, "urn:web", points[i].ResourceID)
				assert.Equal(t, day, points[i].Day)
				assert.Equal(t, want.currency, points[i].Currency)
				assert.InDelta(t, want.amount, points[i].Amount, 0)
				assert.Equal(t, want.provenance, points[i].Provenance)
				assert.True(t, want.written.Equal(points[i].WrittenAt))
			}
			require.NoError(t, db.Close())
		})
	}
}

func TestDailyDB_ReplaceKeepsOneDayWhenAnotherResourceWrites(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
	_, err := db.Replace([]DailyPoint{{
		ResourceID: "urn:bill", Day: day, Currency: "USD", Amount: 10,
		WrittenAt: at, Provenance: DailyProvenanceBilled,
	}})
	require.NoError(t, err)
	kept, err := db.Replace([]DailyPoint{
		{
			ResourceID: "urn:bill", Day: day, Currency: "USD", Amount: 2.5,
			WrittenAt: at.Add(time.Hour), Provenance: DailyProvenanceEstimated,
		},
		{
			ResourceID: "urn:new", Day: day, Currency: "USD", Amount: 1,
			WrittenAt: at.Add(time.Hour), Provenance: DailyProvenanceEstimated,
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, kept)
	points, err := db.Points()
	require.NoError(t, err)
	require.Len(t, points, 2)
	assert.Equal(t, "urn:bill", points[0].ResourceID)
	assert.InDelta(t, 10, points[0].Amount, 0)
	assert.Equal(t, DailyProvenanceBilled, points[0].Provenance)
	assert.Equal(t, "urn:new", points[1].ResourceID)
	assert.InDelta(t, 1, points[1].Amount, 0)
	require.NoError(t, db.Close())
}

func TestDailyDB_LegacyRecordReadsAsUnknownAndIsKept(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "demo@dev.daily.db")
	db := openDaily(t, path)
	require.NoError(t, db.Close())

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	raw, err := bolt.Open(path, dbFilePermissions, &bolt.Options{Timeout: time.Second})
	require.NoError(t, err)
	require.NoError(t, raw.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(dailyBucketPoints))
		if bucket == nil {
			return errors.New("daily points bucket is missing")
		}
		legacy := []byte("urn:old\x00" + day.Format(time.DateOnly) + "\x00USD")
		odd := []byte("urn:odd\x00" + day.Format(time.DateOnly) + "\x00USD")
		if putErr := bucket.Put(legacy, []byte(`{"amount":10,"written_at":"2026-12-03T00:00:00Z"}`)); putErr != nil {
			return putErr
		}
		return bucket.Put(odd, []byte(`{"amount":4,"written_at":"2026-12-03T00:00:00Z","provenance":"nope"}`))
	}))
	require.NoError(t, raw.Close())

	db = openDaily(t, path)
	points, err := db.Points()
	require.NoError(t, err)
	require.Len(t, points, 2)
	assert.Equal(t, DailyProvenanceUnknown, points[0].Provenance)
	assert.Equal(t, DailyProvenanceUnknown, points[1].Provenance)

	kept, err := db.Replace([]DailyPoint{{
		ResourceID: "urn:old", Day: day, Currency: "EUR", Amount: 2.5,
		WrittenAt: day.Add(24 * time.Hour), Provenance: DailyProvenanceEstimated,
	}})
	require.NoError(t, err)
	assert.Equal(t, 1, kept)
	points, err = db.Points()
	require.NoError(t, err)
	require.Len(t, points, 2)
	assert.Equal(t, "urn:odd", points[0].ResourceID)
	assert.InDelta(t, 4, points[0].Amount, 0)
	assert.Equal(t, "urn:old", points[1].ResourceID)
	assert.Equal(t, "USD", points[1].Currency)
	assert.InDelta(t, 10, points[1].Amount, 0)
	assert.Equal(t, DailyProvenanceUnknown, points[1].Provenance)
	require.NoError(t, db.Close())
}

type keptPoint struct {
	currency   string
	amount     float64
	provenance DailyProvenance
	written    time.Time
}
