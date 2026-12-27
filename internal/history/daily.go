package history

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	dailyDBSuffix      = ".daily.db"
	dailySchemaVersion = uint64(1)
	metaKeyDailySchema = "daily_schema"
	dailyBucketPoints  = "daily_points"
	dailyHoursPerDay   = 24
	dailyKeyParts      = 3
	blankDailyCurrency = "USD"
)

// ErrDailyFileAsTimeline is returned when a projected-timeline open is pointed
// at a daily actuals file. The timeline schema is left untouched.
var ErrDailyFileAsTimeline = errors.New(
	"refusing to open a daily actuals file as a projected cost timeline",
)

// ErrTimelineAsDaily is returned when a daily actuals open is pointed at a
// projected cost timeline.
var ErrTimelineAsDaily = errors.New(
	"refusing to open a projected cost timeline as daily actuals",
)

// DailyProvenance records whether a stored day came from a bill.
// The empty value is unknown: the plugin did not say, or the record was
// written before provenance was stored.
type DailyProvenance string

const (
	// DailyProvenanceUnknown is a day with no recorded provenance.
	DailyProvenanceUnknown DailyProvenance = ""
	// DailyProvenanceBilled is a day the plugin marked billed.
	DailyProvenanceBilled DailyProvenance = "billed"
	// DailyProvenanceEstimated is a day the plugin marked estimated.
	DailyProvenanceEstimated DailyProvenance = "estimated"
)

// NormalizeDailyProvenance maps anything other than billed or estimated to unknown.
func NormalizeDailyProvenance(value DailyProvenance) DailyProvenance {
	switch value {
	case DailyProvenanceBilled, DailyProvenanceEstimated:
		return value
	case DailyProvenanceUnknown:
		return DailyProvenanceUnknown
	default:
		return DailyProvenanceUnknown
	}
}

// FoldDailyProvenance labels one resource-day from its rows.
// The day is estimated when any row is estimated, billed when every row is
// billed, and unknown otherwise.
func FoldDailyProvenance(values []DailyProvenance) DailyProvenance {
	allBilled := len(values) > 0
	for _, value := range values {
		normalized := NormalizeDailyProvenance(value)
		if normalized == DailyProvenanceEstimated {
			return DailyProvenanceEstimated
		}
		if normalized != DailyProvenanceBilled {
			allBilled = false
		}
	}
	if allBilled {
		return DailyProvenanceBilled
	}
	return DailyProvenanceUnknown
}

// StampDailyProvenance sets every point of a resource and UTC day to that
// day's fold, across currencies. It updates points in place.
func StampDailyProvenance(points []DailyPoint) {
	rows := make(map[string][]DailyProvenance, len(points))
	for _, point := range points {
		id := dailyDayKey(point)
		rows[id] = append(rows[id], point.Provenance)
	}
	folded := make(map[string]DailyProvenance, len(rows))
	for id, values := range rows {
		folded[id] = FoldDailyProvenance(values)
	}
	for i := range points {
		points[i].Provenance = folded[dailyDayKey(points[i])]
	}
}

func dailyDayKey(point DailyPoint) string {
	return point.ResourceID + "\x00" + point.Day.UTC().Format(time.DateOnly)
}

// DailyPoint is one resource's actual cost for one UTC day and one currency.
type DailyPoint struct {
	ResourceID string
	Day        time.Time
	Currency   string
	Amount     float64
	WrittenAt  time.Time
	Provenance DailyProvenance
}

// DailyFileName maps a stack name to `<sanitized>.daily.db`.
// Slashes become dashes. Names containing `..` are rejected.
func DailyFileName(stack string) (string, error) {
	name, err := CostFileName(stack)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(name, costDBSuffix) + dailyDBSuffix, nil
}

// DailyFileNameFor names the daily actuals file for one stack of one project.
// With no project it returns the legacy `<stack>.daily.db` name.
func DailyFileNameFor(project, stack string) (string, error) {
	if project == "" {
		return DailyFileName(stack)
	}
	name, err := CostFileNameFor(project, stack)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(name, costDBSuffix) + dailyDBSuffix, nil
}

// IsDailyActualsFile reports whether name is a per-stack daily actuals file.
func IsDailyActualsFile(name string) bool {
	return strings.HasSuffix(name, dailyDBSuffix) && name != dailyDBSuffix
}

// ObservedCost is one plugin-reported bucket before it is folded onto a UTC day.
type ObservedCost struct {
	At         time.Time
	Amount     float64
	Currency   string
	Provenance DailyProvenance
}

// PointsFromObservations folds timestamped buckets into one point per UTC day
// and currency. Buckets on the same day and currency are summed. A bucket with
// no timestamp is ignored. An empty result is a skip: the caller must not
// invent a zero for a missing day. A non-finite amount, or a day's sum that overflows, rejects the resource.
func PointsFromObservations(resourceID string, observed []ObservedCost, written time.Time) ([]DailyPoint, error) {
	if err := validateDailyIdentity(resourceID, ""); err != nil {
		return nil, err
	}
	type dayKey struct {
		day      string
		currency string
	}
	sums := make(map[dayKey]float64)
	order := make([]dayKey, 0, len(observed))
	dayRows := make(map[string][]DailyProvenance)
	for _, item := range observed {
		if item.At.IsZero() {
			continue
		}
		if math.IsNaN(item.Amount) || math.IsInf(item.Amount, 0) {
			return nil, fmt.Errorf("resource %s: daily cost is not a finite amount", resourceID)
		}
		if strings.Contains(item.Currency, "\x00") {
			return nil, errors.New("daily point currency contains NUL")
		}
		at := item.At.UTC()
		key := dayKey{
			day:      time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC).Format(time.DateOnly),
			currency: normalizeDailyCurrency(item.Currency),
		}
		if _, ok := sums[key]; !ok {
			order = append(order, key)
		}
		sums[key] += item.Amount
		dayRows[key.day] = append(dayRows[key.day], item.Provenance)
	}
	if len(order) == 0 {
		return nil, nil
	}
	points := make([]DailyPoint, 0, len(order))
	for _, key := range order {
		if math.IsInf(sums[key], 0) {
			return nil, fmt.Errorf("resource %s: the daily cost on %s is not a finite amount", resourceID, key.day)
		}
		day, err := time.Parse(time.DateOnly, key.day)
		if err != nil {
			return nil, fmt.Errorf("parsing daily point day: %w", err)
		}
		points = append(points, DailyPoint{
			ResourceID: resourceID,
			Day:        day.UTC(),
			Currency:   key.currency,
			Amount:     sums[key],
			WrittenAt:  written.UTC(),
			Provenance: FoldDailyProvenance(dayRows[key.day]),
		})
	}
	return points, nil
}

func validateDailyIdentity(resourceID, currency string) error {
	if resourceID == "" || strings.Contains(resourceID, "\x00") {
		return errors.New("daily point resource id is empty or contains NUL")
	}
	if strings.Contains(currency, "\x00") {
		return errors.New("daily point currency contains NUL")
	}
	return nil
}

func normalizeDailyCurrency(currency string) string {
	currency = strings.TrimSpace(currency)
	if currency == "" {
		return blankDailyCurrency
	}
	return currency
}

func dailyPointKey(point DailyPoint) ([]byte, error) {
	currency := normalizeDailyCurrency(point.Currency)
	if err := validateDailyIdentity(point.ResourceID, currency); err != nil {
		return nil, err
	}
	day := point.Day.UTC()
	if day.IsZero() {
		return nil, errors.New("daily point day is required")
	}
	encoded := point.ResourceID + "\x00" + day.Format(time.DateOnly) + "\x00" + currency
	return []byte(encoded), nil
}
