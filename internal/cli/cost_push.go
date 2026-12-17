package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/writers"
	pulumiwriter "github.com/rshade/finfocus/internal/writers/pulumi"
	"github.com/rshade/finfocus/pkg/version"
)

const (
	stackPathPartsWithProject = 3
	stackPathPartsWithOrg     = 2
	outputFormatText          = "text"
)

type costPushGatherResult struct {
	rows   []engine.OverviewRow
	labels publicationLabels
}

// publicationLabels name the choices a publication's amounts were priced with.
type publicationLabels struct {
	usageProfile   string
	projectedBasis string
}

type costPushDeps struct {
	now           func() time.Time
	httpClient    *http.Client
	resolveTarget func(ctx context.Context, stackFlag string) (esc.Session, pulumicloud.StackRef, error)
	gatherState   func(ctx context.Context, cmd *cobra.Command, params overviewParams, dateRange engine.DateRange) (costPushGatherResult, error)
}

// NewCostPushCmd creates the `finfocus cost push` command.
func NewCostPushCmd() *cobra.Command {
	var outputFormat string

	cmd := &cobra.Command{
		Use:   "push",
		Short: "Publish deployed stack costs to Pulumi Cloud",
		Long: `Compute deployed-state projected and month-to-date costs using the same
calculations as 'finfocus overview --state-only' and publish them to Pulumi Cloud
as stack tags (finfocus:projected, finfocus:mtd, finfocus:unpriced) and a
finfocus-cost stack annotation.

Use --project-dir to discover and price a Pulumi project outside the working
directory. Without it, discovery starts in the working directory.
FINFOCUS_PROJECT_DIR selects configuration only.`,
		Example: `  # Publish deployed costs for the current stack
  finfocus cost push

  # Preview tags and annotation size without writing
  finfocus cost push --dry-run

  # Publish a specific stack as JSON
  finfocus cost push --stack prod --output json

  # Preview costs for a project in another directory
  finfocus cost push --project-dir ./infra --stack prod --dry-run`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCostPush(cmd, costPushDeps{})
		},
	}

	cmd.Flags().StringVar(&outputFormat, "output", outputFormatText, "Output format (text, json)")
	addProjectedBasisFlag(cmd)
	return cmd
}

func utcMTDWindow(now time.Time) engine.DateRange {
	end := now.UTC()
	start := time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, time.UTC)
	if !end.After(start) {
		end = start.Add(time.Second)
	}
	return engine.DateRange{Start: start, End: end}
}

// buildDeployedPublication converts deployed-state overview rows into a whitelisted
// Publication using engine.ComputeOverviewResult without adding cost logic.
func buildDeployedPublication(
	rows []engine.OverviewRow,
	dateRange engine.DateRange,
	stack pulumicloud.StackRef,
	stackVersion int,
	labels publicationLabels,
	now time.Time,
) (writers.Publication, error) {
	nowUTC := now.UTC()
	overview := engine.ComputeOverviewResult(rows, nowUTC.Day())
	return writers.BuildPublication(writers.PublicationInput{
		Org:             stack.Org,
		Project:         stack.Project,
		Stack:           stack.Stack,
		StackVersion:    stackVersion,
		GeneratedAt:     nowUTC,
		FinFocusVersion: version.Current(),
		UsageProfile:    labels.usageProfile,
		ProjectedBasis:  labels.projectedBasis,
		Period:          dateRange,
		Overview:        overview,
	})
}

func runCostPush(cmd *cobra.Command, deps costPushDeps) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	outputFlag, _ := cmd.Flags().GetString("output")
	output := resolveOutputFormat(cmd, "output", outputFlag)
	if output != outputFormatText && output != outputFormatJSON {
		return unsupportedOutputError(ctx, output, "text, json")
	}

	if deps.now == nil {
		deps.now = time.Now
	}
	if deps.resolveTarget == nil {
		deps.resolveTarget = func(resolveCtx context.Context, flag string) (esc.Session, pulumicloud.StackRef, error) {
			projectDir, _ := cmd.Flags().GetString("project-dir")
			return resolveDefaultCostPushTarget(resolveCtx, flag, projectDir, deps.httpClient)
		}
	}
	if deps.gatherState == nil {
		deps.gatherState = gatherDeployedOverviewState
	}

	return executeCostPush(ctx, cmd, output, deps)
}

func executeCostPush(
	ctx context.Context,
	cmd *cobra.Command,
	output string,
	deps costPushDeps,
) error {
	log := logging.FromContext(ctx)

	dryRun := dryRunRequested(cmd)
	stackFlag := stackFlagName(cmd)

	log.Debug().
		Ctx(ctx).
		Str("component", "cost_push").
		Str("operation", "validate").
		Bool("dry_run", dryRun).
		Msg("validating Pulumi Cloud stack target")

	session, stackRef, err := deps.resolveTarget(ctx, stackFlag)
	if err != nil {
		return err
	}

	metaClient := pulumicloud.NewMetadataClient(session, deps.httpClient)
	meta, err := metaClient.GetStack(ctx, stackRef)
	if err != nil {
		return pulumiwriter.MapMetadataError(err, stackRef)
	}
	if !dryRun {
		if err = pulumiwriter.RefuseDuringDeployment(meta, stackRef); err != nil {
			return err
		}
	}

	now := deps.now().UTC()
	dateRange := utcMTDWindow(now)
	ctx, params := costPushParams(ctx, cmd, stackFlag, output)

	log.Info().
		Ctx(ctx).
		Str("component", "cost_push").
		Str("operation", "gather").
		Str("stack", stackRef.Path()).
		Int("stack_version", meta.Version).
		Msg("gathering deployed stack costs")

	gathered, err := deps.gatherState(ctx, cmd, params, dateRange)
	if err != nil {
		return err
	}

	pub, err := buildDeployedPublication(
		gathered.rows,
		dateRange,
		stackRef,
		meta.Version,
		gathered.labels,
		now,
	)
	if err != nil {
		return err
	}

	log.Info().
		Ctx(ctx).
		Str("component", "cost_push").
		Str("operation", "write").
		Str("stack", pub.StackPath()).
		Int("stack_version", pub.StackVersion).
		Bool("dry_run", dryRun).
		Int("resource_count", len(pub.Resources)).
		Msg("publishing stack costs")

	writer := pulumiwriter.NewWriter(metaClient)
	result, writeErr := writer.Write(ctx, pub, writers.WriteOptions{DryRun: dryRun})
	if len(result.Outcomes) > 0 {
		if renderErr := renderCostPushResult(cmd, output, result); renderErr != nil && writeErr == nil {
			return renderErr
		}
	}
	if writeErr != nil {
		return pulumiwriter.MapMetadataError(writeErr, stackRef)
	}

	log.Info().
		Ctx(ctx).
		Str("component", "cost_push").
		Str("operation", "complete").
		Str("stack", result.Stack).
		Int("stack_version", result.StackVersion).
		Bool("dry_run", dryRun).
		Int("annotation_bytes", result.AnnotationBytes).
		Msg("cost push complete")
	return nil
}

// costPushParams builds the deployed-state load parameters for the selected
// project and binds that project's ESC source to the returned context.
func costPushParams(
	ctx context.Context,
	cmd *cobra.Command,
	stackFlag, output string,
) (context.Context, overviewParams) {
	projectDir, _ := cmd.Flags().GetString("project-dir")
	return bindProjectDirESC(ctx, cmd, projectDir), overviewParams{
		projectDir: projectDir,
		stack:      stackFlag,
		stateOnly:  true,
		output:     output,
		cfg:        config.New(),
	}
}

// bindProjectDirESC rebinds the ESC source to the stack of the project that
// --project-dir selects, so pricing plugins receive that stack's environment
// imports. The root pre-run binds the working directory's project; without the
// flag that is the priced project, and ctx is returned unchanged.
func bindProjectDirESC(ctx context.Context, cmd *cobra.Command, projectDir string) context.Context {
	if projectDir == "" {
		return ctx
	}
	root, ok := esc.SourceFromContext(ctx)
	if !ok || root == nil {
		return ctx
	}
	opts := root.Options()
	opts.Stack = loadESCStack(cmd, projectDir)
	return esc.WithSource(ctx, esc.NewSource(opts))
}

func resolveDefaultCostPushTarget(
	ctx context.Context,
	stackFlag, startDir string,
	httpClient *http.Client,
) (esc.Session, pulumicloud.StackRef, error) {
	if startDir == "" {
		startDir = "."
	}
	source, srcErr := DetectProjectSource(startDir)
	if srcErr != nil {
		return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
			ctx, fmt.Errorf("pulumi project required for cost push: %w", srcErr),
		)
	}
	if source.Kind != ProjectKindPulumi {
		return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
			ctx, errors.New("cost push supports Pulumi Cloud stacks only"),
		)
	}

	projectDir, err := pulumi.FindProject(startDir)
	if err != nil {
		return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
			ctx, fmt.Errorf("find Pulumi project: %w", err),
		)
	}
	selected := strings.TrimSpace(stackFlag)
	if selected == "" {
		selected, err = pulumi.GetCurrentStack(ctx, projectDir)
		if err != nil {
			return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
				ctx, fmt.Errorf("resolve current Pulumi stack (pass --stack): %w", err),
			)
		}
	}
	stackCtx, err := pulumi.LoadStackContext(projectDir, selected)
	if err != nil {
		return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
			ctx, fmt.Errorf("load stack context: %w", err),
		)
	}

	session, fail := esc.DiscoverSession(os.Getenv, stackCtx.BackendURL, stackCtx.Stack)
	if fail != nil {
		if fail.Category == esc.CategoryUnsupportedBackend {
			return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
				ctx, errors.New("cost push requires a Pulumi Cloud backend (non-cloud backend is not supported)"),
			)
		}
		return esc.Session{}, pulumicloud.StackRef{}, toValidationError(ctx, fmt.Errorf(
			"cost push requires a Pulumi Cloud login and organization (%s): run pulumi login or set PULUMI_ACCESS_TOKEN",
			fail.Category,
		))
	}

	stackRef := parseStackRef(session.Org, stackCtx.ProjectName, stackCtx.Stack)
	avail := pulumicloud.DetectWithClient(ctx, session, stackRef, httpClient)
	if !avail.Available {
		switch avail.Reason {
		case pulumicloud.NonCloudBackend, pulumicloud.InsecureBackend:
			return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
				ctx, fmt.Errorf("cost push requires a Pulumi Cloud backend (%s)", avail.Reason),
			)
		case pulumicloud.NotLoggedIn, pulumicloud.UnknownStack:
			return esc.Session{}, pulumicloud.StackRef{}, toValidationError(
				ctx, fmt.Errorf("pulumi cloud stack unavailable (%s)", avail.Reason),
			)
		case pulumicloud.TokenRejected:
			return esc.Session{}, pulumicloud.StackRef{}, fmt.Errorf(
				"%w for %s",
				pulumicloud.ErrUnauthorized,
				stackRef.Path(),
			)
		case pulumicloud.NoPermission:
			return esc.Session{}, pulumicloud.StackRef{}, pulumiwriter.MapMetadataError(
				pulumicloud.ErrForbidden,
				stackRef,
			)
		case pulumicloud.Unreachable:
			return esc.Session{}, pulumicloud.StackRef{}, errors.New("pulumi cloud backend unreachable")
		}
	}
	return avail.Session, stackRef, nil
}

func parseStackRef(org, projectName, stack string) pulumicloud.StackRef {
	parts := strings.Split(strings.TrimSpace(stack), "/")
	stackName := stack
	switch len(parts) {
	case stackPathPartsWithProject:
		if org == "" {
			org = parts[0]
		}
		if projectName == "" {
			projectName = parts[1]
		}
		stackName = parts[2]
	case stackPathPartsWithOrg:
		if org == "" {
			org = parts[0]
		}
		stackName = parts[1]
	}
	return pulumicloud.StackRef{
		Org:     org,
		Project: projectName,
		Stack:   stackName,
	}
}

func gatherDeployedOverviewState(
	ctx context.Context,
	cmd *cobra.Command,
	params overviewParams,
	dateRange engine.DateRange,
) (costPushGatherResult, error) {
	labels, err := resolvePublicationLabels(cmd, params.cfg)
	if err != nil {
		return costPushGatherResult{}, toValidationError(ctx, err)
	}
	audit := newAuditContext(ctx, "cost_push", map[string]string{
		auditKeyOutput: params.output,
	})
	pipe := newOverviewPipeline(overviewPipelineConfig{
		cmd:            cmd,
		params:         params,
		dateRange:      dateRange,
		audit:          audit,
		loader:         plainOverviewLoader,
		wantBudget:     false,
		budgetFallback: false,
		dismissalRows:  true,
	})
	defer func() {
		if cleanup := pipe.Cleanup(); cleanup != nil {
			cleanup()
		}
	}()
	if runErr := pipe.Run(ctx); runErr != nil {
		return costPushGatherResult{}, runErr
	}
	result := pipe.Result()
	return costPushGatherResult{
		rows:   result.Rows,
		labels: labels,
	}, nil
}

// resolvePublicationLabels resolves the usage profile and projected basis a
// push prices with, from the command's flags and the merged config.
func resolvePublicationLabels(cmd *cobra.Command, cfg *config.Config) (publicationLabels, error) {
	source := usageProfileSource(cfg)
	profile, err := resolveUsageProfile(cmd, source)
	if err != nil {
		return publicationLabels{}, err
	}
	basis, err := resolveProjectedBasis(cmd, source)
	if err != nil {
		return publicationLabels{}, err
	}
	return publicationLabels{
		usageProfile:   config.UsageProfileLabel(profile),
		projectedBasis: string(basis),
	}, nil
}

func renderCostPushResult(cmd *cobra.Command, output string, res writers.WriteResult) error {
	if output == outputFormatJSON {
		return writeJSON(cmd, res)
	}
	return renderCostPushText(cmd.OutOrStdout(), res)
}

func renderCostPushText(w io.Writer, res writers.WriteResult) error {
	display := res.Display()
	if _, err := fmt.Fprintf(w, "Stack: %s\nCoverage: %s\n", display.Stack, display.Coverage); err != nil {
		return err
	}
	if display.BasisNote != "" {
		if _, err := fmt.Fprintf(w, "Basis: %s\n", display.BasisNote); err != nil {
			return err
		}
	}
	for _, o := range display.Outcomes {
		if _, err := fmt.Fprintf(w, "  %-20s %-14s %s\n", o.Target, o.Status, o.Detail); err != nil {
			return err
		}
	}
	return nil
}
