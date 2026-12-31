package engine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// Column widths for the overview table.
const (
	colWidthResource = 34
	colWidthType     = 24
	colWidthStatus   = 12
	colWidthActual   = 14
	colWidthProj     = 14
	colWidthDelta    = 14
	colWidthDrift    = 10
	colWidthRecs     = 6
)

// StatusIcon returns a single-character icon for a ResourceStatus.
func StatusIcon(status ResourceStatus) string {
	switch status {
	case StatusActive:
		return "\u2713" // check mark
	case StatusCreating:
		return "+"
	case StatusUpdating:
		return "~"
	case StatusDeleting:
		return "-"
	case StatusReplacing:
		return "\u21bb" // clockwise arrow
	default:
		return "?"
	}
}

// FormatOverviewCurrency formats an amount as "$X,XXX.XX".
// Negative values are formatted as "-$X,XXX.XX".
func FormatOverviewCurrency(amount float64) string {
	if amount == 0 {
		return "$0.00"
	}
	negative := amount < 0
	abs := math.Abs(amount)
	formatted := formatWithCommas(abs)
	if negative {
		return "-$" + formatted
	}
	return "$" + formatted
}

// FormatOverviewDelta formats a delta amount with a +/- prefix.
// Positive values get "+$", negative get "-$", zero gets "$0.00".
func FormatOverviewDelta(amount float64) string {
	if amount == 0 {
		return "$0.00"
	}
	abs := math.Abs(amount)
	formatted := formatWithCommas(abs)
	if amount > 0 {
		return "+$" + formatted
	}
	return "-$" + formatted
}

// centsMultiplier converts fractional dollars to cents.
const centsMultiplier = 100

// commaGroupSize is the number of digits between commas in formatted numbers.
const commaGroupSize = 3

// tabwriterPadding is the minimum padding between columns in the overview table.
const tabwriterPadding = 2

// truncateMinLen is the minimum truncation length below which no ellipsis is added.
const truncateMinLen = 3

// formatWithCommas formats a positive float64 as "X,XXX.XX".
func formatWithCommas(amount float64) string {
	whole := int64(amount)
	frac := amount - float64(whole)
	cents := int64(math.Round(frac * centsMultiplier))

	// Handle rounding up to next dollar
	if cents >= centsMultiplier {
		whole++
		cents -= centsMultiplier
	}

	// Format whole part with commas
	wholeStr := strconv.FormatInt(whole, 10)
	if len(wholeStr) > commaGroupSize {
		var parts []string
		for len(wholeStr) > commaGroupSize {
			parts = append([]string{wholeStr[len(wholeStr)-commaGroupSize:]}, parts...)
			wholeStr = wholeStr[:len(wholeStr)-commaGroupSize]
		}
		parts = append([]string{wholeStr}, parts...)
		wholeStr = strings.Join(parts, ",")
	}

	return fmt.Sprintf("%s.%02d", wholeStr, cents)
}

// RenderOverviewAsTable writes a formatted ASCII table of the overview result.
// All row values and totals are read from the pre-computed OverviewResult;
// this function performs formatting only.
func RenderOverviewAsTable(w io.Writer, result OverviewResult, stackCtx StackContext) error {
	var table bytes.Buffer
	tw := tabwriter.NewWriter(&table, 0, 0, tabwriterPadding, ' ', 0)

	projectedHeader := "PROJECTED"
	projectedSep := "---------"
	if stackCtx.IsStateOnly {
		projectedHeader = "PROJECTED*"
		projectedSep = "----------"
	}

	supportHeader, supportSep := "", ""
	showSupport := slices.ContainsFunc(
		result.Rows,
		func(row OverviewRowResult) bool { return row.SupportDisplay != "" },
	)
	if showSupport {
		supportHeader, supportSep = "\tSUPPORT", "\t-------"
	}
	policyHeader, policySep := "", ""
	if result.Policy != nil {
		policyHeader, policySep = "\tPOLICY", "\t------"
	}
	// Header
	header := "RESOURCE\tTYPE\tSTATUS\tACTUAL(MTD)\t" + projectedHeader + "\tDELTA\tDRIFT%\tRECS\tWARN" + policyHeader + supportHeader + "\n"
	if _, err := fmt.Fprint(tw, header); err != nil {
		return fmt.Errorf("writing header: %w", err)
	}
	sep := "--------\t----\t------\t-----------\t" + projectedSep + "\t-----\t------\t----\t----" + policySep + supportSep + "\n"
	if _, err := fmt.Fprint(tw, sep); err != nil {
		return fmt.Errorf("writing separator: %w", err)
	}

	// Rows
	for _, row := range result.Rows {
		if err := writeOverviewRow(tw, row, showSupport, result.Policy != nil); err != nil {
			return err
		}
	}

	// Summary footer
	if err := renderSummaryFooter(tw, result.Summary, stackCtx); err != nil {
		return fmt.Errorf("writing summary: %w", err)
	}

	if err := tw.Flush(); err != nil {
		return fmt.Errorf("flushing table: %w", err)
	}
	if err := writeTableWithRowNotes(w, table.String(), result.Rows); err != nil {
		return err
	}

	if len(result.Licenses) > 0 {
		if _, err := io.WriteString(w, FormatLicenses(result.Licenses)); err != nil {
			return fmt.Errorf("writing licenses: %w", err)
		}
	}
	// State-only footnote written after flush so tabwriter alignment does not affect it.
	if stackCtx.IsStateOnly {
		footnote := fmt.Sprintf(
			"* projected at current state (%dh/mo) — rerun with --yes to include pending changes",
			HoursPerMonth,
		)
		if _, err := fmt.Fprintln(w, footnote); err != nil {
			return fmt.Errorf("writing state-only footnote: %w", err)
		}
	}
	// Cluster-expansion footnotes (live data preferred, assumed context).
	for _, note := range stackCtx.ExpansionNotes {
		if _, err := fmt.Fprintln(w, "† "+note); err != nil {
			return fmt.Errorf("writing expansion footnote: %w", err)
		}
	}
	return WritePolicyResults(w, result.Policy)
}

// writeOverviewRow writes one row, then its basis note on a line of its own so
// a commitment warning or billed-rate failure stays visible in the table.
func writeOverviewRow(tw io.Writer, row OverviewRowResult, showSupport, showPolicy bool) error {
	resource := TruncateOverviewResource(row.ResourceDisplay, colWidthResource)
	resType := TruncateOverviewResource(row.Type, colWidthType)

	warn := FormatOverviewWarnings(row.Warnings)
	if showPolicy {
		warn += "\t" + cmp.Or(row.PolicyDisplay, "-")
	}
	if showSupport {
		warn += "\t" + cmp.Or(row.SupportDisplay, "-")
	}
	projected := row.ProjectedDisplay
	if row.SpotDisplay != "" {
		projected += " " + row.SpotDisplay
	}
	if row.BasisTag != "" {
		projected += " " + row.BasisTag
	}
	if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
		resource, resType, row.StatusDisplay,
		row.ActualDisplay, projected, row.DeltaDisplay,
		row.DriftDisplay, row.RecsDisplay, warn,
	); err != nil {
		return fmt.Errorf("writing row: %w", err)
	}
	return nil
}

// overviewRowsStart is the line the first row sits on: the header and the
// separator come first.
const overviewRowsStart = 2

// writeTableWithRowNotes writes the aligned table, adding each row's basis
// note on a line of its own under the row. The notes go in after the table is
// aligned: a line with fewer cells ends a tabwriter column block and would
// shift the columns of the rows after it.
func writeTableWithRowNotes(w io.Writer, table string, rows []OverviewRowResult) error {
	for i, line := range strings.SplitAfter(table, "\n") {
		if _, err := io.WriteString(w, line); err != nil {
			return fmt.Errorf("writing table: %w", err)
		}
		index := i - overviewRowsStart
		if index < 0 || index >= len(rows) || rows[index].BasisNote == "" {
			continue
		}
		if _, err := fmt.Fprintf(w, "  %s\n", rows[index].BasisNote); err != nil {
			return fmt.Errorf("writing row basis note: %w", err)
		}
	}
	return nil
}

// FormatOverviewWarnings renders the Warn column. An empty list is "-".
// Names stay in derivation order.
func FormatOverviewWarnings(warnings []OverviewWarning) string {
	if len(warnings) == 0 {
		return "-"
	}
	parts := make([]string, len(warnings))
	for i, warning := range warnings {
		parts[i] = string(warning)
	}
	return strings.Join(parts, ",")
}

// renderSummaryFooter writes the summary line at the bottom of the table,
// reading the pre-computed totals from the OverviewTotals.
func renderSummaryFooter(tw *tabwriter.Writer, summary OverviewTotals, stackCtx StackContext) error {
	if summary.MixedCurrencies {
		return ErrMixedCurrencies
	}
	if _, err := fmt.Fprintf(tw, "\t\t\t\t\t\t\t\t\n"); err != nil {
		return err
	}

	display := summary.Display()
	if _, writeErr := fmt.Fprintf(tw, "SUMMARY\t%s\t%d resources\t%s\t%s\t%s\t\t\t\n",
		stackCtx.StackName,
		stackCtx.TotalResources,
		withCurrency(display.Actual, summary.Currency),
		withCurrency(display.Projected, summary.Currency),
		withCurrency(display.Delta, summary.Currency),
	); writeErr != nil {
		return writeErr
	}

	if summary.TotalSavings > 0 {
		if _, writeErr := fmt.Fprintf(tw, "\t\t\t\tPotential Savings:\t%s %s\t\t\t\n",
			FormatOverviewCurrency(summary.TotalSavings), summary.Currency); writeErr != nil {
			return writeErr
		}
	}

	if summary.Spot != nil {
		if _, writeErr := fmt.Fprintf(tw, "\t\t\t\t%s:\t%s\n",
			SpotExposureLabel, summary.Spot.Display); writeErr != nil {
			return writeErr
		}
	}

	if stackCtx.HasChanges {
		if _, writeErr := fmt.Fprintf(tw,
			"\t\t\t\t%d pending changes\t\t\t\t\n",
			stackCtx.PendingChanges,
		); writeErr != nil {
			return writeErr
		}
	}

	// A note is the only cell on its line, so tabwriter does not widen a
	// column to fit it.
	for _, note := range display.Notes {
		if _, writeErr := fmt.Fprintln(tw, note); writeErr != nil {
			return writeErr
		}
	}

	return nil
}

// RenderOverviewUnpriced writes the list behind overview --show-unpriced.
func RenderOverviewUnpriced(w io.Writer, result OverviewResult) error {
	rows := make([]OverviewRow, len(result.Rows))
	for i := range result.Rows {
		rows[i] = result.Rows[i].Source
	}
	list := UnpricedResources(rows)
	if _, err := fmt.Fprintf(w, "\n%s\n", UnpricedSummary(len(list))); err != nil {
		return err
	}
	for _, resource := range list {
		if _, err := fmt.Fprintf(w, "\n%s (%s)\n", resource.URN, resource.Type); err != nil {
			return err
		}
		reasons := resource.Reasons
		if resource.detail != nil {
			reasons = resource.detail
		}
		for _, reason := range reasons {
			if _, err := fmt.Fprintf(w, "  %s\n", reason); err != nil {
				return err
			}
		}
	}
	return nil
}

// withCurrency appends the currency to a footer amount; "n/a" has none.
func withCurrency(amount, currency string) string {
	if amount == overviewTotalUnavailable {
		return amount
	}
	return amount + " " + currency
}

// OverviewMetadata holds metadata information for the JSON output.
// It embeds StackContext so field promotion avoids duplication.
// GeneratedAt is promoted from StackContext.
type OverviewMetadata struct {
	StackContext
}

// OverviewRowDisplay carries the strings the overview table prints for one
// row, so every JSON consumer shows the same text without formatting money.
// "-" marks a value the table leaves empty; "ERR" marks a value whose cost
// lookup failed.
type OverviewRowDisplay struct {
	Support   string `json:"support,omitempty"`
	Policy    string `json:"policy,omitempty"`
	Projected string `json:"projected"`
	Actual    string `json:"actual"`
	Delta     string `json:"delta"`
	Status    string `json:"status"`
	// Basis and BasisNote are OverviewRowResult.BasisDisplay and BasisNote.
	Basis     string `json:"basis,omitempty"`
	BasisNote string `json:"basisNote,omitempty"`
}

// OverviewSummaryDisplay carries the footer strings of the overview table,
// without the currency suffix (Currency is a separate field).
// Projected, Actual, and Delta are "n/a" when nothing they cover has a price.
type OverviewSummaryDisplay struct {
	Projected string `json:"projected"`
	Actual    string `json:"actual"`
	Delta     string `json:"delta"`
	// Notes are the footer notes: why a total is "n/a", or how many
	// resources a partial total covers.
	Notes []string `json:"notes,omitempty"`
}

// OverviewJSONRow is one element of the JSON resources array: the full
// OverviewRow schema plus the display strings.
type OverviewJSONRow struct {
	OverviewRow

	Display OverviewRowDisplay `json:"display"`
}

// OverviewSummary holds aggregated summary statistics for the JSON output.
type OverviewSummary struct {
	TotalActualMTD   float64 `json:"totalActualMTD"`
	ProjectedMonthly float64 `json:"projectedMonthly"`
	ProjectedDelta   float64 `json:"projectedDelta"`
	PotentialSavings float64 `json:"potentialSavings"`
	Currency         string  `json:"currency"`
	// Spot is omitted when no projected row is DYNAMIC.
	Spot *SpotExposure `json:"spot,omitempty"`
	// ActualCoverage and ProjectedCoverage count the resources the totals
	// cover. A zero total with a zero priced count is unavailable, not free.
	ActualCoverage    TotalCoverage          `json:"actualCoverage"`
	ProjectedCoverage TotalCoverage          `json:"projectedCoverage"`
	Display           OverviewSummaryDisplay `json:"display"`
}

// OverviewJSONOutput is the top-level JSON output structure.
type OverviewJSONOutput struct {
	Licenses  []LicenseGroup       `json:"licenses,omitempty"`
	Metadata  OverviewMetadata     `json:"metadata"`
	Resources []OverviewJSONRow    `json:"resources"`
	Summary   OverviewSummary      `json:"summary"`
	Budgets   []BudgetHealthResult `json:"budgets,omitempty"`
	Policy    *PolicyReport        `json:"policy,omitempty"`
	Errors    []OverviewRowError   `json:"errors"`
}

// BuildOverviewJSONOutput assembles the JSON overview document from the
// pre-computed result. Resources are marshaled from each row's Source
// OverviewRow, so the numeric schema is unchanged, and each row gains the
// display strings computed once by ComputeOverviewResult; totals come from the
// pre-computed summary.
//
// Parameters:
//   - ctx: context for logging and tracing; threaded to CalculateBudgetHealthResults.
//   - result: pre-computed overview result from ComputeOverviewResult.
//   - stackCtx: stack context and metadata; GeneratedAt is set to the current time if zero.
//   - budgetResult: optional budget data; when non-nil and non-empty, converted
//     budgets are included in the `budgets` field.
//
// Returns ErrMixedCurrencies when the rows carry different currencies.
func BuildOverviewJSONOutput(
	ctx context.Context, result OverviewResult,
	stackCtx StackContext, budgetResult *BudgetResult,
) (OverviewJSONOutput, error) {
	if result.Summary.MixedCurrencies {
		return OverviewJSONOutput{}, ErrMixedCurrencies
	}

	// Initialize resources to empty slice so JSON produces [] instead of null.
	resources := make([]OverviewJSONRow, len(result.Rows))
	for i := range result.Rows {
		row := result.Rows[i]
		resources[i] = OverviewJSONRow{
			OverviewRow: withoutProviderRegionRow(row.Source),
			Display: OverviewRowDisplay{
				Projected: row.ProjectedDisplay,
				Actual:    row.ActualDisplay,
				Delta:     row.DeltaDisplay,
				Status:    row.StatusDisplay,
				Support:   row.SupportDisplay,
				Policy:    row.PolicyDisplay,
				Basis:     row.BasisDisplay,
				BasisNote: row.BasisNote,
			},
		}
	}

	// Ensure errors is non-nil for consistent JSON output.
	errs := result.Summary.Errors
	if errs == nil {
		errs = []OverviewRowError{}
	}

	display := result.Summary.Display()

	// Use caller-provided GeneratedAt if set, otherwise fall back to time.Now().
	if stackCtx.GeneratedAt.IsZero() {
		stackCtx.GeneratedAt = time.Now()
	}

	// Convert budget data to BudgetHealthResult entries when available.
	var budgets []BudgetHealthResult
	if budgetResult != nil && len(budgetResult.Budgets) > 0 {
		budgets = CalculateBudgetHealthResults(ctx, budgetResult.Budgets)
	}

	return OverviewJSONOutput{
		Licenses:  result.Licenses,
		Metadata:  OverviewMetadata{StackContext: stackCtx},
		Resources: resources,
		Summary: OverviewSummary{
			TotalActualMTD:    result.Summary.TotalActual,
			ProjectedMonthly:  result.Summary.TotalProjected,
			ProjectedDelta:    result.Summary.TotalDelta,
			PotentialSavings:  result.Summary.TotalSavings,
			Currency:          result.Summary.Currency,
			Spot:              result.Summary.Spot,
			ActualCoverage:    result.Summary.ActualCoverage,
			ProjectedCoverage: result.Summary.ProjectedCoverage,
			Display: OverviewSummaryDisplay{
				Projected: display.Projected,
				Actual:    display.Actual,
				Delta:     display.Delta,
				Notes:     display.Notes,
			},
		},
		Budgets: budgets,
		Policy:  result.Policy,
		Errors:  errs,
	}, nil
}

// RenderOverviewAsJSON renders the overview result as a structured JSON object
// built by BuildOverviewJSONOutput: metadata, resources with display strings,
// summary, optional budgets, and errors.
//
// Returns ErrMixedCurrencies when the rows carry different currencies, or an
// error if encoding/writing the JSON output fails.
func RenderOverviewAsJSON(
	ctx context.Context, w io.Writer, result OverviewResult,
	stackCtx StackContext, budgetResult *BudgetResult,
) error {
	output, err := BuildOverviewJSONOutput(ctx, result, stackCtx, budgetResult)
	if err != nil {
		return err
	}
	return EncodeOverviewJSON(w, output)
}

// EncodeOverviewJSON writes a JSON overview document with the indentation every
// overview JSON producer shares. The value may embed OverviewJSONOutput.
func EncodeOverviewJSON(w io.Writer, document any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if encErr := encoder.Encode(document); encErr != nil {
		return fmt.Errorf("encoding JSON: %w", encErr)
	}
	return nil
}

// RenderOverviewAsNDJSON renders each overview row as a separate JSON line
// with no metadata wrapper or summary. Rows are marshaled from each result
// row's Source OverviewRow, which carries the pre-computed ComputedDelta.
func RenderOverviewAsNDJSON(w io.Writer, result OverviewResult) error {
	for _, row := range result.Rows {
		data, marshalErr := json.Marshal(withoutProviderRegionRow(row.Source))
		if marshalErr != nil {
			return fmt.Errorf("marshaling row: %w", marshalErr)
		}
		if _, writeErr := fmt.Fprintf(w, "%s\n", data); writeErr != nil {
			return fmt.Errorf("writing NDJSON line: %w", writeErr)
		}
	}
	return nil
}
