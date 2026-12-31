package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/detect"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/spec"
	"github.com/rshade/finfocus/internal/stackload"
)

type collectDeps struct {
	look      func(string) (string, error)
	run       func(context.Context, string, ...string) ([]byte, error)
	price     history.Pricer
	openPrice func(context.Context) (history.Pricer, func(), error)
	dir       string
	confirm   func(string) bool
	cfg       *config.Config
}

type collectFlags struct {
	stack       string
	from        time.Time
	versions    int
	parallel    int
	skipDestroy bool
}

// NewCostHistoryCollectCmd creates `cost history collect`.
func NewCostHistoryCollectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "collect",
		Short: "Store projected costs for Pulumi stack checkpoints",
		Long:  "Collect projected costs from Pulumi checkpoints. Terraform directories are unsupported because plans have no checkpoint list; run cost projected to record Terraform projections instead. Stacks on a self-managed Pulumi backend, such as S3 or local files, are unsupported too, because it cannot export earlier checkpoints.",
		Example: `  finfocus cost history collect --stack dev
  finfocus cost history collect --stack dev --versions 20
  finfocus cost history collect --stack dev --from 2025-01-01 --skip-destroy`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCollect(cmd, collectDeps{cfg: config.GetGlobalConfig()})
		},
	}
	cmd.Flags().String("from", "", "Only collect versions on or after this date (YYYY-MM-DD)")
	cmd.Flags().Int("versions", 0, "Limit to the last N versions (0 = all)")
	cmd.Flags().Int("parallel", defaultParallelExports, "Concurrent pulumi stack exports")
	cmd.Flags().Bool("skip-destroy", false, "Skip destroy versions instead of storing them as $0")
	return cmd
}

const defaultParallelExports = 4

func runCollect(cmd *cobra.Command, deps collectDeps) error {
	if source, err := DetectProjectSource("."); err == nil && source.Kind == ProjectKindTerraform {
		return toValidationError(commandContext(cmd), errTerraformCollect)
	}
	flags, err := readCollectFlags(cmd)
	if err != nil {
		return err
	}
	ctx := commandContext(cmd)
	bin, err := detectStack(ctx, cmd, flags.stack, deps)
	if err != nil {
		return err
	}
	return collectInto(ctx, cmd, bin, flags, deps)
}

func readCollectFlags(cmd *cobra.Command) (collectFlags, error) {
	var flags collectFlags
	var err error
	flags.stack, err = cmd.Flags().GetString("stack")
	if err != nil {
		return flags, err
	}
	flags.stack = strings.TrimSpace(flags.stack)
	if flags.stack == "" {
		return flags, ErrStackRequired
	}
	from, err := cmd.Flags().GetString("from")
	if err != nil {
		return flags, err
	}
	flags.from, err = parseDateFlag(from, false)
	if err != nil {
		return flags, err
	}
	flags.versions, err = cmd.Flags().GetInt("versions")
	if err != nil {
		return flags, err
	}
	if flags.versions < 0 {
		return flags, errors.New("versions must be >= 0")
	}
	flags.parallel, err = cmd.Flags().GetInt("parallel")
	if err != nil {
		return flags, err
	}
	if flags.parallel < 1 {
		return flags, errors.New("parallel must be >= 1")
	}
	flags.skipDestroy, err = cmd.Flags().GetBool("skip-destroy")
	if err != nil {
		return flags, err
	}
	return flags, nil
}

var ErrStackRequired = errors.New("--stack flag required")

// The sentence is the contract hint, including its period.
//
//nolint:staticcheck,revive // contract text is shown to the user unchanged
var errTerraformCollect = errors.New(
	"cost history collect reads Pulumi checkpoints. This directory is Terraform, and a plan has no checkpoint list.",
)

func detectStack(
	ctx context.Context,
	cmd *cobra.Command,
	stack string,
	deps collectDeps,
) (string, error) {
	run := deps.run
	if run == nil {
		run = execCommand
	}
	bin, version, err := detect.Detect(ctx, deps.look, run)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Detecting Pulumi CLI... v%s ✓\n", version)
	raw, err := run(ctx, bin, "stack", "ls", "--json")
	if err != nil {
		return "", fmt.Errorf("listing pulumi stacks: %w", err)
	}
	names, err := parseStackList(raw)
	if err != nil {
		return "", err
	}
	if !stackKnown(stack, names) {
		return "", fmt.Errorf(
			"stack '%s' not found. Available stacks: %s",
			stack,
			joinStacks(names),
		)
	}
	return bin, nil
}

func collectInto(
	ctx context.Context,
	cmd *cobra.Command,
	bin string,
	flags collectFlags,
	deps collectDeps,
) error {
	target, err := resolveHistoryTarget(deps.dir, flags.stack)
	if err != nil {
		return err
	}
	path := target.Path
	db, err := history.OpenCostDBFor(path, target.Project, target.Stack)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	run := deps.run
	if run == nil {
		run = execCommand
	}
	var cleanup func()
	defer func() {
		if cleanup != nil {
			cleanup()
		}
	}()
	started := time.Now()
	result, err := history.Collect(
		ctx,
		db,
		pulumiExporter{bin: bin, stack: flags.stack, run: run},
		history.CollectOptions{
			From:        flags.from,
			Versions:    flags.versions,
			Parallel:    flags.parallel,
			SkipDestroy: flags.skipDestroy,
			Confirm:     collectConfirm(cmd, deps),
			Decode:      decodeCheckpoint,
			Pricer:      deps.price,
			OpenPricer:  collectOpener(cmd, deps, &cleanup),
			OnPlan:      func(plan history.CollectPlan) { writeCollectPlan(cmd.OutOrStdout(), path, plan) },
			Progress:    func(p history.CollectProgress) { writeProgress(cmd.OutOrStdout(), p, started) },
		},
	)
	if errors.Is(err, history.ErrUnversionedHistory) {
		return toValidationError(ctx, fmt.Errorf("cannot collect history for stack '%s': %w. "+
			"A self-managed backend, such as S3 or local files, cannot export earlier checkpoints. "+
			"Run cost history collect-daily to store its daily actual costs instead", flags.stack, err))
	}
	if err != nil {
		return err
	}
	for _, skipped := range result.Skipped {
		fmt.Fprintf(
			cmd.ErrOrStderr(),
			"Warning: skipped version %d: %v\n",
			skipped.Version,
			skipped.Err,
		)
	}
	return autoPruneCostHistory(cmd, db, path, deps.cfg)
}

func collectConfirm(cmd *cobra.Command, deps collectDeps) func(string) bool {
	if deps.confirm != nil {
		return deps.confirm
	}
	return func(warning string) bool {
		if flagYes(cmd) {
			return true
		}
		return confirmWithReader(cmd, warning+" ")
	}
}

func collectOpener(
	cmd *cobra.Command,
	deps collectDeps,
	cleanup *func(),
) func(context.Context) (history.Pricer, error) {
	return func(ctx context.Context) (history.Pricer, error) {
		if deps.openPrice != nil {
			price, closeFn, err := deps.openPrice(ctx)
			*cleanup = closeFn
			return price, err
		}
		price, closeFn, label, err := openHistoryPricer(cmd)
		if err != nil {
			return nil, err
		}
		*cleanup = closeFn
		fmt.Fprintf(cmd.OutOrStdout(), "Starting plugins... %s\n", label)
		return price, nil
	}
}

type pulumiExporter struct {
	bin   string
	stack string
	run   func(context.Context, string, ...string) ([]byte, error)
}

const (
	historyPageSize = 100
	maxHistoryPages = 1000
)

// History returns the stack's update history as one JSON array. `pulumi stack
// history` pages its output (its help shows a default page size of 10), so a
// single call can hold only the newest updates and older checkpoints would never
// be collected. It reads page by page until a page adds nothing new (an empty
// page, or one repeating versions already read), which also ends the loop for a
// Pulumi that ignores the paging flags. A short page is not an end marker: the
// service may return fewer rows than requested. A Pulumi that rejects the flags
// is asked once without them.
func (p pulumiExporter) History(ctx context.Context) ([]byte, error) {
	var merged []json.RawMessage
	seen := make(map[int]struct{})
	for page := 1; page <= maxHistoryPages; page++ {
		raw, last, err := p.historyPage(ctx, page)
		if err != nil {
			return nil, err
		}
		entries, err := newHistoryEntries(raw, seen)
		if err != nil {
			return nil, err
		}
		merged = append(merged, entries...)
		if last || len(entries) == 0 {
			break
		}
	}
	return json.Marshal(merged)
}

// historyPage reads one page of the stack's update history, newest first. A
// Pulumi that rejects the paging flags has one page, read without them. The result
// is true when no page follows.
func (p pulumiExporter) historyPage(ctx context.Context, page int) ([]byte, bool, error) {
	raw, err := p.run(ctx, p.bin, "stack", "history", "--json", "--stack", p.stack,
		"--page-size", strconv.Itoa(historyPageSize), "--page", strconv.Itoa(page))
	if err != nil && page == 1 && flagRejected(err) {
		raw, err = p.run(ctx, p.bin, "stack", "history", "--json", "--stack", p.stack)
		return raw, true, err
	}
	return raw, false, err
}

// flagRejected reports whether a Pulumi error says it does not know a flag.
func flagRejected(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unknown flag") ||
		strings.Contains(message, "unknown shorthand flag")
}

// newHistoryEntries decodes one page and returns the entries whose version was
// not seen on an earlier page. A deployment between two reads shifts every row
// down, so a page can repeat a version from the page before.
func newHistoryEntries(raw []byte, seen map[int]struct{}) ([]json.RawMessage, error) {
	var page []json.RawMessage
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("parsing stack history page: %w", err)
	}
	fresh := make([]json.RawMessage, 0, len(page))
	for _, entry := range page {
		var head struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(entry, &head); err != nil {
			return nil, fmt.Errorf("parsing stack history entry: %w", err)
		}
		if _, dup := seen[head.Version]; dup {
			continue
		}
		seen[head.Version] = struct{}{}
		fresh = append(fresh, entry)
	}
	return fresh, nil
}

func (p pulumiExporter) Export(ctx context.Context, version int) ([]byte, error) {
	return p.run(
		ctx,
		p.bin,
		"stack",
		"export",
		"--stack",
		p.stack,
		"--version",
		strconv.Itoa(version),
	)
}

// decodeCheckpoint maps a checkpoint export through the shared stack loader,
// so it is priced exactly as `cost projected --pulumi-state` prices deployed state.
func decodeCheckpoint(ctx context.Context, data []byte) ([]history.PriceResource, error) {
	snapshot, err := stackload.LoadState(ctx, stackload.Source{StateData: data, SkipPreview: true})
	if err != nil {
		return nil, err
	}
	descriptors := snapshot.DeployedDescriptors()
	resources := make([]history.PriceResource, len(descriptors))
	for i, desc := range descriptors {
		resources[i] = history.PriceResource{
			ID:         desc.ID,
			Type:       desc.Type,
			Provider:   desc.Provider,
			Properties: desc.Properties,
			Refs:       desc.Refs,
		}
	}
	return resources, nil
}

// historyDescriptors is the engine request for one checkpoint's resources.
func historyDescriptors(resources []history.PriceResource) []engine.ResourceDescriptor {
	described := make([]engine.ResourceDescriptor, len(resources))
	for i, resource := range resources {
		described[i] = engine.ResourceDescriptor{
			Type:       resource.Type,
			ID:         resource.ID,
			Provider:   resource.Provider,
			Properties: resource.Properties,
			Refs:       resource.Refs,
		}
	}
	return described
}

func openHistoryPricer(cmd *cobra.Command) (history.Pricer, func(), string, error) {
	ctx := commandContext(cmd)
	clients, cleanup, err := openPlugins(ctx, "", nil)
	if err != nil {
		return nil, nil, "", err
	}
	cfg := config.GetGlobalConfig()
	if cfg == nil {
		cfg = config.New()
	}
	eng, store, cacheCleanup := newEngineWithCache(ctx, cmd, clients, spec.NewLoader(cfg.SpecDir), cfg)
	closer := func() {
		cacheCleanup()
		cleanup()
	}
	return historyPricer(eng, clients, store), closer, formatPluginList(clients), nil
}

// historyPricer prices one checkpoint's resources the way cost projected does.
func historyPricer(eng *engine.Engine, clients []*pluginhost.Client, store cache.Cache) history.Pricer {
	return func(ctx context.Context, resources []history.PriceResource) ([]history.PriceQuote, error) {
		described := resolveResourceTypes(ctx, clients, store, historyDescriptors(resources))
		priced, priceErr := eng.GetProjectedCostWithErrors(ctx, described)
		if priceErr != nil {
			return nil, priceErr
		}
		if priced == nil {
			return nil, nil
		}
		quotes := make([]history.PriceQuote, 0, len(priced.Results))
		for _, result := range priced.Results {
			quotes = append(quotes, history.PriceQuote{
				ResourceID:   result.ResourceID,
				ResourceType: result.ResourceType,
				Adapter:      result.Adapter,
				Currency:     result.Currency,
				Monthly:      result.Monthly,
				Notes:        result.Notes,
				Failed:       result.Error != nil,
			})
		}
		return quotes, nil
	}
}

func formatPluginList(clients []*pluginhost.Client) string {
	parts := make([]string, 0, len(clients))
	for _, client := range clients {
		if client == nil || client.Name == "" {
			continue
		}
		label := client.Name
		if client.Metadata != nil && client.Metadata.Version != "" {
			label = fmt.Sprintf("%s (%s)", client.Name, client.Metadata.Version)
		}
		parts = append(parts, label+" ✓")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func writeCollectPlan(w io.Writer, path string, plan history.CollectPlan) {
	fmt.Fprintf(w, "Fetching stack history... %d versions found\n", plan.TotalHistory)
	label := displayPath(path)
	if plan.Fresh {
		fmt.Fprintf(w, "Database: %s (new)\n", label)
	} else {
		fmt.Fprintf(w, "Database: %s\n", label)
	}
	if plan.LastVersion > 0 {
		collected := "-"
		if !plan.CollectedAt.IsZero() {
			collected = plan.CollectedAt.UTC().Format("2006-01-02")
		}
		fmt.Fprintf(w, "Last collected: v%d (%s)\n", plan.LastVersion, collected)
	}
	if plan.Reset {
		fmt.Fprintln(w, "History reset.")
	}
	if plan.New == 0 {
		fmt.Fprintln(w, "No new versions to collect.")
		return
	}
	fmt.Fprintf(w, "New versions: %d (v%d–v%d)\n", plan.New, plan.FirstNew, plan.LastNew)
}

func writeProgress(w io.Writer, p history.CollectProgress, started time.Time) {
	filled := 0
	if p.Total > 0 {
		filled = min(p.Done*historyProgressWidth/p.Total, historyProgressWidth)
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", historyProgressWidth-filled)
	when := "-"
	if !p.When.IsZero() {
		when = p.When.UTC().Format("2006-01-02")
	}
	fmt.Fprintf(w, "%s  %d/%d  [v%d — %s]\n", bar, p.Done, p.Total, p.Version, when)
	if p.Done > 0 && p.Done < p.Total {
		remain := time.Since(started) / time.Duration(p.Done) * time.Duration(p.Total-p.Done)
		fmt.Fprintf(w, "Estimated time remaining: ~%s\n", formatRemain(remain))
	}
}
