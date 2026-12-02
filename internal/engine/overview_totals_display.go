package engine

import "fmt"

// overviewTotalUnavailable is the total shown when no counted resource has a
// price on that basis. It is never "$0.00", which means priced at zero.
const overviewTotalUnavailable = "n/a"

// noPriceNote explains a totals line where no resource has a price.
const noPriceNote = "No plugin returned a price for any resource, so the totals are unavailable. " +
	"Install a pricing plugin with finfocus plugin install or from the Plugins page."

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
			d.Notes = []string{noPriceNote}
			return d
		}
	}
	d.Notes = appendCoverageNote(d.Notes, "Actual MTD", t.ActualCoverage)
	d.Notes = appendCoverageNote(d.Notes, "Projected", t.ProjectedCoverage)
	return d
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
