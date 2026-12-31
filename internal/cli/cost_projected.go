package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/spec"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/support"
	"github.com/rshade/finfocus/internal/webui"
)

// getBudgetScopeFilter returns the budget-scope flag value or empty string if not set.
func getBudgetScopeFilter(cmd *cobra.Command) string {
	if flag := cmd.Flag("budget-scope"); flag != nil {
		return flag.Value.String()
	}
	return ""
}

// displayErrorSummary prints an error summary to the command output.
// It only displays for table format since JSON/NDJSON formats include errors in their structure.
func displayErrorSummary(
	cmd *cobra.Command,
	resultWithErrors *engine.CostResultWithErrors,
	outputFormat engine.OutputFormat,
) {
	if resultWithErrors.HasErrors() && outputFormat == engine.OutputTable {
		cmd.Println() // Add blank line before error summary
		cmd.Println("ERRORS")
		cmd.Println("======")
		cmd.Print(resultWithErrors.ErrorSummary())
	}
}

// costProjectedParams holds the parameters for the projected cost command execution.
type costProjectedParams struct {
	openPlugins         projectedPluginOpener
	publicInstall       publicInstaller
	reportParser        func(webui.ParserSource)
	pulumiJSONPath      string
	terraformPlan       string
	pulumiState         string
	terraformState      string
	inputPath           string
	detectedFile        string
	inputFormat         string
	parseOptions        []string
	specDir             string
	adapter             string
	output              string
	filter              []string
	utilization         float64
	jobs                int
	showBreakdown       bool
	pricingSpecFallback bool
	explain             bool
	lifetime            bool
	horizon             int
}

// NewCostProjectedCmd returns a Cobra command configured to calculate projected costs
// from a Pulumi preview JSON and render the results in table, JSON, or NDJSON formats.
// The command accepts either an explicit Pulumi preview JSON file or will auto-detect
// and run a Pulumi preview in the current project when the --pulumi-json flag is omitted.
//
// The command registers the following flags:
//   - --pulumi-json: optional path to a Pulumi preview JSON output (auto-detected if omitted).
//   - --terraform-state: optional path to a Terraform state file (mutually exclusive with --pulumi-json).
//   - --spec-dir: directory containing pricing specification files.
//   - --adapter: restricts execution to a single adapter plugin.
//   - --output: output format ("table", "json", or "ndjson").
//   - --filter: repeatable resource filter expressions (e.g., "type=aws:ec2/instance").
//   - --utilization: utilization rate for sustainability calculations (0.0 to 1.0).
//   - --jobs, -j: number of parallel workers (0 = auto based on CPU count).
//   - --show-breakdown: per-component sub-rows in table output. JSON and NDJSON ignore it.
//   - --pricing-spec-fallback: price from plugin GetPricingSpec before local YAML
//     when GetProjectedCost misses. Default off. Overrides cost.pricing_spec_fallback
//     when the flag is set.
//   - --explain: show GetPricingSpec billing mode, unit, rate, source, assumptions,
//     and tiers beside each resource. Display only; the calculated cost is unchanged.
//
// The returned command is ready to be added to the application's command tree.
func NewCostProjectedCmd() *cobra.Command {
	return newCostProjectedCmd(nil)
}

type projectedPluginOpener func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error)

// projectedOpener collects failures for both parser and pricing plugin opens.
func projectedOpener(failures *[]engine.PluginStartupError) projectedPluginOpener {
	return func(ctx context.Context, adapter string, audit *auditContext) ([]*pluginhost.Client, func(), error) {
		return openPluginsReporting(ctx, adapter, audit, true, func(name string, err error) {
			*failures = append(*failures, engine.PluginStartupError{Name: name, Message: err.Error()})
		})
	}
}

func newCostProjectedCmd(open projectedPluginOpener) *cobra.Command {
	params := costProjectedParams{openPlugins: open}

	cmd := &cobra.Command{
		Use:   "projected",
		Short: "Calculate projected costs from a Pulumi or Terraform plan",
		Long: `Calculate projected costs by analyzing a Pulumi preview JSON output.

When --pulumi-json is omitted, finfocus automatically detects the Pulumi project
in the current directory and runs 'pulumi preview --json' to generate the input.
Use --stack to target a specific stack during auto-detection.

In a Terraform directory, runs OpenTofu plan and show without init.
Use --terraform-plan to read saved show -json output without planning, or
--terraform-state to price an existing state file. Inputs are mutually exclusive.
--include-workspace includes the workspace in Terraform history for this run;
otherwise cost.terraform.include_workspace applies. Pulumi ignores this setting.

For other projects, finfocus detects CloudFormation, Bicep, Helm and Kustomize
inputs and uses an installed parser plugin. Use --input to select a file or
directory and --input-format to specify a plugin format (cfn, bicep, helm,
kustomize). --parse-option key=value passes a format-specific option; dotted
keys nest, as in parameters.AWS::Region=us-east-1. When an update or
replacement lacks previous properties, the previous price and change are
unknown (null in JSON).`,
		Example: costProjectedExample,
		RunE: func(cmd *cobra.Command, _ []string) error {
			output, err := resolvedCommandOutput(cmd, params.output)
			if err != nil {
				return err
			}
			params.output = output
			defer pricingUpdates(cmd)()
			return executeCostProjected(cmd, params)
		},
	}

	// --pulumi-json is intentionally optional (not MarkFlagRequired) to support
	// automatic Pulumi project detection via FindProject + preview.
	cmd.Flags().StringVar(&params.pulumiJSONPath, "pulumi-json", "",
		"Path to Pulumi preview JSON output (optional; auto-detected from Pulumi project if omitted)")
	cmd.Flags().
		StringVar(&params.pulumiState, "pulumi-state", "", "Path to Pulumi stack export JSON")
	addIncludeWorkspaceFlag(cmd)
	cmd.Flags().StringVar(&params.terraformPlan, "terraform-plan", "",
		"Path to tofu show -json output; does not run tofu")
	cmd.Flags().StringVar(&params.terraformState, "terraform-state", "",
		"Path to a Terraform state file (terraform.tfstate); mutually exclusive with --pulumi-json")
	cmd.Flags().StringVar(&params.inputPath, flagInput, "",
		"File or directory to parse")
	cmd.Flags().StringVar(&params.inputFormat, flagInputFormat, "",
		"Parser format, e.g. cfn or helm")
	cmd.Flags().StringArrayVar(&params.parseOptions, parseOptionFlag, []string{},
		"Parser option as key=value")
	cmd.Flags().
		StringVar(&params.specDir, "spec-dir", "", "Directory containing pricing spec files")
	cmd.Flags().StringVar(&params.adapter, "adapter", "", "Use only the specified adapter plugin")
	cmd.Flags().StringVar(
		&params.output, "output", "", "Output format: table, json, or ndjson (default from output.default_format, else table)")
	cmd.Flags().StringArrayVar(&params.filter, "filter", []string{},
		"Resource filter expressions (e.g., 'type=aws:ec2/instance')")
	cmd.Flags().Float64Var(
		&params.utilization, "utilization", 1.0, "Utilization rate for sustainability calculations (0.0 to 1.0)")
	cmd.Flags().IntVarP(&params.jobs, "jobs", "j", 0,
		"Number of parallel workers (0 = auto based on CPU count)")
	cmd.Flags().BoolVar(&params.showBreakdown, "show-breakdown", false,
		"Show per-component cost sub-rows in table output")
	cmd.Flags().BoolVar(&params.pricingSpecFallback, "pricing-spec-fallback", false,
		"Price from plugin GetPricingSpec before local YAML when projected cost is missing")
	cmd.Flags().BoolVar(&params.explain, "explain", false,
		"Show plugin GetPricingSpec details for each resource without changing the cost")
	cmd.Flags().BoolVar(&params.lifetime, "lifetime", false,
		"Add each resource's cost from now to its end of support, or --horizon months if sooner")
	cmd.Flags().IntVar(&params.horizon, "horizon", support.DefaultLifetimeHorizonMonths,
		fmt.Sprintf("Months --lifetime covers at most, from 1 to %d", support.MaxLifetimeHorizonMonths))
	addProjectedBasisFlag(cmd)
	addAccessibilityFlags(cmd)
	scopeAccessibilityFlagsToBudget(cmd)

	return cmd
}

const costProjectedExample = `  # Auto-detect from Pulumi project
  finfocus cost projected

  # Specific stack
  finfocus cost projected --stack production

  # Explicit file (existing behavior)
  finfocus cost projected --pulumi-json plan.json

  # Filter resources by type
  finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2/instance"

  # Output as JSON
  finfocus cost projected --pulumi-json plan.json --output json

  # Use a specific adapter plugin
  finfocus cost projected --pulumi-json plan.json --adapter aws-plugin

  # Use custom spec directory
  finfocus cost projected --pulumi-json plan.json --spec-dir ./custom-specs

  # Price from plugin GetPricingSpec before local YAML
  finfocus cost projected --pulumi-json plan.json --pricing-spec-fallback

  # Show how each price was derived
  finfocus cost projected --pulumi-json plan.json --explain`

// validateCostProjectedParams validates the projected cost command parameters
// before any expensive work begins (plan loading, plugin startup) so invalid
// input fails fast.
func validateCostProjectedParams(params costProjectedParams) error {
	if params.jobs < 0 {
		return fmt.Errorf("--jobs must be non-negative, got %d", params.jobs)
	}

	// A Pulumi preview and state file combine, as they do for overview.
	pulumiOnly := params.terraformPlan == "" && params.terraformState == "" && params.inputPath == ""
	if err := validateInputPaths(
		params.terraformPlan, params.pulumiJSONPath, params.pulumiState, params.terraformState, params.inputPath,
	); err != nil && !pulumiOnly {
		return err
	}

	if params.utilization < 0.0 || params.utilization > 1.0 {
		return fmt.Errorf("utilization must be between 0.0 and 1.0, got %f", params.utilization)
	}

	if params.lifetime {
		if err := support.ValidateLifetimeHorizon(params.horizon); err != nil {
			return fmt.Errorf("--horizon: %w", err)
		}
	}

	if !isValidOutputFormat(engine.OutputFormat(config.GetOutputFormat(params.output))) {
		return fmt.Errorf(
			"unsupported output format: %s (supported: table, json, ndjson)",
			params.output,
		)
	}

	return nil
}

// pricingSpecFallbackEnabled reports whether projected cost should call
// GetPricingSpec before local YAML. An explicitly set CLI flag wins.
// Otherwise cost.pricing_spec_fallback is used. Both default to off.
func pricingSpecFallbackEnabled(changed, flagValue bool, cfg *config.Config) bool {
	if changed {
		return flagValue
	}
	if cfg == nil {
		return false
	}
	return cfg.Cost.PricingSpecFallback
}

// pricingSpecFallbackForCmd resolves the fallback setting for a parsed command.
// It is the single place that reads whether --pricing-spec-fallback was set.
func pricingSpecFallbackForCmd(cmd *cobra.Command, flagValue bool, cfg *config.Config) bool {
	return pricingSpecFallbackEnabled(cmd.Flags().Changed("pricing-spec-fallback"), flagValue, cfg)
}

const emptyPlanWarning = "Warning: the plan has no resources to price, so the $0 total is not an estimate. " +
	"A default `pulumi preview --json` omits unchanged resources; make the plan with `--show-sames` " +
	"or run `finfocus overview` to see the whole stack."

// warnIfPlanEmpty reports whether the plan holds nothing to price (no resources,
// or only Pulumi bookkeeping types such as the root stack) and says so on stderr,
// so a $0 total is not read as an estimate. It looks at the loaded plan, before
// any --filter or pricing, so neither a filter nor a missing plugin triggers it.
func warnIfPlanEmpty(cmd *cobra.Command, resources []engine.ResourceDescriptor) bool {
	if !planHasNothingToPrice(resources) {
		return false
	}
	fmt.Fprintln(cmd.ErrOrStderr(), emptyPlanWarning)
	return true
}

func planHasNothingToPrice(resources []engine.ResourceDescriptor) bool {
	for _, r := range resources {
		if r.Origin == engine.OriginPlan && !engine.IsPulumiInternalType(r.Type) {
			return false
		}
	}
	return true
}

// applyProjectedFilters applies --filter, recording an invalid expression in the
// log and audit trail and returning it as a validation error.
func applyProjectedFilters(
	ctx context.Context,
	params costProjectedParams,
	audit *auditContext,
	resources []engine.ResourceDescriptor,
) ([]engine.ResourceDescriptor, error) {
	filtered, err := ApplyFilters(ctx, resources, params.filter)
	if err != nil {
		logging.FromContext(ctx).Error().Ctx(ctx).Err(err).Msg("invalid filter expression")
		audit.logFailure(ctx, err)
		return nil, toValidationError(ctx, fmt.Errorf("applying filters: %w", err))
	}
	return filtered, nil
}

// evaluateProjectedBudget checks the projected after-cost against the budget.
func evaluateProjectedBudget(
	cmd *cobra.Command, output string, diff *engine.DiffResult, resources []engine.ResourceDescriptor,
) error {
	spend := budgetSpend{
		Results: diff.AfterCosts(),
		Total:   diff.Summary.TotalAfter,
		Basis:   engine.SpendBasisFullPeriod,
		Tags:    engine.BudgetTagIndex(resources),
	}
	return evaluateBudgetStatusForOutput(cmd, spend, output, storedBudgetFlagOverrides(cmd))
}

// carryInventoryRefs resolves cross-resource references over the whole
// inventory, with plugin type resolution applied the way pricing will see it,
// and hands each filtered resource the tags it earned. A filter keeps the
// resources it matches, but their references still point at everything it
// dropped. The filter itself matched on the types as loaded, so filtered keeps
// them. The result is nothing when the inventory has no references.
func carryInventoryRefs(
	ctx context.Context,
	clients []*pluginhost.Client,
	store cache.Cache,
	inventory, filtered []engine.ResourceDescriptor,
) {
	if !slices.ContainsFunc(inventory, func(r engine.ResourceDescriptor) bool { return len(r.Refs) > 0 }) {
		return
	}
	resolved := resolveResourceTypes(ctx, clients, store, inventory)
	engine.ResolveInventoryRefs(ctx, resolved)
	byID := make(map[string]*engine.ResolvedRefs, len(resolved))
	for _, resource := range resolved {
		if resource.ID != "" && resource.Resolved != nil {
			byID[resource.ID] = resource.Resolved
		}
	}
	for i := range filtered {
		filtered[i].Resolved = byID[filtered[i].ID]
	}
}

const noChangesMessage = "No changes. Projected monthly cost is zero."

// projectedUnchanged reports a Terraform or OpenTofu plan with no changes
// through writeUnchanged, then records the empty projection.
func projectedUnchanged(
	ctx context.Context,
	cmd *cobra.Command,
	audit *auditContext,
	format string,
	renderEmpty func() error,
) error {
	if err := writeUnchanged(cmd, format, renderEmpty); err != nil {
		audit.logFailure(ctx, err)
		return err
	}
	recordTerraformProjection(ctx, cmd, nil)
	audit.logSuccess(ctx, 0, 0)
	return nil
}

// writeUnchanged prints the no-change sentence for human output. JSON and
// NDJSON instead write the command's own empty document through renderEmpty,
// so stdout stays parseable, and the sentence moves to stderr.
func writeUnchanged(cmd *cobra.Command, format string, renderEmpty func() error) error {
	if !isStructuredOutputFormat(format) {
		cmd.Println(noChangesMessage)
		return nil
	}
	if err := renderEmpty(); err != nil {
		return err
	}
	cmd.PrintErrln(noChangesMessage)
	return nil
}

// renderUnchangedProjected reports a Terraform plan with no changes, naming the
// horizon when --lifetime asks for one.
func renderUnchangedProjected(
	ctx context.Context, cmd *cobra.Command, audit *auditContext, params costProjectedParams,
	resources []engine.ResourceDescriptor, failures *[]engine.PluginStartupError,
) error {
	params.showBreakdown = false
	diff := unchangedProjectedDiff()
	if policyErr := addUnchangedPolicy(ctx, cmd, params, resources, diff); policyErr != nil {
		if err := ctx.Err(); err != nil {
			audit.logFailure(ctx, err)
			return err
		}
		// This report needs no plugin or price, so only the policy part is lost.
		cmd.PrintErrf("Policy results are not available: %v\n", policyErr)
	}
	diff.PluginStartupErrors = *failures
	err := projectedUnchanged(ctx, cmd, audit, params.output, func() error {
		return renderProjectedDiff(cmd, params, diff)
	})
	if err != nil {
		return err
	}
	if !isStructuredOutputFormat(params.output) {
		if err = engine.WriteUnchangedPolicy(cmd.OutOrStdout(), diff); err != nil {
			return err
		}
	}
	if !params.lifetime {
		return nil
	}
	out := cmd.OutOrStdout()
	if isStructuredOutputFormat(params.output) {
		out = cmd.ErrOrStderr()
	}
	_, err = fmt.Fprintf(out, "Lifetime cost over %d months is zero.\n", params.horizon)
	return err
}

// applyLifetime adds lifetime costs to diff when --lifetime asks for them.
func applyLifetime(diff *engine.DiffResult, params costProjectedParams) error {
	if !params.lifetime {
		return nil
	}
	return engine.PopulateDiffLifetime(diff, time.Now().UTC(), params.horizon)
}

// unchangedProjectedDiff is the diff of a plan with no changes. Nothing is
// priced, so JSON sets emptyPlan as it does for an empty Pulumi preview.
func unchangedProjectedDiff() *engine.DiffResult {
	return &engine.DiffResult{
		EmptyPlan: true,
		Summary:   engine.DiffSummary{Currency: defaultCurrency},
	}
}

// addUnchangedPolicy adds the policy results for a Terraform plan that changes
// nothing. Without a policy source it adds nothing. The report prices none of
// these resources, so they are priced here only to weight the results.
func addUnchangedPolicy(
	ctx context.Context, cmd *cobra.Command, params costProjectedParams,
	inventory []engine.ResourceDescriptor, unchanged *engine.DiffResult,
) error {
	if len(inventory) == 0 {
		return nil
	}
	clients, cleanup, err := params.openPlugins(ctx, params.adapter, nil)
	if err != nil {
		return err
	}
	defer cleanup()
	if len(policySources(clients)) == 0 {
		return nil
	}
	resources, err := ApplyFilters(ctx, inventory, params.filter)
	if err != nil {
		return err
	}
	eng, cacheStore, cacheCleanup, err := newProjectedEngine(ctx, cmd, params, clients)
	if err != nil {
		return err
	}
	defer cacheCleanup()
	carryInventoryRefs(ctx, clients, cacheStore, inventory, resources)
	diff, err := eng.GetProjectedCostDiff(ctx, resolveResourceTypes(ctx, clients, cacheStore, resources))
	if err != nil {
		return err
	}
	unchanged.Policy, unchanged.BasisErrors = diff.Policy, diff.BasisErrors
	return nil
}

func projectedLoadError(
	ctx context.Context,
	params costProjectedParams,
	audit *auditContext,
	err error,
) error {
	audit.logFailure(ctx, err)
	userInput := errors.Is(err, ErrNoProjectMarker) ||
		params.terraformState != "" || params.pulumiJSONPath != "" || params.terraformPlan != "" ||
		params.pulumiState != "" || params.inputPath != ""
	if userInput {
		return toValidationError(ctx, err)
	}
	return err
}

func validateProjectedRun(ctx context.Context, cmd *cobra.Command, params costProjectedParams) error {
	if err := validateCostProjectedParams(params); err != nil {
		return toValidationError(ctx, err)
	}
	return rejectBadAutoInstall(ctx, cmd)
}

// reopenProjectedPlugins installs missing public pricing plugins, then opens
// plugins. An install that follows an earlier open closes those clients first.
func reopenProjectedPlugins(
	ctx context.Context,
	cmd *cobra.Command,
	params costProjectedParams,
	audit *auditContext,
	clients []*pluginhost.Client,
	cleanup func(),
	inventory, filtered []engine.ResourceDescriptor,
) ([]*pluginhost.Client, func(), error) {
	installed, installErr := installPlanPlugins(
		ctx, cmd, params.adapter, projectedInstallProviders(inventory, filtered), params.publicInstall,
	)
	if installErr != nil {
		return clients, cleanup, installErr
	}
	if installed && clients != nil {
		if cleanup != nil {
			cleanup()
		}
		cleanup = func() {}
		clients = nil
	}
	opened, openedCleanup, err := ensurePlugins(ctx, cmd, params, audit, clients, filtered)
	if err != nil {
		return clients, cleanup, err
	}
	previous := cleanup
	return opened, func() {
		if openedCleanup != nil {
			openedCleanup()
		}
		if previous != nil {
			previous()
		}
	}, nil
}

// executeCostProjected runs the projected cost calculation pipeline and renders output.
// It returns an error if any step (validation, loading, calculation, rendering) fails.
func executeCostProjected(cmd *cobra.Command, params costProjectedParams) error {
	ctx := cmd.Context()
	params.output = resolveOutputFormatWithConfig(cmd, params.output)

	if err := validateProjectedRun(ctx, cmd, params); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, engine.ContextKeyUtilization, params.utilization)

	log := logging.FromContext(ctx)
	log.Debug().Ctx(ctx).Str("operation", "cost_projected").Str("plan_path", params.pulumiJSONPath).
		Msg("starting projected cost calculation")

	audit := newCostProjectedAudit(ctx, params)
	var failures []engine.PluginStartupError
	if params.openPlugins == nil {
		params.openPlugins = projectedOpener(&failures)
	}

	resources, unchanged, snapshot, clients, cleanup, err := loadProjectedWithPlugins(ctx, cmd, params, audit)
	if err != nil {
		return err
	}
	defer func() {
		if cleanup != nil {
			cleanup()
		}
	}()
	if unchanged {
		return renderUnchangedProjected(ctx, cmd, audit, params, resources, &failures)
	}

	emptyPlan := warnForProjectedPlan(cmd, resources, snapshot)
	inventory := resources
	resources, err = applyProjectedFilters(ctx, params, audit, resources)
	if err != nil {
		return err
	}

	clients, cleanup, err = reopenProjectedPlugins(
		ctx, cmd, params, audit, clients, cleanup, inventory, resources,
	)
	if err != nil {
		return err
	}

	eng, cacheStore, cacheCleanup, err := newProjectedEngine(ctx, cmd, params, clients)
	if err != nil {
		return err
	}
	defer cacheCleanup()
	carryInventoryRefs(ctx, clients, cacheStore, inventory, resources)
	// No-op for Pulumi-sourced resources; see resolveResourceTypes.
	resources = resolveResourceTypes(ctx, clients, cacheStore, resources)
	start := time.Now()
	diff, err := eng.GetProjectedCostDiff(ctx, resources)
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Msg("failed to calculate projected costs")
		audit.logFailure(ctx, err)
		return fmt.Errorf("calculating projected costs: %w", err)
	}

	mergeProjectedDiffRecommendations(ctx, eng, resources, diff)
	diff.PluginStartupErrors = failures
	diff.EmptyPlan = emptyPlan
	setProjectedStackSummary(diff, snapshot)

	if renderErr := renderProjectedDiff(cmd, params, diff); renderErr != nil {
		return renderErr
	}

	printTimingOutput(cmd, start, len(resources), params.output)

	log.Info().Ctx(ctx).Str("operation", "cost_projected").Int("result_count", len(diff.Entries)).
		Dur("duration_ms", time.Since(audit.start)).Msg("projected cost calculation complete")

	return finishProjectedCost(ctx, cmd, params, audit, diff, resources)
}

// finishProjectedCost records a projection only after its budget check passes.
func finishProjectedCost(
	ctx context.Context, cmd *cobra.Command, params costProjectedParams,
	audit *auditContext, diff *engine.DiffResult, resources []engine.ResourceDescriptor,
) error {
	if budgetErr := evaluateProjectedBudget(cmd, params.output, diff, resources); budgetErr != nil {
		audit.logFailure(ctx, budgetErr)
		return toAxExitError(ctx, budgetErr)
	}
	recordProjection(ctx, cmd, params, diff.ListAfterCosts())
	audit.logSuccess(ctx, len(diff.Entries), diff.Summary.TotalAfter)
	return nil
}

// newCostProjectedAudit creates the audit context for the projected-cost
// command, recording the input source selected by params: the Terraform state
// path, the Pulumi plan path, or "auto-detect" when neither flag is set.
func newCostProjectedAudit(ctx context.Context, params costProjectedParams) *auditContext {
	auditParams := map[string]string{auditKeyOutput: params.output}
	switch {
	case params.inputPath != "":
		auditParams["input"] = params.inputPath
		auditParams["input_format"] = params.inputFormat
	case params.terraformState != "":
		auditParams["terraform_state"] = params.terraformState
	case params.pulumiJSONPath != "":
		auditParams[auditKeyPulumiJSON] = params.pulumiJSONPath
	default:
		auditParams[auditKeyPulumiJSON] = "auto-detect"
	}
	if len(params.filter) > 0 {
		auditParams["filter"] = strings.Join(params.filter, ",")
	}
	return newAuditContext(ctx, "cost projected", auditParams)
}

// loadProjectedResources loads resource descriptors for the projected-cost
// command from the source selected by params: a Terraform state file
// (--terraform-state), a Pulumi preview JSON (--pulumi-json), or an
// auto-detected Pulumi preview in the current project.
func loadProjectedResources(
	ctx context.Context,
	cmd *cobra.Command,
	params costProjectedParams,
	audit *auditContext,
) ([]engine.ResourceDescriptor, bool, error) {
	returnProjected, unchanged, _, err := loadProjectedInventory(ctx, cmd, params, audit)
	return returnProjected, unchanged, err
}

func loadProjectedInventory(
	ctx context.Context,
	cmd *cobra.Command,
	params costProjectedParams,
	audit *auditContext,
) ([]engine.ResourceDescriptor, bool, *stackload.Snapshot, error) {
	switch {
	case params.terraformState != "":
		resources, err := loadAndMapTerraformResources(ctx, params.terraformState, audit)
		return resources, false, nil, err
	case params.terraformPlan != "":
		resources, unchanged, err := loadTerraformPlanFile(ctx, cmd, params.terraformPlan)
		return resources, unchanged, nil, err
	case params.pulumiState != "" || params.pulumiJSONPath != "":
		resources, snapshot, err := loadPulumiProjected(ctx, cmd, params)
		return resources, false, snapshot, err
	default:
		source, err := DetectProjectSource(".")
		if err != nil {
			return nil, false, nil, err
		}
		if source.Kind == ProjectKindPulumi {
			resources, snapshot, loadErr := loadPulumiProjected(ctx, cmd, params)
			return resources, false, snapshot, loadErr
		}
		resources, err := loadTerraformDirectory(ctx, cmd, source.Dir)
		return resources, terraformPlanUnchanged(resources), nil, err
	}
}

func warnForProjectedPlan(
	cmd *cobra.Command,
	resources []engine.ResourceDescriptor,
	snapshot *stackload.Snapshot,
) bool {
	empty := planHasNothingToPrice(resources)
	if empty && (snapshot == nil || !snapshot.StateStatus.Loaded) {
		warnIfPlanEmpty(cmd, resources)
	}
	return empty
}

// newProjectedEngine builds the engine cost projected prices with, including the
// policy sources among clients.
func newProjectedEngine(
	ctx context.Context, cmd *cobra.Command, params costProjectedParams, clients []*pluginhost.Client,
) (*engine.Engine, cache.Cache, func(), error) {
	cfg, specDir := projectedPricingConfig(params.specDir)
	eng, cacheStore, cleanup := newEngineWithCache(ctx, cmd, clients, spec.NewLoader(specDir), cfg)
	if err := applyProjectionSettings(cmd, eng, cfg); err != nil {
		cleanup()
		return nil, nil, nil, toValidationError(ctx, err)
	}
	return eng.WithJobs(params.jobs).WithPricingSpecFallback(
		pricingSpecFallbackForCmd(cmd, params.pricingSpecFallback, cfg),
	).WithExplainPricing(params.explain).WithPolicySources(policySources(clients)), cacheStore, cleanup, nil
}

func projectedPricingConfig(specDir string) (*config.Config, string) {
	cfg := config.GetGlobalConfig()
	if specDir == "" {
		specDir = cfg.SpecDir
	}
	return cfg, specDir
}
