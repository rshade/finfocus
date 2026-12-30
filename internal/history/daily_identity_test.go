package history

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"
)

const (
	webURN = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	oldWeb = "i-old"
	newWeb = "i-new"
)

func dailyTestDay(offset int) time.Time {
	return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, offset)
}

func webPoint(identity string, day int, amount float64, provenance DailyProvenance) DailyPoint {
	return DailyPoint{
		ResourceID: webURN, CloudIdentity: identity, Day: dailyTestDay(day), Currency: "USD",
		Amount: amount, WrittenAt: dailyTestDay(day + 3), Provenance: provenance,
	}
}

// writeDailyV1 writes the file FinFocus v0.5.19 leaves: keys of resource, day,
// and currency, and schema version 1.
func writeDailyV1(t *testing.T, records map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "demo@dev.daily.db")
	db, err := bolt.Open(path, dbFilePermissions, &bolt.Options{Timeout: time.Second})
	require.NoError(t, err)
	require.NoError(t, db.Update(func(tx *bolt.Tx) error {
		meta, createErr := tx.CreateBucket([]byte(costBucketMeta))
		if createErr != nil {
			return createErr
		}
		for key, value := range map[string]string{metaKeyProject: "demo", metaKeyStack: "dev"} {
			if putErr := meta.Put([]byte(key), []byte(value)); putErr != nil {
				return putErr
			}
		}
		if putErr := putUint64(meta, metaKeyDailySchema, dailySchemaVersion1); putErr != nil {
			return putErr
		}
		points, createErr := tx.CreateBucket([]byte(dailyBucketPoints))
		if createErr != nil {
			return createErr
		}
		for key, value := range records {
			if putErr := points.Put([]byte(key), []byte(value)); putErr != nil {
				return putErr
			}
		}
		return nil
	}))
	require.NoError(t, db.Close())
	return path
}

func rawDailyRecords(t *testing.T, path string) (uint64, map[string]string) {
	t.Helper()
	db, err := bolt.Open(path, dbFilePermissions, &bolt.Options{ReadOnly: true, Timeout: time.Second})
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	var version uint64
	records := map[string]string{}
	require.NoError(t, db.View(func(tx *bolt.Tx) error {
		version = getUint64(tx.Bucket([]byte(costBucketMeta)), metaKeyDailySchema)
		return tx.Bucket([]byte(dailyBucketPoints)).ForEach(func(key, value []byte) error {
			records[string(key)] = string(value)
			return nil
		})
	}))
	return version, records
}

func manyV1Records(count int) map[string]string {
	records := make(map[string]string, count)
	for i := range count {
		key := fmt.Sprintf("urn:%05d\x00%s\x00USD", i/40, dailyTestDay(-i%40).Format(time.DateOnly))
		records[key] = fmt.Sprintf(
			`{"amount":%d.25,"written_at":"2026-12-03T01:02:03.000000004Z","provenance":"billed"}`,
			i,
		)
	}
	return records
}

func TestDailyMigration_KeepsEveryRecordByteForByte(t *testing.T) {
	t.Parallel()

	v1 := manyV1Records(4000)
	v1["urn:legacy\x002026-12-01\x00USD"] = `{"amount":10,"written_at":"2026-12-03T00:00:00Z"}`
	v1["urn:legacy\x002026-12-01\x00EUR"] = `{"amount":9,"written_at":"2026-12-03T00:00:00Z","later_field":true}`
	path := writeDailyV1(t, v1)

	db := openDaily(t, path)
	points, err := db.Points()
	require.NoError(t, err)
	require.Len(t, points, len(v1))
	for _, point := range points {
		require.Empty(t, point.CloudIdentity, "a version 1 record never named its owner")
	}
	require.NoError(t, db.Close())

	version, migrated := rawDailyRecords(t, path)
	assert.Equal(t, dailySchemaVersion, version)
	want := make(map[string]string, len(v1))
	for key, value := range v1 {
		parsed, parseErr := parseDailyKey(dailySchemaVersion1, []byte(key))
		require.NoError(t, parseErr)
		want[parsed.resourceID+"\x00\x00"+parsed.day+"\x00"+parsed.currency] = value
	}
	assert.True(t, maps.Equal(want, migrated), "each value is copied unread under its new key")

	require.NoError(t, openDaily(t, path).Close())
	_, again := rawDailyRecords(t, path)
	assert.True(t, maps.Equal(migrated, again), "a second open changes no record")
}

func oversizedV1Key() string {
	const tail = "\x002026-12-01\x00USD"
	return strings.Repeat("z", bolt.MaxKeySize-len(tail)) + tail
}

func TestDailyMigration_AFailureLeavesTheFileAsItWas(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		extra   map[string]string
		project string
		stack   string
		wantErr string
	}{
		{
			name:    "a key that is not a version 1 key",
			extra:   map[string]string{"urn:odd\x002026-12-01": `{}`},
			project: "demo",
			stack:   "dev",
			wantErr: `demo@dev.daily.db: daily point key "urn:odd\x002026-12-01" is malformed`,
		},
		{
			// Bolt refuses the longer version 2 key only after the old bucket is
			// gone and every record before it is rewritten.
			name:    "a write that fails partway",
			extra:   map[string]string{oversizedV1Key(): `{}`},
			project: "demo", stack: "dev", wantErr: "demo@dev.daily.db: " + bolterrors.ErrKeyTooLarge.Error(),
		},
		{name: "another stack's file", project: "demo", stack: "prod", wantErr: `does not match "prod"`},
		{name: "another project's file", project: "other", stack: "dev", wantErr: `belongs to project "demo"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			v1 := manyV1Records(50)
			maps.Copy(v1, tc.extra)
			path := writeDailyV1(t, v1)
			before, err := os.ReadFile(path)
			require.NoError(t, err)

			_, err = OpenDailyDB(path, tc.project, tc.stack)
			require.ErrorContains(t, err, tc.wantErr)

			after, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})
	}
}

func TestOpenDailyDB_RefusesANewerSchema(t *testing.T) {
	t.Parallel()

	path := writeDailyV1(t, manyV1Records(3))
	raw, err := bolt.Open(path, dbFilePermissions, &bolt.Options{Timeout: time.Second})
	require.NoError(t, err)
	require.NoError(t, raw.Update(func(tx *bolt.Tx) error {
		return putUint64(tx.Bucket([]byte(costBucketMeta)), metaKeyDailySchema, dailySchemaVersion+1)
	}))
	require.NoError(t, raw.Close())
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	_, err = OpenDailyDB(path, "demo", "dev")
	require.ErrorContains(t, err, "unsupported daily actuals schema version 3")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestOpenDailyDBRead_ReadsVersion1WithoutMigrating(t *testing.T) {
	t.Parallel()

	path := writeDailyV1(t, map[string]string{
		webURN + "\x002026-12-01\x00USD": `{"amount":10,"written_at":"2026-12-03T00:00:00Z","provenance":"billed"}`,
	})
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	reader, err := OpenDailyDBRead(path, "demo", "dev")
	require.NoError(t, err)
	points, err := reader.Points()
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	assert.Equal(t, []DailyPoint{{
		ResourceID: webURN, Day: dailyTestDay(0), Currency: "USD", Amount: 10,
		WrittenAt: dailyTestDay(2), Provenance: DailyProvenanceBilled,
	}}, points)

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

// dailyV1Day is a version 1 store with one record of 10 for the web URN on day 0.
func dailyV1Day(t *testing.T, provenance DailyProvenance) *DailyDB {
	t.Helper()
	return openDaily(t, writeDailyV1(t, map[string]string{
		webURN + "\x002026-12-01\x00USD": fmt.Sprintf(
			`{"amount":10,"written_at":"2026-12-04T00:00:00Z","provenance":%q}`, provenance),
	}))
}

func TestDailyDB_AReplacementHasItsOwnRecord(t *testing.T) {
	t.Parallel()

	billed := DailyProvenanceBilled
	db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
	_, err := db.Replace([]DailyPoint{
		webPoint(oldWeb, 0, 7, billed), webPoint(oldWeb, 1, 8, billed), webPoint(newWeb, 0, 3, billed),
	})
	require.NoError(t, err)

	kept, err := db.Replace([]DailyPoint{webPoint(newWeb, 0, 4, billed)})
	require.NoError(t, err)
	assert.Zero(t, kept)
	points, err := db.Points()
	require.NoError(t, err)
	assert.Equal(t, []DailyPoint{
		webPoint(newWeb, 0, 4, billed), webPoint(oldWeb, 0, 7, billed), webPoint(oldWeb, 1, 8, billed),
	}, points, "one cloud resource's days are together")

	_, err = db.Replace([]DailyPoint{webPoint("i\x00d", 0, 1, billed)})
	require.ErrorContains(t, err, "cloud identity contains NUL")
	_, err = db.Replace([]DailyPoint{webPoint("", 0, 1, billed)})
	require.ErrorContains(t, err, "has no cloud identity", "only a migration makes a record with no owner")
	require.NoError(t, db.Close())
}

// An incomplete day lacks a resource that the migrated record may include, so
// it can't stand in for that record. Without one, there is nothing to protect.
func TestDailyDB_AnIncompleteDayKeepsTheMigratedRecord(t *testing.T) {
	t.Parallel()

	billed := DailyProvenanceBilled
	incomplete := webPoint(newWeb, 0, 7, billed)
	incomplete.Incomplete = true
	for _, migrated := range []DailyProvenance{billed, DailyProvenanceUnknown, DailyProvenanceEstimated} {
		db := dailyV1Day(t, migrated)
		kept, err := db.Replace([]DailyPoint{incomplete})
		require.NoError(t, err)
		assert.Equal(t, 1, kept)
		points, err := db.Points()
		require.NoError(t, err)
		assert.Equal(t, []DailyPoint{webPoint("", 0, 10, migrated)}, points)

		kept, err = db.Replace([]DailyPoint{webPoint(newWeb, 0, 7, billed), webPoint(oldWeb, 0, 4, billed)})
		require.NoError(t, err)
		assert.Zero(t, kept)
		points, err = db.Points()
		require.NoError(t, err)
		assert.Equal(t, []DailyPoint{webPoint("", 0, 11, billed)}, SeriesByResource(points),
			"a complete day takes over")
		require.NoError(t, db.Close())
	}

	db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
	kept, err := db.Replace([]DailyPoint{incomplete})
	require.NoError(t, err)
	assert.Zero(t, kept)
	points, err := db.Points()
	require.NoError(t, err)
	assert.Equal(t, []DailyPoint{webPoint(newWeb, 0, 7, billed)}, points)
	require.NoError(t, db.Close())
}

// Outside AWS there is no ARN, so everything rests on the cloud id. An Azure id
// contains the name, so a replacement with the same name has the same id.
func TestDailyDB_ResourcesWithNoARN(t *testing.T) {
	t.Parallel()

	const vm = "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Compute/virtualMachines/web"
	billed := DailyProvenanceBilled
	tests := []struct {
		name     string
		next     string
		records  int
		seriesOf float64
	}{
		{"a new id is a new resource", "gke-web-2", 2, 13},
		{"a kept id is the same resource", vm, 1, 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
			for _, point := range []DailyPoint{webPoint(vm, 0, 10, billed), webPoint(tc.next, 0, 3, billed)} {
				_, err := db.Replace([]DailyPoint{point})
				require.NoError(t, err)
			}
			points, err := db.Points()
			require.NoError(t, err)
			assert.Len(t, points, tc.records)
			assert.Equal(t, []DailyPoint{webPoint("", 0, tc.seriesOf, billed)}, SeriesByResource(points))
			require.NoError(t, db.Close())
		})
	}
}

func TestDailyDB_KeepRuleBesideAnotherOwner(t *testing.T) {
	t.Parallel()

	billed, unknown, estimated := DailyProvenanceBilled, DailyProvenanceUnknown, DailyProvenanceEstimated
	tests := []struct {
		name     string
		migrated DailyProvenance
		incoming DailyPoint
		kept     int
	}{
		{"a migrated bill blocks an estimate", billed, webPoint(newWeb, 0, 2, estimated), 1},
		{"a migrated bill blocks an unknown day", billed, webPoint(newWeb, 0, 2, unknown), 1},
		{"a migrated unknown day blocks an estimate", unknown, webPoint(newWeb, 0, 2, estimated), 1},
		{"a bill is stored beside a migrated one", billed, webPoint(newWeb, 0, 12, billed), 0},
		{"another day is not compared", billed, webPoint(newWeb, 1, 2, estimated), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			db := dailyV1Day(t, tc.migrated)
			kept, err := db.Replace([]DailyPoint{tc.incoming})
			require.NoError(t, err)
			assert.Equal(t, tc.kept, kept)

			want := []DailyPoint{webPoint("", 0, 10, tc.migrated)}
			if tc.kept == 0 {
				want = append(want, tc.incoming)
			}
			points, err := db.Points()
			require.NoError(t, err)
			assert.Equal(t, want, points, "the stored record is never removed")
			require.NoError(t, db.Close())
		})
	}
}

// A migrated record can hold the sum of an instance and its replacement. Storing
// only one of them beside it would drop the other from the series.
func TestDailyDB_AMigratedDayIsReplacedAsAWhole(t *testing.T) {
	t.Parallel()

	billed, estimated := DailyProvenanceBilled, DailyProvenanceEstimated
	db := dailyV1Day(t, billed)
	merged := webPoint("", 0, 10, billed)
	for _, incoming := range [][]DailyPoint{
		{webPoint(oldWeb, 0, 7, billed), webPoint(newWeb, 0, 3, estimated)},
		{webPoint(oldWeb, 0, 6, estimated), webPoint(newWeb, 0, 3, estimated)},
	} {
		kept, replaceErr := db.Replace(incoming)
		require.NoError(t, replaceErr)
		assert.Equal(t, 1, kept, "one resource-day stayed")
		points, pointsErr := db.Points()
		require.NoError(t, pointsErr)
		assert.Equal(t, []DailyPoint{merged}, points)
	}

	kept, err := db.Replace([]DailyPoint{webPoint(oldWeb, 0, 7, billed), webPoint(newWeb, 0, 3.5, billed)})
	require.NoError(t, err)
	assert.Zero(t, kept)
	points, err := db.Points()
	require.NoError(t, err)
	assert.Equal(t, []DailyPoint{webPoint("", 0, 10.5, billed)}, SeriesByResource(points))
	require.NoError(t, db.Close())
}

func TestDailyDB_AWriteWithNoARNKeepsTheStoredOne(t *testing.T) {
	t.Parallel()

	billed := DailyProvenanceBilled
	before, after := webPoint(oldWeb, 0, 5, billed), webPoint(newWeb, 0, 5, billed)
	before.ARN, after.ARN = "arn:db", "arn:db"
	db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
	_, err := db.Replace([]DailyPoint{before, after})
	require.NoError(t, err)

	after.ARN = ""
	_, err = db.Replace([]DailyPoint{after})
	require.NoError(t, err)
	points, err := db.Points()
	require.NoError(t, err)
	assert.Equal(t, []DailyPoint{webPoint("", 0, 5, billed)}, SeriesByResource(points), "still one shared bill")
	require.NoError(t, db.Close())
}

func TestDailyDB_KeptCountsResourceDays(t *testing.T) {
	t.Parallel()

	billed, estimated := DailyProvenanceBilled, DailyProvenanceEstimated
	db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
	_, err := db.Replace([]DailyPoint{
		webPoint(oldWeb, 0, 7, billed), webPoint(newWeb, 0, 3, billed), webPoint(newWeb, 1, 3, billed),
	})
	require.NoError(t, err)
	kept, err := db.Replace([]DailyPoint{
		webPoint(oldWeb, 0, 1, estimated), webPoint(newWeb, 0, 1, estimated), webPoint(newWeb, 1, 1, estimated),
	})
	require.NoError(t, err)
	assert.Equal(t, 2, kept, "two instances on one day are one resource-day")
	require.NoError(t, db.Close())
}

func TestDailyDB_ErrorsNameTheKeyAndTheFile(t *testing.T) {
	t.Parallel()

	db := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
	require.NoError(t, db.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(dailyBucketPoints)).Put([]byte("urn:odd"), []byte(`{}`))
	}))
	_, err := db.Points()
	require.ErrorContains(t, err, `"urn:odd"`)
	require.ErrorContains(t, err, db.Path())
	require.NoError(t, db.Close())
}

func TestDailyDB_PruneReadsTheDayOfTheKey(t *testing.T) {
	t.Parallel()

	db := dailyV1Day(t, DailyProvenanceBilled)
	_, err := db.Replace([]DailyPoint{
		webPoint(oldWeb, 0, 1, DailyProvenanceBilled),
		webPoint(newWeb, 5, 1, DailyProvenanceBilled),
	})
	require.NoError(t, err)
	pruned, err := db.PruneBefore(dailyTestDay(5), []string{webURN})
	require.NoError(t, err)
	assert.Zero(t, pruned)
	pruned, err = db.PruneBefore(dailyTestDay(5), nil)
	require.NoError(t, err)
	assert.Equal(t, 2, pruned)
	require.NoError(t, db.Close())
}

func TestSeriesByResource(t *testing.T) {
	t.Parallel()

	const arnA, arnB = "arn:a", "arn:b"
	billed, unknown, estimated := DailyProvenanceBilled, DailyProvenanceUnknown, DailyProvenanceEstimated
	withARN := func(point DailyPoint, arn string) DailyPoint {
		point.ARN = arn
		return point
	}
	later := func(point DailyPoint) DailyPoint {
		point.WrittenAt = point.WrittenAt.Add(time.Hour)
		return point
	}
	tests := []struct {
		name   string
		points []DailyPoint
		want   []DailyPoint
	}{
		{name: "nothing stored", want: []DailyPoint{}},
		{
			name:   "migrated records read as they did in version 1",
			points: []DailyPoint{webPoint("", 0, 10, billed), webPoint("", 1, 11, unknown)},
			want:   []DailyPoint{webPoint("", 0, 10, billed), webPoint("", 1, 11, unknown)},
		},
		{
			name:   "an instance and its replacement are added",
			points: []DailyPoint{webPoint(oldWeb, 0, 7, billed), later(webPoint(newWeb, 0, 3, billed))},
			want:   []DailyPoint{later(webPoint("", 0, 10, billed))},
		},
		{
			name: "different ARNs are added",
			points: []DailyPoint{
				withARN(webPoint(oldWeb, 0, 7, billed), arnA), withARN(webPoint(newWeb, 0, 3, billed), arnB),
			},
			want: []DailyPoint{webPoint("", 0, 10, billed)},
		},
		{
			name:   "an ARN beside none is added",
			points: []DailyPoint{withARN(webPoint(oldWeb, 0, 7, billed), arnA), webPoint(newWeb, 0, 3, billed)},
			want:   []DailyPoint{webPoint("", 0, 10, billed)},
		},
		{
			name: "one ARN is one bill, and the later write is used",
			points: []DailyPoint{
				later(withARN(webPoint(newWeb, 0, 3, billed), arnA)), withARN(webPoint(oldWeb, 0, 3.5, billed), arnA),
			},
			want: []DailyPoint{later(webPoint("", 0, 3, billed))},
		},
		{
			name: "one ARN in one write uses the amount for the longer part of the day",
			points: []DailyPoint{
				withARN(webPoint(newWeb, 0, 1, billed), arnA), withARN(webPoint(oldWeb, 0, 3, billed), arnA),
			},
			want: []DailyPoint{webPoint("", 0, 3, billed)},
		},
		{
			name: "one ARN: a bill is used instead of a later estimate",
			points: []DailyPoint{
				withARN(webPoint(oldWeb, 0, 3, billed), arnA), later(withARN(webPoint(newWeb, 0, 9, estimated), arnA)),
			},
			want: []DailyPoint{webPoint("", 0, 3, billed)},
		},
		{
			name:   "an estimate gives way to a later collect that no longer has its resource",
			points: []DailyPoint{webPoint(oldWeb, 0, 7, estimated), later(webPoint(newWeb, 0, 3, billed))},
			want:   []DailyPoint{later(webPoint("", 0, 3, billed))},
		},
		{
			name:   "a later estimate also replaces an earlier one",
			points: []DailyPoint{webPoint(oldWeb, 0, 7, estimated), later(webPoint(newWeb, 0, 3, estimated))},
			want:   []DailyPoint{later(webPoint("", 0, 3, estimated))},
		},
		{
			name:   "an unknown amount can be a bill and stays",
			points: []DailyPoint{webPoint(oldWeb, 0, 7, unknown), later(webPoint(newWeb, 0, 3, billed))},
			want:   []DailyPoint{later(webPoint("", 0, 10, unknown))},
		},
		{
			name:   "an estimate and a bill from one collect are added as an estimate",
			points: []DailyPoint{webPoint(oldWeb, 0, 7, billed), webPoint(newWeb, 0, 3, estimated)},
			want:   []DailyPoint{webPoint("", 0, 10, estimated)},
		},
		{
			name:   "the same bill collected again after the migration counts once",
			points: []DailyPoint{webPoint("", 0, 10, billed), webPoint(newWeb, 0, 10.5, billed)},
			want:   []DailyPoint{webPoint("", 0, 10.5, billed)},
		},
		{
			name:   "a migrated bill stands against an estimate",
			points: []DailyPoint{webPoint("", 0, 10, billed), webPoint(newWeb, 0, 2, estimated)},
			want:   []DailyPoint{webPoint("", 0, 10, billed)},
		},
		{
			name:   "a migrated estimate gives way",
			points: []DailyPoint{webPoint("", 0, 2, estimated), webPoint(newWeb, 0, 3, estimated)},
			want:   []DailyPoint{webPoint("", 0, 3, estimated)},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			before := append([]DailyPoint(nil), tc.points...)
			assert.Equal(t, tc.want, SeriesByResource(tc.points))
			assert.Equal(t, before, tc.points)
		})
	}
}

func TestUniqueDailyPoints_OneResourceListedTwiceHasOneBill(t *testing.T) {
	t.Parallel()

	billed := DailyProvenanceBilled
	euro := webPoint(oldWeb, 0, 2, billed)
	euro.Currency = "EUR"
	assert.Equal(t,
		[]DailyPoint{webPoint(oldWeb, 0, 7, billed), webPoint(newWeb, 0, 3, billed), euro},
		UniqueDailyPoints([]DailyPoint{
			webPoint(oldWeb, 0, 7, billed), webPoint(newWeb, 0, 3, billed), webPoint(oldWeb, 0, 6, billed), euro,
		}))
}
