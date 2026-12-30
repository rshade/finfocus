package history

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

// DailyDB is the per-stack daily actual-cost file. It is not the projected
// timeline and it is not the resource-observation store.
type DailyDB struct {
	db        *bolt.DB
	file      *os.File
	path      string
	version   uint64
	upgraded  bool
	damage    error
	closeOnce sync.Once
	closeErr  error
}

type dailyRecord struct {
	Amount     float64         `json:"amount"`
	WrittenAt  time.Time       `json:"written_at"`
	Provenance DailyProvenance `json:"provenance,omitempty"`
	ARN        string          `json:"arn,omitempty"`
}

// OpenDailyDB creates or opens the daily actuals file for stack of project.
// An existing symlink or other non-regular file is rejected. A projected
// timeline is rejected. A database that already belongs to another project or
// stack is an error. A store written by an older version is migrated, which
// Upgraded reports. A file found to be damaged is ErrDailyDamaged and is not
// changed.
func OpenDailyDB(path, project, stack string) (*DailyDB, error) {
	if path == "" {
		return nil, errors.New("daily actuals path is required")
	}
	if err := rejectNonRegularDailyFile(path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), dbDirPermissions); err != nil {
		return nil, fmt.Errorf("creating daily actuals directory: %w", err)
	}
	if err := checkDailyFile(path); err != nil {
		return nil, err
	}
	db, file, err := openDailyBolt(path, false)
	if err != nil {
		return nil, err
	}
	store := &DailyDB{db: db, file: file, path: path}
	if initErr := store.init(project, stack); initErr != nil {
		_ = store.Close()
		return nil, initErr
	}
	return store, nil
}

// OpenDailyDBRead opens an existing daily actuals file read-only. Nothing is
// created and nothing is initialized: the store kind, the schema version, and
// the recorded owner are checked as they stand, so a reader can never adopt
// somebody else's file or seed a stray one with meta. An older schema version is
// read as it is, because this open cannot migrate it. A missing, unformatted,
// or other-store-kind file is an error, unlike OpenDailyDB, which initializes.
func OpenDailyDBRead(path, project, stack string) (*DailyDB, error) {
	if path == "" {
		return nil, errors.New("daily actuals path is required")
	}
	if err := rejectNonRegularDailyFile(path); err != nil {
		return nil, err
	}
	db, file, err := openDailyBolt(path, true)
	if err != nil {
		return nil, err
	}
	store := &DailyDB{db: db, file: file, path: path}
	if err = store.validate(project, stack); err != nil {
		_ = store.Close()
		return nil, err
	}
	return store, nil
}

// validate checks an existing store in a read transaction: a projected
// timeline is refused, the schema version must be one this build reads, the
// recorded owner must match, and the points bucket must exist. No bucket is
// created and no meta is written.
func (d *DailyDB) validate(project, stack string) error {
	return d.view(func(tx *bolt.Tx) error {
		if err := rejectTimelineFile(tx); err != nil {
			return err
		}
		meta := tx.Bucket([]byte(costBucketMeta))
		if meta == nil {
			return errors.New("daily actuals meta bucket is missing")
		}
		version := getUint64(meta, metaKeyDailySchema)
		if version == 0 {
			return errors.New("daily actuals schema version is missing")
		}
		if err := checkDailySchema(version); err != nil {
			return err
		}
		if err := checkDailyOwner(meta, project, stack); err != nil {
			return err
		}
		if tx.Bucket([]byte(dailyBucketPoints)) == nil {
			return errors.New("daily points bucket is missing")
		}
		d.version = version
		return nil
	})
}

// checkDailyOwner compares the recorded owner without writing. A stack
// mismatch is the same error the writing open reports; a project mismatch
// reports the daily store the reader opened.
func checkDailyOwner(meta *bolt.Bucket, project, stack string) error {
	existing := string(meta.Get([]byte(metaKeyStack)))
	if stack != "" && existing != "" && existing != stack {
		return fmt.Errorf("daily actuals database stack %q does not match %q", existing, stack)
	}
	stored := string(meta.Get([]byte(metaKeyProject)))
	if project != "" && stored != "" && stored != project {
		return fmt.Errorf("daily actuals database belongs to project %q, not %q", stored, project)
	}
	return nil
}

// openDailyFile is the only place the path is resolved for the open: it refuses
// a symlink at the final component and a non-regular file, so a link swapped in
// after rejectNonRegularDailyFile cannot send the database elsewhere. The Lstat
// pre-check stays as the portable fallback where O_NOFOLLOW does not exist.
func openDailyFile(path string, flag int, perm os.FileMode) (*os.File, error) {
	file, err := os.OpenFile(path, flag|noFollowFlag, perm)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, errors.New("daily actuals file is not a regular file")
	}
	return file, nil
}

func rejectNonRegularDailyFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("statting daily actuals file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("daily actuals file is not a regular file")
	}
	return nil
}

// Close closes the file. A second call returns the first result.
func (d *DailyDB) Close() error {
	if d == nil || d.db == nil {
		return nil
	}
	d.closeOnce.Do(func() {
		d.closeErr = d.db.Close()
	})
	return d.closeErr
}

// Path returns the database file path.
func (d *DailyDB) Path() string {
	if d == nil {
		return ""
	}
	return d.path
}

// Upgraded reports whether this open migrated the file from an older schema
// version. It stays true when a later write fails, because the file has changed.
func (d *DailyDB) Upgraded() bool {
	return d != nil && d.upgraded
}

// ready reports whether the file already is what init would make it. A
// transaction that changes nothing still rewrites the file's meta pages.
func (d *DailyDB) ready(project, stack string) (bool, error) {
	ready := false
	err := d.view(func(tx *bolt.Tx) error {
		meta := tx.Bucket([]byte(costBucketMeta))
		ready = meta != nil && tx.Bucket([]byte(dailyBucketPoints)) != nil &&
			getUint64(meta, metaKeyDailySchema) == dailySchemaVersion &&
			(stack == "" || string(meta.Get([]byte(metaKeyStack))) == stack) &&
			(project == "" || string(meta.Get([]byte(metaKeyProject))) == project)
		return nil
	})
	return ready, err
}

func (d *DailyDB) init(project, stack string) error {
	ready, readyErr := d.ready(project, stack)
	if readyErr != nil {
		return readyErr
	}
	if ready {
		d.version = dailySchemaVersion
		return nil
	}
	upgraded := false
	err := d.update(func(tx *bolt.Tx) error {
		if err := rejectTimelineFile(tx); err != nil {
			return err
		}
		meta, err := tx.CreateBucketIfNotExists([]byte(costBucketMeta))
		if err != nil {
			return fmt.Errorf("creating daily actuals meta: %w", err)
		}
		if _, pointErr := tx.CreateBucketIfNotExists([]byte(dailyBucketPoints)); pointErr != nil {
			return fmt.Errorf("creating daily points bucket: %w", pointErr)
		}
		stored := getUint64(meta, metaKeyDailySchema)
		if err = checkDailySchema(stored); err != nil {
			return err
		}
		upgraded = stored == dailySchemaVersion1
		if err = writeDailyOwner(meta, project, stack); err != nil {
			return err
		}
		if err = migrateDailySchema(tx, meta); err != nil {
			return fmt.Errorf("migrating daily actuals %s: %w", d.path, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	d.version = dailySchemaVersion
	d.upgraded = upgraded
	return nil
}

func rejectTimelineFile(tx *bolt.Tx) error {
	meta := tx.Bucket([]byte(costBucketMeta))
	if meta != nil && len(meta.Get([]byte(metaKeyDailySchema))) > 0 {
		return nil
	}
	if meta != nil && len(meta.Get([]byte(metaKeyVersion))) > 0 {
		return ErrTimelineAsDaily
	}
	if tx.Bucket([]byte(costBucketSnapshots)) != nil {
		return ErrTimelineAsDaily
	}
	return nil
}

func writeDailyOwner(meta *bolt.Bucket, project, stack string) error {
	existing := string(meta.Get([]byte(metaKeyStack)))
	if existing == "" && stack != "" {
		if err := meta.Put([]byte(metaKeyStack), []byte(stack)); err != nil {
			return fmt.Errorf("writing stack name: %w", err)
		}
	} else if stack != "" && existing != "" && existing != stack {
		return fmt.Errorf("daily actuals database stack %q does not match %q", existing, stack)
	}
	return initProject(meta, project)
}

// Replace writes each cloud resource's UTC day when the stored day allows it.
// A day is one resource id and cloud identity across every currency.
//
// The incoming day is estimated when any point is estimated, billed when
// every point is billed, and unknown otherwise. The stored day is billed
// when any stored currency is billed, unknown when any other stored currency
// has no provenance, and estimated only when every stored currency is estimated.
//
// Nothing stored is written. A stored bill is replaced only by a bill. A
// stored unknown day is kept when the incoming day is estimated, because a
// record from before provenance may be a bill. An estimate replaces only an
// estimate. Currencies absent from an allowed write stay stored.
//
// A migrated record has no identity and can cover several resources under its id,
// so it is compared with all of the id's incoming points for that day together.
// It is always kept when one of them is Incomplete. When it is kept, none of them
// is written. A point with no identity is refused: only a migration makes such a
// record.
//
// The count is the number of resource-days left unchanged, in whole or in part.
// points is not modified, and holds each key once.
func (d *DailyDB) Replace(points []DailyPoint) (int, error) {
	if d == nil || d.db == nil {
		return 0, errors.New("daily actuals are not open")
	}
	incoming := slices.Clone(points)
	StampDailyProvenance(incoming)
	if err := validateDailyPoints(incoming); err != nil {
		return 0, err
	}
	kept := 0
	err := d.update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(dailyBucketPoints))
		if bucket == nil {
			return errors.New("daily points bucket is missing")
		}
		var writeErr error
		kept, writeErr = replaceDailyDays(bucket, incoming)
		return writeErr
	})
	if err != nil {
		return 0, err
	}
	return kept, nil
}

func validateDailyPoints(points []DailyPoint) error {
	for i := range points {
		if _, err := dailyPointKey(points[i]); err != nil {
			return err
		}
		if points[i].CloudIdentity == "" {
			return fmt.Errorf("daily point for %s has no cloud identity", points[i].ResourceID)
		}
	}
	return nil
}

func replaceDailyDays(bucket *bolt.Bucket, incoming []DailyPoint) (int, error) {
	type resourceDay struct{ resourceID, day string }
	days := make(map[resourceDay][]DailyPoint, len(incoming))
	for _, point := range incoming {
		id := resourceDay{resourceID: point.ResourceID, day: point.Day.UTC().Format(time.DateOnly)}
		days[id] = append(days[id], point)
	}
	kept := 0
	for _, points := range days {
		allowed, err := allowedDailyPoints(bucket, points)
		if err != nil {
			return 0, err
		}
		if len(allowed) < len(points) {
			kept++
		}
		for _, point := range allowed {
			if err = putDailyPoint(bucket, point); err != nil {
				return 0, err
			}
		}
	}
	return kept, nil
}

// allowedDailyPoints returns the points of one resource id and UTC day that the
// keep rule lets Replace write. One that names no ARN keeps the stored one: the
// resource is the same, and its bill may be shared with another id.
func allowedDailyPoints(bucket *bolt.Bucket, incoming []DailyPoint) ([]DailyPoint, error) {
	first := incoming[0]
	migrated, err := storedDailyDay(bucket, dailyDayPrefix(first.ResourceID, "", first.Day))
	if err != nil {
		return nil, err
	}
	incomplete := slices.ContainsFunc(incoming, func(point DailyPoint) bool { return point.Incomplete })
	if len(migrated) > 0 && incomplete ||
		keepDailyDay(provenances(migrated), FoldDailyProvenance(provenances(incoming))) {
		return nil, nil
	}
	allowed := make([]DailyPoint, 0, len(incoming))
	for _, point := range incoming {
		stored, storedErr := storedDailyDay(bucket, dailyDayKey(point))
		if storedErr != nil {
			return nil, storedErr
		}
		if keepDailyDay(provenances(stored), point.Provenance) {
			continue
		}
		for _, known := range stored {
			point.ARN = cmp.Or(point.ARN, known.ARN)
		}
		allowed = append(allowed, point)
	}
	return allowed, nil
}

func storedDailyDay(bucket *bolt.Bucket, dayPrefix string) ([]DailyPoint, error) {
	prefix := []byte(dayPrefix)
	var stored []DailyPoint
	cursor := bucket.Cursor()
	for key, value := cursor.Seek(prefix); key != nil && bytes.HasPrefix(key, prefix); key, value = cursor.Next() {
		point, err := decodeDailyPoint(dailySchemaVersion, key, value)
		if err != nil {
			return nil, err
		}
		stored = append(stored, point)
	}
	return stored, nil
}

func keepDailyDay(stored []DailyProvenance, incoming DailyProvenance) bool {
	if len(stored) == 0 {
		return false
	}
	switch storedDailyProvenance(stored) {
	case DailyProvenanceBilled:
		return incoming != DailyProvenanceBilled
	case DailyProvenanceEstimated:
		return false
	case DailyProvenanceUnknown:
		return incoming == DailyProvenanceEstimated
	default:
		return incoming == DailyProvenanceEstimated
	}
}

func putDailyPoint(bucket *bolt.Bucket, point DailyPoint) error {
	key, err := dailyPointKey(point)
	if err != nil {
		return err
	}
	body, err := json.Marshal(dailyRecord{
		Amount:     point.Amount,
		WrittenAt:  point.WrittenAt.UTC(),
		Provenance: NormalizeDailyProvenance(point.Provenance),
		ARN:        point.ARN,
	})
	if err != nil {
		return fmt.Errorf("encoding daily point: %w", err)
	}
	if err = bucket.Put(key, body); err != nil {
		return fmt.Errorf("writing daily point: %w", err)
	}
	return nil
}

// Points returns every stored point, ordered by resource, cloud identity,
// day, then currency.
func (d *DailyDB) Points() ([]DailyPoint, error) {
	if d == nil || d.db == nil {
		return nil, errors.New("daily actuals are not open")
	}
	var points []DailyPoint
	err := d.view(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(dailyBucketPoints))
		if bucket == nil {
			return errors.New("daily points bucket is missing")
		}
		return bucket.ForEach(func(key, value []byte) error {
			point, decodeErr := decodeDailyPoint(d.version, key, value)
			if decodeErr != nil {
				return fmt.Errorf("reading daily actuals %s: %w", d.path, decodeErr)
			}
			points = append(points, point)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(points, compareDailyPoints)
	return points, nil
}

func decodeDailyPoint(version uint64, key, value []byte) (DailyPoint, error) {
	parsed, err := parseDailyKey(version, key)
	if err != nil {
		return DailyPoint{}, err
	}
	day, err := time.Parse(time.DateOnly, parsed.day)
	if err != nil {
		return DailyPoint{}, fmt.Errorf("parsing daily point day: %w", err)
	}
	var record dailyRecord
	if err = json.Unmarshal(value, &record); err != nil {
		return DailyPoint{}, fmt.Errorf("decoding daily point: %w", err)
	}
	return DailyPoint{
		ResourceID:    parsed.resourceID,
		CloudIdentity: parsed.cloudIdentity,
		ARN:           record.ARN,
		Day:           day.UTC(),
		Currency:      parsed.currency,
		Amount:        record.Amount,
		WrittenAt:     record.WrittenAt.UTC(),
		Provenance:    NormalizeDailyProvenance(record.Provenance),
	}, nil
}

func compareDailyPoints(a, b DailyPoint) int {
	return cmp.Or(
		strings.Compare(a.ResourceID, b.ResourceID),
		strings.Compare(a.CloudIdentity, b.CloudIdentity),
		a.Day.Compare(b.Day),
		strings.Compare(a.Currency, b.Currency),
	)
}

// PruneBefore deletes points whose UTC day is strictly before day.
// Resource ids in keep are left stored, including days older than day.
func (d *DailyDB) PruneBefore(day time.Time, keep []string) (int, error) {
	if d == nil || d.db == nil {
		return 0, errors.New("daily actuals are not open")
	}
	cutoff := day.UTC().Format(time.DateOnly)
	kept := make(map[string]struct{}, len(keep))
	for _, id := range keep {
		kept[id] = struct{}{}
	}
	deleted := 0
	err := d.update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(dailyBucketPoints))
		if bucket == nil {
			return errors.New("daily points bucket is missing")
		}
		var drop [][]byte
		scanErr := bucket.ForEach(func(key, _ []byte) error {
			parsed, parseErr := parseDailyKey(d.version, key)
			if parseErr != nil || parsed.day >= cutoff {
				return nil //nolint:nilerr // a key this build cannot read has no known age: it stays
			}
			if _, skip := kept[parsed.resourceID]; skip {
				return nil
			}
			drop = append(drop, append([]byte(nil), key...))
			return nil
		})
		if scanErr != nil {
			return scanErr
		}
		for _, key := range drop {
			if err := bucket.Delete(key); err != nil {
				return fmt.Errorf("deleting daily point: %w", err)
			}
			deleted++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
