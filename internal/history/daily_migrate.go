package history

import (
	"bytes"
	"errors"
	"fmt"

	bolt "go.etcd.io/bbolt"
)

// checkDailySchema refuses a version this build cannot read.
func checkDailySchema(version uint64) error {
	if version > dailySchemaVersion {
		return fmt.Errorf("unsupported daily actuals schema version %d", version)
	}
	return nil
}

// migrateDailySchema brings a store up to dailySchemaVersion inside the caller's
// transaction, so a failure or an interruption leaves the old records in place.
// Version 1 did not record which cloud resource was billed: its records get an
// empty identity, and their values are copied unread. The other key parts are
// copied as they are, so no two records can end up under one key.
func migrateDailySchema(tx *bolt.Tx, meta *bolt.Bucket) error {
	if getUint64(meta, metaKeyDailySchema) >= dailySchemaVersion {
		return nil
	}
	records, err := readDailyV1Records(tx.Bucket([]byte(dailyBucketPoints)))
	if err != nil {
		return err
	}
	if err = tx.DeleteBucket([]byte(dailyBucketPoints)); err != nil {
		return err
	}
	bucket, err := tx.CreateBucket([]byte(dailyBucketPoints))
	if err != nil {
		return err
	}
	for _, record := range records {
		if err = bucket.Put(record.key, record.value); err != nil {
			return err
		}
	}
	return putUint64(meta, metaKeyDailySchema, dailySchemaVersion)
}

type dailyRawRecord struct {
	key   []byte
	value []byte
}

// readDailyV1Records copies every record out of bucket with its version 2 key.
// Bolt's own slices are not valid once the bucket is deleted.
func readDailyV1Records(bucket *bolt.Bucket) ([]dailyRawRecord, error) {
	if bucket == nil {
		return nil, errors.New("daily points bucket is missing")
	}
	var records []dailyRawRecord
	err := bucket.ForEach(func(key, value []byte) error {
		parsed, err := parseDailyKey(dailySchemaVersion1, key)
		if err != nil {
			return err
		}
		records = append(records, dailyRawRecord{key: parsed.encode(), value: bytes.Clone(value)})
		return nil
	})
	return records, err
}
