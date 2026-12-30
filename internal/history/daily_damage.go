package history

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"time"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

// ErrDailyDamaged is returned when a daily actuals file is found to be damaged.
// The file is left as it is: its bills may be older than the provider still
// returns.
var ErrDailyDamaged = errors.New("daily actuals file is damaged")

// guardDamage turns the panic bbolt raises on a damaged page into
// ErrDailyDamaged. A file that is shorter than bbolt expects raises a memory
// fault instead, which only SetPanicOnFault makes recoverable, and only for the
// calling goroutine.
func guardDamage(path string, call func() error) (err error) {
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if raised := recover(); raised != nil {
			err = fmt.Errorf("%w: %s: %v", ErrDailyDamaged, path, raised)
		}
	}()
	return call()
}

// openDailyBolt opens path with bbolt and returns the file handle beside the
// database. bbolt can panic while it opens a file for writing, and then nothing
// else holds the handle that has to be unlocked.
func openDailyBolt(path string, readOnly bool) (*bolt.DB, *os.File, error) {
	var (
		db   *bolt.DB
		file *os.File
	)
	err := guardDamage(path, func() error {
		var openErr error
		db, openErr = bolt.Open(path, dbFilePermissions, &bolt.Options{
			ReadOnly: readOnly,
			Timeout:  time.Second,
			OpenFile: func(name string, flag int, perm os.FileMode) (*os.File, error) {
				var fileErr error
				file, fileErr = openDailyFile(name, flag, perm)
				return file, fileErr
			},
		})
		return openErr
	})
	if err != nil {
		if errors.Is(err, ErrDailyDamaged) {
			releaseDailyFile(file)
		}
		return nil, nil, fmt.Errorf("opening daily actuals: %w", err)
	}
	return db, file, nil
}

// DailyFileInUse reports whether err is an open that gave up because another
// process has the daily actuals file open.
func DailyFileInUse(err error) bool {
	return errors.Is(err, berrors.ErrTimeout)
}

// releaseDailyFile unlocks and closes a handle that bbolt can no longer close.
// Closing alone is not enough: on Linux the lock lives as long as the memory
// mapping, which bbolt left behind.
func releaseDailyFile(file *os.File) {
	if file == nil {
		return
	}
	_ = unlockDailyFile(file)
	_ = file.Close()
}

// closeDamaged gives up a database after a panic. The panic may have left
// bbolt's own locks held, which its Close would wait for, so the file is
// released first and nothing waits for the unmapping.
func closeDamaged(db *bolt.DB, file *os.File) {
	releaseDailyFile(file)
	go func() { _ = guardDamage("", db.Close) }()
}

// checkDailyFile reads every page that a write could follow, before the file is
// opened for writing. A write that met a damaged page halfway would already have
// changed the file. A missing or empty file has nothing to check.
func checkDailyFile(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && info.Size() == 0) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("statting daily actuals file: %w", err)
	}
	db, file, err := openDailyBolt(path, true)
	if err != nil {
		return err
	}
	store := &DailyDB{db: db, file: file, path: path}
	defer func() { _ = store.Close() }()
	return store.view(func(tx *bolt.Tx) error {
		if timelineErr := rejectTimelineFile(tx); timelineErr != nil {
			return timelineErr
		}
		meta := tx.Bucket([]byte(costBucketMeta))
		points := tx.Bucket([]byte(dailyBucketPoints))
		if meta == nil && points == nil {
			return nil
		}
		if meta == nil || points == nil {
			return fmt.Errorf("%w: %s: one of its two buckets is missing", ErrDailyDamaged, path)
		}
		version := getUint64(meta, metaKeyDailySchema)
		if version == 0 {
			return fmt.Errorf("%w: %s: its schema version is missing", ErrDailyDamaged, path)
		}
		if schemaErr := checkDailySchema(version); schemaErr != nil {
			return schemaErr
		}
		if recordErr := checkDailyRecords(version, points); recordErr != nil {
			return fmt.Errorf("%w: %s: %w", ErrDailyDamaged, path, recordErr)
		}
		return nil
	})
}

// checkDailyRecords refuses a file whose records a reader would reject. The
// format has no checksum, so a changed amount or day that still parses is not
// noticed.
func checkDailyRecords(version uint64, points *bolt.Bucket) error {
	var previous []byte
	return points.ForEach(func(key, value []byte) error {
		if previous != nil && bytes.Compare(previous, key) >= 0 {
			return errors.New("its records are out of order")
		}
		previous = key
		_, err := decodeDailyPoint(version, key, value)
		return err
	})
}

func (d *DailyDB) view(read func(*bolt.Tx) error) error {
	return d.guard(func() error { return d.db.View(read) })
}

func (d *DailyDB) update(write func(*bolt.Tx) error) error {
	return d.guard(func() error { return d.db.Update(write) })
}

// guard runs one transaction. After a panic the store is given up, and every
// later call returns the same error without touching it.
func (d *DailyDB) guard(transaction func() error) error {
	if d.damage != nil {
		return d.damage
	}
	err := guardDamage(d.path, transaction)
	if errors.Is(err, ErrDailyDamaged) {
		d.damage = err
		d.closeOnce.Do(func() { closeDamaged(d.db, d.file) })
	}
	return err
}
