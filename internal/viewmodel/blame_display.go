package viewmodel

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

const (
	blameDateLayout   = "2006-01-02"
	blameTimeLayout   = "2006-01-02 15:04Z"
	blameRangeJoiner  = " – "
	blameShortCommit  = 7
	blameSharedMin    = 2
	blamePerDay       = "/day"
	blamePerMonth     = "/mo"
	blameNoValue      = "none"
	blameUnknown      = "unknown"
	blameArrowForward = " → "
	blameArrowBack    = " ← "
)

// PopulateBlameDisplay fills every display field of report, so that each
// surface prints the same text.
func PopulateBlameDisplay(report *blame.Report) {
	if report == nil {
		return
	}
	report.Display = blameReportDisplay(*report)
	for i := range report.Inflections {
		inflection := &report.Inflections[i]
		currency := inflection.Currency
		if currency == "" {
			currency = report.Currency
		}
		inflection.Display = blameInflectionDisplay(*inflection, currency)
		for j := range inflection.Causes {
			populateBlameCause(&inflection.Causes[j], currency)
		}
	}
}

func blameReportDisplay(report blame.Report) *blame.ReportDisplay {
	start, end := report.Window.Start.UTC(), report.Window.End.UTC()
	display := &blame.ReportDisplay{Window: blameDateRange(report.Window)}
	if len(report.Inflections) == 0 {
		sentence := fmt.Sprintf("No spend inflections detected in %s..%s (%s considered).",
			start.Format(blameDateLayout), end.Format(blameDateLayout), blameCount(report.Considered, "resource"))
		display.Summary, display.Status = sentence, sentence
		return display
	}
	display.Summary = fmt.Sprintf("%s across %s",
		blameCount(len(report.Inflections), "spend inflection"), blameCount(report.Considered, "resource"))
	display.Status = display.Summary
	if through := report.Availability.SettledThrough; through != "" {
		display.Status += fmt.Sprintf(" (settled through %s)", through)
	}
	return display
}

func blameCount(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func blameDateRange(window engine.DateRange) string {
	return window.Start.UTC().Format(blameDateLayout) + blameRangeJoiner + window.End.UTC().Format(blameDateLayout)
}

func blameAmount(amount float64, currency string) string {
	if currency == "" || currency == defaultCurrency {
		return FormatMoneyShort(amount)
	}
	return FormatMoney(amount, currency)
}

func blameDelta(amount float64, currency, unit string) string {
	sign := "+"
	if amount < 0 {
		sign = "-"
	}
	return sign + blameAmount(math.Abs(amount), currency) + unit
}

func blameInflectionDisplay(inflection blame.SpendInflection, currency string) blame.InflectionDisplay {
	daily := blameDelta(inflection.DailyDelta, currency, blamePerDay)
	monthly := blameDelta(inflection.MonthlyDelta, currency, blamePerMonth)
	return blame.InflectionDisplay{
		DailyDelta:   daily,
		MonthlyDelta: monthly,
		Headline:     fmt.Sprintf("%s (%s) inflection on %s", daily, monthly, inflection.Date),
	}
}

func populateBlameCause(cause *blame.AttributionCause, currency string) {
	if cause.PrimaryUpdate != nil {
		cause.PrimaryUpdate.Display = blameUpdateLabel(*cause.PrimaryUpdate)
	}
	for i := range cause.CandidateUpdates {
		cause.CandidateUpdates[i].Display = blameUpdateLabel(cause.CandidateUpdates[i])
	}
	populateBlameTransitions(cause.Transitions, currency)
	for i := range cause.IndirectDrivers {
		populateBlameDriver(&cause.IndirectDrivers[i], currency)
	}
	populateBlameSite(cause.Location)
	cause.Display = blameCauseDisplay(*cause, currency)
}

func blameCauseDisplay(cause blame.AttributionCause, currency string) blame.CauseDisplay {
	display := blame.CauseDisplay{
		BaselineDaily:      blameAmount(cause.BaselineDaily, currency) + blamePerDay,
		ObservedDaily:      blameAmount(cause.ObservedDaily, currency) + blamePerDay,
		DailyDelta:         blameDelta(cause.DailyDelta, currency, blamePerDay),
		MonthlyDelta:       blameDelta(cause.MonthlyDelta, currency, blamePerMonth),
		Classification:     blameClassification(cause.Classification),
		Provenance:         blameProvenance(cause.Provenance),
		Change:             blameChange(cause.Transitions, cause.ChangedInputs),
		Drivers:            blameDriverLines(cause.IndirectDrivers),
		UnattributedReason: blameReason(cause.UnattributedReason),
	}
	if cause.PercentChange != nil {
		display.PercentChange = fmt.Sprintf("%+.1f%%", *cause.PercentChange)
	}
	if cause.SharePercent != nil {
		display.Share = fmt.Sprintf("%.1f%%", *cause.SharePercent)
	}
	if cause.BaselineWindow != nil {
		display.BaselineWindow = blameDateRange(*cause.BaselineWindow)
	}
	if cause.PrimaryUpdate != nil {
		display.Update = cause.PrimaryUpdate.Display
	}
	if cause.Location != nil {
		display.Location = cause.Location.Display
	}
	return display
}

func blameClassification(classification blame.Classification) string {
	switch classification {
	case blame.Direct:
		return "Direct"
	case blame.Indirect:
		return "Indirect candidate"
	case blame.Unattributed:
		return "Unattributed"
	default:
		return string(classification)
	}
}

func blameProvenance(provenance history.DailyProvenance) string {
	if provenance == "" {
		return blameUnknown
	}
	return string(provenance)
}

func blameReason(reason string) string {
	switch reason {
	case blame.ReasonNoDeployment:
		return "no deployment in the correlation window explains this change"
	case blame.ReasonUnverifiedUpdate:
		return "updates in the window could not be verified"
	case blame.ReasonHistoryUnavailable:
		return "deployment history is unavailable"
	default:
		return reason
	}
}

func blameUpdateLabel(event blame.DeploymentEvent) string {
	var parts []string
	if commit := []rune(event.Commit); len(commit) > 0 {
		parts = append(parts, "commit "+string(commit[:min(len(commit), blameShortCommit)]))
	}
	if event.PullRequest != "" {
		parts = append(parts, "PR #"+strings.TrimPrefix(event.PullRequest, "#"))
	}
	if !event.Timestamp.IsZero() {
		parts = append(parts, event.Timestamp.UTC().Format(blameTimeLayout))
	}
	if event.Result == blame.ResultFailed {
		parts = append(parts, blame.ResultFailed)
	}
	label := "Pulumi update"
	if event.Version > 0 {
		label = fmt.Sprintf("Pulumi Update #%d", event.Version)
	}
	if len(parts) == 0 {
		return label
	}
	return label + " (" + strings.Join(parts, ", ") + ")"
}

func populateBlameTransitions(transitions []blame.PricingTransition, currency string) {
	for i := range transitions {
		transitions[i].Display = blameTransition(transitions[i], currency)
	}
}

func blameTransition(transition blame.PricingTransition, currency string) string {
	name := transition.Field
	before, after := transition.Before, transition.After
	if transition.Field == blame.FieldProjectedMonthly {
		name = "projected monthly"
		before, after = blameDecimal(before, currency), blameDecimal(after, currency)
	}
	if before == "" {
		before = blameNoValue
	}
	if after == "" {
		after = blameNoValue
	}
	return name + ": " + before + blameArrowForward + after
}

func blameDecimal(value, currency string) string {
	amount, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return value
	}
	return blameAmount(amount, currency)
}

func blameChange(transitions []blame.PricingTransition, inputs []string) string {
	parts := make([]string, 0, len(transitions)+1)
	for _, transition := range transitions {
		parts = append(parts, transition.Display)
	}
	if len(inputs) > 0 {
		parts = append(parts, "changed inputs: "+strings.Join(inputs, ", "))
	}
	return strings.Join(parts, "; ")
}

func populateBlameDriver(driver *blame.IndirectDriver, currency string) {
	driver.Update.Display = blameUpdateLabel(driver.Update)
	populateBlameTransitions(driver.Transitions, currency)
	populateBlameSite(driver.Location)
	driver.PathDisplay = blamePath(*driver)
	driver.Display = blame.DriverDisplay{
		Operation: blameOperation(driver.Operation),
		Change:    blameChange(driver.Transitions, driver.ChangedInputs),
	}
}

func blameOperation(operation string) string {
	switch operation {
	case blame.OperationCreate:
		return "created"
	case blame.OperationUpdate:
		return "updated"
	case blame.OperationReplace:
		return "replaced"
	case blame.OperationDelete:
		return "deleted"
	default:
		return operation
	}
}

// blamePath joins the logical names along the path. An arrow points from a
// resource to the one it depends on. A connector depends on both neighbors.
func blamePath(driver blame.IndirectDriver) string {
	connectors := make(map[string]bool, len(driver.ConnectorURNs))
	for _, urn := range driver.ConnectorURNs {
		connectors[urn] = true
	}
	reversed := driver.Reverse && len(connectors) == 0

	var path strings.Builder
	for i, urn := range driver.Path {
		if i > 0 {
			arrow := blameArrowForward
			if reversed || (connectors[urn] && !connectors[driver.Path[i-1]]) {
				arrow = blameArrowBack
			}
			path.WriteString(arrow)
		}
		path.WriteString(engine.ExtractResourceDisplayName(urn))
	}
	return path.String()
}

// blameDriverLines writes one line per resource type and operation, naming the
// path of the first driver in each group.
func blameDriverLines(drivers []blame.IndirectDriver) []string {
	type group struct{ resourceType, operation string }
	counts := make(map[group]int, len(drivers))
	var first []blame.IndirectDriver
	for _, driver := range drivers {
		key := group{driver.ResourceType, driver.Operation}
		if counts[key] == 0 {
			first = append(first, driver)
		}
		counts[key]++
	}

	var lines []string
	for _, driver := range first {
		count := counts[group{driver.ResourceType, driver.Operation}]
		noun := "resources"
		if count == 1 {
			noun = "resource"
		}
		lines = append(lines, fmt.Sprintf("%d %s %s %s linked via %s",
			count, driver.Display.Operation, driver.ResourceType, noun, driver.PathDisplay))
	}
	return lines
}

func populateBlameSite(site *blame.DeclarationSite) {
	if site == nil {
		return
	}
	site.Display = fmt.Sprintf("%s:%d", site.File, site.Line)
	if site.SharedCount >= blameSharedMin {
		site.Display += fmt.Sprintf(" (shared by %d resources)", site.SharedCount)
	}
}
