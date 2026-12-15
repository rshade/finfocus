package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
)

const anomalyPeriodDateLayout = "2006-01-02"

// AnomalyPeriodOngoing ends the shown period of a vendor anomaly the vendor
// has not closed, in the CLI table and the web view alike.
const AnomalyPeriodOngoing = "ongoing"

// RenderAnomaliesAsTable writes the anomaly list as an aligned table followed
// by a count line. It prints no total: rows may be in different currencies.
// A METHOD column appears only when a vendor row or a vendor "also flagged"
// mark is listed, so a report without vendor anomalies renders as it always
// did. Vendor anomalies outside the stack and the vendor notes follow.
func RenderAnomaliesAsTable(w io.Writer, report AnomalyReport) error {
	if err := renderStackAnomalies(w, report); err != nil {
		return fmt.Errorf("writing anomalies: %w", err)
	}
	if err := renderOutsideStackAnomalies(w, report.OutsideStack); err != nil {
		return fmt.Errorf("writing anomalies: %w", err)
	}
	if report.Vendor != nil {
		for _, note := range report.Vendor.Notes() {
			if _, err := fmt.Fprintln(w, note); err != nil {
				return fmt.Errorf("writing anomalies: %w", err)
			}
		}
	}
	return nil
}

func renderStackAnomalies(w io.Writer, report AnomalyReport) error {
	if len(report.Anomalies) == 0 {
		_, err := fmt.Fprintf(w, "No anomalies found (%d resources considered)\n", report.Considered)
		return err
	}

	showMethod := report.ShowsMethod()
	tw := tabwriter.NewWriter(w, 0, 0, defaultTabPadding, ' ', 0)
	if showMethod {
		fmt.Fprintln(tw, "RESOURCE\tTYPE\tMETHOD\tPERIOD\tBASELINE\tOBSERVED\tDEVIATION\tDRIFT %\tCURRENCY")
	} else {
		fmt.Fprintln(tw, "RESOURCE\tTYPE\tBASELINE\tOBSERVED\tDEVIATION\tDRIFT %\tCURRENCY")
	}
	for _, a := range report.Anomalies {
		lead := a.Resource + "\t" + a.Type
		if showMethod {
			lead += "\t" + a.MethodLabel() + "\t" + anomalyPeriodText(a)
		}
		fmt.Fprintf(tw, "%s\t%.2f\t%.2f\t%+.2f\t%s\t%s\n",
			lead, a.Baseline, a.Observed, a.Deviation, anomalyDriftText(a), a.Currency)
	}
	fmt.Fprintf(tw, "\n%d of %d resources\n", len(report.Anomalies), report.Considered)
	return tw.Flush()
}

// renderOutsideStackAnomalies writes the vendor anomalies that name no stack
// resource, after the per-resource table. It writes nothing for none.
func renderOutsideStackAnomalies(w io.Writer, outside []Anomaly) error {
	if len(outside) == 0 {
		return nil
	}
	if _, err := fmt.Fprint(w, "\nVendor anomalies outside this stack:\n"); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, defaultTabPadding, ' ', 0)
	fmt.Fprintln(tw, "SCOPE\tSOURCE\tPERIOD\tBASELINE\tOBSERVED\tDEVIATION\tDRIFT %\tCURRENCY")
	for _, a := range outside {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%.2f\t%.2f\t%+.2f\t%s\t%s\n",
			a.ScopeLabel(), a.Source, anomalyPeriodText(a), a.Baseline, a.Observed, a.Deviation,
			anomalyDriftText(a), a.Currency)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w)
	return err
}

// ShowsMethod reports whether the list needs a method column: a listed row
// is a vendor row or carries vendor anomalies it won over. The CLI table and
// the web page both follow it, so a report without vendor anomalies renders
// as it always did.
func (report AnomalyReport) ShowsMethod() bool {
	for _, a := range report.Anomalies {
		if a.Method == AnomalyMethodVendor || len(a.AlsoFlagged) > 0 {
			return true
		}
	}
	return false
}

// anomalyDriftText is the signed percent, or "n/a" when the row has none.
func anomalyDriftText(a Anomaly) string {
	if !a.HasPercentDrift() {
		return unavailableAnomalyDrift
	}
	return fmt.Sprintf("%+.1f%%", a.PercentDrift)
}

// anomalyPeriodText is the period as start..end dates, ending in
// "ongoing" when the vendor sent no end.
func anomalyPeriodText(a Anomaly) string {
	end := a.Period.End.Format(anomalyPeriodDateLayout)
	if a.Vendor != nil && a.Vendor.Ongoing {
		end = AnomalyPeriodOngoing
	}
	return a.Period.Start.Format(anomalyPeriodDateLayout) + ".." + end
}

// RenderAnomaliesAsJSON writes the report as one indented JSON document with
// the considered count and the anomaly array.
func RenderAnomaliesAsJSON(w io.Writer, report AnomalyReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling anomalies: %w", err)
	}
	if _, err = fmt.Fprintf(w, "%s\n", data); err != nil {
		return fmt.Errorf("writing anomalies: %w", err)
	}
	return nil
}

// RenderAnomaliesAsNDJSON writes one anomaly per line: the per-resource rows,
// then the vendor anomalies outside the stack, which carry
// "scope": "outside-stack". An empty report writes nothing; the report-level
// counts are only in JSON.
func RenderAnomaliesAsNDJSON(w io.Writer, report AnomalyReport) error {
	for _, group := range [][]Anomaly{report.Anomalies, report.OutsideStack} {
		for _, a := range group {
			data, err := json.Marshal(a)
			if err != nil {
				return fmt.Errorf("marshaling anomaly: %w", err)
			}
			if _, err = fmt.Fprintf(w, "%s\n", data); err != nil {
				return fmt.Errorf("writing NDJSON line: %w", err)
			}
		}
	}
	return nil
}
