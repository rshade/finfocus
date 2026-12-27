package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
)

const (
	compareStackArgCount = 2
	compareMinThreshold  = 0
	compareMinTop        = 0
	compareSummaryKind   = "summary"

	// compareStackTimeout ends a comparison whose plugin never answers.
	compareStackTimeout = 5 * time.Minute
)

type costCompareParams struct {
	basis     string
	from      string
	to        string
	threshold float64
	top       int
	output    string
}

type stackCompareLoader func(
	ctx context.Context,
	cmd *cobra.Command,
	stack string,
	params costCompareParams,
	dateRange engine.DateRange,
	cfg *config.Config,
	audit *auditContext,
	stores *sharedStores,
) ([]engine.OverviewRow, error)

// costCompareSource checks and loads the two stacks. Tests replace it.
type costCompareSource struct {
	check func(ctx context.Context, stacks []string) error
	load  stackCompareLoader
}

// NewCostCompareCmd creates `finfocus cost compare <stack-a> <stack-b>`.
func NewCostCompareCmd() *cobra.Command {
	var params costCompareParams

	cmd := &cobra.Command{
		Use:   "compare <stack-a> <stack-b>",
		Short: "Compare the cost of two stacks in the same project",
		Long: `Compare projected monthly costs (or actual costs over a shared window)
between two stacks of the same Pulumi project.

Resources are paired by stack-less URN so only the stack segment is ignored
while component parent chains remain part of the key. Unpriced resources are
counted and listed separately and are never treated as $0 in the gap.

CUM SHARE is the running share of every difference between the stacks,
including resources that only one of them has.

With --basis actual, * marks an amount that includes an estimate from the plugin
or the stack state.`,
		Example: `  finfocus cost compare dev prod
  finfocus cost compare dev prod --top 10 --threshold 5
  finfocus cost compare dev prod --basis actual --from 2026-01-01 --to 2026-02-01
  finfocus cost compare dev prod --output json`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != compareStackArgCount {
				return toValidationError(
					cmd.Context(),
					fmt.Errorf(
						"expected %d stack names (<stack-a> <stack-b>), got %d",
						compareStackArgCount,
						len(args),
					),
				)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCostCompare(cmd, args[0], args[1], params, costCompareSource{
				check: validateCompareStacks, load: loadStackCompareRows,
			})
		},
	}

	cmd.Flags().StringVar(&params.basis, projectedBasisFlag, engine.CompareBasisProjected,
		"Cost basis to compare: projected or actual")
	cmd.Flags().Lookup(projectedBasisFlag).Annotations = map[string][]string{ownBasisAnnotation: {}}
	cmd.Flags().StringVar(&params.from, "from", "",
		"Start date for actual-basis comparison (YYYY-MM-DD or RFC3339)")
	cmd.Flags().StringVar(&params.to, "to", "",
		"End date for actual-basis comparison (YYYY-MM-DD or RFC3339)")
	cmd.Flags().Float64Var(&params.threshold, "threshold", 0,
		"Hide paired resources whose abs(delta) is below this amount")
	cmd.Flags().IntVar(&params.top, "top", 0,
		"Limit the number of ranked paired resources shown (0 = unlimited)")
	cmd.Flags().StringVar(&params.output, "output", outputFormatTable,
		"Output format: table, json, or ndjson")

	return cmd
}

func validateCostCompareInputs(
	ctx context.Context,
	cmd *cobra.Command,
	stackA, stackB string,
	params *costCompareParams,
) (engine.DateRange, error) {
	params.output = resolveOutputFormat(cmd, "output", params.output)
	switch params.output {
	case outputFormatTable, outputFormatJSON, outputFormatNDJSON:
	default:
		return engine.DateRange{}, unsupportedOutputError(ctx, params.output, "table, json, ndjson")
	}

	stackA = strings.TrimSpace(stackA)
	stackB = strings.TrimSpace(stackB)
	if stackA == "" || stackB == "" {
		return engine.DateRange{}, toValidationError(ctx, errors.New("both stack names are required"))
	}
	if sameStackName(stackA, stackB) {
		return engine.DateRange{}, toValidationError(ctx, fmt.Errorf("cannot compare stack %q with itself", stackA))
	}

	basis := strings.ToLower(strings.TrimSpace(params.basis))
	if basis == "" {
		basis = engine.CompareBasisProjected
	}
	if basis != engine.CompareBasisProjected && basis != engine.CompareBasisActual {
		return engine.DateRange{}, toValidationError(
			ctx,
			fmt.Errorf("unsupported basis %q (supported: %s, %s)",
				params.basis, engine.CompareBasisProjected, engine.CompareBasisActual),
		)
	}
	params.basis = basis

	if params.threshold < compareMinThreshold || math.IsNaN(params.threshold) || math.IsInf(params.threshold, 0) {
		return engine.DateRange{}, toValidationError(ctx, errors.New("--threshold must be a finite number >= 0"))
	}
	if params.top < compareMinTop {
		return engine.DateRange{}, toValidationError(ctx, errors.New("--top must be >= 0"))
	}

	if params.basis != engine.CompareBasisActual && (params.from != "" || params.to != "") {
		return engine.DateRange{}, toValidationError(ctx, errors.New("--from and --to need --basis actual"))
	}
	dateRange, err := resolveOverviewDateRange(params.from, params.to, time.Now())
	if err != nil {
		return engine.DateRange{}, toValidationError(ctx, fmt.Errorf("invalid date range: %w", err))
	}
	return dateRange, nil
}

// sameStackName reports whether a and b name one stack of the project, when one
// of them is qualified: dev, org/dev, and org/project/dev.
func sameStackName(a, b string) bool {
	a, b = withoutProject(a), withoutProject(b)
	return a == b || strings.HasSuffix(a, "/"+b) || strings.HasSuffix(b, "/"+a)
}

// withoutProject shortens org/project/stack to org/stack. Both stacks belong to
// one project, so its name tells nothing apart.
func withoutProject(stack string) string {
	org, rest, _ := strings.Cut(stack, "/")
	if _, name, qualified := strings.Cut(rest, "/"); qualified {
		return org + "/" + name
	}
	return stack
}

// validateCompareStacks requires a Pulumi project that has both stacks. A
// Terraform root has one deployment, which would be compared with itself.
func validateCompareStacks(ctx context.Context, stacks []string) error {
	return validateProjectStacks(ctx, stacks,
		errors.New("cost compare needs a Pulumi project directory: it compares two stacks of one project"))
}

func runCostCompare(
	cmd *cobra.Command,
	stackA, stackB string,
	params costCompareParams,
	source costCompareSource,
) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	stackA = strings.TrimSpace(stackA)
	stackB = strings.TrimSpace(stackB)

	dateRange, err := validateCostCompareInputs(ctx, cmd, stackA, stackB, &params)
	if err != nil {
		return err
	}

	if err = source.check(ctx, []string{stackA, stackB}); err != nil {
		return err
	}

	cfg := config.GetGlobalConfig()
	audit := newAuditContext(ctx, "cost compare", map[string]string{
		"stack_a": stackA,
		"stack_b": stackB,
		"basis":   params.basis,
		"output":  params.output,
	})
	stores := openSharedStores(ctx, cmd, cfg)
	defer stores.Close(ctx)

	pool := pluginhost.NewPool(ctx)
	defer pool.Close()
	stackCtx := pluginhost.WithPool(ctx, pool)

	rowsA, err := source.load(stackCtx, cmd, stackA, params, dateRange, cfg, audit, stores)
	if err != nil {
		return fmt.Errorf("loading stack %q: %w", stackA, err)
	}
	rowsB, err := source.load(stackCtx, cmd, stackB, params, dateRange, cfg, audit, stores)
	if err != nil {
		return fmt.Errorf("loading stack %q: %w", stackB, err)
	}

	opts := engine.CompareOptions{
		StackA:    stackA,
		StackB:    stackB,
		Basis:     params.basis,
		Threshold: params.threshold,
		Top:       params.top,
	}
	if params.basis == engine.CompareBasisActual {
		opts.From = dateRange.Start.Format(time.RFC3339)
		opts.To = dateRange.End.Format(time.RFC3339)
	}
	comparison, err := engine.CompareStacks(rowsA, rowsB, opts)
	if err != nil {
		if errors.Is(err, engine.ErrCompareValidation) {
			return toValidationError(ctx, err)
		}
		return err
	}

	return renderCostCompare(cmd, params.output, comparison)
}

func loadStackCompareRows(
	ctx context.Context,
	cmd *cobra.Command,
	stack string,
	params costCompareParams,
	dateRange engine.DateRange,
	cfg *config.Config,
	audit *auditContext,
	stores *sharedStores,
) ([]engine.OverviewRow, error) {
	if root, ok := esc.SourceFromContext(ctx); ok && root != nil {
		project, err := DetectProjectSource(".")
		if err != nil {
			return nil, fmt.Errorf("finding the project for stack credentials: %w", err)
		}
		ctx = esc.WithSource(ctx, stackESCSource(ctx, root, project.Dir, stack))
	}
	ovParams := overviewParams{
		stack:     stack,
		stateOnly: true,
		fromStr:   params.from,
		toStr:     params.to,
		cfg:       cfg,
	}
	pipe := newOverviewPipeline(overviewPipelineConfig{
		cmd:       cmd,
		params:    ovParams,
		dateRange: dateRange,
		audit:     audit,
		loader:    plainOverviewLoader,
		stores:    stores,
	})
	ctx, cancel := context.WithTimeout(ctx, compareStackTimeout)
	defer cancel()
	runErr := pipe.Run(ctx)
	// A run that fails after plugins opened still has a cleanup to call.
	if cleanup := pipe.Cleanup(); cleanup != nil {
		defer cleanup()
	}
	// Pricing stops at the deadline and leaves its remaining rows without a cost.
	if runErr = cmp.Or(runErr, ctx.Err()); runErr != nil {
		return nil, runErr
	}
	return pipe.Result().Rows, nil
}

func renderCostCompare(cmd *cobra.Command, format string, comparison engine.StackComparison) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(cmd, comparison)
	case outputFormatNDJSON:
		return writeCostCompareNDJSON(cmd.OutOrStdout(), comparison)
	default:
		return writeCostCompareTable(cmd.OutOrStdout(), comparison)
	}
}

type compareNDJSONLine struct {
	Kind string `json:"kind"`
	Data any    `json:"data"`
}

func writeCostCompareNDJSON(w io.Writer, c engine.StackComparison) error {
	enc := json.NewEncoder(w)
	summary := struct {
		Project         string   `json:"project,omitempty"`
		StackA          string   `json:"stackA"`
		StackB          string   `json:"stackB"`
		Basis           string   `json:"basis"`
		From            string   `json:"from,omitempty"`
		To              string   `json:"to,omitempty"`
		Currency        string   `json:"currency,omitempty"`
		CurrencyMixed   bool     `json:"currencyMixed,omitempty"`
		TotalsWithheld  bool     `json:"totalsWithheld,omitempty"`
		Note            string   `json:"note,omitempty"`
		EstimateNote    string   `json:"estimateNote,omitempty"`
		TotalA          *float64 `json:"totalA,omitempty"`
		TotalB          *float64 `json:"totalB,omitempty"`
		Gap             *float64 `json:"gap,omitempty"`
		Ratio           *float64 `json:"ratio,omitempty"`
		TotalADisplay   string   `json:"totalADisplay,omitempty"`
		TotalBDisplay   string   `json:"totalBDisplay,omitempty"`
		GapDisplay      string   `json:"gapDisplay,omitempty"`
		RatioDisplay    string   `json:"ratioDisplay,omitempty"`
		PairedTotal     int      `json:"pairedTotal"`
		PairedTruncated bool     `json:"pairedTruncated,omitempty"`
		OnlyInACount    int      `json:"onlyInACount"`
		OnlyInBCount    int      `json:"onlyInBCount"`
		UnpricedCountA  int      `json:"unpricedCountA"`
		UnpricedCountB  int      `json:"unpricedCountB"`
		UnpricedTotal   int      `json:"unpricedTotal"`
	}{
		Project:         c.Project,
		StackA:          c.StackA,
		StackB:          c.StackB,
		Basis:           c.Basis,
		From:            c.From,
		To:              c.To,
		Currency:        c.Currency,
		CurrencyMixed:   c.CurrencyMixed,
		TotalsWithheld:  c.TotalsWithheld,
		Note:            c.Note,
		EstimateNote:    c.EstimateNote,
		TotalA:          c.TotalA,
		TotalB:          c.TotalB,
		Gap:             c.Gap,
		Ratio:           c.Ratio,
		TotalADisplay:   c.TotalADisplay,
		TotalBDisplay:   c.TotalBDisplay,
		GapDisplay:      c.GapDisplay,
		RatioDisplay:    c.RatioDisplay,
		PairedTotal:     c.PairedTotal,
		PairedTruncated: c.PairedTruncated,
		OnlyInACount:    len(c.OnlyInA),
		OnlyInBCount:    len(c.OnlyInB),
		UnpricedCountA:  c.UnpricedCountA,
		UnpricedCountB:  c.UnpricedCountB,
		UnpricedTotal:   c.UnpricedTotal,
	}
	if err := enc.Encode(compareNDJSONLine{Kind: compareSummaryKind, Data: summary}); err != nil {
		return fmt.Errorf("encoding compare summary: %w", err)
	}
	for _, row := range c.Paired {
		if err := enc.Encode(compareNDJSONLine{Kind: "paired", Data: row}); err != nil {
			return fmt.Errorf("encoding paired row: %w", err)
		}
	}
	for _, row := range c.OnlyInA {
		if err := enc.Encode(compareNDJSONLine{Kind: "only_in_a", Data: row}); err != nil {
			return fmt.Errorf("encoding only-in-a row: %w", err)
		}
	}
	for _, row := range c.OnlyInB {
		if err := enc.Encode(compareNDJSONLine{Kind: "only_in_b", Data: row}); err != nil {
			return fmt.Errorf("encoding only-in-b row: %w", err)
		}
	}
	for _, row := range c.Unpriced {
		if err := enc.Encode(compareNDJSONLine{Kind: "unpriced", Data: row}); err != nil {
			return fmt.Errorf("encoding unpriced row: %w", err)
		}
	}
	return nil
}

func writeCostCompareTable(w io.Writer, c engine.StackComparison) error {
	var out strings.Builder
	writeCompareSummary(&out, c)
	writeComparePaired(&out, c)
	writeCompareOnlyIn(&out, c.StackA, c.OnlyInA)
	writeCompareOnlyIn(&out, c.StackB, c.OnlyInB)
	writeCompareUnpriced(&out, c)
	if c.EstimateNote != "" {
		fmt.Fprintf(&out, "\n%s\n", c.EstimateNote)
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func writeCompareSummary(w io.Writer, c engine.StackComparison) {
	project := ""
	if c.Project != "" {
		project = " [" + c.Project + "]"
	}
	fmt.Fprintf(w, "Stack comparison%s: %s vs %s (%s)\n", project, c.StackA, c.StackB, c.Basis)
	if c.From != "" {
		fmt.Fprintf(w, "Window: %s -> %s\n", c.From, c.To)
	}
	if c.TotalsWithheld {
		fmt.Fprintf(w, "Totals withheld: %s\n", c.Note)
		return
	}
	fmt.Fprintf(w, "%s: %s %s  |  %s: %s %s  |  Gap: %s %s  |  Ratio: %s\n",
		c.StackA, c.TotalADisplay, c.Currency,
		c.StackB, c.TotalBDisplay, c.Currency,
		c.GapDisplay, c.Currency,
		c.RatioDisplay)
}

func writeComparePaired(w io.Writer, c engine.StackComparison) {
	if c.PairedTotal == 0 {
		return
	}
	fmt.Fprintf(w, "\nPaired resources, largest difference first (showing %d of %d):\n", len(c.Paired), c.PairedTotal)
	if len(c.Paired) == 0 {
		return
	}
	table := tabwriter.NewWriter(w, 0, 0, tabPadding, ' ', 0)
	fmt.Fprintf(table, "  RESOURCE\t%s\t%s\tDELTA\tCUM SHARE\n", c.StackA, c.StackB)
	for _, row := range c.Paired {
		fmt.Fprintf(table, "  %s\t%s\t%s\t%s\t%s\n", compareResourceLabel(row.Key, c.Project),
			row.CostADisplay, row.CostBDisplay, row.DeltaDisplay, row.CumulativeShareDisplay)
	}
	_ = table.Flush()
}

func writeCompareOnlyIn(w io.Writer, stack string, rows []engine.CompareResourceCost) {
	if len(rows) == 0 {
		return
	}
	fmt.Fprintf(w, "\nOnly in %s (%d):\n", stack, len(rows))
	table := tabwriter.NewWriter(w, 0, 0, tabPadding, ' ', 0)
	for _, row := range rows {
		fmt.Fprintf(
			table,
			"  %s\t%s\n",
			compareResourceLabel(row.Key, history.ProjectFromURN(row.URN)),
			row.CostDisplay,
		)
	}
	_ = table.Flush()
}

func writeCompareUnpriced(w io.Writer, c engine.StackComparison) {
	if c.UnpricedTotal == 0 {
		return
	}
	fmt.Fprintf(w, "\nUnpriced (excluded from gap): %d total (%s: %d, %s: %d)\n",
		c.UnpricedTotal, c.StackA, c.UnpricedCountA, c.StackB, c.UnpricedCountB)
	sides := map[string]string{"a": c.StackA, "b": c.StackB, "both": "both"}
	for _, row := range c.Unpriced {
		fmt.Fprintf(w, "  %s [%s]\n", compareResourceLabel(row.Key, c.Project), sides[row.Side])
	}
}

// compareResourceLabel drops the parts of the pairing key every row shares.
func compareResourceLabel(key, project string) string {
	if _, label, ok := strings.Cut(key, "::"+project+"::"); ok && project != "" {
		return label
	}
	return key
}
