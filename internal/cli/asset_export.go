package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/pkg/version"
)

// assetPricingTimeout ends a scheduled export whose plugin never answers. The
// dashboard has its own query limit.
const assetPricingTimeout = 5 * time.Minute

type assetExportParams struct {
	outputFile     string
	includeRetired bool
	stack          string
	pulumiState    string
	pulumiJSON     string
	terraformState string
	adapter        string
}

// assetInventory is the resources one export covers and the stack they belong
// to. Terraform input has no Pulumi stack or project.
type assetInventory struct {
	resources []engine.ResourceDescriptor
	stack     string
	project   string
	terraform bool
	// terraformState is the state or plan file of Terraform input. It is empty
	// when the dashboard loaded the current directory's own plan.
	terraformState string
	// omitted counts the unchanged resources a preview file leaves out.
	omitted int
}

// NewAssetExportCmd creates the `finfocus asset export` command.
func NewAssetExportCmd() *cobra.Command {
	var params assetExportParams

	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export stack resources as an asset register with costs",
		Long: `Export a stack's resources as an asset register: one row per resource with its
identity, dates, tags, projected monthly cost, and month-to-date actual cost.

--format is the root flag. This command accepts csv (the default), json, and
cyclonedx, a CycloneDX 1.5 JSON BOM.

A cost no plugin reports is left empty, and with no plugins the export still
succeeds. Actual cost needs a bill: when the bill lacks some days, the amount
includes the plugin's estimate for them, as in cost actual, but a resource with
no bill is left empty.
--include-retired adds destroyed resources from the stack's cost history,
flagged as retired and left out of the totals. It needs the deployed stack, so
it cannot be combined with --pulumi-json. A preview also leaves out unchanged
resources unless it was made with --show-sames. With --terraform-state, run it from the
Terraform directory that holds the state file.`,
		Example: `  # Export the current stack as CSV
  finfocus asset export

  # Export as JSON to a file, with destroyed resources from cost history
  finfocus asset export --stack prod --format json --include-retired --output-file assets.json

  # Export a saved Terraform state as a CycloneDX BOM
  finfocus asset export --terraform-state terraform.tfstate --format cyclonedx`,
		// Args runs before ax.Execute resolves --format, as in cost history export.
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.NoArgs(cmd, args); err != nil {
				return toValidationError(commandContext(cmd), err)
			}
			return rememberExportFormat(cmd, engine.AssetFormatCSV, engine.AssetFormatCycloneDX)
		},
		// Cobra checks the flag groups after this, with a plain error that exits 1.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			return toValidationError(commandContext(cmd), cmd.ValidateFlagGroups())
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAssetExport(cmd, params)
		},
	}

	cmd.Flags().StringVar(&params.outputFile, "output-file", "",
		"Write the register to this file instead of stdout")
	cmd.Flags().BoolVar(&params.includeRetired, "include-retired", false,
		"Add destroyed resources from cost history, flagged as retired and left out of totals")
	cmd.Flags().StringVar(&params.stack, "stack", "",
		"Pulumi stack to export (default: the selected stack)")
	cmd.Flags().StringVar(&params.pulumiState, "pulumi-state", "",
		"Path to Pulumi state JSON from 'pulumi stack export'")
	cmd.Flags().StringVar(&params.pulumiJSON, "pulumi-json", "",
		"Path to Pulumi preview JSON output")
	cmd.Flags().StringVar(&params.terraformState, "terraform-state", "",
		"Path to Terraform state JSON file")
	cmd.Flags().StringVar(&params.adapter, "adapter", "",
		"Use only this plugin for costs")
	cmd.MarkFlagsMutuallyExclusive("pulumi-state", "pulumi-json", "terraform-state")

	return cmd
}

func runAssetExport(cmd *cobra.Command, params assetExportParams) error {
	ctx := commandContext(cmd)
	format, err := assetExportFormat(cmd)
	if err != nil {
		return toValidationError(ctx, err)
	}
	if params.includeRetired && params.pulumiJSON != "" {
		return toValidationError(ctx,
			fmt.Errorf("--include-retired cannot be used with --pulumi-json: %w", engine.ErrRetiredNeedsState))
	}
	if _, err = resolveUsageProfile(cmd, config.GetGlobalConfig()); err != nil {
		return toValidationError(ctx, err)
	}
	inventory, err := loadAssetInventory(ctx, params)
	if err != nil {
		return err
	}

	if inventory.omitted > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: the preview leaves out %d unchanged resources, so the register "+
			"is not the whole stack. Use --pulumi-state, or create the preview with --show-sames.\n", inventory.omitted)
	}

	now := time.Now().UTC()
	costs, err := openAssetCosts(ctx, cmd, params.adapter, inventory.resources, now)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: some costs could not be read and are left empty: %v\n", err)
	}
	var retired []engine.RetiredAsset
	if params.includeRetired {
		if retired, err = loadRetiredAssets(ctx, "", terraformWorkspaceFromConfig(), inventory); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "Warning: retired resources are not included: %v\n", err)
		}
	}
	if ctx.Err() != nil {
		return fmt.Errorf("exporting assets: %w", ctx.Err())
	}
	register := newAssetRegister(inventory.stack, inventory.resources, costs, retired, now)
	return writeAssetExport(ctx, cmd, params.outputFile, format, register)
}

// assetExportFormat reads the export format; without --format it is CSV.
func assetExportFormat(cmd *cobra.Command) (string, error) {
	raw, ok := exportFormatFromContext(cmd)
	if !ok {
		if flag := cmd.Flags().Lookup("format"); flag != nil && flag.Changed {
			raw = flag.Value.String()
		}
	}
	return engine.ValidateAssetFormat(raw)
}

func newAssetRegister(
	stack string,
	resources []engine.ResourceDescriptor,
	costs assetCosts,
	retired []engine.RetiredAsset,
	now time.Time,
) engine.AssetRegister {
	register := engine.BuildAssetRegister(stack, resources, costs.projected, costs.actual, retired, now)
	register.ToolVersion = version.GetVersion()
	return register
}

func loadAssetInventory(ctx context.Context, params assetExportParams) (assetInventory, error) {
	switch {
	case params.terraformState != "":
		resources, err := loadAndMapTerraformResources(ctx, params.terraformState, nil)
		if err != nil {
			return assetInventory{}, toValidationError(ctx, err)
		}
		return assetInventory{resources: resources, terraform: true, terraformState: params.terraformState}, nil
	case params.pulumiState != "":
		snapshot, err := stackload.LoadState(ctx, stackload.Source{StatePath: params.pulumiState})
		if err != nil {
			return assetInventory{}, toValidationError(ctx, fmt.Errorf("loading Pulumi state: %w", err))
		}
		return savedAssetInventory(ctx, params.stack, snapshot, snapshot.UniqueDeployedDescriptors())
	case params.pulumiJSON != "":
		snapshot, err := stackload.LoadPlan(ctx, stackload.Source{PlanPath: params.pulumiJSON})
		if err != nil {
			return assetInventory{}, toValidationError(ctx, fmt.Errorf("loading Pulumi preview: %w", err))
		}
		inventory, err := savedAssetInventory(ctx, params.stack, snapshot, liveDescriptors(snapshot.Descriptors()))
		inventory.omitted = snapshot.OmittedUnchanged
		return inventory, err
	}
	if source, err := DetectProjectSource("."); err == nil && source.Kind == ProjectKindTerraform {
		return assetInventory{}, toValidationError(ctx,
			errors.New("a Terraform directory needs --terraform-state with a saved state file"))
	}
	_, stack, err := detectPulumiProject(ctx, params.stack)
	if err != nil {
		return assetInventory{}, err
	}
	snapshot, err := loadDeployedSnapshot(ctx, stack)
	if err != nil {
		return assetInventory{}, err
	}
	resources := snapshot.UniqueDeployedDescriptors()
	project, _ := snapshotIdentity(snapshot)
	return assetInventory{resources: resources, stack: stack, project: project}, nil
}

// savedAssetInventory takes the stack from the file's own URNs. A --stack that
// names another one would add that stack's history to this file's resources.
func savedAssetInventory(
	ctx context.Context,
	flag string,
	snapshot *stackload.Snapshot,
	resources []engine.ResourceDescriptor,
) (assetInventory, error) {
	project, stack := snapshotIdentity(snapshot)
	if flag != "" {
		flagProject, flagStack := history.SplitStack(flag)
		if stack != "" && flagStack != stack || project != "" && flagProject != "" && flagProject != project {
			return assetInventory{}, toValidationError(
				ctx,
				fmt.Errorf(
					"--stack %s does not match the stack %q of project %q in the input file",
					flag,
					stack,
					project,
				),
			)
		}
		stack = flag
	}
	return assetInventory{resources: resources, stack: stack, project: project}, nil
}

// assetCosts holds the plugin results for the exported resources.
type assetCosts struct {
	projected []engine.CostResult
	actual    []engine.CostResult
}

// openAssetCosts prices resources with the installed plugins. No plugins is not
// an error: the register then has no costs.
func openAssetCosts(
	ctx context.Context,
	cmd *cobra.Command,
	adapter string,
	resources []engine.ResourceDescriptor,
	now time.Time,
) (assetCosts, error) {
	if len(resources) == 0 {
		return assetCosts{}, nil
	}
	clients, cleanup, err := openPluginsHinting(ctx, adapter, nil, false)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return assetCosts{}, err
	}
	if len(clients) == 0 {
		return assetCosts{}, nil
	}
	eng, store, cacheCleanup := newEngineWithCache(ctx, cmd, clients, nil, config.GetGlobalConfig())
	defer cacheCleanup()
	if err = applyUsageProfile(cmd, eng, config.GetGlobalConfig()); err != nil {
		return assetCosts{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, assetPricingTimeout)
	defer cancel()
	return priceAssets(ctx, eng, clients, store, adapter, resources, now)
}

// priceAssets is the register's one cost query, for the command and the
// dashboard. It returns what it could read with the error of what it could not.
func priceAssets(
	ctx context.Context,
	eng *engine.Engine,
	clients []*pluginhost.Client,
	store cache.Cache,
	adapter string,
	resources []engine.ResourceDescriptor,
	now time.Time,
) (assetCosts, error) {
	// Resolution rewrites types on a copy: the register keeps the type the
	// state file names.
	priced := resolveResourceTypes(ctx, clients, store, cloneWebResources(resources))

	var costs assetCosts
	projected, projectedErr := eng.GetProjectedCostWithErrors(ctx, priced)
	if projected != nil {
		costs.projected = projected.Results
		logAssetErrors(ctx, "projected", projected.Errors)
	}
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if !now.After(month) {
		return costs, projectedErr
	}
	actual, actualErr := eng.GetActualCostWithOptionsAndErrors(ctx, engine.ActualCostRequest{
		Resources: priced, From: month, To: now, Adapter: adapter, SkipStateEstimate: true,
	})
	if actual != nil {
		costs.actual = actual.Results
		logAssetErrors(ctx, "actual", actual.Errors)
	}
	return costs, errors.Join(projectedErr, actualErr, ctx.Err())
}

func logAssetErrors(ctx context.Context, basis string, details []engine.ErrorDetail) {
	for _, detail := range details {
		logging.FromContext(ctx).Warn().Ctx(ctx).
			Str("component", "cli").
			Str("operation", "asset_export").
			Str("basis", basis).
			Str("resource_id", detail.ResourceID).
			Err(detail.Error).
			Msg("asset cost lookup failed")
	}
}

// loadRetiredAssets reads the exported stack's own cost history. An empty dir
// is the configured history directory.
func loadRetiredAssets(
	ctx context.Context,
	dir string,
	includeWorkspace bool,
	inventory assetInventory,
) ([]engine.RetiredAsset, error) {
	target, err := assetHistoryTarget(ctx, dir, includeWorkspace, inventory)
	if err != nil {
		return nil, err
	}
	db, err := openHistoryTargetReadExisting(target)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return readRetiredAssets(db, inventory.resources)
}

func assetHistoryTarget(
	ctx context.Context,
	dir string,
	includeWorkspace bool,
	inventory assetInventory,
) (historyTarget, error) {
	if inventory.terraform {
		if inventory.terraformState != "" && !stateInTerraformDir(inventory.terraformState) {
			return historyTarget{}, errStateElsewhere
		}
		target, ok, err := terraformHistoryTargetContext(ctx, dir, includeWorkspace)
		if err == nil && !ok {
			err = errStateElsewhere
		}
		return target, err
	}
	if strings.TrimSpace(inventory.stack) == "" {
		return historyTarget{}, errors.New("the input names no stack")
	}
	return resolveHistoryTargetFor(dir, inventory.stack, inventory.project)
}

// errStateElsewhere is a Terraform state file outside the current project. The
// file does not name its project, and another project's history would list that
// project's resources as destroyed.
var errStateElsewhere = errors.New(
	"run the command from the Terraform directory the state belongs to, with the state file in it")

func stateInTerraformDir(statePath string) bool {
	source, err := DetectProjectSource(".")
	return err == nil && source.Kind == ProjectKindTerraform && sameDir(source.Dir, filepath.Dir(statePath))
}

func sameDir(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

func readRetiredAssets(db *history.CostDB, resources []engine.ResourceDescriptor) ([]engine.RetiredAsset, error) {
	snapshots, err := db.Snapshots(time.Time{}, time.Time{})
	if err != nil {
		return nil, fmt.Errorf("reading cost history: %w", err)
	}
	selected, err := history.SelectCurrency(snapshots, history.CurrencyChoice{})
	if err != nil {
		return nil, err
	}
	active := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		active[resource.ID] = struct{}{}
	}
	return engine.RetiredAssetsFromSnapshots(selected.Snapshots, active), nil
}

func writeAssetExport(
	ctx context.Context,
	cmd *cobra.Command,
	outputFile, format string,
	register engine.AssetRegister,
) error {
	if outputFile == "" {
		return engine.WriteAssetRegister(cmd.OutOrStdout(), format, register)
	}
	var document bytes.Buffer
	if err := engine.WriteAssetRegister(&document, format, register); err != nil {
		return err
	}
	return ax.Perform(ctx, func(context.Context) error {
		cmd.PrintErrf("Would write %d assets to %s\n", len(register.Assets), outputFile)
		return nil
	}, func(context.Context) error {
		if err := os.MkdirAll(filepath.Dir(outputFile), 0o750); err != nil {
			return fmt.Errorf("creating the output directory: %w", err)
		}
		if err := os.WriteFile(outputFile, document.Bytes(), 0o600); err != nil {
			return fmt.Errorf("writing the asset register: %w", err)
		}
		return nil
	})
}
