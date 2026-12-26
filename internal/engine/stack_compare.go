package engine

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/rshade/finfocus/internal/history"
)

const (
	// CompareBasisProjected compares monthly 730h projected cost across two stacks.
	CompareBasisProjected = "projected"
	// CompareBasisActual compares actual cost across a shared window for two stacks.
	CompareBasisActual = "actual"

	compareDefaultCurrency = "USD"
	comparePercentScale    = 100
)

// ErrCompareValidation marks invalid inputs passed to CompareStacks.
var ErrCompareValidation = errors.New("stack compare validation error")

// CompareOptions configures CompareStacks.
type CompareOptions struct {
	// StackA is the baseline stack name (required).
	StackA string
	// StackB is the comparison stack name (required, must differ from StackA).
	StackB string
	// Basis selects "projected" (default) or "actual".
	Basis string
	// From and To carry optional window metadata for actual-basis comparisons.
	From string
	To   string
	// Threshold hides paired rows whose abs(delta) is below this amount.
	// Totals and gap always include all comparable priced rows.
	Threshold float64
	// Top caps the number of ranked paired rows returned (0 means unlimited).
	Top int
}

// CompareResourceCost describes a priced resource present on only one stack.
type CompareResourceCost struct {
	Key           string  `json:"key"`
	URN           string  `json:"urn"`
	Type          string  `json:"type"`
	Cost          float64 `json:"cost"`
	CostDisplay   string  `json:"costDisplay"`
	Currency      string  `json:"currency,omitempty"`
	PricedEntries int     `json:"pricedEntries,omitempty"`
	// Estimated says the actual cost includes an estimate.
	Estimated bool `json:"estimated,omitempty"`
}

// ComparePairedRow describes a resource present and priced on both stacks.
type ComparePairedRow struct {
	Key                    string  `json:"key"`
	URNA                   string  `json:"urnA"`
	URNB                   string  `json:"urnB"`
	Type                   string  `json:"type"`
	CostA                  float64 `json:"costA"`
	CostB                  float64 `json:"costB"`
	Delta                  float64 `json:"delta"`
	SharePercent           float64 `json:"sharePercent"`
	CumulativeSharePercent float64 `json:"cumulativeSharePercent"`
	ShareDisplay           string  `json:"shareDisplay"`
	CumulativeShareDisplay string  `json:"cumulativeShareDisplay"`
	CostADisplay           string  `json:"costADisplay"`
	CostBDisplay           string  `json:"costBDisplay"`
	DeltaDisplay           string  `json:"deltaDisplay"`
	Currency               string  `json:"currency,omitempty"`
	// EstimatedA and EstimatedB say that stack's actual cost includes an estimate.
	EstimatedA bool `json:"estimatedA,omitempty"`
	EstimatedB bool `json:"estimatedB,omitempty"`
}

// CompareUnpricedRow describes a resource that could not be compared because it
// lacked a price on one or both stacks. Unpriced rows are never treated as $0
// in the cost gap.
type CompareUnpricedRow struct {
	Key    string `json:"key"`
	Type   string `json:"type"`
	URNA   string `json:"urnA,omitempty"`
	URNB   string `json:"urnB,omitempty"`
	Side   string `json:"side"` // "a", "b", or "both"
	Reason string `json:"reason,omitempty"`
}

// StackComparison is the structured result of comparing two stacks of one project.
type StackComparison struct {
	Project         string                `json:"project,omitempty"`
	StackA          string                `json:"stackA"`
	StackB          string                `json:"stackB"`
	Basis           string                `json:"basis"`
	From            string                `json:"from,omitempty"`
	To              string                `json:"to,omitempty"`
	Currency        string                `json:"currency,omitempty"`
	CurrencyMixed   bool                  `json:"currencyMixed,omitempty"`
	TotalsWithheld  bool                  `json:"totalsWithheld,omitempty"`
	Note            string                `json:"note,omitempty"`
	EstimateNote    string                `json:"estimateNote,omitempty"`
	TotalA          *float64              `json:"totalA,omitempty"`
	TotalB          *float64              `json:"totalB,omitempty"`
	Gap             *float64              `json:"gap,omitempty"`
	Ratio           *float64              `json:"ratio,omitempty"`
	TotalADisplay   string                `json:"totalADisplay,omitempty"`
	TotalBDisplay   string                `json:"totalBDisplay,omitempty"`
	GapDisplay      string                `json:"gapDisplay,omitempty"`
	RatioDisplay    string                `json:"ratioDisplay,omitempty"`
	PairedTotal     int                   `json:"pairedTotal"`
	PairedTruncated bool                  `json:"pairedTruncated,omitempty"`
	Paired          []ComparePairedRow    `json:"paired"`
	OnlyInA         []CompareResourceCost `json:"onlyInA"`
	OnlyInB         []CompareResourceCost `json:"onlyInB"`
	UnpricedCountA  int                   `json:"unpricedCountA"`
	UnpricedCountB  int                   `json:"unpricedCountB"`
	UnpricedTotal   int                   `json:"unpricedTotal"`
	Unpriced        []CompareUnpricedRow  `json:"unpriced"`
}

type compareSideEntry struct {
	key       string
	urn       string
	typ       string
	cost      float64
	currency  string
	priced    bool
	unpriced  bool
	estimated bool
	count     int
	reason    string
}

// compareEstimateNote explains the mark compareCostDisplay adds.
const compareEstimateNote = "* includes an estimate from the plugin or the stack state"

func compareCostDisplay(cost float64, estimated bool) string {
	display := FormatOverviewCurrency(cost)
	if estimated {
		display += "*"
	}
	return display
}

// lacksPrice reports a resource the stack has but could not price in full. A
// nil entry is not unpriced: the stack does not have the resource.
func (e *compareSideEntry) lacksPrice() bool {
	return e != nil && (e.unpriced || !e.priced)
}

// CompareStacks compares the costs of two stacks belonging to the same project.
// Resources are paired using history.StacklessURN so only the stack segment is
// ignored while parent chains remain part of the key. Unpriced resources are
// counted and listed separately and are never treated as $0 in the gap.
func CompareStacks(a, b []OverviewRow, opts CompareOptions) (StackComparison, error) {
	stackA := strings.TrimSpace(opts.StackA)
	stackB := strings.TrimSpace(opts.StackB)
	basis, err := validateCompareOptions(stackA, stackB, opts)
	if err != nil {
		return StackComparison{}, err
	}

	projectA, err := detectCompareProject(a, stackA)
	if err != nil {
		return StackComparison{}, err
	}
	projectB, err := detectCompareProject(b, stackB)
	if err != nil {
		return StackComparison{}, err
	}
	if projectA != "" && projectB != "" && projectA != projectB {
		return StackComparison{}, fmt.Errorf(
			"%w: cannot compare stacks from different projects (%q vs %q)",
			ErrCompareValidation, projectA, projectB,
		)
	}
	project := projectA
	if project == "" {
		project = projectB
	}

	mapA, orderA := aggregateCompareSide(a, basis)
	mapB, orderB := aggregateCompareSide(b, basis)

	result := StackComparison{
		Project:  project,
		StackA:   stackA,
		StackB:   stackB,
		Basis:    basis,
		From:     strings.TrimSpace(opts.From),
		To:       strings.TrimSpace(opts.To),
		Paired:   []ComparePairedRow{},
		OnlyInA:  []CompareResourceCost{},
		OnlyInB:  []CompareResourceCost{},
		Unpriced: []CompareUnpricedRow{},
	}

	pairing := comparePairing{result: &result}
	for _, key := range mergeCompareKeys(orderA, orderB) {
		pairing.add(key, mapA[key], mapB[key])
	}

	result.UnpricedTotal = len(result.Unpriced)
	rankAndSharePaired(&result, opts.Threshold, opts.Top)
	sortOnlyInSide(result.OnlyInA)
	sortOnlyInSide(result.OnlyInB)
	pairing.setTotals()
	return result, nil
}

// comparePairing sorts each resource into its list and keeps the totals of the
// priced ones.
type comparePairing struct {
	result         *StackComparison
	totalA, totalB float64
	// estimatedA and estimatedB say a priced resource of that stack is estimated.
	estimatedA, estimatedB bool

	currency string
	mixed    bool
}

// add files one resource. A nil entry is a stack that does not have it.
func (p *comparePairing) add(key string, a, b *compareSideEntry) {
	unpricedA, unpricedB := a.lacksPrice(), b.lacksPrice()
	if unpricedA || unpricedB {
		p.addUnpriced(key, a, b, unpricedA, unpricedB)
		return
	}
	p.estimatedA = p.estimatedA || a != nil && a.estimated
	p.estimatedB = p.estimatedB || b != nil && b.estimated
	switch {
	case b == nil:
		p.totalA += a.cost
		p.result.OnlyInA = append(p.result.OnlyInA, p.oneSided(a))
	case a == nil:
		p.totalB += b.cost
		p.result.OnlyInB = append(p.result.OnlyInB, p.oneSided(b))
	default:
		p.totalA += a.cost
		p.totalB += b.cost
		p.recordCurrency(b.currency)
		delta := b.cost - a.cost
		p.result.Paired = append(p.result.Paired, ComparePairedRow{
			Key:          key,
			URNA:         a.urn,
			URNB:         b.urn,
			Type:         cmp.Or(a.typ, b.typ),
			CostA:        a.cost,
			CostB:        b.cost,
			Delta:        delta,
			CostADisplay: compareCostDisplay(a.cost, a.estimated),
			CostBDisplay: compareCostDisplay(b.cost, b.estimated),
			EstimatedA:   a.estimated,
			EstimatedB:   b.estimated,
			DeltaDisplay: FormatOverviewDelta(delta),
			Currency:     p.recordCurrency(a.currency),
		})
	}
}

func (p *comparePairing) addUnpriced(key string, a, b *compareSideEntry, unpricedA, unpricedB bool) {
	row := CompareUnpricedRow{Key: key, Side: "both"}
	if a != nil {
		row.URNA, row.Type, row.Reason = a.urn, a.typ, a.reason
	}
	if b != nil {
		row.URNB = b.urn
		row.Type = cmp.Or(row.Type, b.typ)
		row.Reason = cmp.Or(row.Reason, b.reason)
	}
	if unpricedA {
		p.result.UnpricedCountA++
	} else {
		row.Side = "b"
	}
	if unpricedB {
		p.result.UnpricedCountB++
	} else {
		row.Side = "a"
	}
	p.result.Unpriced = append(p.result.Unpriced, row)
}

func (p *comparePairing) oneSided(entry *compareSideEntry) CompareResourceCost {
	return CompareResourceCost{
		Key:           entry.key,
		URN:           entry.urn,
		Type:          entry.typ,
		Cost:          entry.cost,
		CostDisplay:   compareCostDisplay(entry.cost, entry.estimated),
		Estimated:     entry.estimated,
		Currency:      p.recordCurrency(entry.currency),
		PricedEntries: entry.count,
	}
}

// recordCurrency returns currency, or the default when it is blank.
func (p *comparePairing) recordCurrency(currency string) string {
	currency = cmp.Or(currency, compareDefaultCurrency)
	p.currency = cmp.Or(p.currency, currency)
	p.mixed = p.mixed || p.currency != currency
	return currency
}

func (p *comparePairing) setTotals() {
	result := p.result
	if p.estimatedA || p.estimatedB {
		result.EstimateNote = compareEstimateNote
	}
	if p.mixed {
		result.CurrencyMixed = true
		result.TotalsWithheld = true
		result.Note = "mixed currencies detected; totals withheld"
		return
	}
	result.Currency = cmp.Or(p.currency, compareDefaultCurrency)
	gap := p.totalB - p.totalA
	result.TotalA, result.TotalB, result.Gap = &p.totalA, &p.totalB, &gap
	result.TotalADisplay = compareCostDisplay(p.totalA, p.estimatedA)
	result.TotalBDisplay = compareCostDisplay(p.totalB, p.estimatedB)
	result.GapDisplay = FormatOverviewDelta(gap)
	result.RatioDisplay = overviewTotalUnavailable
	if p.totalA > 0 {
		ratio := p.totalB / p.totalA
		result.Ratio = &ratio
		result.RatioDisplay = fmt.Sprintf("%.2fx", ratio)
	}
}

func validateCompareOptions(stackA, stackB string, opts CompareOptions) (string, error) {
	if stackA == "" || stackB == "" {
		return "", fmt.Errorf("%w: both stack names are required", ErrCompareValidation)
	}
	if stackA == stackB {
		return "", fmt.Errorf("%w: cannot compare stack %q with itself", ErrCompareValidation, stackA)
	}
	basis := strings.ToLower(strings.TrimSpace(opts.Basis))
	if basis == "" {
		basis = CompareBasisProjected
	}
	if basis != CompareBasisProjected && basis != CompareBasisActual {
		return "", fmt.Errorf("%w: unsupported basis %q (supported: %s, %s)",
			ErrCompareValidation, opts.Basis, CompareBasisProjected, CompareBasisActual)
	}
	if opts.Threshold < 0 || math.IsNaN(opts.Threshold) || math.IsInf(opts.Threshold, 0) {
		return "", fmt.Errorf("%w: threshold must be a finite number >= 0", ErrCompareValidation)
	}
	if opts.Top < 0 {
		return "", fmt.Errorf("%w: top must be >= 0", ErrCompareValidation)
	}
	return basis, nil
}

func detectCompareProject(rows []OverviewRow, stack string) (string, error) {
	project := ""
	for _, row := range rows {
		p := history.ProjectFromURN(row.URN)
		if p == "" {
			continue
		}
		if project == "" {
			project = p
			continue
		}
		if project != p {
			return "", fmt.Errorf(
				"%w: stack %q contains resources from multiple projects (%q and %q)",
				ErrCompareValidation, stack, project, p,
			)
		}
	}
	return project, nil
}

func aggregateCompareSide(rows []OverviewRow, basis string) (map[string]*compareSideEntry, []string) {
	entries := make(map[string]*compareSideEntry, len(rows))
	order := make([]string, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		// A live workload row repeats part of its cluster's own cost.
		if row.ExpansionSource == ExpansionSourceLive {
			continue
		}
		key := history.StacklessURN(row.URN)
		if key == "" {
			key = row.URN
		}
		cost, cur, ok, reason := extractCompareCost(row, basis)
		if !ok && !compareExpectsCost(row, basis) {
			continue
		}
		entry, exists := entries[key]
		if !exists {
			entry = &compareSideEntry{
				key: key,
				urn: row.URN,
				typ: row.Type,
			}
			entries[key] = entry
			order = append(order, key)
		}
		if !ok {
			entry.unpriced = true
			if entry.reason == "" {
				entry.reason = reason
			}
			continue
		}
		entry.priced = true
		entry.cost += cost
		entry.estimated = entry.estimated || basis == CompareBasisActual && row.actualFromEstimate
		entry.count++
		if entry.currency == "" {
			entry.currency = cur
		}
	}
	return entries, order
}

// compareExpectsCost reports whether a row without a cost is an unpriced
// resource, by the rule Overview's coverage uses.
func compareExpectsCost(row *OverviewRow, basis string) bool {
	if basis == CompareBasisActual {
		return row.Status != StatusCreating && !IsPulumiInternalType(row.Type)
	}
	return coverageCounts(row)
}

// extractCompareCost reads the row's cost, or why it has none. Projected is the
// list price for both stacks, whatever basis the row shows.
func extractCompareCost(row *OverviewRow, basis string) (float64, string, bool, string) {
	if basis == CompareBasisActual {
		if row.ActualCost == nil || row.ActualLookupFailed() {
			return 0, "", false, compareErrorReason(row.ActualError, row.Error)
		}
		return row.ActualCost.MTDCost, strings.TrimSpace(row.ActualCost.Currency), true, ""
	}
	cost := row.ListProjectedCost()
	if cost == nil || row.ProjectedLookupFailed() {
		return 0, "", false, cmp.Or(strings.Join(row.Unpriced, "; "), compareErrorReason(row.ProjectedError, row.Error))
	}
	return cost.MonthlyCost, strings.TrimSpace(cost.Currency), true, ""
}

func compareErrorReason(errs ...*OverviewRowError) string {
	for _, err := range errs {
		if err != nil {
			return err.Message
		}
	}
	return ""
}

func mergeCompareKeys(orderA, orderB []string) []string {
	seen := make(map[string]struct{}, len(orderA)+len(orderB))
	keys := make([]string, 0, len(orderA)+len(orderB))
	for _, k := range orderA {
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	for _, k := range orderB {
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	return keys
}

// rankAndSharePaired orders the pairs by how far apart they cost. A share is
// of every difference between the stacks, resources only one of them has
// included, so the pairs of two stacks that differ in both ways end below 100%.
func rankAndSharePaired(result *StackComparison, threshold float64, top int) {
	slices.SortFunc(result.Paired, func(x, y ComparePairedRow) int {
		if c := cmp.Compare(math.Abs(y.Delta), math.Abs(x.Delta)); c != 0 {
			return c
		}
		return cmp.Compare(x.Key, y.Key)
	})

	absTotal := 0.0
	for _, p := range result.Paired {
		absTotal += math.Abs(p.Delta)
	}

	for _, side := range [][]CompareResourceCost{result.OnlyInA, result.OnlyInB} {
		for _, only := range side {
			absTotal += math.Abs(only.Cost)
		}
	}

	cum := 0.0
	for i := range result.Paired {
		if absTotal > 0 {
			share := (math.Abs(result.Paired[i].Delta) / absTotal) * comparePercentScale
			cum += share
			result.Paired[i].SharePercent = share
			result.Paired[i].CumulativeSharePercent = cum
		}
		result.Paired[i].ShareDisplay = fmt.Sprintf("%.1f%%", result.Paired[i].SharePercent)
		result.Paired[i].CumulativeShareDisplay = fmt.Sprintf("%.1f%%", result.Paired[i].CumulativeSharePercent)
	}

	result.PairedTotal = len(result.Paired)
	if threshold > 0 {
		filtered := make([]ComparePairedRow, 0, len(result.Paired))
		for _, p := range result.Paired {
			if math.Abs(p.Delta) >= threshold {
				filtered = append(filtered, p)
			}
		}
		result.Paired = filtered
	}
	if top > 0 && len(result.Paired) > top {
		result.Paired = result.Paired[:top]
		result.PairedTruncated = true
	}
}

func sortOnlyInSide(items []CompareResourceCost) {
	slices.SortFunc(items, func(x, y CompareResourceCost) int {
		if c := cmp.Compare(math.Abs(y.Cost), math.Abs(x.Cost)); c != 0 {
			return c
		}
		return cmp.Compare(x.Key, y.Key)
	})
}
