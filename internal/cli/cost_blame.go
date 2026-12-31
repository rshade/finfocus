package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"time"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/cloudhistory"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/sourcepos"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/viewmodel"
)

// pluginUse runs use with the open plugins, which must not be kept after it
// returns. The dashboard holds its query gate only that long, so no other page
// waits for a history download.
type pluginUse func(ctx context.Context, use func(*engine.Engine, []*pluginhost.Client) error) error

// costBlameDeps is everything one report reads. The command and the dashboard
// each fill it from what they already hold; executeCostBlame opens nothing.
type costBlameDeps struct {
	// plugins is nil when no plugin can be asked.
	plugins pluginUse
	// snapshot is nil for a Terraform or parser input, whose resources are in input.
	snapshot *stackload.Snapshot
	input    []engine.ResourceDescriptor
	// rows are priced overview rows. They may be filtered.
	rows []engine.OverviewRow
	// dates is the period rows were priced over.
	dates engine.DateRange
	// store finds the resources that left the stack. It may be nil.
	store   history.Store
	stack   string
	now     time.Time
	daily   blameDailyDeps
	history blameHistoryDeps
}

// executeCostBlame builds the report that the CLI, the MCP tool, and the
// dashboard return, display text included.
func executeCostBlame(ctx context.Context, query blame.Query, deps costBlameDeps) (blame.Report, error) {
	span := blameLoadSpan(query, deps.now)
	all := blameInventory(ctx, deps, span)
	targets, err := filterInventory(all, query.Filter, deps.snapshot)
	if err != nil {
		return blame.Report{}, err
	}
	if query.URN != "" {
		targets = resourcesWithURN(targets, query.URN)
	}
	daily, err := loadBlameDaily(ctx, deps.daily, query, deps.now, targets)
	if err != nil {
		return blame.Report{}, err
	}
	scored := blame.ScoredSpans(query, deps.now, daily.points)
	lifecycle := arrivalDays(targets, scored, span.start, query.CorrelationWindow)
	gaps := gapDays(targets, scored)
	earliest := slices.MinFunc(slices.Concat([]time.Time{query.From}, lifecycle, gaps), time.Time.Compare)
	if query.Direction != blame.DirectionIncrease {
		lifecycle = append(lifecycle, departureDays(targets, scored)...)
	}
	past := blameHistory{source: blame.SourceUnavailable, notes: []string{
		"Only a Pulumi stack has a deployment history and a dependency graph, so no update was matched.",
	}}
	if deps.snapshot != nil {
		past, err = loadBlameHistory(ctx, deps.history, earliest.Add(-query.CorrelationWindow), span.end, all)
		if err != nil {
			return blame.Report{}, err
		}
	}
	in := blame.Input{
		Query: query, Now: deps.now, Stack: deps.stack, Daily: daily.points,
		Targets: blameTargets(targets), Deployments: past.deployments,
	}
	if deps.snapshot != nil {
		in.Graph = deps.snapshot.Graph()
		in.Locations = declaredLocations(deps.snapshot)
	}
	days, err := compareNearShifts(ctx, deps.history, &past, &in, lifecycle, gaps)
	if err != nil {
		return blame.Report{}, err
	}
	if len(days) > 0 {
		if in.Costs, err = blameCostEvidence(ctx, deps); err != nil {
			return blame.Report{}, err
		}
	}
	if err = ctx.Err(); err != nil {
		return blame.Report{}, err
	}
	in.Availability = blame.AvailabilityStatus{
		DailySource: daily.source, DeploymentHistory: past.source, FailedResources: daily.failed,
		Notes: slices.Concat(daily.notes, past.notes, past.comparison.notes()),
	}
	if query.URN != "" && len(targets) == 0 {
		in.Availability.Notes = append(in.Availability.Notes, "No resource in scope has the URN "+query.URN+".")
	}
	report := blame.Analyze(in)
	viewmodel.PopulateBlameDisplay(&report)
	return report, nil
}

// compareNearShifts compares the updates near each shift and each lifecycle day,
// the only ones worth downloading, and gives them to in. The gaps come last: most
// are only days without a bill, and one report compares a limited number of
// updates. It returns the days of the shifts.
func compareNearShifts(
	ctx context.Context, deps blameHistoryDeps, past *blameHistory, in *blame.Input, lifecycle, gaps []time.Time,
) ([]time.Time, error) {
	days := inflectionDays(blame.Analyze(*in))
	compare := func(near []time.Time) error {
		err := past.compareUpdates(ctx, deps, near, in.Query.CorrelationWindow)
		in.Deployments = past.deployments
		return err
	}
	for _, evidence := range [][]time.Time{lifecycle, gaps} {
		if err := compare(slices.Concat(days, evidence)); err != nil {
			return nil, err
		}
		if len(evidence) == 0 {
			continue
		}
		// A proven creation or deletion starts a new baseline, which can show more shifts.
		days = inflectionDays(blame.Analyze(*in))
		if err := compare(days); err != nil {
			return nil, err
		}
	}
	return days, nil
}

// blameInventory lists the deployed resources and the ones that left the stack
// during span.
func blameInventory(ctx context.Context, deps costBlameDeps, span daySpan) []engine.ResourceDescriptor {
	if deps.snapshot == nil {
		return cloneWebResources(deps.input)
	}
	var resources []engine.ResourceDescriptor
	for _, resource := range deps.snapshot.ActualDescriptors() {
		if !engine.IsPulumiInternalType(resource.Type) {
			resources = append(resources, resource)
		}
	}
	engine.ResolveInventoryRefs(ctx, resources)
	stack := deps.history.stack
	if stack.Stack == "" || inputStackMismatch(resources, stack) || inputProjectMismatch(resources, stack) {
		return resources
	}
	// The dashboard serves several stacks from one command context.
	stackCtx := context.WithValue(ctx, historyStackContextKey{}, stack)
	return enrichWithHistoricalResources(stackCtx, deps.store, resources, span.start, span.end)
}

func resourcesWithURN(resources []engine.ResourceDescriptor, urn string) []engine.ResourceDescriptor {
	var matched []engine.ResourceDescriptor
	for _, resource := range resources {
		if resource.ID == urn {
			matched = append(matched, resource)
		}
	}
	return matched
}

func blameTargets(resources []engine.ResourceDescriptor) []blame.Target {
	targets := make([]blame.Target, 0, len(resources))
	for _, resource := range resources {
		targets = append(targets, blame.Target{
			URN: resource.ID, Type: resource.Type, Created: createdTime(resource),
		})
	}
	return targets
}

func declaredLocations(snapshot *stackload.Snapshot) map[string]sourcepos.Location {
	locations := make(map[string]sourcepos.Location)
	for _, resource := range snapshot.State {
		if resource.Location != nil {
			locations[resource.URN] = *resource.Location
		}
	}
	return locations
}

func inflectionDays(report blame.Report) []time.Time {
	days := make([]time.Time, 0, len(report.Inflections))
	for _, inflection := range report.Inflections {
		if day, err := time.Parse(time.DateOnly, inflection.Date); err == nil {
			days = append(days, day)
		}
	}
	return days
}

// arrivalDays returns the first scored day of each resource whose creation time
// is not recorded or belongs to a later creation, and the day after it, whose
// updates decide whether both days are one shift. Only an update proves that such
// a resource is new. A creation time near the first day needs both days too: the
// update that made the resource can have replaced an earlier one. Every arrival counts, whatever the window and direction of
// the report, because a proven one resets the baseline of the days after it. A
// resource that already had a cost on loaded, the first day read, did not arrive.
func arrivalDays(
	resources []engine.ResourceDescriptor, scored map[string]blame.DaySpan, loaded time.Time, window time.Duration,
) []time.Time {
	var days []time.Time
	for _, resource := range resources {
		span, ok := scored[resource.ID]
		if !ok || !span.First.After(loaded) {
			continue
		}
		second := span.First.AddDate(0, 0, 1)
		if !createdBefore(resource, second) || blame.InWindow(span.First, createdTime(resource), window) {
			days = append(days, span.First, second)
		}
	}
	return days
}

// gapDays returns the days on each side of every gap in which a resource could
// have been deleted and created again, and the day after each. Like an arrival, a
// gap counts whatever the window and direction of the report.
func gapDays(resources []engine.ResourceDescriptor, scored map[string]blame.DaySpan) []time.Time {
	var days []time.Time
	for _, resource := range resources {
		for _, gap := range scored[resource.ID].Gaps {
			gone := gap.Before.AddDate(0, 0, 1)
			if !createdBefore(resource, gone) {
				days = append(days, gap.Before, gone, gap.After, gap.After.AddDate(0, 0, 1))
			}
		}
	}
	return days
}

// createdBefore reports whether the resource as it is now is known to be older
// than day. Pulumi records a new creation time each time it creates the URN.
func createdBefore(resource engine.ResourceDescriptor, day time.Time) bool {
	created := createdTime(resource)
	return !created.IsZero() && created.Before(day)
}

// departureDays returns the day after the last scored day of each resource that
// left the stack, or that was created again too late to have a scored day since.
// Such a drop counts only once an update proves the deletion.
func departureDays(resources []engine.ResourceDescriptor, scored map[string]blame.DaySpan) []time.Time {
	var days []time.Time
	for _, resource := range resources {
		span, ok := scored[resource.ID]
		if !ok {
			continue
		}
		if gone := span.Last.AddDate(0, 0, 1); leftStack(resource) || !createdTime(resource).Before(gone) {
			days = append(days, gone)
		}
	}
	return days
}

// blameCommandDeps are the seams command tests replace. A nil field selects the
// production behavior.
type blameCommandDeps struct {
	pipeline anomaliesDeps
	now      func() time.Time
	// readers replaces every daily-cost and deployment-history source.
	readers func(*costBlameDeps)
}

// NewCostBlameCmd returns `cost blame`, which lists the days on which spend
// shifted and the stack updates that explain each shift.
func NewCostBlameCmd() *cobra.Command {
	return newCostBlameCmd(blameCommandDeps{})
}

func newCostBlameCmd(deps blameCommandDeps) *cobra.Command {
	var (
		params overviewParams
		raw    blame.RawQuery
		window time.Duration
		delta  float64
	)
	cmd := &cobra.Command{
		Use:   "blame",
		Short: "Trace daily cost changes to the stack updates behind them",
		Long: `Find the days on which a resource's daily cost shifted, and name the stack
update, the changed inputs, and the line of code behind each shift.

A day is compared with the resource's daily cost before it. Shifts of one day
are grouped, newest day first, and each resource gets one cause:

  Direct              an update changed, created, replaced, or deleted the resource
  Indirect candidate  an update changed a resource wired to it; a lead, not a proof
  Unattributed        no update in the correlation window explains the shift

Daily costs come from the series that "finfocus cost history collect-daily"
stores, and from the plugins for days it does not hold. Updates come from
Pulumi Cloud, from the checkpoints that "finfocus cost history collect" stores,
and from "pulumi stack history". The setting cost.history.pulumi_cloud.enabled
controls Pulumi Cloud and is false by default. Set it to auto to compare the
stack before and after each update; without that, or a collected checkpoint on
each side, an update is listed but what it changed is not verified.

Nothing is added to the cost history or the resource history. With Pulumi Cloud
on, the stored copy of the stack's update list is refreshed.

A cloud bill takes about two days to finish posting, so the default window is
the seven settled days before that. Property names of changed inputs are shown,
never their values.

A Terraform project has no deployment history, so its shifts are listed without
a cause.`,
		Example: `  finfocus cost blame
  finfocus cost blame --from 2026-12-01 --to 2026-12-20 --direction all
  finfocus cost blame --filter type=aws:rds/instance:Instance --min-delta 5
  finfocus cost blame --urn 'urn:pulumi:prod::shop::aws:rds/instance:Instance::db' --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw.Filter = params.filter
			raw.CorrelationWindow = window.String()
			raw.MinDelta = strconv.FormatFloat(delta, 'g', -1, 64)
			return runCostBlame(cmd, params, raw, deps)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&raw.From, "from", "",
		"start date (YYYY-MM-DD or RFC3339; defaults to seven days before the last settled day)")
	flags.StringVar(&raw.To, "to", "",
		"end date, included (YYYY-MM-DD or RFC3339; defaults to the last settled day)")
	flags.StringVar(&raw.Direction, "direction", string(blame.DirectionIncrease),
		"shifts to report: increase, decrease, or all")
	flags.StringVar(&raw.URN, "urn", "", "report only the resource with this exact URN")
	flags.DurationVar(&window, "correlation-window", blame.DefaultCorrelationWindow,
		"how far before the end of a day an update can explain it (at most 720h)")
	flags.Float64Var(&delta, "min-delta", blame.DefaultMinDelta,
		"smallest daily shift to report, in the stack's currency")
	flags.StringVar(&params.pulumiState, "pulumi-state", "", "path to Pulumi state JSON")
	flags.StringVarP(&params.adapter, "adapter", "a", "", "restrict to a specific adapter plugin")
	flags.StringSliceVarP(&params.filter, "filter", "f", nil,
		"resource filters (key=value; keys: type, status, provider)")
	flags.StringVar(&params.output, "output", "", "output format (table, json, ndjson)")
	// These declarations use existing command flags and fixed valid schema values.
	_ = ax.DeclareCapability(cmd, ax.CapabilityReadOnly,
		"Reads costs and deployment history without changing resources or recording costs; "+
			"may refresh the cached Pulumi Cloud update list")
	_ = ax.DeclareFlagEnum(cmd, "direction", string(blame.DirectionIncrease),
		string(blame.DirectionDecrease), string(blame.DirectionAll))
	return cmd
}

// runCostBlame validates every input before any state is loaded, runs the
// overview pipeline, and renders the report.
func runCostBlame(cmd *cobra.Command, params overviewParams, raw blame.RawQuery, deps blameCommandDeps) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	output, err := resolvedCommandOutput(cmd, params.output)
	if err != nil {
		return err
	}
	params.output = output
	clock := deps.now
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	query, err := blame.ParseQuery(raw, now)
	if err != nil {
		return toValidationError(ctx, err)
	}
	if err = validateInfrastructureInputs(cmd); err != nil {
		return toValidationError(ctx, err)
	}
	if params.cfg == nil {
		params.cfg = config.New()
	}
	if _, err = resolveUsageProfile(cmd, usageProfileSource(params.cfg)); err != nil {
		return toValidationError(ctx, err)
	}
	if params.pulumiState == "" {
		params.stack = stackFlagName(cmd)
	}
	params.stateOnly = true
	dates, err := resolveOverviewDateRange("", "", now)
	if err != nil {
		return err
	}
	audit := newAuditContext(ctx, "cost blame", map[string]string{
		auditKeyPulumiState: params.pulumiState, auditKeyOutput: params.output,
	})
	stores := openSharedStores(ctx, cmd, params.cfg)
	defer stores.Close(ctx)
	loader := deps.pipeline.loader
	if loader == nil {
		loader = plainOverviewLoader
	}
	pipe := newOverviewPipeline(overviewPipelineConfig{
		cmd: cmd, params: params, dateRange: dates, audit: audit, loader: loader, stores: stores,
		openPlugins: deps.pipeline.openPlugins, newEngine: deps.pipeline.newEngine,
		enrichRows: deps.pipeline.enrichRows, skipIdentityRecording: true,
	})
	var report blame.Report
	reportErr := errors.New("overview finished without producing rows")
	// The report prices days through the plugins, so it runs while they are open.
	pipe.OnReady = func(result OverviewPipelineResult) {
		blameDeps := newCostBlameDeps(ctx, blameSource{
			result: result, params: params, config: config.GetGlobalConfig(), stores: stores, dates: dates, now: now,
		})
		if deps.readers != nil {
			deps.readers(&blameDeps)
		}
		report, reportErr = executeCostBlame(ctx, query, blameDeps)
	}
	if err = runOverviewPipeline(ctx, pipe); err != nil {
		return err
	}
	if reportErr != nil {
		audit.logFailure(ctx, reportErr)
		return blameError(ctx, reportErr)
	}
	if err = renderBlame(cmd, params.output, report); err != nil {
		audit.logFailure(ctx, err)
		return err
	}
	audit.logSuccess(ctx, report.Considered, 0)
	return nil
}

// blameError gives a Pulumi Cloud setting that can't work its exit code 2.
func blameError(ctx context.Context, err error) error {
	if required, ok := errors.AsType[*cloudhistory.RequiredError](err); ok && required.Validation {
		return toValidationError(ctx, err)
	}
	return err
}

func renderBlame(cmd *cobra.Command, output string, report blame.Report) error {
	w := cmd.OutOrStdout()
	var err error
	switch output {
	case outputFormatJSON:
		var data []byte
		if data, err = json.MarshalIndent(report, "", "  "); err == nil {
			_, err = fmt.Fprintf(w, "%s\n", data)
		}
	case outputFormatNDJSON:
		err = renderBlameLines(w, report)
		for _, note := range report.Availability.Notes {
			cmd.PrintErrln("Note: " + note)
		}
	default:
		err = viewmodel.RenderBlameTable(w, report)
	}
	if err != nil {
		return fmt.Errorf("rendering cost blame: %w", err)
	}
	return nil
}

func renderBlameLines(w io.Writer, report blame.Report) error {
	encoder := json.NewEncoder(w)
	for i := range report.Inflections {
		if err := encoder.Encode(report.Inflections[i]); err != nil {
			return err
		}
	}
	return nil
}
