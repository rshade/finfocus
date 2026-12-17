package engine

import (
	"fmt"
	"slices"
	"strings"
)

// overviewTotalUnavailable is the total shown when no counted resource has a
// price on that basis. It is never "$0.00", which means priced at zero.
const overviewTotalUnavailable = "n/a"

// noPriceNote explains a totals line where no resource has a price.
const noPriceNote = "No plugin returned a price for any resource, so the totals are unavailable. " +
	"Install a pricing plugin with finfocus plugin install or from the Plugins page."

// declinedNoteLead replaces noPriceNote when every unpriced resource was
// declined by an installed plugin, so installing one is not the answer.
const declinedNoteLead = "No installed plugin could price any resource, so the totals are unavailable. "

// unpricedDeclinePrefix starts each OverviewRow.Unpriced line.
const unpricedDeclinePrefix = "Declined by "

const (
	unpricedNoPrice      = "No installed plugin returned a price."
	unpricedPluginFailed = "A pricing plugin call failed"
	unpricedLookupFailed = "Price lookup failed: "
)

// UnpricedResource is a resource the projected total leaves out, and why.
type UnpricedResource struct {
	URN     string   `json:"urn"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Reasons []string `json:"reasons"`

	declined bool
	// detail replaces Reasons in terminal output when set.
	detail []string
}

// coverageCounts reports whether ProjectedCoverage counts the row when it has
// no price.
func coverageCounts(row *OverviewRow) bool {
	return row.ExpansionSource != ExpansionSourceLive &&
		row.Status != StatusDeleting && !IsPulumiInternalType(row.Type)
}

// projectedUnpriced reports whether the row is one ProjectedCoverage counts as
// unpriced.
func projectedUnpriced(row *OverviewRow) bool {
	priced := row.ProjectedCost != nil && !row.ProjectedLookupFailed()
	return !priced && coverageCounts(row)
}

// UnpricedResources lists the resources ProjectedCoverage counts as unpriced,
// in row order.
func UnpricedResources(rows []OverviewRow) []UnpricedResource {
	list := []UnpricedResource{}
	for i := range rows {
		row := &rows[i]
		if !projectedUnpriced(row) {
			continue
		}
		list = append(list, UnpricedResource{
			URN:      row.URN,
			Name:     ExtractResourceDisplayName(row.URN),
			Type:     row.Type,
			Reasons:  unpricedReasons(row),
			declined: len(row.Unpriced) > 0,
			detail:   failureLines(row, true),
		})
	}
	return list
}

func unpricedReasons(row *OverviewRow) []string {
	var reasons []string
	switch failure := row.ProjectedError; {
	case len(row.Unpriced) > 0:
		reasons = row.Unpriced
	case row.ProjectedLookupFailed():
		if failure == nil {
			failure = row.Error
		}
		reasons = []string{unpricedLookupFailed + failure.Message}
	case row.ProjectedPricingFailed:
		reasons = failureLines(row, false)
		if reasons == nil {
			reasons = []string{unpricedPluginFailed + "."}
		}
	default:
		reasons = []string{unpricedNoPrice}
	}
	return singleLines(reasons)
}

// singleLines returns a copy of lines with runs of whitespace, newlines
// included, collapsed, so each entry renders as one line.
func singleLines(lines []string) []string {
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = strings.Join(strings.Fields(line), " ")
	}
	return out
}

// failureLines explains a failed pricing call and the declines before it, or
// returns nil when the row records none. The error text is included only for
// terminal output; it never goes to the browser.
func failureLines(row *OverviewRow, withError bool) []string {
	failure := row.PricingFailure
	if failure == nil {
		return nil
	}
	line := unpricedPluginFailed + ": " + failure.Plugin
	switch {
	case withError:
		line += ": " + failure.Error
	case failure.Code != "":
		line += ": " + failure.Code
	}
	return singleLines(append([]string{line}, row.FailureDeclines...))
}

// UnpricedLines is the detail-view explanation of a row with no projected
// price. withError includes a failed call's error text, for terminal output.
func (r *OverviewRow) UnpricedLines(withError bool) []string {
	if len(r.Unpriced) > 0 {
		return singleLines(r.Unpriced)
	}
	return failureLines(r, withError)
}

// UnpricedSummary heads a list of count unpriced resources.
func UnpricedSummary(count int) string {
	switch count {
	case 0:
		return "No unpriced resources."
	case 1:
		return "1 resource has no projected price."
	default:
		return fmt.Sprintf("%d resources have no projected price.", count)
	}
}

// declinedNote replaces noPriceNote when every listed resource was declined.
func declinedNote(list []UnpricedResource) string {
	if len(list) == 0 || slices.ContainsFunc(list, func(r UnpricedResource) bool { return !r.declined }) {
		return noPriceNote
	}
	reasons := map[string]struct{}{}
	for _, resource := range list {
		for _, reason := range resource.Reasons {
			reasons[reason] = struct{}{}
		}
	}
	note := declinedNoteLead + list[0].Type + " was declined by " +
		strings.TrimPrefix(list[0].Reasons[0], unpricedDeclinePrefix)
	if len(reasons) > 1 {
		note += fmt.Sprintf(" (first of %d distinct reasons)", len(reasons))
	}
	return note
}

// TotalCoverage counts the resources one overview total covers. Priced
// resources are in the total; unpriced ones (no price, or a failed fetch) are
// not. A live allocation child is never counted. A resource whose status
// expects no value on that basis (creating for actual, deleting for
// projected) and an unpriced Pulumi bookkeeping type (pulumi:providers:*)
// count only when they have a price.
type TotalCoverage struct {
	Priced   int `json:"priced"`
	Unpriced int `json:"unpriced"`
}

func (c *TotalCoverage) count(row *OverviewRow, priced, expected bool) {
	switch {
	case priced:
		c.Priced++
	case expected && !IsPulumiInternalType(row.Type):
		c.Unpriced++
	}
}

// Unavailable reports that resources were counted and none had a price, so
// the total is "n/a" rather than an amount.
func (c *TotalCoverage) Unavailable() bool { return c.Priced == 0 && c.Unpriced > 0 }

// OverviewTotalsDisplay is the totals text every overview renderer prints:
// the table footer, the JSON summary display, and the web totals bar.
type OverviewTotalsDisplay struct {
	Actual    string
	Projected string
	Delta     string
	Savings   string
	// Notes say what the totals leave out: that nothing was priced, or how
	// many resources a partial total covers. Empty when every counted
	// resource has a price.
	Notes []string
}

// Display computes the totals text from the totals and their coverage. A
// total is "n/a" when none of its counted resources has a price; delta and
// savings are "n/a" when nothing is priced on either basis (savings only
// while it is zero). The no-price note is used only when both totals are
// "n/a" and no live allocation child (left out of the totals) has a price;
// otherwise each total with unpriced resources gets a coverage note. It does
// not handle MixedCurrencies, which callers report on their own.
func (t *OverviewTotals) Display() OverviewTotalsDisplay {
	nothingPriced := t.ActualCoverage.Priced+t.ProjectedCoverage.Priced == 0 &&
		t.ActualCoverage.Unpriced+t.ProjectedCoverage.Unpriced > 0

	d := OverviewTotalsDisplay{
		Actual:    coveredTotal(&t.ActualCoverage, t.TotalActual),
		Projected: coveredTotal(&t.ProjectedCoverage, t.TotalProjected),
		Delta:     FormatOverviewDelta(t.TotalDelta),
		Savings:   FormatOverviewCurrency(t.TotalSavings),
	}
	if nothingPriced {
		d.Delta = overviewTotalUnavailable
		if t.TotalSavings == 0 {
			d.Savings = overviewTotalUnavailable
		}
		if d.Actual == overviewTotalUnavailable && d.Projected == overviewTotalUnavailable && !t.livePriced {
			d.Notes = []string{declinedNote(t.unpriced)}
			if note := basisFailureNote(t.basisFailures); note != "" {
				d.Notes = append(d.Notes, note)
			}
			return d
		}
	}
	d.Notes = append(d.Notes, t.SupportNotes...)
	d.Notes = appendCoverageNote(d.Notes, "Actual MTD", t.ActualCoverage)
	d.Notes = appendCoverageNote(d.Notes, "Projected", t.ProjectedCoverage)
	if note := basisMixNoteCounts(t.billedRows, t.listRows); note != "" {
		d.Notes = append(d.Notes, note)
	}
	if note := basisFailureNote(t.basisFailures); note != "" {
		d.Notes = append(d.Notes, note)
	}
	return d
}

// UnpricedLink is the web link text to the unpriced list. It is empty when the
// projected total leaves no resource out.
func (t *OverviewTotals) UnpricedLink() string {
	c := t.ProjectedCoverage
	if c.Unpriced == 0 {
		return ""
	}
	total := c.Priced + c.Unpriced
	noun := "resources"
	if total == 1 {
		noun = "resource"
	}
	return fmt.Sprintf("%d of %d %s priced, see unpriced", c.Priced, total, noun)
}

func coveredTotal(c *TotalCoverage, total float64) string {
	if c.Unavailable() {
		return overviewTotalUnavailable
	}
	return FormatOverviewCurrency(total)
}

func appendCoverageNote(notes []string, label string, c TotalCoverage) []string {
	if c.Unpriced == 0 {
		return notes
	}
	total := c.Priced + c.Unpriced
	noun := "resources"
	if total == 1 {
		noun = "resource"
	}
	return append(notes, fmt.Sprintf("%s: %d of %d %s priced", label, c.Priced, total, noun))
}
