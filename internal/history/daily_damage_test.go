package history

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

const damageTestWait = 10 * time.Second

func damagePoints(n int) []DailyPoint {
	points := make([]DailyPoint, 0, n)
	for i := range n {
		points = append(points, DailyPoint{
			ResourceID:    fmt.Sprintf("urn:pulumi:dev::demo::aws:s3/bucket:Bucket::b%04d", i),
			CloudIdentity: fmt.Sprintf("b-%04d", i),
			Day:           time.Date(2026, 12, 1+i%20, 0, 0, 0, 0, time.UTC),
			Currency:      "USD",
			Amount:        float64(i),
			WrittenAt:     time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
			Provenance:    DailyProvenanceBilled,
		})
	}
	return points
}

// damageDir is t.TempDir without its cleanup check: Windows cannot delete a file
// that is still mapped, and nothing can unmap one bbolt panicked on while opening.
func damageDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "daily-damage-") //nolint:usetesting // see above
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// unrelatedPoint is a save that touches none of the stored days, so only a check
// of the whole file can notice the damage.
func unrelatedPoint() []DailyPoint {
	point := damagePoints(1)[0]
	point.ResourceID = "urn:new"
	return []DailyPoint{point}
}

type storePage struct {
	id   int
	kind string
}

// healthyStore returns the bytes of a store and what each of its pages holds.
func healthyStore(t *testing.T) ([]byte, []storePage) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "demo@dev.daily.db")
	store := openDaily(t, path)
	_, err := store.Replace(damagePoints(600))
	require.NoError(t, err)
	var pages []storePage
	require.NoError(t, store.db.View(func(tx *bolt.Tx) error {
		for id := 2; ; {
			page, pageErr := tx.Page(id)
			if pageErr != nil || page == nil {
				return pageErr
			}
			pages = append(pages, storePage{id: id, kind: page.Type})
			id += 1 + page.OverflowCount
		}
	}))
	require.NoError(t, store.Close())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data, pages
}

func overwritePage(data []byte, id int, fill byte) []byte {
	size := os.Getpagesize()
	damaged := append([]byte(nil), data...)
	for i := id * size; i < (id+1)*size; i++ {
		damaged[i] = fill
	}
	return damaged
}

func inTime(t *testing.T, what string, call func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		call()
	}()
	select {
	case <-done:
	case <-time.After(damageTestWait):
		require.Fail(t, "call hung", what)
	}
}

// requireUnlocked fails when this process still holds a lock on path. bbolt
// takes the lock before it looks at the contents, so a damaged file tells too.
// Compare the contents first: on Windows this open extends a short file.
func requireUnlocked(t *testing.T, path string) {
	t.Helper()
	db, file, err := openDailyBolt(path, false)
	require.NotErrorIs(t, err, berrors.ErrTimeout, "the file is still locked")
	if err == nil {
		closeDamaged(db, file)
	}
}

// changedStore is data after one committed change, so its pages are all valid.
func changedStore(t *testing.T, data []byte, change func(*bolt.Tx) error) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "changed.db")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	db, err := bolt.Open(path, 0o600, nil)
	require.NoError(t, err)
	require.NoError(t, db.Update(change))
	require.NoError(t, db.Close())
	changed, err := os.ReadFile(path)
	require.NoError(t, err)
	return changed
}

func TestDailyDB_LeavesADamagedFileAlone(t *testing.T) {
	t.Parallel()

	data, pages := healthyStore(t)
	cases := map[string][]byte{
		"text":           []byte("this is not a database, it is text\n"),
		"cut in half":    data[:len(data)/2],
		"only the metas": data[:2*os.Getpagesize()],
		"records out of order": bytes.ReplaceAll(
			data, []byte("Bucket::b0001\x00"), []byte("Bucket::z0001\x00"),
		),
		"one record": bytes.Replace(data, []byte(`{"amount":42,`), []byte(`{"amount"!42,`), 1),
		"both metas": overwritePage(overwritePage(data, 0, 0xff), 1, 0xff),
	}
	for name, remove := range map[string]func(*bolt.Tx) error{
		"no records bucket": func(tx *bolt.Tx) error { return tx.DeleteBucket([]byte(dailyBucketPoints)) },
		"no meta bucket":    func(tx *bolt.Tx) error { return tx.DeleteBucket([]byte(costBucketMeta)) },
		"no schema version": func(tx *bolt.Tx) error {
			return tx.Bucket([]byte(costBucketMeta)).Delete([]byte(metaKeyDailySchema))
		},
		"no schema version and no records": func(tx *bolt.Tx) error {
			if err := tx.DeleteBucket([]byte(dailyBucketPoints)); err != nil {
				return err
			}
			if _, err := tx.CreateBucket([]byte(dailyBucketPoints)); err != nil {
				return err
			}
			return tx.Bucket([]byte(costBucketMeta)).Delete([]byte(metaKeyDailySchema))
		},
	} {
		cases[name] = changedStore(t, data, remove)
	}
	kinds := map[string]bool{}
	for _, page := range pages {
		if page.kind == "free" {
			continue
		}
		kinds[page.kind] = true
		for _, fill := range []byte{0, 0xff} {
			cases[fmt.Sprintf("%s page %d filled with %02x", page.kind, page.id, fill)] = overwritePage(
				data,
				page.id,
				fill,
			)
		}
	}
	require.Equal(t, map[string]bool{"leaf": true, "branch": true, "freelist": true}, kinds)

	dir := damageDir(t)
	n := 0
	for name, damaged := range cases {
		n++
		path := filepath.Join(dir, fmt.Sprintf("demo%d@dev.daily.db", n))
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, os.WriteFile(path, damaged, 0o600))
			inTime(t, "write", func() {
				store, err := OpenDailyDB(path, "demo", "dev")
				if err == nil {
					_, err = store.Replace(unrelatedPoint())
					_ = store.Close()
				}
				assert.Error(t, err)
			})
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, damaged, after, "a damaged file must be left as it is")
			requireUnlocked(t, path)
		})
	}
}

func TestDailyDB_ReadsNoDamagedFile(t *testing.T) {
	t.Parallel()

	data, pages := healthyStore(t)
	last := 0
	for _, page := range pages {
		if page.kind == "leaf" {
			last = page.id
		}
	}
	cases := map[string][]byte{
		"cut in half":                 data[:len(data)/2],
		"cut before the last records": data[:last*os.Getpagesize()],
		"cut to a quarter of the use": data[:last/4*os.Getpagesize()],
	}
	for _, page := range pages {
		if page.kind == "leaf" || page.kind == "branch" {
			cases[fmt.Sprintf("%s page %d", page.kind, page.id)] = overwritePage(data, page.id, 0xff)
		}
	}
	dir := damageDir(t)
	n := 0
	for name, damaged := range cases {
		n++
		path := filepath.Join(dir, fmt.Sprintf("demo%d@dev.daily.db", n))
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, os.WriteFile(path, damaged, 0o600))
			inTime(t, "read", func() {
				store, err := OpenDailyDBRead(path, "demo", "dev")
				if err == nil {
					_, err = store.Points()
					_ = store.Close()
				}
				assert.ErrorIs(t, err, ErrDailyDamaged)
			})
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, damaged, after)
			requireUnlocked(t, path)
		})
	}
}

func TestDailyDB_DamageAfterTheOpen(t *testing.T) {
	t.Parallel()

	data, pages := healthyStore(t)
	calls := map[string]func(*DailyDB) error{
		"replace": func(d *DailyDB) error { _, err := d.Replace(damagePoints(600)); return err },
		"points":  func(d *DailyDB) error { _, err := d.Points(); return err },
		"prune": func(d *DailyDB) error {
			_, err := d.PruneBefore(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nil)
			return err
		},
	}
	damaged := data
	for _, page := range pages {
		if page.kind != "free" {
			damaged = overwritePage(damaged, page.id, 0xff)
		}
	}
	dir := damageDir(t)
	for name, call := range calls {
		path := filepath.Join(dir, name+"@dev.daily.db")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, os.WriteFile(path, data, 0o600))
			var writeErr, callErr, laterErr, closeErr error
			inTime(t, name, func() {
				store, err := OpenDailyDB(path, "demo", "dev")
				if err != nil {
					callErr = err
					return
				}
				file, err := os.OpenFile(path, os.O_RDWR, 0o600)
				if err != nil {
					callErr = err
					return
				}
				_, err = file.WriteAt(damaged, 0)
				writeErr = errors.Join(err, file.Close())
				callErr = call(store)
				_, laterErr = store.Points()
				closeErr = store.Close()
			})
			require.NoError(t, writeErr)
			require.ErrorIs(t, callErr, ErrDailyDamaged)
			require.ErrorIs(t, laterErr, ErrDailyDamaged, "a later call must not touch the store")
			require.NoError(t, closeErr)
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, damaged, after)
			requireUnlocked(t, path)
		})
	}
}

func TestDailyDB_AGivenUpStoreIsNotTouched(t *testing.T) {
	t.Parallel()

	store := &DailyDB{db: &bolt.DB{}, damage: ErrDailyDamaged}
	_, err := store.Points()
	require.ErrorIs(t, err, ErrDailyDamaged)
}

func TestDailyDB_OpenWritesNothingToACurrentFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "demo@dev.daily.db")
	store := openDaily(t, path)
	_, err := store.Replace(damagePoints(30))
	require.NoError(t, err)
	require.NoError(t, store.Close())
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	store = openDaily(t, path)
	assert.False(t, store.Upgraded())
	require.NoError(t, store.Close())
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestDailyDB_ReportsAnUpgradeOnce(t *testing.T) {
	t.Parallel()

	record := map[string]string{
		webURN + "\x002026-12-01\x00USD": `{"amount":7,"written_at":"2026-12-04T00:00:00Z","provenance":"billed"}`,
	}
	t.Run("a version 1 file, then a version 2 file", func(t *testing.T) {
		t.Parallel()
		path := writeDailyV1(t, record)
		store := openDaily(t, path)
		assert.True(t, store.Upgraded())
		require.NoError(t, store.Close())
		store = openDaily(t, path)
		assert.False(t, store.Upgraded())
		require.NoError(t, store.Close())
	})
	t.Run("a new file", func(t *testing.T) {
		t.Parallel()
		store := openDaily(t, filepath.Join(t.TempDir(), "demo@dev.daily.db"))
		assert.False(t, store.Upgraded())
		require.NoError(t, store.Close())
	})
	t.Run("the write after it fails", func(t *testing.T) {
		t.Parallel()
		store := openDaily(t, writeDailyV1(t, record))
		_, err := store.Replace([]DailyPoint{{ResourceID: webURN, Day: time.Now(), Currency: "USD"}})
		require.Error(t, err)
		assert.True(t, store.Upgraded(), "the file is version 2 now, whatever happened next")
		require.NoError(t, store.Close())
	})
	t.Run("the upgrade fails", func(t *testing.T) {
		t.Parallel()
		path := writeDailyV1(t, map[string]string{"not a key": "{}"})
		before, err := os.ReadFile(path)
		require.NoError(t, err)
		_, err = OpenDailyDB(path, "demo", "dev")
		require.Error(t, err)
		after, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, before, after)
	})
	t.Run("several opens at once", func(t *testing.T) {
		t.Parallel()
		path := writeDailyV1(t, record)
		var upgraded atomic.Int32
		var group sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			group.Go(func() {
				store, err := OpenDailyDB(path, "demo", "dev")
				if err != nil {
					errs[i] = err
					return
				}
				if store.Upgraded() {
					upgraded.Add(1)
				}
				errs[i] = store.Close()
			})
		}
		group.Wait()
		require.NoError(t, errors.Join(errs...))
		assert.Equal(t, int32(1), upgraded.Load())
	})
}
