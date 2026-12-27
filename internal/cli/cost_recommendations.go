package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/rshade/finfocus/internal/cli/pagination"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/sourcepos"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/tui"
)

// Note: The engine.Recommendation struct has these fields:
// - ResourceID string
// - Type string (maps from proto ActionType)
// - Description string
// - EstimatedSavings float64
// - Currency string

const (
	// progressDelayMS is the delay before showing progress indicator (500ms).
	progressDelayMS = 500
	// progressTickerMS is the spinner update interval (100ms).
	progressTickerMS = 100
	// batchSize is the number of resources per batch for progress calculation.
	progressBatchSize = 100
	// statusActive is the default status label for active recommendations.
	statusActive engine.RecommendationStatus = engine.RecommendationStatusActive
)

// costRecommendationsParams holds the parameters for the recommendations command execution.
type costRecommendationsParams struct {
	pulumiJSONPath   string
	terraformPlan    string
	pulumiState      string
	terraformState   string
	adapter          string
	output           string
	filter           []string
	verbose          bool
	limit            int
	page             int
	pageSize         int
	offset           int
	sort             string
	includeDismissed bool
	scoringDryRun    bool
	noScoring        bool
}

// NewCostRecommendationsCmd creates the "recommendations" subcommand that fetches cost optimization
// recommendations for resources described in a Pulumi preview JSON.
//
// The command is configured with flags:
//   - --pulumi-json or --terraform-plan: path to infrastructure plan JSON output
//   - --adapter: restrict to a specific adapter plugin
//   - --output: output format (table, json, ndjson; defaults from configuration)
//   - --filter: filter expressions for recommendations (e.g., 'action=MIGRATE', 'risk<=0.3')
//   - --sort: sort expression (e.g., 'savings:desc', 'risk')
//   - --scoring-dry-run: print the requests that scoring would send, and send nothing
//   - --no-scoring: skip the optional scoring step for this run
//
// The returned *cobra.Command is ready to be added to the CLI command tree.
func NewCostRecommendationsCmd() *cobra.Command {
	var params costRecommendationsParams
	cmd := &cobra.Command{
		Use:   "recommendations",
		Short: "Get cost optimization recommendations",
		Long: `Fetch cost optimization recommendations for resources from cloud provider APIs and plugins.

In a Terraform directory, omitting input flags runs tofu plan.
Use --terraform-plan with saved tofu show -json output to avoid running a binary.
In a Pulumi project, omitting input flags loads the live state and preview inventory.
Use --stack to select a Pulumi stack. Infrastructure input flags are mutually
exclusive. --include-workspace overrides the Terraform history identity setting for
this run and is ignored for Pulumi. FinFocus does not run init or configure credentials.
Saved plan input errors exit 2; plan execution failures exit 1.

The dismiss and snooze subcommands use local state without planning. --pulumi-json looks the
recommendation up in that preview so the dismissal keeps its details; both reject --terraform-plan.

By default, shows a summary with the top 5 recommendations sorted by savings.
Use --verbose to see all recommendations with full details.

In interactive terminals, launches a TUI with:
  - Keyboard navigation (up/down arrows)
  - Filter by typing '/' and entering search text
  - Sort cycling by pressing 's'
  - Detail view by pressing Enter
  - Quit by pressing 'q' or Ctrl+C

Valid action types for filtering:
  RIGHTSIZE, TERMINATE, PURCHASE_COMMITMENT, ADJUST_REQUESTS, MODIFY,
  DELETE_UNUSED, MIGRATE, CONSOLIDATE, SCHEDULE, REFACTOR, OTHER`,
		Example: `  # Get all cost optimization recommendations (shows top 5 by savings)
  finfocus cost recommendations --pulumi-json plan.json

  # Show all recommendations with full details
  finfocus cost recommendations --pulumi-json plan.json --verbose

  # Output recommendations as JSON (includes summary section)
  finfocus cost recommendations --pulumi-json plan.json --output json

  # Output as newline-delimited JSON (first line is summary)
  finfocus cost recommendations --pulumi-json plan.json --output ndjson

  # Filter recommendations by action type
  finfocus cost recommendations --pulumi-json plan.json --filter "action=MIGRATE"

  # Filter by multiple action types (comma-separated)
  finfocus cost recommendations --pulumi-json plan.json --filter "action=RIGHTSIZE,TERMINATE"

  # Use a specific adapter plugin
  finfocus cost recommendations --pulumi-json plan.json --adapter aws-public

  # With scoring enabled in the config: list the lowest-risk recommendations first
  finfocus cost recommendations --pulumi-json plan.json --sort risk:asc --filter "risk<=0.3"

  # Show exactly what would be sent to the scorer plugin, without sending it
  finfocus cost recommendations --pulumi-json plan.json --scoring-dry-run`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			output, err := resolvedCommandOutput(cmd, params.output)
			if err != nil {
				return err
			}
			params.output = output
			defer pricingUpdates(cmd)()
			return executeCostRecommendations(cmd, params)
		},
	}

	addCostRecommendationsFlags(cmd, &params)
	declareImplementRecommendations(cmd)
	// Add subcommands for recommendation lifecycle management
	cmd.AddCommand(
		newRecommendationsDismissCmd(),
		newRecommendationsSnoozeCmd(),
		newRecommendationsUndismissCmd(),
		newRecommendationsHistoryCmd(),
	)
	addAccessibilityFlags(cmd)

	return cmd
}

// addCostRecommendationsFlags registers the cost recommendations flags, bound to params.
func addCostRecommendationsFlags(cmd *cobra.Command, params *costRecommendationsParams) {
	cmd.Flags().
		StringVar(&params.pulumiJSONPath, "pulumi-json", "", "Path to Pulumi preview JSON output")
	cmd.Flags().StringVar(&params.terraformPlan, "terraform-plan", "", "Path to tofu show -json plan output")
	cmd.Flags().StringVar(&params.pulumiState, "pulumi-state", "", "Path to Pulumi stack export JSON")
	cmd.Flags().StringVar(&params.terraformState, "terraform-state", "", "Path to Terraform state JSON")
	addIncludeWorkspaceFlag(cmd)
	cmd.Flags().StringVar(&params.adapter, "adapter", "", "Use only the specified adapter plugin")

	cmd.Flags().StringVar(&params.output, "output", "",
		"Output format: table, json, or ndjson (default from output.default_format, else table)")
	cmd.Flags().StringArrayVar(&params.filter, "filter", []string{},
		"Filter expressions (e.g., 'action=MIGRATE,RIGHTSIZE')")
	cmd.Flags().BoolVar(&params.verbose, "verbose", false,
		"Show all recommendations with full details (default shows top 5 by savings)")
	cmd.Flags().IntVar(&params.limit, "limit", 0,
		"Maximum number of recommendations to return (0 = unlimited)")
	cmd.Flags().IntVar(&params.page, "page", 0,
		"Page number for page-based pagination (1-indexed, 0 = disabled)")
	cmd.Flags().IntVar(&params.pageSize, "page-size", 0,
		"Number of items per page (requires --page)")
	cmd.Flags().IntVar(&params.offset, "offset", 0,
		"Number of items to skip for offset-based pagination")
	cmd.Flags().StringVar(&params.sort, "sort", "",
		"Sort expression (e.g., 'savings:desc', 'name:asc'; with scoring: 'risk', 'priority', 'worth_acting')")
	cmd.Flags().BoolVar(&params.scoringDryRun, "scoring-dry-run", false,
		"Print exactly what would be sent to the scorer plugin and send nothing (requires scoring.enabled)")
	cmd.Flags().BoolVar(&params.noScoring, "no-scoring", false,
		"Skip the scoring step for this run even when scoring.enabled is set")
	cmd.Flags().BoolVar(&params.includeDismissed, "include-dismissed", false,
		"Show dismissed and snoozed recommendations, and ask plugins to include ones they have dismissed")
}

// executeCostRecommendations orchestrates the cost recommendations workflow: it loads
// resources from a Pulumi plan, opens adapter plugins, initializes a cache, queries the
// recommendation engine, optionally merges dismissed/snoozed records, applies action-type
// filters, sorting, and pagination, renders the results, and records audit metadata.
// It returns an error if any step fails.
func executeCostRecommendations(cmd *cobra.Command, params costRecommendationsParams) error {
	ctx := cmd.Context()
	log := logging.FromContext(ctx)
	params.output = resolveOutputFormatWithConfig(cmd, params.output)
	scoringCfg := config.New().Scoring.Resolve()
	if flagErr := validateRecommendationOptions(cmd, params, scoringCfg); flagErr != nil {
		return toValidationError(ctx, flagErr)
	}

	log.Debug().Ctx(ctx).Str("operation", "cost_recommendations").Str("plan_path", params.pulumiJSONPath).
		Msg("starting recommendations fetch")

	audit := newCostRecommendationsAudit(ctx, params)

	resources, unchanged, snapshot, err := loadRecommendationsResources(ctx, cmd, params, audit)
	if err != nil {
		return err
	}

	// Neither path builds the normal view. Apply the same flag checks to
	// an empty result before reporting success or previewing the scorer.
	if unchanged || params.scoringDryRun {
		if _, _, _, viewErr := buildRecommendationsView(ctx, &engine.RecommendationsResult{}, params); viewErr != nil {
			return toValidationError(ctx, viewErr)
		}
	}

	if unchanged {
		return projectedUnchanged(ctx, cmd, audit, params.output, func() error {
			empty := &engine.RecommendationsResult{Currency: defaultCurrency}
			return RenderRecommendationsOutput(ctx, cmd, params.output, empty, params.verbose, nil)
		})
	}

	// Open plugin connections
	clients, cleanup, err := openRecommendationPlugins(ctx, params.adapter, audit)
	if err != nil {
		return err
	}
	defer cleanup()

	// Create engine with optional cache and router
	eng, cacheStore, cacheCleanup := newEngineWithCache(ctx, cmd, clients, nil)
	defer cacheCleanup()
	resources = prepareRecommendationResources(ctx, clients, cacheStore, resources)
	if profileErr := applyUsageProfile(cmd, eng, config.GetGlobalConfig()); profileErr != nil {
		return toValidationError(ctx, profileErr)
	}

	// Fetch recommendations with progress indicator
	result, err := fetchRecommendationsWithProgress(ctx, cmd, eng, resources, params.includeDismissed)
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Msg("failed to fetch recommendations")
		audit.logFailure(ctx, err)
		return fmt.Errorf("fetching recommendations: %w", err)
	}

	if result == nil {
		log.Warn().Ctx(ctx).Msg("no recommendation results returned")
		return nil
	}

	// Annotate active recommendations with status
	annotateActiveStatus(result)

	// Optional scoring step: rates active recommendations, never dismisses or hides any
	stack := scoringStack{eng: eng, inventory: resources, selected: resources}
	done, scorerCleanup, scoreErr := runScoringStep(
		ctx, cmd, params, scoringCfg, clients, cacheStore, audit, stack, result)
	defer scorerCleanup()
	if scoreErr != nil || done {
		return scoreErr
	}

	completeRecommendations(ctx, "cost_recommendations", params.includeDismissed,
		mergeDismissedRecommendations, snapshot, result)
	warnAboutCommitmentSupport(ctx, eng, resources, resources, result)

	filteredResult, filteredRecommendations, paginationMeta, err := buildRecommendationsView(ctx, result, params)
	if err != nil {
		return toValidationError(ctx, err)
	}

	// Render output
	if renderErr := RenderRecommendationsOutput(
		ctx, cmd, params.output, filteredResult, params.verbose, paginationMeta,
	); renderErr != nil {
		return renderErr
	}

	log.Info().Ctx(ctx).Str("operation", "cost_recommendations").
		Int("recommendation_count", len(filteredRecommendations)).
		Dur("duration_ms", time.Since(audit.start)).
		Msg("recommendations fetch complete")

	audit.logSuccess(ctx, len(filteredRecommendations), filteredResult.TotalSavings)
	return nil
}

func validateRecommendationOptions(
	cmd *cobra.Command, params costRecommendationsParams, scoring config.ResolvedScoring,
) error {
	if !isValidOutputFormat(engine.OutputFormat(config.GetOutputFormat(params.output))) {
		return unsupportedOutputError(cmd.Context(), params.output, "table, json, ndjson")
	}
	if err := validateRecommendationsInputs(cmd, params); err != nil {
		return err
	}
	return validateScoringFlags(params, scoring)
}

// prepareRecommendationResources resolves Terraform types using the same plugin and cache path as projected cost.
func prepareRecommendationResources(
	ctx context.Context,
	clients []*pluginhost.Client,
	store cache.Cache,
	resources []engine.ResourceDescriptor,
) []engine.ResourceDescriptor {
	return resolveResourceTypes(ctx, clients, store, resources)
}

// openRecommendationPlugins opens the plugins cost recommendations queries. It
// is a variable so command tests can supply an in-process plugin.
//
//nolint:gochecknoglobals // Test seam for the plugin connections, like openDismissPlugins.
var openRecommendationPlugins = openPlugins

// loadRecommendationsResources classifies saved plan and state errors as invalid
// input. The snapshot is the Pulumi stack load the resources came from, used to
// locate each recommendation; it is nil for Terraform input.
func loadRecommendationsResources(
	ctx context.Context,
	cmd *cobra.Command,
	params costRecommendationsParams,
	audit *auditContext,
) ([]engine.ResourceDescriptor, bool, *stackload.Snapshot, error) {
	resources, unchanged, snapshot, err := loadProjectedInventory(ctx, cmd, costProjectedParams{
		pulumiJSONPath: params.pulumiJSONPath,
		terraformPlan:  params.terraformPlan,
		pulumiState:    params.pulumiState,
		terraformState: params.terraformState,
	}, audit)
	if err != nil && (params.terraformPlan != "" || params.terraformState != "") {
		return nil, false, nil, toValidationError(ctx, err)
	}
	if err != nil {
		return nil, false, nil, pulumiInputError(ctx, err, params.pulumiState, params.pulumiJSONPath)
	}
	// Recommend for each URN once, from the replacement's new state, never for
	// the resource a replacement removes.
	return collapseLiveReplacements(resources), unchanged, snapshot, nil
}

// completeRecommendations finishes a fetched result the same way for the CLI
// and the dashboard. With include set, it merges dismissed and snoozed records
// through merge. It then names each entry's stack resource and declaration
// (stackload.Snapshot.LocateRecommendations), merged entries included; a nil
// snapshot (Terraform input) locates nothing. Either step failing only costs
// its additions, so the failure is logged and the recommendations are kept.
// operation names the caller in the log.
func completeRecommendations(
	ctx context.Context,
	operation string,
	include bool,
	merge func(context.Context, *engine.RecommendationsResult) error,
	snapshot *stackload.Snapshot,
	result *engine.RecommendationsResult,
) {
	if result == nil {
		return
	}
	log := logging.FromContext(ctx)
	if include {
		if err := merge(ctx, result); err != nil {
			log.Warn().Ctx(ctx).Err(err).Str("component", "cli").Str("operation", operation).
				Msg("failed to merge dismissed recommendations, continuing with active only")
		}
	}
	if snapshot == nil {
		return
	}
	if err := snapshot.LocateRecommendations(ctx, result.Recommendations); err != nil {
		log.Warn().Ctx(ctx).Err(err).Str("component", "cli").Str("operation", operation).
			Msg("recommendation locations unavailable")
	}
}

// warnAboutCommitmentSupport flags commitments that outlast the standard
// support of the stack resources they cover. Only a commitment with a term it
// can read needs the resources priced; a pricing failure only costs the warning.
func warnAboutCommitmentSupport(
	ctx context.Context,
	eng *engine.Engine,
	inventory, selected []engine.ResourceDescriptor,
	result *engine.RecommendationsResult,
) {
	if result == nil || !engine.HasCommitmentTerm(result.Recommendations) {
		return
	}
	found, err := eng.ResourceSupport(ctx, inventory, selected)
	if err != nil {
		logging.FromContext(ctx).Warn().Ctx(ctx).Err(err).Str("component", "cli").
			Msg("support data unavailable; commitments are not checked against it")
		return
	}
	engine.AnnotateCommitmentSupportWarnings(result.Recommendations, found, time.Now())
}

// newCostRecommendationsAudit records the selected input and recommendation filters.
func newCostRecommendationsAudit(ctx context.Context, params costRecommendationsParams) *auditContext {
	auditParams := map[string]string{
		auditKeyPulumiJSON: params.pulumiJSONPath,
		auditKeyOutput:     params.output,
	}
	if params.terraformPlan != "" {
		auditParams["terraform_plan"] = params.terraformPlan
	}
	if len(params.filter) > 0 {
		auditParams["filter"] = strings.Join(params.filter, ",")
	}
	return newAuditContext(ctx, "cost recommendations", auditParams)
}

// validateRecommendationsInputs requires an input file unless a Pulumi or Terraform project is detected.
func validateRecommendationsInputs(cmd *cobra.Command, params costRecommendationsParams) error {
	if err := validateInfrastructureInputs(cmd); err != nil {
		return err
	}
	if params.pulumiJSONPath != "" || params.terraformPlan != "" ||
		params.pulumiState != "" || params.terraformState != "" {
		return nil
	}
	source, err := DetectProjectSource(".")
	if err != nil || (source.Kind != ProjectKindPulumi && source.Kind != ProjectKindTerraform) {
		return errors.New(
			"--pulumi-json is required for plan input outside a Pulumi or Terraform project",
		)
	}
	return nil
}

// buildRecommendationsView applies filters, sorting and pagination to result. It returns the
// result to render, the full filtered list (before pagination), and the pagination metadata.
func buildRecommendationsView(
	ctx context.Context,
	result *engine.RecommendationsResult,
	params costRecommendationsParams,
) (*engine.RecommendationsResult, []engine.Recommendation, *pagination.PaginationMeta, error) {
	filtered, err := applyActionTypeFilters(ctx, result.Recommendations, params.filter)
	if err != nil {
		return nil, nil, nil, err
	}

	filtered, err = applyScoreFilters(filtered, params.filter)
	if err != nil {
		return nil, nil, nil, err
	}

	filtered, err = applySortExpression(ctx, filtered, params.sort)
	if err != nil {
		return nil, nil, nil, err
	}

	paginated, paginationMeta, err := paginateRecommendations(ctx, filtered, params)
	if err != nil {
		return nil, nil, nil, err
	}

	view := &engine.RecommendationsResult{
		Recommendations: paginated,
		Errors:          result.Errors,
		TotalSavings:    calculateTotalSavings(filtered),
		Currency:        result.Currency,
		Scoring:         result.Scoring,
		Profile:         result.Profile,
	}
	if params.sort != "" {
		view.SortedBy, _, _ = pagination.ParseSortExpression(params.sort)
	}
	if field := scoreSortField(params.sort); field != "" && view.Scoring != nil {
		summary := *view.Scoring
		summary.OrderedBy = field
		view.Scoring = &summary
	}
	return view, filtered, paginationMeta, nil
}

// fetchRecommendationsWithProgress fetches recommendations while showing a progress
// indicator for operations that exceed 500ms.
func fetchRecommendationsWithProgress(
	ctx context.Context,
	cmd *cobra.Command,
	eng *engine.Engine,
	resources []engine.ResourceDescriptor,
	includeDismissed bool,
) (*engine.RecommendationsResult, error) {
	progressCtx, cancelProgress := context.WithCancel(ctx)
	defer cancelProgress()

	var spinnerWg sync.WaitGroup

	spinnerWg.Go(func() {
		showProgressIndicator(progressCtx, cmd, resources)
	})

	var result *engine.RecommendationsResult
	var err error
	if includeDismissed {
		result, err = eng.GetRecommendationsForResourcesWithDismissed(ctx, resources)
	} else {
		result, err = eng.GetRecommendationsForResources(ctx, resources)
	}

	cancelProgress()
	spinnerWg.Wait()

	// Clear progress line if it was shown
	if term.IsTerminal(int(os.Stderr.Fd())) {
		fmt.Fprint(cmd.ErrOrStderr(), "\r\033[K")
	}

	return result, err
}

// annotateActiveStatus sets the status to "Active" for any recommendation without a status.
func annotateActiveStatus(result *engine.RecommendationsResult) {
	for i := range result.Recommendations {
		if result.Recommendations[i].Status == "" {
			result.Recommendations[i].Status = statusActive
		}
	}
}

// applyActionTypeFilters applies all action type filter expressions to recommendations.
func applyActionTypeFilters(
	ctx context.Context,
	recommendations []engine.Recommendation,
	filters []string,
) ([]engine.Recommendation, error) {
	filtered := recommendations
	for _, f := range filters {
		if f == "" {
			continue
		}
		var err error
		filtered, err = applyActionTypeFilter(ctx, filtered, f)
		if err != nil {
			return nil, err
		}
	}
	return filtered, nil
}

// applySortExpression applies a sort expression to recommendations.
// Returns the original slice unchanged if sortExpr is empty.
func applySortExpression(
	ctx context.Context,
	recommendations []engine.Recommendation,
	sortExpr string,
) ([]engine.Recommendation, error) {
	if sortExpr == "" {
		return recommendations, nil
	}

	log := logging.FromContext(ctx)
	sorter := pagination.NewRecommendationSorter()

	field, order, parseErr := pagination.ParseSortExpression(sortExpr)
	if parseErr != nil {
		return nil, fmt.Errorf("invalid sort expression: %w", parseErr)
	}

	if !sorter.IsValidField(field) {
		return nil, fmt.Errorf("invalid sort field: %q (valid fields: %s)",
			field, strings.Join(sorter.GetValidFields(), ", "))
	}

	sorted := sorter.Sort(recommendations, field, order)
	log.Debug().Ctx(ctx).
		Str("field", field).Str("order", order).
		Int("count", len(sorted)).
		Msg("applied sorting")

	return sorted, nil
}

// paginateRecommendations applies pagination to recommendations and returns the
// paginated slice along with pagination metadata.
func paginateRecommendations(
	ctx context.Context,
	recommendations []engine.Recommendation,
	params costRecommendationsParams,
) ([]engine.Recommendation, *pagination.PaginationMeta, error) {
	log := logging.FromContext(ctx)

	paginationParams := pagination.PaginationParams{
		Limit:    params.limit,
		Offset:   params.offset,
		Page:     params.page,
		PageSize: params.pageSize,
	}

	if validationErr := paginationParams.Validate(); validationErr != nil {
		return nil, nil, fmt.Errorf("invalid pagination parameters: %w", validationErr)
	}

	if !paginationParams.IsEnabled() {
		return recommendations, nil, nil
	}

	paginated := applyPaginationWindow(paginationParams, recommendations)

	log.Debug().Ctx(ctx).
		Int("total", len(recommendations)).
		Int("returned", len(paginated)).
		Msg("applied pagination")

	meta := pagination.NewPaginationMeta(paginationParams, len(recommendations))
	log.Debug().Ctx(ctx).
		Int("current_page", meta.CurrentPage).
		Int("total_pages", meta.TotalPages).
		Bool("has_next", meta.HasNext).
		Bool("has_previous", meta.HasPrevious).
		Msg("generated pagination metadata")

	return paginated, &meta, nil
}

// applyPaginationWindow slices recommendations based on pagination offset and limit,
// handling out-of-bounds page capping for page-based pagination.
func applyPaginationWindow(
	pp pagination.PaginationParams,
	recommendations []engine.Recommendation,
) []engine.Recommendation {
	offset, limit := pp.CalculateOffsetLimit()

	// Handle out-of-bounds page edge case (T036):
	// cap offset to the last available page for page-based pagination.
	if pp.IsPageBased() && offset >= len(recommendations) && len(recommendations) > 0 {
		pageSize := pp.PageSize
		if pageSize <= 0 {
			pageSize = len(recommendations)
		}
		offset = ((len(recommendations) - 1) / pageSize) * pageSize
	}

	if offset >= len(recommendations) {
		return []engine.Recommendation{}
	}

	end := offset + limit
	if limit == 0 || end > len(recommendations) {
		end = len(recommendations)
	}

	return recommendations[offset:end]
}

// applyActionTypeFilter filters recommendations by action type based on a filter expression.
// Filter format: "action=TYPE1,TYPE2,..."
// Matching is case-insensitive. Returns error for invalid action types.
func applyActionTypeFilter(
	ctx context.Context,
	recommendations []engine.Recommendation,
	filter string,
) ([]engine.Recommendation, error) {
	log := logging.FromContext(ctx)

	// Parse filter expression: "action=MIGRATE,RIGHTSIZE"
	parts := strings.SplitN(filter, "=", keyValueParts)
	if len(parts) != keyValueParts {
		return recommendations, nil // Not an action filter, return unchanged
	}

	key := strings.TrimSpace(strings.ToLower(parts[0]))
	if key != "action" {
		return recommendations, nil // Not an action filter, return unchanged
	}

	// Parse and validate action types using proto utilities
	actionTypesStr := strings.TrimSpace(parts[1])
	actionTypes, err := proto.ParseActionTypeFilter(actionTypesStr)
	if err != nil {
		return nil, fmt.Errorf("invalid action type filter: %w", err)
	}

	// Filter recommendations using proto.MatchesActionType
	var filtered []engine.Recommendation
	for _, rec := range recommendations {
		if proto.MatchesActionType(rec.Type, actionTypes) {
			filtered = append(filtered, rec)
		}
	}

	log.Debug().Ctx(ctx).
		Int("original_count", len(recommendations)).
		Int("filtered_count", len(filtered)).
		Str("filter", filter).
		Msg("applied action type filter")

	return filtered, nil
}

// calculateTotalSavings returns the savings that can all be realized, not the sum of alternatives.
func calculateTotalSavings(recommendations []engine.Recommendation) float64 {
	return engine.AchievableSavings(recommendations)
}

// RenderRecommendationsOutput routes the recommendations results to the appropriate
// rendering function based on the output format and terminal mode.
// In interactive terminals, it launches the TUI; otherwise, it renders table output.
// Returns an error if result is nil.
func RenderRecommendationsOutput(
	_ context.Context,
	cmd *cobra.Command,
	outputFormat string,
	result *engine.RecommendationsResult,
	verbose bool,
	paginationMeta *pagination.PaginationMeta,
) error {
	if result == nil {
		return errors.New("render recommendations: result cannot be nil")
	}

	fmtType := engine.OutputFormat(config.GetOutputFormat(outputFormat))

	// Validate format is supported
	if !isValidOutputFormat(fmtType) {
		return fmt.Errorf("unsupported output format: %s", fmtType)
	}

	// JSON/NDJSON bypass TUI entirely
	switch fmtType {
	case engine.OutputJSON:
		return renderRecommendationsJSON(cmd.OutOrStdout(), result, paginationMeta)
	case engine.OutputNDJSON:
		// T050: Disable pagination metadata in NDJSON streaming mode
		// NDJSON is designed for line-by-line streaming without pagination
		err := renderRecommendationsNDJSON(cmd.OutOrStdout(), result, nil)
		// T049: Handle SIGPIPE gracefully for streaming output
		// When piped to commands like `head -n 5`, suppress broken pipe errors
		if isBrokenPipe(err) {
			return nil
		}
		return err
	case engine.OutputTable:
		// Fall through to terminal mode detection below
	}

	// For table output, detect terminal mode from flags and the environment.
	mode := outputModeFromCmd(cmd)

	switch mode {
	case tui.OutputModeInteractive:
		return runInteractiveRecommendations(result)

	case tui.OutputModeStyled:
		// Styled mode renders the summary with lipgloss styling
		return renderStyledRecommendationsOutput(cmd.OutOrStdout(), result, verbose)

	case tui.OutputModePlain:
		fallthrough
	default:
		return renderRecommendationsTableWithVerbose(cmd.OutOrStdout(), result, verbose)
	}
}

// runInteractiveRecommendations launches the interactive TUI for recommendations.
// Uses NewRecommendationsViewModel which starts with data already loaded.
func runInteractiveRecommendations(result *engine.RecommendationsResult) error {
	model := tui.NewRecommendationsViewModelWithProfile(result.Recommendations, result.Profile).
		WithPluginErrors(result.Errors)
	p := tea.NewProgram(model)
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("failed to run interactive recommendations TUI: %w", err)
	}
	return nil
}

// renderStyledRecommendationsOutput renders styled output using TUI summary renderer.
func renderStyledRecommendationsOutput(
	w io.Writer,
	result *engine.RecommendationsResult,
	verbose bool,
) error {
	// Use TUI summary renderer for styled output
	fmt.Fprintf(w, "Profile: %s\n", displayedUsageProfile(result.Profile))
	summary := tui.NewRecommendationsSummary(result.Recommendations)
	fmt.Fprint(w, tui.RenderRecommendationsSummaryTUI(summary, tui.TerminalWidth()))

	// Then render the table
	return renderRecommendationsTableWithVerbose(w, result, verbose)
}

// tabPadding is the minimum column padding for tabwriter output.
const tabPadding = 2

// defaultTopRecommendations is the number of recommendations to show by default.
const defaultTopRecommendations = 5

// headerSeparatorLen is the length of the separator line below section headers.
const headerSeparatorLen = 40

// renderRecommendationsSummary renders a summary section showing aggregate statistics.
// This includes total count, total savings, and breakdown by action type.
func renderRecommendationsSummary(w io.Writer, recommendations []engine.Recommendation, profile string) {
	summary := engine.BuildRecommendationSummary(recommendations)
	countByAction := summary.CountByActionType
	savingsByAction := summary.SavingsByAction
	currency := summary.Currency

	fmt.Fprintln(w, "RECOMMENDATIONS SUMMARY")
	fmt.Fprintln(w, "=======================")
	fmt.Fprintf(w, "Profile: %s\n", displayedUsageProfile(profile))
	fmt.Fprintf(w, "Total Recommendations: %d\n", summary.TotalCount)
	fmt.Fprintf(w, "Total Potential Savings: %.2f %s\n", summary.TotalSavings, currency)
	if summary.TotalAnomalyOverspend > 0 {
		fmt.Fprintf(w, "Anomaly Overspend: %.2f %s\n", summary.TotalAnomalyOverspend, currency)
	}

	if len(countByAction) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "By Action Type:")

		// Sort action types for consistent output
		actionTypes := make([]string, 0, len(countByAction))
		for at := range countByAction {
			actionTypes = append(actionTypes, at)
		}
		sortActionTypes(actionTypes)

		for _, at := range actionTypes {
			count := countByAction[at]
			savings := savingsByAction[at]
			fmt.Fprintf(
				w,
				"  %s: %d (%.2f %s)\n",
				formatActionTypeLabel(at),
				count,
				savings,
				currency,
			)
		}
	}

	fmt.Fprintln(w)
}

// sortActionTypes sorts action type strings alphabetically.
func sortActionTypes(actionTypes []string) {
	slices.Sort(actionTypes)
}

// userSortField returns the sort field a user chose for result, or "" for the canonical order.
func userSortField(result *engine.RecommendationsResult) string {
	if result.SortedBy != "" {
		return result.SortedBy
	}
	if result.Scoring != nil {
		return result.Scoring.OrderedBy
	}
	return ""
}

// sortFieldLabel renders a sort field name as a header word: resourceType and
// worth_acting become RESOURCE TYPE and WORTH ACTING.
func sortFieldLabel(field string) string {
	var label strings.Builder
	for i, r := range field {
		switch {
		case r == '_':
			label.WriteRune(' ')
		case i > 0 && unicode.IsUpper(r):
			label.WriteRune(' ')
			label.WriteRune(r)
		default:
			label.WriteRune(unicode.ToUpper(r))
		}
	}
	return label.String()
}

// renderRecommendationsTableWithVerbose renders recommendations in table format.
// When verbose is false: shows summary section and top 5 recommendations sorted by savings.
// When verbose is true: shows summary section and ALL recommendations sorted by savings.
func renderRecommendationsTableWithVerbose(
	w io.Writer,
	result *engine.RecommendationsResult,
	verbose bool,
) error {
	// Render summary section first
	renderRecommendationsSummary(w, result.Recommendations, result.Profile)
	if result.Scoring != nil {
		fmt.Fprint(w, scoringSummaryLine(result.Scoring, result.Recommendations))
		fmt.Fprintln(w)
	}

	if len(result.Recommendations) == 0 {
		if !result.HasErrors() {
			fmt.Fprintln(w, "No recommendations available.")
			return nil
		}
		fmt.Fprintf(w, "No recommendations available: %s (see ERRORS below).\n",
			failedPluginsPhrase(result.FailedPluginCount()))
		writeRecommendationErrors(w, result)
		return nil
	}

	// Keep a user-chosen order; otherwise use the canonical one, which leads with savings.
	sortLabel := "SAVINGS"
	sorted := sortRecommendationsBySavings(result.Recommendations)
	if field := userSortField(result); field != "" {
		sorted = result.Recommendations
		sortLabel = sortFieldLabel(field)
	}
	displayRecs := sorted
	showMoreHint := false

	// In non-verbose mode, limit to top 5
	if !verbose && len(sorted) > defaultTopRecommendations {
		displayRecs = sorted[:defaultTopRecommendations]
		showMoreHint = true
	}

	// Header for recommendations
	if verbose {
		fmt.Fprintf(w, "ALL %d RECOMMENDATIONS (SORTED BY %s)\n", len(displayRecs), sortLabel)
	} else {
		fmt.Fprintf(w, "TOP %d RECOMMENDATIONS BY %s\n", len(displayRecs), sortLabel)
	}
	fmt.Fprintln(w, strings.Repeat("-", headerSeparatorLen))

	tw := tabwriter.NewWriter(w, 0, 0, tabPadding, ' ', 0)

	columns := recommendationColumnsFor(displayRecs)
	header, rule := columns.header()
	fmt.Fprintln(tw, header)
	fmt.Fprintln(tw, rule)

	// Recommendations (top 5 or all in verbose)
	for _, rec := range displayRecs {
		writeRecommendationRow(tw, rec, columns)
	}

	if err := tw.Flush(); err != nil {
		return fmt.Errorf("flushing table writer: %w", err)
	}

	// Show hint if more recommendations exist
	if showMoreHint {
		remaining := len(sorted) - defaultTopRecommendations
		fmt.Fprintf(
			w,
			"\n... and %d more recommendation(s). Use --verbose to see all.\n",
			remaining,
		)
	}

	if result.HasErrors() {
		writeRecommendationErrors(w, result)
	}

	return nil
}

func writeRecommendationErrors(w io.Writer, result *engine.RecommendationsResult) {
	fmt.Fprintln(w)
	fmt.Fprintln(w, "ERRORS")
	fmt.Fprintln(w, "======")
	fmt.Fprintln(w, result.ErrorSummary())
}

func failedPluginsPhrase(count int) string {
	if count == 1 {
		return "1 plugin failed"
	}
	return fmt.Sprintf("%d plugins failed", count)
}

type recommendationColumns struct {
	status   bool
	pricing  bool
	impact   bool
	scores   bool
	warnings bool
}

// recommendationColumnsFor turns on each optional column that some row fills.
func recommendationColumnsFor(recs []engine.Recommendation) recommendationColumns {
	return recommendationColumns{
		status:   hasStatusAnnotations(recs),
		pricing:  hasSpotRecommendations(recs),
		impact:   hasImpactMetrics(recs),
		scores:   hasScores(recs),
		warnings: hasSupportWarnings(recs),
	}
}

// header returns the heading line and the rule under it.
func (c recommendationColumns) header() (string, string) {
	header, rule := "RESOURCE\tACTION TYPE\tDESCRIPTION\tSAVINGS", "--------\t-----------\t-----------\t-------"
	if c.status {
		header = "STATUS\t" + header
		rule = "------\t" + rule
	}
	if c.pricing {
		header += "\tPRICING"
		rule += "\t-------"
	}
	if c.impact {
		header += "\tIMPACT"
		rule += "\t------"
	}
	if c.scores {
		header += "\tRISK\tFALSE POS\tWORTH\tPRIORITY\tREVIEW\tGROUP"
		rule += "\t----\t---------\t-----\t--------\t------\t-----"
	}
	if c.warnings {
		header += "\tWARNING"
		rule += "\t-------"
	}
	return header, rule
}

func hasSpotRecommendations(recs []engine.Recommendation) bool {
	return slices.ContainsFunc(recs, func(r engine.Recommendation) bool { return r.PricingCategory.IsSpot() })
}

func hasImpactMetrics(recs []engine.Recommendation) bool {
	return slices.ContainsFunc(recs, func(r engine.Recommendation) bool {
		return r.ImpactDetail.HasImpactMetrics()
	})
}

func hasSupportWarnings(recs []engine.Recommendation) bool {
	return slices.ContainsFunc(recs, func(r engine.Recommendation) bool { return r.SupportWarning != "" })
}

// writeRecommendationRow writes a single recommendation row to the tabwriter.
func writeRecommendationRow(tw *tabwriter.Writer, rec engine.Recommendation, cols recommendationColumns) {
	savings := ""
	if rec.ShowsSavings() {
		savings = fmt.Sprintf("%.2f %s", rec.EstimatedSavings, rec.Currency)
	}

	// Truncate long descriptions
	description := rec.Description
	const maxDescLen = 50
	if len(description) > maxDescLen {
		description = description[:maxDescLen-3] + "..."
	}

	row := fmt.Sprintf("%s\t%s\t%s\t%s",
		rec.ResourceID, formatActionTypeLabel(rec.Type), description, savings)
	if cols.status {
		status := rec.Status
		if status == "" {
			status = statusActive
		}
		row = fmt.Sprintf("%s\t%s", status, row)
	}
	if cols.pricing {
		row += "\t" + rec.SpotDisplay()
	}
	if cols.impact {
		row += "\t" + rec.ImpactDetail.ImpactDisplay()
	}
	if cols.scores {
		row += "\t" + scoreCells(rec.Scores)
	}
	if cols.warnings {
		row += "\t" + rec.SupportWarning
	}
	fmt.Fprintln(tw, row)
}

// renderRecommendationsJSON renders recommendations in JSON format.
func renderRecommendationsJSON(
	w io.Writer,
	result *engine.RecommendationsResult,
	paginationMeta *pagination.PaginationMeta,
) error {
	// Build summary from recommendations
	summary := buildJSONSummary(result.Recommendations)

	output := recommendationsJSONOutput{
		Summary:         summary,
		Recommendations: make([]recommendationJSON, 0, len(result.Recommendations)),
		TotalSavings:    result.TotalSavings,
		Currency:        result.Currency,
		Profile:         displayedUsageProfile(result.Profile),
		Errors:          result.Errors,
		Pagination:      paginationMeta,
		Scoring:         newScoringJSON(result.Scoring),
	}

	for _, rec := range result.Recommendations {
		jsonRec := newRecommendationJSON(rec)
		output.Recommendations = append(output.Recommendations, jsonRec)
	}

	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		return fmt.Errorf("encoding JSON: %w", err)
	}
	return nil
}

// renderRecommendationsNDJSON renders recommendations in NDJSON format.
// The first line is a summary object with type: "summary", followed by
// individual recommendation objects.
func renderRecommendationsNDJSON(
	w io.Writer,
	result *engine.RecommendationsResult,
	paginationMeta *pagination.PaginationMeta,
) error {
	encoder := json.NewEncoder(w)

	// Build and emit summary as first line
	jsonSum := buildJSONSummary(result.Recommendations)
	summary := ndjsonSummary{
		Type:              "summary",
		TotalCount:        jsonSum.TotalCount,
		TotalSavings:      jsonSum.TotalSavings,
		Currency:          jsonSum.Currency,
		Profile:           displayedUsageProfile(result.Profile),
		CountByActionType: jsonSum.CountByActionType,
		SavingsByAction:   jsonSum.SavingsByAction,
		AnomalyOverspend:  jsonSum.TotalAnomalyOverspend,
		Pagination:        paginationMeta,
		Scoring:           newScoringJSON(result.Scoring),
		Errors:            result.Errors,
	}
	if err := encoder.Encode(summary); err != nil {
		return fmt.Errorf("encoding NDJSON summary: %w", err)
	}

	// Emit individual recommendations
	for _, rec := range result.Recommendations {
		jsonRec := newRecommendationJSON(rec)
		if err := encoder.Encode(jsonRec); err != nil {
			return fmt.Errorf("encoding NDJSON: %w", err)
		}
	}
	return nil
}

// hasStatusAnnotations returns true if any recommendation has a non-empty, non-Active status.
// This is used to conditionally display the Status column in table output.
func hasStatusAnnotations(recs []engine.Recommendation) bool {
	for _, rec := range recs {
		if rec.Status != "" && rec.Status != statusActive {
			return true
		}
	}
	return false
}

// formatActionTypeLabel returns a human-readable label for an action type.
// Uses the proto utilities for consistent label formatting across the codebase.
func formatActionTypeLabel(actionType string) string {
	return proto.ActionTypeLabelFromString(actionType)
}

// isBrokenPipe checks if an error is a broken pipe error (SIGPIPE).
// This occurs when output is piped to commands like `head` that close the pipe early.
// T049: Handle SIGPIPE gracefully for streaming output.
func isBrokenPipe(err error) bool {
	if err == nil {
		return false
	}
	// Check for EPIPE (broken pipe) error
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno == syscall.EPIPE
	}
	// Also check error message as fallback
	return strings.Contains(err.Error(), "broken pipe")
}

// mergeDismissedRecommendations loads the local dismissal store and appends
// dismissed/snoozed recommendations to the result with status annotations.
// Active recommendations already in the result are not duplicated.
func mergeDismissedRecommendations(ctx context.Context, result *engine.RecommendationsResult) error {
	log := logging.FromContext(ctx)

	store, err := loadDismissalStore()
	if err != nil {
		return fmt.Errorf("loading dismissal store for merge: %w", err)
	}

	allRecords := store.GetAllRecords()
	if len(allRecords) == 0 {
		return nil
	}

	originalLen := len(result.Recommendations)

	mergeDismissalRecordsIntoResult(allRecords, result)

	mergedCount := len(result.Recommendations) - originalLen

	log.Debug().Ctx(ctx).
		Int("dismissed_merged", mergedCount).
		Int("merged_total", len(result.Recommendations)).
		Msg("merged dismissed recommendations into results")

	return nil
}

// mergeDismissalRecordsIntoResult appends dismissed/snoozed records into the result,
// skipping any that match active recommendations. A record matches by
// recommendation id, or by resource, action type, and description together,
// which is the same recommendation returned under a new id (aws-public mints a
// new id on every call). Another recommendation on the same resource, even
// one with the same action type, does not hide the record. The merged list is
// put back in the canonical order, as every other surface shows it.
func mergeDismissalRecordsIntoResult(records map[string]*config.DismissalRecord, result *engine.RecommendationsResult) {
	type sameRecommendation struct{ resourceID, actionType, description string }
	activeRecommendations := make(map[sameRecommendation]bool, len(result.Recommendations))
	activeRecommendationIDs := make(map[string]bool, len(result.Recommendations))
	for _, rec := range result.Recommendations {
		activeRecommendations[sameRecommendation{rec.ResourceID, rec.Type, rec.Description}] = true
		if rec.ID != "" {
			activeRecommendationIDs[rec.ID] = true
		}
	}

	for _, record := range records {
		// Skip active (undismissed) records — they are kept only for history
		if record.Status == config.StatusActive {
			continue
		}

		if record.LastKnown != nil &&
			activeRecommendations[sameRecommendation{
				record.LastKnown.ResourceID, record.LastKnown.Type, record.LastKnown.Description,
			}] {
			continue
		}
		// Check the recommendation ID against active recommendation IDs
		if activeRecommendationIDs[record.RecommendationID] {
			continue
		}

		// Determine display status
		status := engine.RecommendationStatusDismissed
		if record.Status == config.StatusSnoozed {
			status = engine.RecommendationStatusSnoozed
		}

		var rec engine.Recommendation
		if record.LastKnown != nil {
			rec = engine.RecommendationFromSnapshot(record.RecommendationID, status, record.LastKnown)
		} else {
			rec = engine.Recommendation{
				ID:          record.RecommendationID,
				Status:      status,
				ResourceID:  record.RecommendationID,
				Description: fmt.Sprintf("%s recommendation (no details available)", status),
			}
		}

		result.Recommendations = append(result.Recommendations, rec)
	}
	engine.SortRecommendations(result.Recommendations)
}

// JSON output structures for recommendations.
type recommendationsJSONOutput struct {
	Summary         jsonSummary                  `json:"summary"`
	Recommendations []recommendationJSON         `json:"recommendations"`
	TotalSavings    float64                      `json:"total_savings"`
	Currency        string                       `json:"currency"`
	Profile         string                       `json:"profile"`
	Errors          []engine.RecommendationError `json:"errors,omitempty"`
	Pagination      *pagination.PaginationMeta   `json:"pagination,omitempty"`
	Scoring         *scoringJSON                 `json:"scoring,omitempty"`
}

// jsonSummary represents the summary section in JSON output.
type jsonSummary = engine.RecommendationSummary

// ndjsonSummary represents the summary line in NDJSON output.
type ndjsonSummary struct {
	Type              string                       `json:"type"`
	TotalCount        int                          `json:"total_count"`
	TotalSavings      float64                      `json:"total_savings"`
	Currency          string                       `json:"currency"`
	Profile           string                       `json:"profile"`
	CountByActionType map[string]int               `json:"count_by_action_type"`
	SavingsByAction   map[string]float64           `json:"savings_by_action_type"`
	AnomalyOverspend  float64                      `json:"total_anomaly_overspend,omitempty"`
	Pagination        *pagination.PaginationMeta   `json:"pagination,omitempty"`
	Scoring           *scoringJSON                 `json:"scoring,omitempty"`
	Errors            []engine.RecommendationError `json:"errors,omitempty"`
}

type recommendationJSON struct {
	ResourceID       string  `json:"resource_id"`
	ActionType       string  `json:"action_type"`
	Description      string  `json:"description"`
	EstimatedSavings float64 `json:"estimated_savings,omitempty"`
	Currency         string  `json:"currency,omitempty"`
	Status           string  `json:"status,omitempty"`

	// URN and Location name the one stack resource ResourceID matches and where
	// it is declared; ActionDetail is the plugin's concrete change.
	URN          string                          `json:"urn,omitempty"`
	Location     *sourcepos.Location             `json:"location,omitempty"`
	ActionDetail *recommendationActionDetailJSON `json:"action_detail,omitempty"`

	ID              string                      `json:"id,omitempty"`
	Category        string                      `json:"category,omitempty"`
	Priority        string                      `json:"priority,omitempty"`
	ConfidenceScore *float64                    `json:"confidence_score,omitempty"`
	Source          string                      `json:"source,omitempty"`
	CreatedAt       *time.Time                  `json:"created_at,omitempty"`
	Metadata        map[string]string           `json:"metadata,omitempty"`
	Reasoning       []string                    `json:"reasoning,omitempty"`
	Impact          *recommendationImpactJSON   `json:"impact,omitempty"`
	Resource        *recommendationResourceJSON `json:"resource,omitempty"`
	Scores          *recommendationScoresJSON   `json:"scores,omitempty"`

	PricingCategory      string  `json:"pricing_category,omitempty"`
	SpotInterruptionRisk float64 `json:"spot_interruption_risk,omitempty"`
	SupportWarning       string  `json:"support_warning,omitempty"`
}

type impactMetricJSON struct {
	Kind       string  `json:"kind,omitempty"`
	Value      float64 `json:"value"`
	Unit       string  `json:"unit,omitempty"`
	Provenance string  `json:"provenance,omitempty"`
}

type impactMetricChangeJSON struct {
	Kind      string            `json:"kind"`
	Unit      string            `json:"unit,omitempty"`
	Current   *impactMetricJSON `json:"current,omitempty"`
	Projected *impactMetricJSON `json:"projected,omitempty"`
	Delta     *float64          `json:"delta,omitempty"`
}

type recommendationImpactJSON struct {
	ProjectionPeriod       string                   `json:"projection_period,omitempty"`
	CurrentCost            float64                  `json:"current_cost,omitempty"`
	ProjectedCost          float64                  `json:"projected_cost,omitempty"`
	SavingsPercentage      float64                  `json:"savings_percentage,omitempty"`
	ImplementationCost     *float64                 `json:"implementation_cost,omitempty"`
	MigrationEffortHours   *float64                 `json:"migration_effort_hours,omitempty"`
	CurrentImpactMetrics   []impactMetricJSON       `json:"current_impact_metrics,omitempty"`
	ProjectedImpactMetrics []impactMetricJSON       `json:"projected_impact_metrics,omitempty"`
	ImpactMetricChanges    []impactMetricChangeJSON `json:"impact_metric_changes,omitempty"`
}

type recommendationResourceJSON struct {
	Name         string                         `json:"name,omitempty"`
	Provider     string                         `json:"provider,omitempty"`
	ResourceType string                         `json:"resource_type,omitempty"`
	Region       string                         `json:"region,omitempty"`
	SKU          string                         `json:"sku,omitempty"`
	Tags         map[string]string              `json:"tags,omitempty"`
	Utilization  *recommendationUtilizationJSON `json:"utilization,omitempty"`
}

type recommendationUtilizationJSON struct {
	CPUPercent     float64            `json:"cpu_percent,omitempty"`
	MemoryPercent  float64            `json:"memory_percent,omitempty"`
	StoragePercent float64            `json:"storage_percent,omitempty"`
	NetworkInMbps  float64            `json:"network_in_mbps,omitempty"`
	NetworkOutMbps float64            `json:"network_out_mbps,omitempty"`
	CustomMetrics  map[string]float64 `json:"custom_metrics,omitempty"`
}

// newRecommendationJSON maps an engine recommendation to its JSON/NDJSON representation.
func newRecommendationJSON(rec engine.Recommendation) recommendationJSON {
	out := recommendationJSON{
		ResourceID:       rec.ResourceID,
		ActionType:       rec.Type,
		Description:      rec.Description,
		EstimatedSavings: rec.EstimatedSavings,
		Currency:         rec.Currency,
		Status:           string(rec.Status),
		URN:              rec.URN,
		Location:         rec.Location,
		ActionDetail:     newActionDetailJSON(rec.ActionDetail),
		ID:               rec.ID,
		Category:         rec.Category,
		Priority:         rec.Priority,
		ConfidenceScore:  rec.ConfidenceScore,
		Source:           rec.Source,
		CreatedAt:        rec.CreatedAt,
		Metadata:         rec.Metadata,
		Reasoning:        rec.Reasoning,
		Scores:           newScoresJSON(rec.Scores),

		PricingCategory:      string(rec.PricingCategory),
		SpotInterruptionRisk: rec.SpotInterruptionRisk,
		SupportWarning:       rec.SupportWarning,
	}

	if d := rec.ImpactDetail; d != nil {
		out.Impact = &recommendationImpactJSON{
			ProjectionPeriod:       d.ProjectionPeriod,
			CurrentCost:            d.CurrentCost,
			ProjectedCost:          d.ProjectedCost,
			SavingsPercentage:      d.SavingsPercentage,
			ImplementationCost:     d.ImplementationCost,
			MigrationEffortHours:   d.MigrationEffortHours,
			CurrentImpactMetrics:   newImpactMetricsJSON(d.CurrentImpactMetrics),
			ProjectedImpactMetrics: newImpactMetricsJSON(d.ProjectedImpactMetrics),
			ImpactMetricChanges:    newImpactMetricChangesJSON(d.ImpactMetricChanges()),
		}
	}

	if r := rec.ResourceInfo; r != nil {
		out.Resource = &recommendationResourceJSON{
			Name:         r.Name,
			Provider:     r.Provider,
			ResourceType: r.ResourceType,
			Region:       r.Region,
			SKU:          r.SKU,
			Tags:         r.Tags,
		}
		out.Resource.Utilization = newUtilizationJSON(r.Utilization)
	}

	return out
}

// buildJSONSummary constructs the summary structure for JSON/NDJSON output.
func buildJSONSummary(recommendations []engine.Recommendation) jsonSummary {
	return engine.BuildRecommendationSummary(recommendations)
}

// showProgressIndicator displays a spinner with batch progress for queries >500ms.
// This function is designed to run in a goroutine and will only show progress if
// the operation takes longer than 500ms.
func showProgressIndicator(
	ctx context.Context,
	cmd *cobra.Command,
	resources []engine.ResourceDescriptor,
) {
	// Wait before showing progress
	timer := time.NewTimer(progressDelayMS * time.Millisecond)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		// Operation completed before threshold
		return
	case <-timer.C:
		// Operation exceeded threshold, show progress
	}

	// Only show progress if stderr is a terminal
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return
	}

	// Spinner frames
	spinnerFrames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	frameIndex := 0

	// Calculate total batches
	totalBatches := len(resources) / progressBatchSize
	if len(resources)%progressBatchSize > 0 {
		totalBatches++
	}

	ticker := time.NewTicker(progressTickerMS * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Update spinner frame
			frame := spinnerFrames[frameIndex%len(spinnerFrames)]
			frameIndex++

			// Show spinner with resource count and estimated batches
			msg := fmt.Sprintf("\r%s Fetching recommendations for %d resources (%d batches)...",
				frame, len(resources), totalBatches)
			fmt.Fprint(cmd.ErrOrStderr(), msg)
		}
	}
}
