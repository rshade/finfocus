package viewmodel

import (
	"fmt"
	"math"
	"strings"

	"github.com/rshade/finfocus/internal/engine"
)

const (
	anomalyDateLayout     = "Jan 2"
	anomalyDateYearLayout = "Jan 2, 2006"
	anomalyPeriodJoiner   = " – "
	// unavailableAnomalyDrift is what the browser shows for an anomaly with no
	// percent: a robust-median row whose median is zero, or a vendor row whose
	// expected cost is zero. The percent would be a division by zero.
	unavailableAnomalyDrift = "n/a"
)

// AnomalyDisplay is the text the web page shows for one anomaly. The browser
// formats nothing, so every amount, the drift, and the period are built here.
type AnomalyDisplay struct {
	Baseline  string `json:"baseline"`
	Observed  string `json:"observed"`
	Deviation string `json:"deviation"`
	Drift     string `json:"drift"`
	Period    string `json:"period"`
	// Method is the method column's text, set only when the page shows that
	// column (engine.AnomalyReport.ShowsMethod).
	Method string `json:"method,omitempty"`
	// Scope names what an outside-the-stack row is about: the resource id the
	// plugin reported, or its sorted key=value dimensions.
	Scope string `json:"scope,omitempty"`
}

// BuildAnomalyDisplay formats one anomaly. Amounts use the symbol of the
// anomaly's own currency, so a euro row never reads as dollars. showMethod is
// the report's engine.AnomalyReport.ShowsMethod, the rule the CLI table uses.
func BuildAnomalyDisplay(a engine.Anomaly, showMethod bool) AnomalyDisplay {
	display := AnomalyDisplay{
		Baseline:  anomalyAmount(a.Baseline, a.Currency, false),
		Observed:  anomalyAmount(a.Observed, a.Currency, false),
		Deviation: anomalyAmount(a.Deviation, a.Currency, true),
		Drift:     anomalyDrift(a),
		Period:    anomalyPeriod(a),
	}
	if showMethod {
		display.Method = a.MethodLabel()
	}
	if a.Scope == engine.AnomalyScopeOutsideStack {
		display.Scope = a.ScopeLabel()
	}
	return display
}

// AnomalyNotes are the status-line sentences that explain vendor anomalies
// the list could not show, the same lines the CLI table prints.
func AnomalyNotes(status *engine.VendorAnomalyStatus) []string {
	if status == nil {
		return nil
	}
	return status.Notes()
}

// anomalyDrift renders the drift text. An anomaly with no defined percent
// (engine.Anomaly.HasPercentDrift) shows that no value exists instead of a
// computed zero; its JSON leaves percentDrift out.
func anomalyDrift(a engine.Anomaly) string {
	if !a.HasPercentDrift() {
		return unavailableAnomalyDrift
	}
	return fmt.Sprintf("%+.1f%%", a.PercentDrift)
}

// AnomalySummary is the count line shared by the web status line.
func AnomalySummary(shown, considered int) string {
	return fmt.Sprintf("%d of %d resources", shown, considered)
}

// AnomalyStatusLine is the Anomalies view's whole status line when notes
// follow the count: the count, worded as "No anomalies found" for an empty
// list, then the notes.
func AnomalyStatusLine(shown, considered int, notes []string) string {
	summary := AnomalySummary(shown, considered)
	if shown == 0 {
		summary = "No anomalies found (" + summary + ")"
	}
	if shown > 0 && len(notes) == 0 {
		return summary
	}
	return strings.Join(append([]string{summary + "."}, notes...), " ")
}

func anomalyAmount(amount float64, currency string, signed bool) string {
	if currency == "" {
		currency = defaultCurrency
	}
	sign := ""
	switch {
	case amount < 0:
		sign = "-"
	case signed && amount > 0:
		sign = "+"
	}
	digits := strings.TrimPrefix(FormatMoneyShort(math.Abs(amount)), "$")
	return sign + CurrencySymbol(currency) + digits
}

func anomalyPeriod(a engine.Anomaly) string {
	p := a.Period
	if p.Start.IsZero() && p.End.IsZero() {
		return ""
	}
	if a.Vendor != nil && a.Vendor.Ongoing {
		return p.Start.Format(anomalyDateYearLayout) + anomalyPeriodJoiner + engine.AnomalyPeriodOngoing
	}
	if p.Start.Year() == p.End.Year() {
		return p.Start.Format(anomalyDateLayout) + anomalyPeriodJoiner + p.End.Format(anomalyDateYearLayout)
	}
	return p.Start.Format(anomalyDateYearLayout) + anomalyPeriodJoiner + p.End.Format(anomalyDateYearLayout)
}
