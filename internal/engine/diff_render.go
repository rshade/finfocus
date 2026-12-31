// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/rshade/finfocus/internal/support"
)

// RenderProjectedDiff writes a projected cost diff as a table, JSON, or NDJSON.
// JSON keeps finfocus.summary.totalMonthly as the after total and adds
// finfocus.diff. NDJSON writes one DiffEntry per line. showBreakdown adds
// component sub-rows under the after cost and is ignored for JSON and NDJSON.
func RenderProjectedDiff(
	w io.Writer,
	format OutputFormat,
	diff *DiffResult,
	showBreakdown bool,
) error {
	if diff == nil {
		return fmt.Errorf("rendering projected cost diff: %w", ErrEmptyResults)
	}
	switch format {
	case OutputTable:
		if err := renderDiffTable(w, diff, showBreakdown); err != nil {
			return err
		}
		return writePluginStartupErrors(w, diff.PluginStartupErrors)
	case OutputJSON:
		return renderDiffJSON(w, diff)
	case OutputNDJSON:
		return renderDiffNDJSON(w, diff.Entries)
	default:
		return fmt.Errorf("unsupported output format: %s", format)
	}
}

func displayedBasis(basis string) string {
	if basis == "" {
		return basisList
	}
	return basis
}

func displayedProfile(profile string) string {
	if profile == "" {
		return "default"
	}
	return profile
}

// NoChangesStackSummary is the explanation for a plan with nothing to price
// when a complete stack total exists. ok is false in every other case.
func NoChangesStackSummary(diff *DiffResult) (string, bool) {
	if diff == nil || !diff.IncludeStack || !diff.EmptyPlan || !diff.Summary.StackComplete {
		return "", false
	}
	return fmt.Sprintf(
		"No changes. Projected monthly cost is zero.\nStack total: %s across %d unchanged resources.\n",
		formatDiffMonthly(diff.Summary.StackTotal, diff.Summary.StackCurrency),
		diff.Summary.StackResources,
	), true
}

func renderDiffTable(w io.Writer, diff *DiffResult, showBreakdown bool) error {
	return renderDiffTableAt(w, diff, showBreakdown, time.Now())
}

// renderDiffTableAt writes the table with its support column as of at.
func renderDiffTableAt(w io.Writer, diff *DiffResult, showBreakdown bool, at time.Time) error {
	supportCells := diffSupportTable(diff, at)
	if summary, ok := NoChangesStackSummary(diff); ok && !supportCells.present && diff.Lifetime == nil {
		if _, err := io.WriteString(w, summary); err != nil {
			return err
		}
		if err := WritePolicyResults(w, diff.Policy); err != nil {
			return err
		}
		return writeDiffNotes(w, diff)
	}
	tw := tabwriter.NewWriter(w, 0, 0, defaultTabPadding, ' ', 0)
	writeDiffSummary(tw, diff)
	if err := writePolicySummary(tw, diff.Policy); err != nil {
		return err
	}
	header := diffTableHeader(diff, supportCells.present)
	fmt.Fprintln(tw, header)
	for i := range diff.Entries {
		writeDiffRow(tw, &diff.Entries[i], showBreakdown, &supportCells, diff)
	}
	if diff.IncludeStack && diff.Summary.StackComplete {
		if len(diff.StackUnchanged) > 0 {
			fmt.Fprintln(tw, "\nUNCHANGED RESOURCES (not in the plan total)")
			fmt.Fprintln(tw, header)
			for i := range diff.StackUnchanged {
				writeDiffRow(tw, &diff.StackUnchanged[i], showBreakdown, &supportCells, diff)
			}
		}
		fmt.Fprintf(
			tw,
			"Stack total: %s across %d resources (plan total %s)\n",
			formatDiffMonthly(
				diff.Summary.StackTotal,
				diff.Summary.StackCurrency,
			),
			diff.Summary.StackResources,
			formatDiffMonthly(diff.Summary.TotalAfter, diff.Summary.Currency),
		)
	}
	for _, note := range supportCells.summary.Notes() {
		fmt.Fprintln(tw, note)
	}
	renderSustainabilitySummary(context.Background(), tw, AggregateResults(diff.AfterCosts()))
	if err := tw.Flush(); err != nil {
		return err
	}
	if err := writeDiffPolicyFailures(w, diff.Policy); err != nil {
		return err
	}
	return writeDiffNotes(w, diff)
}

// writeDiffPolicyFailures separates the failure list from the table above it.
func writeDiffPolicyFailures(w io.Writer, report *PolicyReport) error {
	if report == nil || len(report.failures) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	return writePolicyFailures(w, report)
}

// diffTableHeader names the columns. The optional ones appear only when the
// diff has data for them.
func diffTableHeader(diff *DiffResult, support bool) string {
	header := "OP\tRESOURCE\tBEFORE\tAFTER\tCHANGE\tCURRENCY"
	if support {
		header += "\tSUPPORT"
	}
	if diff.Lifetime != nil {
		header += "\tLIFETIME"
	}
	if diff.Policy != nil {
		header += "\tPOLICY"
	}
	return header
}

// writeDiffNotes writes the pricing errors and billed-rate notes that end the
// report.
func writeDiffNotes(w io.Writer, diff *DiffResult) error {
	if err := writeDiffErrors(w, displayedDiffErrors(diff)); err != nil {
		return err
	}
	return writeBasisErrors(w, diff.BasisErrors)
}

// writeDiffSummary writes the totals block above the diff table: the profile,
// the basis, the before and after totals with their basis notes, spot
// exposure, and the resource counts.
func writeDiffSummary(tw io.Writer, diff *DiffResult) {
	fmt.Fprintf(tw, "Profile: %s\n", displayedProfile(diff.Profile))
	fmt.Fprintf(tw, "Basis: %s\n", BasisChoiceDisplay(diff.Basis))
	fmt.Fprintln(tw, "COST DIFF")
	if diff.Summary.BaselineUnavailable {
		fmt.Fprintln(tw, "Before\tunknown")
	} else {
		fmt.Fprintf(tw, "Before\t%.2f %s\n", diff.Summary.TotalBefore, diff.Summary.Currency)
	}
	if note := BeforeBasisMixNote(diff.BeforeCosts()); note != "" {
		fmt.Fprintf(tw, "\t%s\n", note)
	}
	fmt.Fprintf(tw, "After\t%.2f %s\n", diff.Summary.TotalAfter, diff.Summary.Currency)
	if diff.Summary.BaselineUnavailable {
		fmt.Fprintln(tw, "Change\tunknown (previous resource properties unavailable)")
	} else {
		fmt.Fprintf(tw, "Change\t%+.2f %s%s\n",
			diff.Summary.TotalDelta, diff.Summary.Currency, missingOldPriceNote(diff.Entries))
	}
	if note := BasisMixNote(diff.AfterCosts()); note != "" {
		fmt.Fprintf(tw, "\t%s\n", note)
	}
	if spot := SpotExposureFromCosts(diff.AfterCosts()); spot != nil {
		fmt.Fprintf(tw, "%s\t%s\n", SpotExposureLabel, spot.Display)
	}
	if change := ComputeSpotExposureChange(diff); change != nil {
		fmt.Fprintf(tw, "%s\t%s\n", SpotChangeLabel, change.Display)
	}
	fmt.Fprintf(tw, "Resources\t%d (%d create, %d update, %d delete, %d unchanged)\n",
		len(diff.Entries), diff.Summary.Creates, diff.Summary.Updates,
		diff.Summary.Deletes, diff.Summary.Unchanged)
	writeLifetimeSummary(tw, diff.Lifetime)
	fmt.Fprintln(tw)
}

// missingOldPriceNote says how many resources the change counts from $0 because
// their old side has no price. It is empty when every old price is known.
func missingOldPriceNote(entries []DiffEntry) string {
	missing := 0
	for i := range entries {
		if entries[i].beforeError() != nil {
			missing++
		}
	}
	switch missing {
	case 0:
		return ""
	case 1:
		return " (not exact: 1 resource has no old price)"
	default:
		return fmt.Sprintf(" (not exact: %d resources have no old price)", missing)
	}
}

// writeBasisErrors lists failed billed-rate lookups. Each row kept its list
// price, so these are notes, printed apart from pricing errors.
func writeBasisErrors(w io.Writer, errs []ErrorDetail) error {
	if len(errs) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w, "\nBILLED RATE NOTES"); err != nil {
		return err
	}
	for _, detail := range errs {
		msg := ""
		if detail.Error != nil {
			msg = detail.Error.Error()
		}
		if _, err := fmt.Fprintf(w, "%s %s: %s\n", detail.ResourceType, detail.ResourceID, msg); err != nil {
			return err
		}
	}
	return nil
}

// displayedDiffErrors adds state-origin failures only when the stack section is shown.
func displayedDiffErrors(diff *DiffResult) []ErrorDetail {
	if !diff.IncludeStack || !diff.Summary.StackComplete || len(diff.StackErrors) == 0 {
		return diff.Errors
	}
	return append(append([]ErrorDetail{}, diff.Errors...), diff.StackErrors...)
}

func formatDiffMonthly(amount float64, currency string) string {
	if currency == defaultCurrency {
		return fmt.Sprintf("$%.2f/mo", amount)
	}
	if currency == "" {
		return fmt.Sprintf("%.2f (mixed currencies)/mo", amount)
	}
	return fmt.Sprintf("%.2f %s/mo", amount, currency)
}

func writeDiffRow(
	w io.Writer, entry *DiffEntry, showBreakdown bool, supportCells *supportTable, diff *DiffResult,
) {
	suffix := ""
	if supportCells.present {
		suffix = "\t" + supportCells.cell(entry.After, entry.supportCurrency())
	}
	if diff.Lifetime != nil {
		suffix += "\t" + cmp.Or(entry.Lifetime.Display(""), "-")
	}
	if diff.Policy != nil {
		suffix += "\t" + entry.Policy.Display()
	}
	before, delta := fmt.Sprintf("%.2f", monthlyOf(entry.Before)), fmt.Sprintf("%+.2f", entry.DeltaMonthly)
	if entry.BaselineUnavailable {
		const unknownPrice = "unknown"
		before, delta = unknownPrice, unknownPrice
	}
	fmt.Fprintf(w, "%s\t%s\t%s\t%.2f\t%s\t%s%s\n",
		diffOpSymbol(entry.Operation),
		formatResourceName(entry.ResourceType, entry.ResourceID),
		before,
		monthlyOf(entry.After),
		delta,
		entry.Currency, suffix,
	)
	if note := diffRowNote(entry); note != "" {
		fmt.Fprintf(w, "\t%s\n", note)
	}
	if note := diffBasisNote(entry); note != "" {
		fmt.Fprintf(w, "\t%s\n", note)
	}
	writePricingExplanation(w, entry.PricingSpec)
	if showBreakdown && entry.After != nil {
		writeBreakdownSubrows(w, entry.After.Breakdown, diffTableColumns, diffAfterColumn)
	}
}

// diffRowNote keeps plugin notes, including Supports declines, visible in the
// diff table. The after cost is the current price; a delete's note lives on
// the before cost because its after cost is zero.
func diffRowNote(entry *DiffEntry) string {
	if entry.After != nil {
		if note := formatResourceNotes(*entry.After); note != "" {
			return note
		}
	}
	if entry.Before != nil {
		before := *entry.Before
		if entry.Operation != DiffOperationDelete {
			// The old price's pricing model no longer applies to a resource
			// that still exists, so its spot label must not carry over.
			before.PricingCategory = ""
			before.SpotInterruptionRisk = 0
		}
		return formatResourceNotes(before)
	}
	return ""
}

// diffBasisNote names a billed row's window and commitments. A delete shows
// its before side, the only side it has.
func diffBasisNote(entry *DiffEntry) string {
	cost := entry.After
	if entry.Operation == DiffOperationDelete || cost == nil {
		cost = entry.Before
	}
	if cost == nil {
		return ""
	}
	return BasisNote(cost.ProjectedBasis, cost.BilledWindow, cost.Commitments)
}

const (
	diffTableColumns = 6
	diffAfterColumn  = 3
)

func diffOpSymbol(op string) string {
	switch op {
	case DiffOperationCreate:
		return "+"
	case DiffOperationUpdate:
		return "~"
	case DiffOperationDelete:
		return "-"
	default:
		return "="
	}
}

func writeDiffErrors(w io.Writer, errs []ErrorDetail) error {
	if len(errs) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "ERRORS"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "======"); err != nil {
		return err
	}
	for _, detail := range errs {
		msg := ""
		if detail.Error != nil {
			msg = detail.Error.Error()
		}
		if _, err := fmt.Fprintf(w, "%s %s %s: %s\n",
			detail.ResourceType, detail.ResourceID, detail.PluginName, msg); err != nil {
			return err
		}
	}
	return nil
}

type projectedDiffResource struct {
	CostResult

	Operation     string   `json:"operation"`
	BeforeMonthly *float64 `json:"beforeMonthly"`
	// BeforeError says why the old side of an update or delete has no price.
	// Both amounts are null when the parser cannot supply old properties.
	BeforeError *StructuredError `json:"beforeError,omitempty"`
	// BeforeSustainability is the before side's plugin metrics, units
	// unchanged. Absent means no data, never zero.
	BeforeSustainability map[string]SustainabilityMetric `json:"beforeSustainability,omitempty"`
	DeltaMonthly         *float64                        `json:"deltaMonthly"`
	PricingSpec          *PricingSpecView                `json:"pricing_spec,omitempty"`
	Lifetime             *support.LifetimeCost           `json:"lifetime,omitempty"`
	// BeforeBasis, BeforeBilledWindow, and BeforeCommitments describe the
	// before side's own pricing. The embedded fields describe the after side,
	// which for a delete is a synthetic zero that has no basis. They are
	// absent when both sides took the same basis, window, and commitments.
	BeforeBasis        string             `json:"beforeBasis,omitempty"`
	BeforeBilledWindow *BilledWindow      `json:"beforeBilledWindow,omitempty"`
	BeforeCommitments  []BilledCommitment `json:"beforeCommitments,omitempty"`
	Policy             *ResourcePolicy    `json:"policy,omitempty"`
}

type projectedStackResource struct {
	CostResult

	Lifetime *support.LifetimeCost `json:"lifetime,omitempty"`
	Policy   *ResourcePolicy       `json:"policy,omitempty"`
}

type projectedStackDocument struct {
	TotalMonthly     float64                  `json:"totalMonthly"`
	Currency         string                   `json:"currency"`
	Resources        int                      `json:"resources"`
	Complete         bool                     `json:"complete"`
	IncompleteReason string                   `json:"incompleteReason,omitempty"`
	OmittedUnchanged int                      `json:"omittedUnchanged,omitempty"`
	Unchanged        []projectedStackResource `json:"unchanged,omitempty"`
	Errors           []diffErrorJSON          `json:"errors,omitempty"`
}

type projectedDiffDocument struct {
	Stack     *projectedStackDocument `json:"stack,omitempty"`
	Summary   CostSummary             `json:"summary"`
	Resources []projectedDiffResource `json:"resources"`
	Diff      DiffSummary             `json:"diff"`
	SpotDiff  *SpotExposureChange     `json:"spotChange,omitempty"`
	EmptyPlan bool                    `json:"emptyPlan,omitempty"`
	Profile   string                  `json:"profile"`
	// Basis is the basis choice. Each resource names the basis it took.
	Basis     string `json:"basis"`
	BasisNote string `json:"basisNote,omitempty"`
	// BeforeBasisNote is BasisNote for the before total (diff.totalBefore).
	BeforeBasisNote     string               `json:"beforeBasisNote,omitempty"`
	Errors              []diffErrorJSON      `json:"errors,omitempty"`
	PluginStartupErrors []PluginStartupError `json:"pluginStartupErrors,omitempty"`
	BasisErrors         []diffErrorJSON      `json:"basisErrors,omitempty"`
	Lifetime            *LifetimeSummary     `json:"lifetime,omitempty"`
	Policy              *PolicyReport        `json:"policy,omitempty"`
}

type diffErrorJSON struct {
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId"`
	PluginName   string `json:"pluginName,omitempty"`
	Message      string `json:"message"`
}

func renderDiffJSON(w io.Writer, diff *DiffResult) error {
	after := diff.AfterCosts()
	aggregated := AggregateResults(after)
	aggregated.Summary.TotalMonthly = diff.Summary.TotalAfter
	doc := projectedDiffDocument{
		Summary:             aggregated.Summary,
		Resources:           make([]projectedDiffResource, 0, len(diff.Entries)),
		Diff:                diff.Summary,
		SpotDiff:            ComputeSpotExposureChange(diff),
		EmptyPlan:           diff.EmptyPlan,
		Profile:             displayedProfile(diff.Profile),
		Basis:               displayedBasis(diff.Basis),
		BasisNote:           BasisMixNote(after),
		BeforeBasisNote:     BeforeBasisMixNote(diff.BeforeCosts()),
		Errors:              diffErrorsJSON(diff.Errors),
		PluginStartupErrors: diff.PluginStartupErrors,
		BasisErrors:         diffErrorsJSON(diff.BasisErrors),
		Lifetime:            diff.Lifetime,
		Policy:              diff.Policy,
	}
	if diff.IncludeStack {
		doc.Stack = &projectedStackDocument{
			TotalMonthly: diff.Summary.StackTotal, Currency: diff.Summary.StackCurrency,
			Resources: diff.Summary.StackResources, Complete: diff.Summary.StackComplete,
			IncompleteReason: diff.Summary.StackIncompleteReason,
			OmittedUnchanged: diff.Summary.OmittedUnchanged,
			Errors:           diffErrorsJSON(diff.StackErrors),
		}
		if diff.Summary.StackComplete {
			doc.Stack.IncompleteReason = ""
			for _, entry := range diff.StackUnchanged {
				if entry.After != nil {
					doc.Stack.Unchanged = append(
						doc.Stack.Unchanged,
						projectedStackResource{
							CostResult: *entry.After, Lifetime: entry.Lifetime, Policy: entry.Policy,
						},
					)
				}
			}
		}
	}
	for i := range diff.Entries {
		entry := &diff.Entries[i]
		resource := projectedDiffResource{
			Operation:   entry.Operation,
			BeforeError: entry.beforeError(),
		}
		if !entry.BaselineUnavailable {
			resource.BeforeMonthly = new(monthlyOf(entry.Before))
			resource.DeltaMonthly = &entry.DeltaMonthly
		}
		if entry.Before != nil {
			resource.BeforeSustainability = entry.Before.Sustainability
		}
		if entry.After != nil {
			resource.CostResult = *entry.After
		}
		if entry.Before != nil && !sameBasisProvenance(entry.Before, entry.After) {
			resource.BeforeBasis = entry.Before.ProjectedBasis
			resource.BeforeBilledWindow = entry.Before.BilledWindow
			resource.BeforeCommitments = entry.Before.Commitments
		}
		resource.PricingSpec = entry.PricingSpec
		resource.Lifetime = entry.Lifetime
		resource.Policy = entry.Policy
		doc.Resources = append(doc.Resources, resource)
	}
	payload := map[string]any{"finfocus": doc}
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(payload)
}

// sameBasisProvenance reports whether two sides carry the same basis, billed
// window, and commitments, so the before-side fields would only repeat the
// after side's.
func sameBasisProvenance(before, after *CostResult) bool {
	if after == nil {
		return false
	}
	return before.ProjectedBasis == after.ProjectedBasis &&
		reflect.DeepEqual(before.BilledWindow, after.BilledWindow) &&
		reflect.DeepEqual(before.Commitments, after.Commitments)
}

func diffErrorsJSON(errs []ErrorDetail) []diffErrorJSON {
	if len(errs) == 0 {
		return nil
	}
	out := make([]diffErrorJSON, 0, len(errs))
	for _, detail := range errs {
		msg := ""
		if detail.Error != nil {
			msg = detail.Error.Error()
		}
		out = append(out, diffErrorJSON{
			ResourceType: detail.ResourceType,
			ResourceID:   detail.ResourceID,
			PluginName:   detail.PluginName,
			Message:      msg,
		})
	}
	return out
}

func renderDiffNDJSON(w io.Writer, entries []DiffEntry) error {
	encoder := json.NewEncoder(w)
	for i := range entries {
		if err := encoder.Encode(&entries[i]); err != nil {
			return err
		}
	}
	return nil
}

func writePricingExplanation(w io.Writer, spec *PricingSpecView) {
	if spec == nil {
		return
	}
	if spec.BillingMode != "" {
		fmt.Fprintf(w, "\tBilling Mode: %s\n", spec.BillingMode)
	}
	if spec.Unit != "" {
		fmt.Fprintf(w, "\tUnit: %s\n", spec.Unit)
	}
	fmt.Fprintf(w, "\tRate: %s\n", formatExplainRate(spec.RatePerUnit, spec.Unit))
	if spec.Source != "" {
		fmt.Fprintf(w, "\tSource: %s\n", spec.Source)
	}
	for _, assumption := range spec.Assumptions {
		fmt.Fprintf(w, "\t- %s\n", assumption)
	}
	if len(spec.PricingTiers) == 0 {
		fmt.Fprintf(w, "\tPricing Tiers: (none)\n")
		return
	}
	for _, tier := range spec.PricingTiers {
		fmt.Fprintf(w, "\tPricing Tier: %s from %.0f to %.0f\n",
			formatExplainRate(tier.RatePerUnit, spec.Unit), tier.MinQuantity, tier.MaxQuantity)
	}
}

func formatExplainRate(rate float64, unit string) string {
	text := "$" + strconv.FormatFloat(rate, 'f', -1, 64)
	if unit == "" {
		return text
	}
	return text + "/" + unit
}

func writePluginStartupErrors(w io.Writer, failures []PluginStartupError) error {
	if len(failures) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w, "\nPLUGIN STARTUP ERRORS"); err != nil {
		return err
	}
	for _, failure := range failures {
		if _, err := fmt.Fprintf(w, "  - %s: %s\n", failure.Name, failure.Message); err != nil {
			return err
		}
	}
	return nil
}
