package blame

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/queryinput"
)

const (
	// DefaultCorrelationWindow covers the inflection day and the day before it.
	DefaultCorrelationWindow = 48 * time.Hour
	// MaxCorrelationWindow is the widest accepted correlation window.
	MaxCorrelationWindow = 720 * time.Hour
	// DefaultMinDelta is the smallest reported daily shift, in the stack's currency.
	DefaultMinDelta = 1.0

	// BaselineDays is how many days before the window callers load by default.
	BaselineDays = 7

	defaultWindowDays = 7
	maxURNBytes       = 1024
	hoursPerDay       = 24
	percent           = 100
)

// Direction selects which spend shifts to report.
type Direction string

const (
	// DirectionIncrease reports days that cost more than their baseline.
	DirectionIncrease Direction = "increase"
	// DirectionDecrease reports days that cost less than their baseline.
	DirectionDecrease Direction = "decrease"
	// DirectionAll reports both.
	DirectionAll Direction = "all"
)

// Classification says how a spend shift relates to the deployment history.
type Classification string

const (
	// Direct means the resource itself changed in a correlated update.
	Direct Classification = "direct"
	// Indirect means a structurally linked resource changed. It is a candidate,
	// not a proven cause.
	Indirect Classification = "indirect"
	// Unattributed means no verified change explains the shift.
	Unattributed Classification = "unattributed"
)

const (
	// ReasonNoDeployment means history was searched and no update fits.
	ReasonNoDeployment = "no_correlated_deployment"
	// ReasonUnverifiedUpdate means an update in the window could not be ruled out.
	ReasonUnverifiedUpdate = "unverified_update_in_window"
	// ReasonHistoryUnavailable means no deployment history could be read.
	ReasonHistoryUnavailable = "deployment_history_unavailable"
)

const (
	// SourceStored means the daily costs came from the local daily store.
	SourceStored = "stored"
	// SourceLivePlugin means the daily costs came from the plugins.
	SourceLivePlugin = "live_plugin"
	// SourceMerged means more than one source contributed.
	SourceMerged = "merged"
	// SourceUnavailable means no source had data.
	SourceUnavailable = "unavailable"
	// SourceLocal means deployments came from local history.
	SourceLocal = "local_snapshots"
	// SourcePulumiCloud means deployments came from Pulumi Cloud.
	SourcePulumiCloud = "pulumi_cloud"
)

const (
	// OperationCreate is a resource that a deployment created.
	OperationCreate = "create"
	// OperationUpdate is a resource that a deployment changed in place.
	OperationUpdate = "update"
	// OperationReplace is a resource that a deployment replaced.
	OperationReplace = "replace"
	// OperationDelete is a resource that a deployment deleted.
	OperationDelete = "delete"

	// ResultSucceeded is a completed update.
	ResultSucceeded = "succeeded"
	// ResultFailed is an update that stopped part way.
	ResultFailed = "failed"
)

const (
	// FieldSKU is a changed SKU.
	FieldSKU = "sku"
	// FieldRegion is a changed region.
	FieldRegion = "region"
	// FieldType is a changed resource type.
	FieldType = "type"
	// FieldCloudID is a changed cloud ID.
	FieldCloudID = "cloudId"
	// FieldProjectedMonthly is a changed projected monthly cost.
	FieldProjectedMonthly = "projectedMonthly"
)

// RawQuery is the text a flag or a URL parameter carried. An empty field
// selects its default.
type RawQuery struct {
	From              string
	To                string
	Direction         string
	URN               string
	Filter            []string
	CorrelationWindow string
	MinDelta          string
}

// Query is a validated request. Build one with ParseQuery.
type Query struct {
	// From and To are inclusive bounds. Only whole UTC days inside them are scored.
	From time.Time
	To   time.Time
	// ToExplicit is true when the caller gave To. When it is false, a resource
	// with only estimated costs is scored past To, through the last complete day.
	ToExplicit bool
	Direction  Direction
	// URN restricts the report to one resource. Empty means every target.
	URN string
	// Filter holds key=value filters. The caller applies them to the targets.
	Filter            []string
	CorrelationWindow time.Duration
	MinDelta          float64
}

// ParseQuery validates raw and applies the defaults. Every surface calls it, so
// each one rejects the same input.
func ParseQuery(raw RawQuery, now time.Time) (Query, error) {
	query := Query{
		Direction:         DirectionIncrease,
		URN:               raw.URN,
		Filter:            raw.Filter,
		CorrelationWindow: DefaultCorrelationWindow,
		MinDelta:          DefaultMinDelta,
		ToExplicit:        raw.To != "",
	}
	if err := parseWindow(&query, raw, now); err != nil {
		return Query{}, err
	}
	switch direction := Direction(raw.Direction); direction {
	case "":
	case DirectionIncrease, DirectionDecrease, DirectionAll:
		query.Direction = direction
	default:
		return Query{}, fmt.Errorf(
			"unsupported direction %q (supported: increase, decrease, all)", raw.Direction)
	}
	if len(raw.URN) > maxURNBytes {
		return Query{}, fmt.Errorf("urn is longer than %d bytes", maxURNBytes)
	}
	if err := queryinput.ValidateFilters(raw.Filter); err != nil {
		return Query{}, err
	}
	if err := parseThresholds(&query, raw); err != nil {
		return Query{}, err
	}
	return query, nil
}

func parseThresholds(query *Query, raw RawQuery) error {
	if raw.CorrelationWindow != "" {
		window, err := time.ParseDuration(raw.CorrelationWindow)
		if err != nil || window <= 0 || window > MaxCorrelationWindow {
			return fmt.Errorf(
				"invalid correlation window %q: use a duration above 0 and at most 720h, such as 48h",
				raw.CorrelationWindow)
		}
		if window%time.Second != 0 {
			return fmt.Errorf("invalid correlation window %q: use a whole number of seconds, such as 48h or 90s",
				raw.CorrelationWindow)
		}
		query.CorrelationWindow = window
	}
	if raw.MinDelta != "" {
		delta, err := strconv.ParseFloat(raw.MinDelta, 64)
		if err != nil || delta < 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
			return fmt.Errorf("invalid minimum daily delta %q: use a number of 0 or more", raw.MinDelta)
		}
		query.MinDelta = delta
	}
	return nil
}

func parseWindow(query *Query, raw RawQuery, now time.Time) error {
	const day = 24 * time.Hour
	cutoff := engine.SettledCutoff(now)
	query.From = cutoff.AddDate(0, 0, -defaultWindowDays)
	query.To = cutoff.Add(-time.Second)
	if raw.From != "" {
		from, err := queryinput.ParseDate(raw.From, now)
		if err != nil {
			return fmt.Errorf("parsing 'from' date: %w", err)
		}
		query.From = from.UTC()
	}
	if raw.To != "" {
		to, err := queryinput.ParseEndDate(raw.To, now)
		if err != nil {
			return fmt.Errorf("parsing 'to' date: %w", err)
		}
		query.To = to.UTC()
	}
	switch {
	case query.To.After(query.From):
		// Rounded up, because a started day would be one too many.
		if days, ok := queryinput.RangeDays(query.From, query.To.Add(day-time.Nanosecond)); !ok {
			return fmt.Errorf("date range too large: %d days (max %d days)", days, queryinput.MaxRangeDays)
		}
		return nil
	case raw.To == "":
		return fmt.Errorf(
			"'from' date must not be after the last settled day (%s); give a 'to' date to look past it",
			query.To.Format(time.DateOnly))
	case raw.From == "":
		return fmt.Errorf(
			"'to' date must be after 'from' date, which defaults to %s; give a 'from' date",
			query.From.Format(time.DateOnly))
	default:
		return errors.New("'to' date must be after 'from' date")
	}
}

// Report is the attribution of every spend shift in a window.
type Report struct {
	Stack                    string             `json:"stack,omitempty"`
	Window                   engine.DateRange   `json:"window"`
	Direction                Direction          `json:"direction"`
	CorrelationWindowSeconds int64              `json:"correlationWindowSeconds"`
	MinDelta                 float64            `json:"minDelta"`
	Considered               int                `json:"considered"`
	Currency                 string             `json:"currency,omitempty"`
	Availability             AvailabilityStatus `json:"availability"`
	// Inflections is ordered newest first, and is empty rather than nil when no
	// day qualifies.
	Inflections []SpendInflection `json:"inflections"`
	Display     *ReportDisplay    `json:"display,omitempty"`
}

// ReportDisplay is the formatted text of a Report.
type ReportDisplay struct {
	Window  string `json:"window"`
	Summary string `json:"summary"`
	Status  string `json:"status"`
}

// AvailabilityStatus says which sources contributed.
type AvailabilityStatus struct {
	DailySource       string `json:"dailySource"`
	DeploymentHistory string `json:"deploymentHistory"`
	DependencyGraph   bool   `json:"dependencyGraph"`
	// SettledThrough is the last UTC day whose bill has finished posting.
	SettledThrough string `json:"settledThrough,omitempty"`
	// FailedResources counts resources whose cost lookup failed and that no
	// other plugin or stored day answered for.
	FailedResources int      `json:"failedResources,omitempty"`
	Notes           []string `json:"notes,omitempty"`
}

// SpendInflection groups the spend shifts of one UTC day.
type SpendInflection struct {
	Date         string             `json:"date"`
	DailyDelta   float64            `json:"dailyDelta"`
	MonthlyDelta float64            `json:"monthlyDelta"`
	Currency     string             `json:"currency"`
	Causes       []AttributionCause `json:"causes"`
	Display      InflectionDisplay  `json:"display"`
}

// InflectionDisplay is the formatted text of a SpendInflection.
type InflectionDisplay struct {
	DailyDelta   string `json:"dailyDelta"`
	MonthlyDelta string `json:"monthlyDelta"`
	Headline     string `json:"headline"`
}

// AttributionCause is one resource's part of a SpendInflection.
type AttributionCause struct {
	URN            string                  `json:"urn"`
	ResourceType   string                  `json:"resourceType"`
	Classification Classification          `json:"classification"`
	Provenance     history.DailyProvenance `json:"provenance"`
	BaselineDaily  float64                 `json:"baselineDaily"`
	ObservedDaily  float64                 `json:"observedDaily"`
	DailyDelta     float64                 `json:"dailyDelta"`
	MonthlyDelta   float64                 `json:"monthlyDelta"`
	// PercentChange is nil when the baseline is $0.
	PercentChange *float64 `json:"percentChange,omitempty"`
	// SharePercent is this cause's part of the day's shifts in the same
	// direction. It is nil when increases and decreases cancel out.
	SharePercent *float64 `json:"sharePercent,omitempty"`
	// BaselineWindow is nil for a resource that is new.
	BaselineWindow *engine.DateRange `json:"baselineWindow,omitempty"`
	PrimaryUpdate  *DeploymentEvent  `json:"primaryUpdate,omitempty"`
	// CandidateUpdates lists earlier updates that changed the resource, failed
	// updates in the window, and updates that could not be verified. For a direct
	// cause, only unverified updates newer than PrimaryUpdate are listed.
	CandidateUpdates []DeploymentEvent   `json:"candidateUpdates,omitempty"`
	Operation        string              `json:"operation,omitempty"`
	Transitions      []PricingTransition `json:"transitions,omitempty"`
	// ChangedInputs holds property names only, never values.
	ChangedInputs      []string         `json:"changedInputs,omitempty"`
	IndirectDrivers    []IndirectDriver `json:"indirectDrivers,omitempty"`
	Location           *DeclarationSite `json:"location,omitempty"`
	UnattributedReason string           `json:"unattributedReason,omitempty"`
	Display            CauseDisplay     `json:"display"`
}

// CauseDisplay is the formatted text of an AttributionCause.
type CauseDisplay struct {
	BaselineDaily      string   `json:"baselineDaily"`
	ObservedDaily      string   `json:"observedDaily"`
	DailyDelta         string   `json:"dailyDelta"`
	MonthlyDelta       string   `json:"monthlyDelta"`
	PercentChange      string   `json:"percentChange,omitempty"`
	Share              string   `json:"share,omitempty"`
	BaselineWindow     string   `json:"baselineWindow,omitempty"`
	Classification     string   `json:"classification"`
	Provenance         string   `json:"provenance"`
	Update             string   `json:"update,omitempty"`
	Change             string   `json:"change,omitempty"`
	Drivers            []string `json:"drivers,omitempty"`
	UnattributedReason string   `json:"unattributedReason,omitempty"`
	Location           string   `json:"location,omitempty"`
}

// DeploymentEvent is one stack update.
type DeploymentEvent struct {
	Version int `json:"version"`
	// Timestamp is the completion time, or the start when none was recorded.
	Timestamp   time.Time `json:"timestamp"`
	Kind        string    `json:"kind,omitempty"`
	Result      string    `json:"result"`
	Commit      string    `json:"commit,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	PullRequest string    `json:"pullRequest,omitempty"`
	Source      string    `json:"source"`
	Display     string    `json:"display"`
}

// PricingTransition is one pricing field before and after an update.
type PricingTransition struct {
	Field   string `json:"field"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
	Display string `json:"display"`
}

// IndirectDriver is a changed resource wired to the one whose spend shifted.
type IndirectDriver struct {
	URN           string              `json:"urn"`
	ResourceType  string              `json:"resourceType"`
	Operation     string              `json:"operation"`
	Update        DeploymentEvent     `json:"update"`
	Transitions   []PricingTransition `json:"transitions,omitempty"`
	ChangedInputs []string            `json:"changedInputs,omitempty"`
	Hops          int                 `json:"hops"`
	// ConnectorURNs lists the wiring resources where the path changes direction.
	ConnectorURNs []string `json:"connectorUrns,omitempty"`
	// Reverse is true when the affected resource depends on the driver, so path arrows point back.
	Reverse bool `json:"-"`
	// Path runs from the driver to the affected resource.
	Path        []string         `json:"path"`
	PathDisplay string           `json:"pathDisplay"`
	Location    *DeclarationSite `json:"location,omitempty"`
	Display     DriverDisplay    `json:"display"`
}

// DriverDisplay is the formatted text of an IndirectDriver.
type DriverDisplay struct {
	Operation string `json:"operation"`
	Change    string `json:"change,omitempty"`
}

// DeclarationSite is where the program declares a resource.
type DeclarationSite struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column,omitempty"`
	// SharedCount and SharedURNs are set when several resources share the line,
	// as in a loop or a component class.
	SharedCount int      `json:"sharedCount,omitempty"`
	SharedURNs  []string `json:"sharedUrns,omitempty"`
	Display     string   `json:"display"`
}
