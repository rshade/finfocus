package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/cloudhistory"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/resourcetype"
	"github.com/rshade/finfocus/internal/stackload"
)

const (
	filterKeyValueParts = 2   // For "key=value" pairs
	maxDateRangeDays    = 366 // Maximum date range (1 year + 1 day for leap years)
	maxPastYears        = 5   // Maximum years in the past allowed
	hoursPerDay         = 24  // Hours in a day for date calculations
)

// costActualParams holds the parameters for the actual cost command execution.
type costActualParams struct {
	planPath           string // Path to Pulumi preview JSON (mutually exclusive with statePath)
	statePath          string // Path to Pulumi state JSON (mutually exclusive with planPath)
	terraformState     string // Path to Terraform state file (mutually exclusive with planPath/statePath)
	estimateConfidence bool   // Show confidence level for cost estimates
	showConfidence     bool   // Add a confidence column to table output
	showBreakdown      bool   // Show per-component cost sub-rows in table output
	fallbackEstimate   bool   // Include $0 placeholders for resources with no plugin data
	adapter            string
	output             string
	fromStr            string
	toStr              string
	groupBy            string
	filter             []string
	jobs               int
	verbose            bool
	billedOnly         bool // --basis billed; list and an absent flag stay calculated
}

// defaultToNow returns s if non-empty, otherwise returns the current time in RFC3339 format.
func defaultToNow(s string) string {
	if s == "" {
		return time.Now().Format(time.RFC3339)
	}
	return s
}

// actualBasisHelp is the --basis usage on cost actual. It is not the projected
// basis help: list here keeps the calculated actual total.
const actualBasisHelp = "Cost basis: list (default) or billed"

const costActualLong = `Fetch actual historical costs for resources from cloud provider billing APIs,
or estimate costs from Pulumi state file timestamps.

When --pulumi-json and --pulumi-state are both omitted, finfocus automatically
detects the Pulumi project in the current directory and runs 'pulumi stack export'
to generate the input. The --from date is auto-detected from the earliest Created
timestamp, and --stack can be used to target a specific stack.

When using --pulumi-state, costs are estimated based on resource runtime calculated
from the Created timestamp. The --from date is auto-detected from the earliest
timestamp if not provided.

A bill can take up to 48 hours to post. When a plugin marks its daily costs as
billed, cost after the last UTC midnight at least 48 hours before now is
calculated from the billed rate, and a warning names the last billed day. Use
--basis billed for only the cost a plugin marks as billed. The
cost.projected.basis setting doesn't apply to this command.`

// NewCostActualCmd creates the "actual" subcommand for fetching actual historical costs.
//
// The command retrieves historical costs from cloud provider billing APIs or estimates
// costs based on Pulumi preview JSON or Pulumi state timestamps. When neither
// --pulumi-json nor --pulumi-state is provided the current Pulumi project is
// auto-detected and `pulumi stack export` is used; in that mode the --from date is
// auto-detected from the earliest resource Created timestamp. Common flags registered
// include --pulumi-json, --pulumi-state, --from, --to, --adapter, --output, --group-by,
// --estimate-confidence, --show-confidence, --show-breakdown, --fallback-estimate,
// --filter, and --jobs. --show-confidence and --show-breakdown change table output
// only. --estimate-confidence still controls the plugin request and JSON/NDJSON
// confidence field. Validation of flag combinations is performed by executeCostActual.
func NewCostActualCmd() *cobra.Command {
	var params costActualParams

	cmd := &cobra.Command{
		Use:   "actual",
		Short: "Fetch actual historical costs",
		Long:  costActualLong,
		Example: `  # Auto-detect from Pulumi project (dates auto-detected from state)
  finfocus cost actual

  # Auto-detect with specific stack
  finfocus cost actual --stack production

  # Get costs for the last 7 days (to defaults to now)
  finfocus cost actual --pulumi-json plan.json --from 2025-01-07

  # Get costs for a specific date range
  finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --to 2025-01-31

  # Estimate costs from Pulumi state (--from auto-detected from timestamps)
  finfocus cost actual --pulumi-state state.json

  # Estimate costs from state with explicit date range
  finfocus cost actual --pulumi-state state.json --from 2025-01-01 --to 2025-01-31

  # Group costs by resource type
  finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by type

  # Daily cross-provider aggregation table
  finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --to 2025-01-07 --group-by daily

  # Monthly cross-provider aggregation table
  finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --to 2025-03-31 --group-by monthly

  # Output as JSON with grouping by provider
  finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --output json --group-by provider

  # Show confidence levels for cost estimates (useful for imported resources)
  finfocus cost actual --pulumi-state state.json --estimate-confidence`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			run := params
			output, err := resolvedCommandOutput(cmd, params.output)
			if err != nil {
				return err
			}
			run.output = output
			defer pricingUpdates(cmd)()
			return executeCostActual(cmd, run)
		},
	}

	cmd.Flags().
		StringVar(&params.planPath, "pulumi-json", "", "Path to Pulumi preview JSON output")
	cmd.Flags().
		StringVar(&params.statePath, "pulumi-state", "", "Path to Pulumi state JSON from 'pulumi stack export'")
	cmd.Flags().
		StringVar(&params.terraformState, "terraform-state", "", "Path to a Terraform state file (mutually exclusive with --pulumi-json/--pulumi-state)")
	cmd.Flags().StringVar(
		&params.fromStr, "from", "", "Start date (YYYY-MM-DD or RFC3339, auto-detected with --pulumi-state)",
	)
	cmd.Flags().StringVar(&params.toStr, "to", "",
		"End date (YYYY-MM-DD or RFC3339) (defaults to now)")
	cmd.Flags().String(projectedBasisFlag, "", actualBasisHelp)
	cmd.Flags().StringVar(&params.adapter, "adapter", "", "Use only the specified adapter plugin")

	cmd.Flags().StringVar(&params.output, "output", "",
		"Output format: table, json, or ndjson (default from output.default_format, else table)")
	cmd.Flags().
		StringVar(&params.groupBy, "group-by", "", "Group results by: resource, type, provider, date, daily, monthly, or filter by tag:key=value")
	cmd.Flags().BoolVar(
		&params.estimateConfidence,
		"estimate-confidence",
		false,
		"Show confidence level for cost estimates",
	)
	cmd.Flags().BoolVar(&params.showConfidence, "show-confidence", false,
		"Add a confidence column to table output")
	cmd.Flags().BoolVar(&params.showBreakdown, "show-breakdown", false,
		"Show per-component cost sub-rows in table output")
	cmd.Flags().BoolVar(
		&params.fallbackEstimate,
		"fallback-estimate",
		false,
		"Include $0 placeholder results for resources with no plugin cost data",
	)
	cmd.Flags().StringArrayVar(&params.filter, "filter", []string{},
		"Resource filter expressions (e.g., 'type=aws:ec2/instance', 'tag:env=prod')")
	cmd.Flags().IntVarP(&params.jobs, "jobs", "j", 0,
		"Number of parallel workers (0 = auto based on CPU count)")
	cmd.Flags().BoolVar(&params.verbose, "verbose", false, "Print Cloud history import counters to stderr")
	addAccessibilityFlags(cmd)

	// Note: --pulumi-json and --from are no longer required - validation is done in executeCostActual

	return cmd
}

// executeCostActual orchestrates the "actual" cost workflow: it validates input flags,
// loads and filters resources, resolves the time range, opens adapter plugins, fetches
// historical costs via the engine, merges recommendations, renders output, evaluates
// budget status, and records audit information. It returns an error when any step fails
// (flag validation, resource loading, time parsing, plugin initialization, cost retrieval,
// rendering, or budget evaluation) and nil on success.
func executeCostActual(cmd *cobra.Command, params costActualParams) error {
	ctx := actualHistoryContext(cmd)
	log := logging.FromContext(ctx)

	if err := validateActualParams(params); err != nil {
		return toValidationError(ctx, err)
	}
	if err := rejectBadAutoInstall(ctx, cmd); err != nil {
		return err
	}
	billedOnly, basisErr := actualBilledOnly(cmd)
	if basisErr != nil {
		return toValidationError(ctx, basisErr)
	}
	params.billedOnly = billedOnly

	log.Debug().Ctx(ctx).Str("operation", "cost_actual").
		Str("plan_path", params.planPath).Str("state_path", params.statePath).
		Str("from", params.fromStr).Str("to", params.toStr).Str("group_by", params.groupBy).
		Msg("starting actual cost calculation")

	audit := newAuditContext(ctx, "cost actual", buildActualAuditParams(params))

	resources, err := loadActualResources(ctx, cmd, params, audit)
	if err != nil {
		return wrapActualLoadError(ctx, params, err)
	}
	if installErr := installActualPlan(ctx, cmd, params.adapter, resources); installErr != nil {
		return installErr
	}

	clients, cleanup, err := openPlugins(ctx, params.adapter, audit)
	if err != nil {
		return err
	}
	defer cleanup()

	warnNoTypeResolvingPlugin(cmd, params.terraformState, clients, resources)

	eng, historyStore, cacheStore, combinedCleanup, historyErr := newActualEngineWithHistory(ctx, cmd, clients)
	defer combinedCleanup()
	eng = eng.WithJobs(params.jobs)

	// Decide once, before anything is written: an input for another stack must
	// not be recorded under, or enriched from, the selected stack's history.
	otherStack := inputBelongsToOtherStack(ctx, cmd, historyStore, resources)
	if !otherStack {
		recordDescriptorHistory(ctx, historyStore, resources)
	}

	window := actualWindow{
		params: params, base: resources, historyStore: historyStore, skipHistory: otherStack,
		clients: clients, cacheStore: cacheStore,
	}
	resources, request, historyImport, err := actualCostQuery(ctx, cmd, audit, window, historyErr)
	if err != nil {
		return err
	}
	ctx, fetches := collectActualFetches(ctx)
	defer newBilledDaySaver(cmd, stackFlagName(cmd), params.terraformState).save(ctx, fetches)
	start := time.Now()
	resultWithErrors, err := eng.GetActualCostWithOptionsAndErrors(ctx, request)
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Msg("failed to fetch actual costs")
		audit.logFailure(ctx, err)
		return fmt.Errorf("fetching actual costs: %w", err)
	}

	fetchAndMergeRecommendations(ctx, eng, resources, resultWithErrors.Results)
	markHistoryImportStatus(cmd, resultWithErrors, historyImport)

	if renderErr := RenderActualCostOutput(
		ctx, cmd, params.output, resultWithErrors, request.GroupBy,
		params.estimateConfidence, params.showBreakdown, params.showConfidence,
	); renderErr != nil {
		return renderErr
	}

	printTimingOutput(cmd, start, len(resources), params.output)

	log.Info().Ctx(ctx).Str("operation", "cost_actual").Int("result_count", len(resultWithErrors.Results)).
		Dur("duration_ms", time.Since(audit.start)).Msg("actual cost calculation complete")

	return finishActualBudget(ctx, cmd, params, audit, eng, window, request, resultWithErrors)
}

func installActualPlan(
	ctx context.Context, cmd *cobra.Command, adapter string, resources []engine.ResourceDescriptor,
) error {
	_, err := installPlanPlugins(ctx, cmd, adapter, providersFromDescriptors(resources), nil)
	return err
}

func finishActualBudget(
	ctx context.Context,
	cmd *cobra.Command,
	params costActualParams,
	audit *auditContext,
	eng *engine.Engine,
	window actualWindow,
	request engine.ActualCostRequest,
	result *engine.CostResultWithErrors,
) error {
	spend, spendErr := actualBudgetSpend(
		ctx, cmd, eng, window, request, result.Results, len(result.Errors),
	)
	if spendErr != nil {
		audit.logFailure(ctx, spendErr)
		return toAxExitError(ctx, checkBudgetExit(cmd, nil, spendErr))
	}
	if budgetErr := evaluateBudgetStatusForOutput(
		cmd, spend, params.output, storedBudgetFlagOverrides(cmd),
	); budgetErr != nil {
		audit.logFailure(ctx, budgetErr)
		return toAxExitError(ctx, budgetErr)
	}
	audit.logSuccess(ctx, len(result.Results), sumTotalCosts(result.Results))
	return nil
}

// ParseTimeRange parses the provided from and to date strings into time values and validates that the range is chronological.
//
// ParseTimeRange accepts two date strings, parses each into a [time.Time], and ensures the 'to' time is after the 'from' time.
// It returns the parsed from and to times on success. If either date cannot be parsed or if the 'to' time is not after
// the 'from' time, an error is returned describing the failure.
// Additionally validates that the date range does not exceed maximum limits.
func ParseTimeRange(fromStr, toStr string) (time.Time, time.Time, error) {
	from, err := ParseTime(fromStr)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("parsing 'from' date: %w", err)
	}

	to, err := ParseTime(toStr)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("parsing 'to' date: %w", err)
	}

	if !to.After(from) {
		return time.Time{}, time.Time{}, errors.New("'to' date must be after 'from' date")
	}

	// Validate date range is within acceptable limits
	if rangeErr := ValidateDateRange(from, to); rangeErr != nil {
		return time.Time{}, time.Time{}, rangeErr
	}

	return from, to, nil
}

// ParseTime parses str as a date in either "YYYY-MM-DD" or RFC3339 format.
// It validates that the parsed time is not in the future and is not more than maxPastYears years in the past.
func ParseTime(str string) (time.Time, error) {
	layouts := []string{
		"2006-01-02",
		time.RFC3339,
	}

	var parsedTime time.Time
	var parseErr error
	parsed := false

	for _, layout := range layouts {
		t, err := time.Parse(layout, str)
		if err == nil {
			parsedTime = t
			parsed = true
			break
		}
		parseErr = err
	}

	if !parsed {
		return time.Time{}, fmt.Errorf(
			"unable to parse date: %s (use YYYY-MM-DD or RFC3339): %w",
			str,
			parseErr,
		)
	}

	// Validate: date cannot be in the future
	now := time.Now()
	if parsedTime.After(now) {
		return time.Time{}, fmt.Errorf("date cannot be in the future: %s", str)
	}

	// Validate: date cannot be more than maxPastYears years in the past
	oldestAllowed := now.AddDate(-maxPastYears, 0, 0)
	if parsedTime.Before(oldestAllowed) {
		return time.Time{}, fmt.Errorf(
			"date too far in past: %s (max %d years ago)",
			str,
			maxPastYears,
		)
	}

	return parsedTime, nil
}

// ValidateDateRange validates that the date range is within acceptable limits.
// Returns an error if the range exceeds maxDateRangeDays (approximately 1 year).
func ValidateDateRange(from, to time.Time) error {
	days := int(to.Sub(from).Hours() / hoursPerDay)
	if days > maxDateRangeDays {
		return fmt.Errorf("date range too large: %d days (max %d days / ~1 year). "+
			"Tip: Use --group-by monthly to analyze longer periods efficiently", days, maxDateRangeDays)
	}
	return nil
}

// parseTagFilter parses a group-by specifier for a tag filter and returns the parsed tags and the resulting groupBy.
// If groupBy is of the form "tag:key=value", it returns a map containing {key: value} and an empty actualGroupBy.
func parseTagFilter(groupBy string) (map[string]string, string) {
	if tag, ok := strings.CutPrefix(groupBy, "tag:"); ok {
		if tags, err := engine.ParseActualTagFilter(tag); err == nil {
			return tags, ""
		}
	}
	return map[string]string{}, groupBy
}

// renderActualCostOutput renders actual cost results to writer using the specified outputFormat.
// Time-based grouping aggregates the per-resource rows. Other groupings are
// applied here. The estimateConfidence flag controls whether confidence values
// are included in non-aggregated output.
//
// Parameters:
//   - writer: destination for rendered output.
//   - outputFormat: format to render results in (table, json, ndjson, etc.).
//   - results: slice of cost results to render or aggregate.
//   - actualGroupBy: grouping spec; time-based values trigger cross-provider aggregation.
//   - estimateConfidence: include confidence levels in the rendered output when applicable.
//
// Returns an error if aggregation or rendering fails.
func renderActualCostOutput(
	writer io.Writer,
	outputFormat engine.OutputFormat,
	results []engine.CostResult,
	actualGroupBy string,
	estimateConfidence bool,
) error {
	// Check if we need cross-provider aggregation
	groupByType := engine.GroupBy(actualGroupBy)
	if groupByType.IsTimeBasedGrouping() {
		// Nothing deployed (a first deploy) has no periods, as the web Cost view shows.
		aggregations := []engine.CrossProviderAggregation{}
		if len(results) > 0 {
			var err error
			aggregations, err = engine.CreateCrossProviderAggregation(results, groupByType)
			if err != nil {
				return fmt.Errorf("creating cross-provider aggregation: %w", err)
			}
		}
		return engine.RenderCrossProviderAggregation(
			writer,
			outputFormat,
			aggregations,
			groupByType,
		)
	}

	listed := engine.DisplayActualResults(results, groupByType)
	return engine.RenderActualCostResults(writer, outputFormat, listed, estimateConfidence)
}

// validateActualParams validates all parameters for the actual cost command.
func validateActualParams(params costActualParams) error {
	if params.jobs < 0 {
		return fmt.Errorf("--jobs must be non-negative, got %d", params.jobs)
	}
	if _, group := parseTagFilter(params.groupBy); !engine.GroupBy(group).IsValid() {
		return fmt.Errorf("invalid --group-by value %q", params.groupBy)
	}
	if !isValidOutputFormat(engine.OutputFormat(config.GetOutputFormat(params.output))) {
		return fmt.Errorf("unsupported output format: %s (supported: table, json, ndjson)", params.output)
	}
	return validateActualInputFlags(params)
}

// validateActualInputFlags validates the combinations of CLI input flags used by the
// "actual" cost command, ensuring mutual exclusivity and required options.
//
// Returns an error if more than one of --pulumi-json, --pulumi-state, and
// --terraform-state is provided at the same time, if --pulumi-json is supplied
// without an explicit --from date, or if --terraform-state is supplied without
// --from (Terraform state carries no timestamps to auto-detect it from). When
// no input flag is provided, auto-detection is permitted and --from is optional.
func validateActualInputFlags(params costActualParams) error {
	hasPlan := params.planPath != ""
	hasState := params.statePath != ""
	hasTerraform := params.terraformState != ""

	// Check mutual exclusivity
	inputCount := 0
	for _, set := range []bool{hasPlan, hasState, hasTerraform} {
		if set {
			inputCount++
		}
	}
	if inputCount > 1 {
		return errors.New(
			"--pulumi-json, --pulumi-state, and --terraform-state are mutually exclusive; use only one")
	}

	// When using --pulumi-json, --from is required
	if hasPlan && params.fromStr == "" {
		return errors.New("--from is required when using --pulumi-json")
	}

	// Terraform state carries no timestamps, so --from cannot be auto-detected
	if hasTerraform && params.fromStr == "" {
		return errors.New("--from is required when using --terraform-state")
	}

	// Neither provided is valid: auto-detection will be attempted
	// When using --pulumi-state or auto-detection, --from is optional (auto-detected from timestamps)

	return nil
}

// loadResourcesFromState loads resources from a Pulumi state file (from `pulumi stack export`).
// It parses the state JSON and maps custom resources to ResourceDescriptors.
func loadResourcesFromState(
	ctx context.Context,
	statePath string,
	audit *auditContext,
) ([]engine.ResourceDescriptor, error) {
	snapshot, err := stackload.LoadState(ctx, stackload.Source{StatePath: statePath})
	if err != nil {
		audit.logFailure(ctx, err)
		return nil, fmt.Errorf("loading Pulumi state: %w", err)
	}
	return snapshot.DeployedDescriptors(), nil
}

// buildActualAuditParams constructs a map of audit parameters from the provided costActualParams.
// The returned map always contains the keys "from", "to", "adapter", "output", "group_by",
// "estimate_confidence", and "fallback_estimate". If present in the params, "plan_path" and
// "state_path" are added to the map. The values are stringified suitable for audit logging.
func buildActualAuditParams(params costActualParams) map[string]string {
	auditParams := map[string]string{
		"from":                params.fromStr,
		"to":                  params.toStr,
		"adapter":             params.adapter,
		auditKeyOutput:        params.output,
		"group_by":            params.groupBy,
		"estimate_confidence": strconv.FormatBool(params.estimateConfidence),
		"fallback_estimate":   strconv.FormatBool(params.fallbackEstimate),
	}
	if params.planPath != "" {
		auditParams["plan_path"] = params.planPath
	}
	if params.statePath != "" {
		auditParams["state_path"] = params.statePath
	}
	return auditParams
}

// loadActualResources loads resource descriptors for the actual-cost command.
// It chooses the source based on params:
//   - If params.terraformState is set, it loads and maps resources from the given Terraform state file.
//   - If params.statePath is set, it loads resources from the given Pulumi state file.
//   - If params.planPath is set, it loads the plan through the shared stack loader: the deployed
//     resources when the surrounding project's state can be read, otherwise the plan's resources.
//   - Otherwise it auto-detects resources from the current Pulumi project, using the value of the command's --stack flag.
//
// Parameters:
//   - ctx: request context used for logging and cancellation.
//   - cmd: the cobra command used to read the --stack flag when auto-detecting.
//   - params: command parameters that determine which source to use (planPath, statePath).
//   - audit: audit context to record failures when loading or mapping resources.
//
// Returns:
//   - a slice of engine.ResourceDescriptor on success.
//   - a non-nil error if loading or mapping fails, if reading the --stack flag fails, or if auto-detection cannot resolve resources.
func loadActualResources(
	ctx context.Context,
	cmd *cobra.Command,
	params costActualParams,
	audit *auditContext,
) ([]engine.ResourceDescriptor, error) {
	log := logging.FromContext(ctx)

	if params.terraformState != "" {
		return loadAndMapTerraformResources(ctx, params.terraformState, audit)
	}

	if params.statePath != "" {
		return loadResourcesFromState(ctx, params.statePath, audit)
	}

	if params.planPath != "" {
		src, err := buildStackSource(ctx, cmd, params.planPath, "")
		if err == nil {
			var snapshot *stackload.Snapshot
			if snapshot, err = stackload.Load(ctx, src); err == nil {
				return snapshot.ActualDescriptors(), nil
			}
		}
		log.Error().Ctx(ctx).Err(err).Str("plan_path", params.planPath).
			Msg("failed to load Pulumi plan")
		audit.logFailure(ctx, err)
		return nil, err
	}

	// Auto-detect from Pulumi project (neither --pulumi-json nor --pulumi-state provided)
	source, detectErr := DetectProjectSource(".")
	if detectErr != nil {
		return nil, fmt.Errorf("find pulumi project: %w", detectErr)
	}
	if source.Kind == ProjectKindTerraform {
		return nil, errTerraformActual
	}
	stackFlag, err := cmd.Flags().GetString("stack")
	if err != nil {
		return nil, fmt.Errorf("reading --stack flag: %w", err)
	}
	return resolveResourcesFromPulumi(ctx, stackFlag)
}

// resolveFromDate determines the RFC3339-formatted start date ("from") to use for the actual cost
// calculation.
//
// If params.fromStr is non-empty, it is returned unchanged. If params.planPath is empty (i.e. not
// using a Pulumi plan JSON), the function attempts to auto-detect the earliest resource Created
// timestamp from resources and returns that timestamp formatted as RFC3339. If auto-detection fails,
// an error is returned advising to specify --from explicitly. If params.planPath is set and no
// fromStr was provided, an error is returned indicating that a --from date is required.
func resolveFromDate(
	ctx context.Context,
	params costActualParams,
	resources []engine.ResourceDescriptor,
) (string, error) {
	log := logging.FromContext(ctx)

	// If --from was provided, use it directly
	if params.fromStr != "" {
		return params.fromStr, nil
	}

	// Auto-detect from state timestamps (applicable for --pulumi-state and auto-detection).
	// This is equivalent to "not --pulumi-json" because validateActualInputFlags enforces
	// mutual exclusivity between --pulumi-json and --pulumi-state.
	if params.planPath == "" {
		earliest, err := engine.FindEarliestCreatedTimestamp(resources)
		if err != nil {
			log.Error().Ctx(ctx).Err(err).
				Msg("failed to auto-detect --from date from state timestamps")
			return "", fmt.Errorf(
				"auto-detecting --from date: %w (use --from to specify explicitly)",
				err,
			)
		}
		fromStr := earliest.Format(time.RFC3339)
		log.Info().Ctx(ctx).Str("auto_detected_from", fromStr).
			Msg("auto-detected --from date from earliest resource timestamp")
		return fromStr, nil
	}

	// This shouldn't happen due to validation, but handle gracefully
	return "", errors.New("--from date is required")
}

// actualCostQuery applies the billing window, Cloud history, and filters.
func actualCostQuery(
	ctx context.Context,
	cmd *cobra.Command,
	audit *auditContext,
	window actualWindow,
	historyErr error,
) ([]engine.ResourceDescriptor, engine.ActualCostRequest, cloudhistory.Result, error) {
	log := logging.FromContext(ctx)
	params := window.params
	fromStr, err := resolveFromDate(ctx, params, window.base)
	if err != nil {
		return nil, engine.ActualCostRequest{}, cloudhistory.Result{}, toValidationError(ctx, err)
	}
	from, to, err := ParseTimeRange(fromStr, defaultToNow(params.toStr))
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Msg("failed to parse time range")
		audit.logFailure(ctx, err)
		return nil, engine.ActualCostRequest{}, cloudhistory.Result{}, toValidationError(
			ctx, fmt.Errorf("parsing time range: %w", err),
		)
	}
	var historyImport cloudhistory.Result
	if !window.skipHistory {
		now := time.Now()
		importFrom, importTo := from, to
		if budgetConfigured() {
			// The budget prices the month to date from the same store.
			cutoff := now.AddDate(0, 0, -resolvedHistoryRetention(ctx, config.GetGlobalConfig()))
			importFrom, importTo = coverMonthToDate(from, to, now, cutoff)
		}
		var importErr error
		historyImport, importErr = runActualCloudHistory(
			cmd, window.historyStore, importFrom, importTo, now, historyErr, params.verbose,
		)
		if importErr != nil {
			return nil, engine.ActualCostRequest{}, cloudhistory.Result{}, importErr
		}
	}
	request, err := window.request(ctx, from, to)
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Msg("invalid filter expression")
		audit.logFailure(ctx, err)
		return nil, engine.ActualCostRequest{}, cloudhistory.Result{}, toValidationError(ctx, err)
	}
	return request.Resources, request, historyImport, nil
}

// actualWindow builds the actual-cost request for one billing window from the
// loaded resources. The window decides which deleted resources history adds,
// so a request for another window (the budget's month to date) is built again
// here rather than by changing the dates of an existing request.
type actualWindow struct {
	params       costActualParams
	base         []engine.ResourceDescriptor
	historyStore history.Store
	skipHistory  bool
	clients      []*pluginhost.Client
	cacheStore   cache.Cache
}

// request enriches the resources from history for [from, to], applies the
// filters, and resolves raw Terraform types after filtering so type filters
// match the raw token.
func (w actualWindow) request(ctx context.Context, from, to time.Time) (engine.ActualCostRequest, error) {
	resources := w.base
	// Before history adds copies of a URN and the filter drops the resources
	// that references point at.
	engine.ResolveInventoryRefs(ctx, resources)
	if !w.skipHistory {
		// Enrich before filtering so merged entries are also subject to filter criteria.
		resources = enrichWithHistoricalResources(ctx, w.historyStore, resources, from, to)
	}
	resources, err := ApplyFilters(ctx, resources, w.params.filter)
	if err != nil {
		return engine.ActualCostRequest{}, fmt.Errorf("applying filters: %w", err)
	}
	resources = resolveResourceTypes(ctx, w.clients, w.cacheStore, resources)
	return buildActualCostRequest(w.params, resources, from, to), nil
}

// inputBelongsToOtherStack keeps a saved input from acquiring the cloud IDs of
// the stack the workspace happens to have selected.
func inputBelongsToOtherStack(
	ctx context.Context,
	cmd *cobra.Command,
	store history.Store,
	resources []engine.ResourceDescriptor,
) bool {
	if store == nil || !store.IsEnabled() {
		return false
	}
	stack, ok := detectHistoryStackContext(ctx)
	if !ok || !inputStackMismatch(resources, stack) {
		return false
	}
	cmd.PrintErrln("Warning: the input names a different stack than the selected one; " +
		"Pulumi Cloud and local history was not applied.")
	logging.FromContext(cmd.Context()).Warn().
		Str("component", "history").
		Str("selected_stack", stack.Stack).
		Msg("input names a different stack than the selected one, skipping history")
	return true
}

// buildActualCostRequest constructs an ActualCostRequest from the resolved parameters.
func buildActualCostRequest(
	params costActualParams,
	resources []engine.ResourceDescriptor,
	from, to time.Time,
) engine.ActualCostRequest {
	tags, actualGroupBy := parseTagFilter(params.groupBy)
	return engine.ActualCostRequest{
		Resources:          resources,
		From:               from,
		To:                 to,
		Adapter:            params.adapter,
		GroupBy:            actualGroupBy,
		Tags:               tags,
		EstimateConfidence: params.estimateConfidence,
		FallbackEstimate:   params.fallbackEstimate,
		BilledOnly:         params.billedOnly,
	}
}

// actualBilledOnly reads --basis on cost actual. An absent flag and list keep
// the calculated total. billed returns the posted part only. The projected
// config is not consulted: cost.projected.basis must not change this command.
func actualBilledOnly(cmd *cobra.Command) (bool, error) {
	if cmd == nil {
		return false, nil
	}
	flag := cmd.Flags().Lookup(projectedBasisFlag)
	if flag == nil || !flag.Changed {
		return false, nil
	}
	basis, err := config.ParseProjectedBasis(flag.Value.String())
	if err != nil {
		return false, fmt.Errorf("--%s: %w", projectedBasisFlag, err)
	}
	return basis == config.ProjectedBasisBilled, nil
}

// recordDescriptorHistory records engine ResourceDescriptors to the history store
// (fire-and-forget). Skips when store is nil or disabled.
func recordDescriptorHistory(ctx context.Context, store history.Store, resources []engine.ResourceDescriptor) {
	if store == nil || !store.IsEnabled() {
		return
	}
	stackCtx, ok := detectHistoryStackContext(ctx)
	if !ok {
		return
	}
	writer := history.NewWriter(store, *logging.FromContext(ctx))
	stateResources := convertDescriptorsToHistoryState(resources)
	writer.RecordStateSnapshot(stackCtx, stateResources)
}

// enrichWithHistoricalResources queries the history store for historical and
// deleted cloud IDs within the date range and merges them into the resource
// list. Returns resources unchanged if history is nil or disabled.
func enrichWithHistoricalResources(
	ctx context.Context,
	store history.Store,
	resources []engine.ResourceDescriptor,
	from, to time.Time,
) []engine.ResourceDescriptor {
	if store == nil || !store.IsEnabled() {
		return resources
	}
	log := logging.FromContext(ctx)

	// Capture current URN hashes before merging historical entries so
	// GetDeletedResources correctly identifies resources no longer in state.
	currentURNHashes := buildCurrentURNHashSet(resources)

	stackCtx, ok := detectHistoryStackContext(ctx)
	if !ok {
		return resources
	}
	reader := history.NewReader(store, *log)
	historical, histErr := reader.GetResourcesForPeriod(stackCtx, from.Unix(), to.Unix())
	if histErr != nil {
		log.Warn().Ctx(ctx).Err(histErr).
			Str("component", "history").
			Msg("failed to query historical resources, continuing without history")
	} else if len(historical) > 0 {
		resources = MergeHistoricalResources(resources, historical)
		log.Debug().Ctx(ctx).
			Str("component", "history").
			Int("historical_resources", len(historical)).
			Int("total_resources", len(resources)).
			Msg("merged historical cloud IDs into resource list")
	}

	// Also include deleted resources (in history but not in current state).
	deleted, delErr := store.GetDeletedResources(
		stackCtx.Hash(), currentURNHashes, from.Unix(), to.Unix(),
	)
	if delErr != nil {
		log.Warn().Ctx(ctx).Err(delErr).
			Str("component", "history").
			Msg("failed to query deleted resources, continuing without them")
	} else if len(deleted) > 0 {
		deletedHistorical := entriesToHistoricalResources(deleted)
		resources = MergeHistoricalResources(resources, deletedHistorical)
		log.Debug().Ctx(ctx).
			Str("component", "history").
			Int("deleted_resources", len(deleted)).
			Int("total_resources", len(resources)).
			Msg("merged deleted resource cloud IDs into resource list")
	}

	return resources
}

// buildCurrentURNHashSet builds a set of URN hashes from the current
// ResourceDescriptor list, used to identify deleted resources.
func buildCurrentURNHashSet(resources []engine.ResourceDescriptor) map[string]bool {
	hashes := make(map[string]bool, len(resources))
	for _, r := range resources {
		if r.ID != "" {
			hashes[history.URNHash(r.ID)] = true
		}
	}
	return hashes
}

// entriesToHistoricalResources converts raw history entries into
// HistoricalResource structs suitable for MergeHistoricalResources.
func entriesToHistoricalResources(entries []history.ResourceHistoryEntry) []history.HistoricalResource {
	grouped := make(map[string]*history.HistoricalResource)
	for _, e := range entries {
		hr, exists := grouped[e.URN]
		if !exists {
			hr = &history.HistoricalResource{
				URN:               e.URN,
				Type:              e.Type,
				Provider:          e.Provider,
				CloudIDs:          []string{},
				Tags:              make(map[string]string),
				LastSeenByCloudID: map[string]int64{},
			}
			grouped[e.URN] = hr
		}
		if hr.LastSeenByCloudID == nil {
			hr.LastSeenByCloudID = map[string]int64{}
		}
		if !slices.Contains(hr.CloudIDs, e.CloudID) {
			hr.CloudIDs = append(hr.CloudIDs, e.CloudID)
		}
		if e.CloudID != "" && e.LastSeen >= hr.LastSeenByCloudID[e.CloudID] {
			hr.LastSeenByCloudID[e.CloudID] = e.LastSeen
		}
	}
	result := make([]history.HistoricalResource, 0, len(grouped))
	for _, hr := range grouped {
		result = append(result, *hr)
	}
	return result
}

// convertDescriptorsToHistoryState converts engine ResourceDescriptors to
// history StateResources for recording to the history store.
func convertDescriptorsToHistoryState(resources []engine.ResourceDescriptor) []history.StateResource {
	result := make([]history.StateResource, 0, len(resources))
	for _, r := range resources {
		cloudID, _ := r.Properties["pulumi:cloudId"].(string)
		if cloudID == "" {
			continue
		}
		result = append(result, history.StateResource{
			URN:      r.ID,
			CloudID:  cloudID,
			Type:     r.Type,
			Provider: r.Provider,
			Tags:     history.ExtractTagsFromProperties(r.Properties),
		})
	}
	return result
}

// MergeHistoricalResources enriches a current ResourceDescriptor list with
// historical cloud IDs from the history store. For each HistoricalResource,
// it creates a new ResourceDescriptor per cloud ID that is not already present
// in the current list. This ensures billing queries include costs from replaced
// or deleted resources.
//
// The function preserves the engine's single-cloud-ID-per-resource invariant:
// a resource replaced mid-month produces TWO ResourceDescriptors (one per
// cloud ID), each flowing through the existing adapter pipeline unchanged.
func MergeHistoricalResources(
	current []engine.ResourceDescriptor,
	historical []history.HistoricalResource,
) []engine.ResourceDescriptor {
	if len(historical) == 0 {
		return current
	}

	// Build set of existing (provider, cloudID) pairs for deduplication.
	// Keyed by "provider|cloudID" composite to avoid collisions when different
	// providers happen to share the same cloud ID string while still deduplicating
	// same-provider entries correctly.
	existingCloudIDs := make(map[string]bool)
	for i := range current {
		if cloudID, ok := current[i].Properties["pulumi:cloudId"]; ok {
			if idStr, isStr := cloudID.(string); isStr {
				existingCloudIDs[resourcetype.NormalizeProvider(current[i].Provider)+"|"+idStr] = true
			}
		}
	}

	merged := make([]engine.ResourceDescriptor, 0, len(current)+len(historical))
	merged = append(merged, current...)

	for _, hr := range historical {
		for _, cloudID := range hr.CloudIDs {
			compositeKey := resourcetype.NormalizeProvider(hr.Provider) + "|" + cloudID
			if existingCloudIDs[compositeKey] {
				continue
			}

			existingCloudIDs[compositeKey] = true
			props := map[string]any{
				"pulumi:cloudId": cloudID,
			}
			// A cloud ID already on a current resource is skipped above, so only
			// a resource that has left the stack gets a last-seen time.
			if seen := hr.LastSeenByCloudID[cloudID]; seen > 0 {
				props[engine.PropertyPulumiLastSeen] = time.Unix(seen, 0).UTC().Format(time.RFC3339)
			}
			merged = append(merged, engine.ResourceDescriptor{
				ID:         hr.URN,
				Type:       hr.Type,
				Provider:   resourcetype.NormalizeProvider(hr.Provider),
				Properties: props,
			})
		}
	}

	return merged
}

// wrapActualLoadError classifies a resource-loading failure as a validation
// error when the resources came from a user-supplied input file, so it exits
// with ax.ExitValidation. Auto-detected Pulumi project failures are returned
// unchanged.
func wrapActualLoadError(ctx context.Context, params costActualParams, err error) error {
	userFile := params.terraformState != "" || params.statePath != "" || params.planPath != ""
	if errors.Is(err, errTerraformActual) || errors.Is(err, ErrNoProjectMarker) || userFile {
		return toValidationError(ctx, err)
	}
	return err
}

// The sentence is the contract hint, including its capitalization and period.
//
//nolint:staticcheck,revive // contract text is shown to the user unchanged
var errTerraformActual = errors.New(
	"This directory is Terraform. Pass --terraform-state with a state file. FinFocus does not run a plan for actual cost.",
)
