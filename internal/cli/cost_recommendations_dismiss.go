package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/stackload"
)

// openDismissPlugins opens the plugins that dismiss and snooze talk to.
// Tests replace it with in-process fakes.
//
//nolint:gochecknoglobals // test seam, swapped only by non-parallel tests
var openDismissPlugins = openPlugins

// dismissParams holds the parameters for the dismiss subcommand.
type dismissParams struct {
	reason   string
	note     string
	force    bool
	planPath string
	adapter  string
}

// snoozeParams holds the parameters for the snooze subcommand.
type snoozeParams struct {
	until    string
	reason   string
	note     string
	force    bool
	planPath string
	adapter  string
}

// newRecommendationsDismissCmd creates the "dismiss" subcommand for permanently dismissing
// a recommendation with a reason.
func newRecommendationsDismissCmd() *cobra.Command {
	var params dismissParams

	cmd := &cobra.Command{
		Use:   "dismiss <recommendation-id>",
		Short: "Dismiss a cost optimization recommendation",
		Long: `Permanently dismiss a recommendation by ID with a reason.

When the connected plugin supports dismissal (DISMISS_RECOMMENDATIONS capability),
the DismissRecommendation RPC is called. The dismissal is always persisted locally
for client-side filtering.

Valid reasons:
  not-applicable        Recommendation doesn't apply to your situation
  already-implemented   You've already acted on this recommendation
  business-constraint   Business requirements prevent action
  technical-constraint  Technical limitations prevent action
  deferred              Will address later (use with snooze for auto-expiry)
  inaccurate            Recommendation data or savings estimate is wrong
  other                 Custom reason (requires --note)`,
		Example: `  # Dismiss with a reason
  finfocus cost recommendations dismiss rec-123abc --reason business-constraint --pulumi-json plan.json

  # Dismiss with a custom note
  finfocus cost recommendations dismiss rec-123abc --reason other --note "Intentional oversizing" --pulumi-json plan.json

  # Skip confirmation prompt
  finfocus cost recommendations dismiss rec-123abc --reason not-applicable --force --pulumi-json plan.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeDismiss(cmd, args[0], params)
		},
	}

	cmd.Flags().StringVarP(&params.reason, "reason", "r", "", "Dismissal reason (required)")
	cmd.Flags().StringVarP(&params.note, "note", "n", "", "Free-text explanation (required for 'other' reason)")
	cmd.Flags().BoolVarP(&params.force, "force", "f", false, "Skip confirmation prompt")
	cmd.Flags().
		StringVar(&params.planPath, "pulumi-json", "", "Path to Pulumi preview JSON (connects plugins and records the recommendation's details)")
	cmd.Flags().StringVar(&params.adapter, "adapter", "", "Use specific adapter plugin")

	_ = cmd.MarkFlagRequired("reason")

	return cmd
}

// newRecommendationsSnoozeCmd creates the "snooze" subcommand for temporarily dismissing
// a recommendation until a future date.
func newRecommendationsSnoozeCmd() *cobra.Command {
	var params snoozeParams

	cmd := &cobra.Command{
		Use:   "snooze <recommendation-id>",
		Short: "Snooze a recommendation until a future date",
		Long: `Temporarily dismiss a recommendation until a specific date.
The recommendation automatically reappears when the snooze date passes.

Supports direct transitions: a dismissed recommendation can be snoozed directly,
and a snoozed recommendation can have its expiry updated by re-snoozing.`,
		Example: `  # Snooze until a specific date
  finfocus cost recommendations snooze rec-456def --until 2026-04-01 --pulumi-json plan.json

  # Snooze with reason and note
  finfocus cost recommendations snooze rec-456def --until 2026-07-01 --reason deferred \
    --note "Scheduled for Q2 review" --pulumi-json plan.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeSnooze(cmd, args[0], params)
		},
	}

	cmd.Flags().StringVar(&params.until, "until", "", "Snooze until date (required, YYYY-MM-DD or RFC3339)")
	cmd.Flags().StringVarP(&params.reason, "reason", "r", "deferred", "Dismissal reason")
	cmd.Flags().StringVarP(&params.note, "note", "n", "", "Free-text explanation")
	cmd.Flags().BoolVarP(&params.force, "force", "f", false, "Skip confirmation prompt")
	cmd.Flags().
		StringVar(&params.planPath, "pulumi-json", "", "Path to Pulumi preview JSON (connects plugins and records the recommendation's details)")
	cmd.Flags().StringVar(&params.adapter, "adapter", "", "Use specific adapter plugin")

	_ = cmd.MarkFlagRequired("until")

	return cmd
}

// executeDismiss handles the dismiss subcommand logic.
func executeDismiss(cmd *cobra.Command, recommendationID string, params dismissParams) error {
	ctx := cmd.Context()
	log := logging.FromContext(ctx)

	// Validate reason
	if _, err := proto.ParseDismissalReason(params.reason); err != nil {
		return toValidationError(ctx, fmt.Errorf("invalid reason: %w", err))
	}

	// Validate "other" requires --note
	if strings.EqualFold(params.reason, "other") && params.note == "" {
		return toValidationError(ctx, errors.New("--note is required when reason is 'other'"))
	}

	// Unify --force and global --yes
	ctx = ax.WithApproval(ctx, params.force || ax.ApprovalFromContext(ctx))

	// Get confirmation status
	reasonLabel := proto.DismissalReasonLabel(mustParseDismissalReason(params.reason))
	confirmSubject := fmt.Sprintf("dismiss recommendation %s (%s)", recommendationID, reasonLabel)
	outcome, confirmErr := ax.Confirm(ctx, confirmSubject)
	if confirmErr != nil {
		return confirmErr
	}

	// Handle confirmation outcomes
	switch outcome {
	case ax.ConfirmationBlocked:
		// ax.Confirm pairs Blocked with a non-nil error, which the check above
		// already returned, so this branch is unreachable today. Fail closed if
		// that contract ever changes: returning confirmErr here would be nil and
		// would skip the mutation while exiting 0.
		return errors.New("confirmation required: re-run with --yes")
	case ax.ConfirmationPromptRequired:
		// Need to do interactive prompt
		cmd.PrintErrf("Dismiss recommendation %s?\n", recommendationID)
		cmd.PrintErrf("  Reason: %s\n", reasonLabel)
		if params.note != "" {
			cmd.PrintErrf("  Note: %s\n", params.note)
		}
		cmd.PrintErrln()
		if !confirmWithReader(cmd, "Continue? [y/N]: ") {
			cmd.PrintErrln("Dismissal cancelled.")
			return nil
		}
	case ax.ConfirmationApproved:
		// Already approved, proceed
	}

	// Build dismiss request
	req := engine.DismissRequest{
		RecommendationID: recommendationID,
		Reason:           params.reason,
		CustomReason:     params.note,
	}

	// Load dismissal store
	store, err := loadDismissalStore()
	if err != nil {
		return err
	}

	// Create engine with or without plugins
	eng, clients, cleanup, engineErr := createDismissEngine(ctx, params.planPath, params.adapter, store)
	if engineErr != nil {
		return engineErr
	}
	defer cleanup()

	// Commit: execute the dismissal (wrapping in ax.Perform for dry-run support)
	commit := func(ctx2 context.Context) error {
		req.Recommendation = findDismissedRecommendation(
			ctx2,
			cmd,
			eng,
			clients,
			store,
			params.planPath,
			recommendationID,
		)

		// Execute dismissal
		result, dismissErr := eng.DismissRecommendation(ctx2, store, req)
		if dismissErr != nil {
			return fmt.Errorf("dismissing recommendation: %w", dismissErr)
		}

		// Render result
		renderDismissResult(cmd, result)

		log.Info().
			Ctx(ctx2).
			Str("component", "cli").
			Str("operation", "dismiss").
			Str("recommendation_id", recommendationID).
			Bool("plugin_dismissed", result.PluginDismissed).
			Bool("local_persisted", result.LocalPersisted).
			Msg("recommendation dismissed")

		return nil
	}

	rehearse := func(_ context.Context) error {
		cmd.Printf("Would %s\n", confirmSubject)
		return nil
	}

	return ax.Perform(ctx, rehearse, commit)
}

// executeSnooze handles the snooze subcommand logic.
func executeSnooze(cmd *cobra.Command, recommendationID string, params snoozeParams) error {
	ctx := cmd.Context()
	log := logging.FromContext(ctx)

	// Parse the --until date
	expiresAt, err := parseSnoozeDate(params.until)
	if err != nil {
		return toValidationError(ctx, err)
	}

	// Validate future date
	if !expiresAt.After(time.Now()) {
		return toValidationError(ctx, fmt.Errorf("snooze date must be in the future: %s", params.until))
	}

	// Validate reason
	if _, reasonErr := proto.ParseDismissalReason(params.reason); reasonErr != nil {
		return toValidationError(ctx, fmt.Errorf("invalid reason: %w", reasonErr))
	}

	// Unify --force and global --yes
	ctx = ax.WithApproval(ctx, params.force || ax.ApprovalFromContext(ctx))

	// Get confirmation status
	reasonLabel := proto.DismissalReasonLabel(mustParseDismissalReason(params.reason))
	confirmSubject := fmt.Sprintf("snooze recommendation %s until %s", recommendationID, expiresAt.Format("2006-01-02"))
	outcome, confirmErr := ax.Confirm(ctx, confirmSubject)
	if confirmErr != nil {
		return confirmErr
	}

	// Handle confirmation outcomes
	switch outcome {
	case ax.ConfirmationBlocked:
		// ax.Confirm pairs Blocked with a non-nil error, which the check above
		// already returned, so this branch is unreachable today. Fail closed if
		// that contract ever changes: returning confirmErr here would be nil and
		// would skip the mutation while exiting 0.
		return errors.New("confirmation required: re-run with --yes")
	case ax.ConfirmationPromptRequired:
		// Need to do interactive prompt
		cmd.PrintErrf("Snooze recommendation %s?\n", recommendationID)
		cmd.PrintErrf("  Until: %s\n", expiresAt.Format("2006-01-02"))
		cmd.PrintErrf("  Reason: %s\n", reasonLabel)
		if params.note != "" {
			cmd.PrintErrf("  Note: %s\n", params.note)
		}
		cmd.PrintErrln()
		if !confirmWithReader(cmd, "Continue? [y/N]: ") {
			cmd.PrintErrln("Snooze cancelled.")
			return nil
		}
	case ax.ConfirmationApproved:
		// Already approved, proceed
	}

	// Build dismiss request with expiry
	req := engine.DismissRequest{
		RecommendationID: recommendationID,
		Reason:           params.reason,
		CustomReason:     params.note,
		ExpiresAt:        &expiresAt,
	}

	// Load dismissal store
	store, err := loadDismissalStore()
	if err != nil {
		return err
	}

	// Create engine with or without plugins
	eng, clients, cleanup, engineErr := createDismissEngine(ctx, params.planPath, params.adapter, store)
	if engineErr != nil {
		return engineErr
	}
	defer cleanup()

	// Commit: execute the snooze (wrapping in ax.Perform for dry-run support)
	commit := func(ctx2 context.Context) error {
		req.Recommendation = findDismissedRecommendation(
			ctx2,
			cmd,
			eng,
			clients,
			store,
			params.planPath,
			recommendationID,
		)

		// Execute snooze (dismiss with expiry)
		result, snoozeErr := eng.DismissRecommendation(ctx2, store, req)
		if snoozeErr != nil {
			return fmt.Errorf("snoozing recommendation: %w", snoozeErr)
		}

		// Render result
		renderSnoozeResult(cmd, result, expiresAt)

		log.Info().
			Ctx(ctx2).
			Str("component", "cli").
			Str("operation", "snooze").
			Str("recommendation_id", recommendationID).
			Str("until", expiresAt.Format(time.RFC3339)).
			Bool("plugin_dismissed", result.PluginDismissed).
			Msg("recommendation snoozed")

		return nil
	}

	rehearse := func(_ context.Context) error {
		cmd.Printf("Would %s\n", confirmSubject)
		return nil
	}

	return ax.Perform(ctx, rehearse, commit)
}

// loadDismissalStore creates and loads the dismissal store.
func loadDismissalStore() (*config.DismissalStore, error) {
	store, err := config.NewDismissalStore("")
	if err != nil {
		return nil, fmt.Errorf("creating dismissal store: %w", err)
	}

	if loadErr := store.Load(); loadErr != nil {
		if errors.Is(loadErr, config.ErrStoreCorrupted) {
			return nil, fmt.Errorf("dismissal state file is corrupted; "+
				"remove or fix %s to continue: %w", store.FilePath(), loadErr)
		}
		// Other load errors (e.g., permissions) are fatal
		return nil, fmt.Errorf("loading dismissal store: %w", loadErr)
	}

	return store, nil
}

// createDismissEngine creates an engine instance, optionally with plugin connections.
// With a plan it gets the same router and dismissal store as
// `cost recommendations`. The cache is opened only by the snapshot lookup, which
// runs in the commit, so a dry run creates no cache files. It returns a non-nil
// error if plugin initialization fails.
func createDismissEngine(
	ctx context.Context,
	planPath string,
	adapter string,
	store *config.DismissalStore,
) (*engine.Engine, []*pluginhost.Client, func(), error) {
	if planPath == "" {
		// No plugins needed - local-only dismissal
		return engine.New(nil, nil), nil, func() {}, nil
	}

	// Open plugin connections using the shared helper
	audit := newAuditContext(ctx, "dismiss recommendation", map[string]string{
		auditKeyPulumiJSON: planPath,
	})

	clients, cleanup, err := openDismissPlugins(ctx, adapter, audit)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("opening plugins: %w", err)
	}

	return buildEngine(ctx, clients, nil, config.New()).WithDismissalStore(store), clients, cleanup, nil
}

// findDismissedRecommendation looks up the recommendation being dismissed in
// the plan, so the dismissal can store its last-known details. It loads the
// inventory and asks the plugins the way `cost recommendations` does, and
// matches on the id alone: a plugin may mint new ids on every call, and a
// match by resource or type could snapshot a different recommendation.
//
// It uses the recommendations cache, so a plugin that mints new ids on every
// call can still match the id from the `cost recommendations` run that showed
// it, while the cache entry lasts.
//
// The lookup is best effort. Without a plan, on a load or plugin failure, or
// when no recommendation has the id, it returns nil and the dismissal goes
// ahead with no snapshot. Failures are logged at debug so the command's output
// stays as it was.
func findDismissedRecommendation(
	ctx context.Context,
	cmd *cobra.Command,
	eng *engine.Engine,
	clients []*pluginhost.Client,
	store *config.DismissalStore,
	planPath string,
	recommendationID string,
) *engine.Recommendation {
	if planPath == "" {
		return nil
	}
	log := logging.FromContext(ctx).With().
		Str("component", "cli").
		Str("operation", "dismiss_lookup").
		Str("recommendation_id", recommendationID).
		Logger()

	// The plan is loaded as loadPulumiProjected loads it, without the stack
	// notices that would add output to a dismissal.
	src, err := buildStackSource(ctx, cmd, planPath, "")
	if err != nil {
		log.Debug().Ctx(ctx).Err(err).Msg("no snapshot: cannot read the plan")
		return nil
	}
	snapshot, err := stackload.Load(ctx, src)
	if err != nil {
		log.Debug().Ctx(ctx).Err(err).Msg("no snapshot: cannot load the plan")
		return nil
	}
	resources := collapseLiveReplacements(snapshot.Descriptors())

	if profileErr := applyUsageProfile(cmd, eng, config.GetGlobalConfig()); profileErr != nil {
		log.Debug().Ctx(ctx).Err(profileErr).Msg("no snapshot: invalid usage profile")
		return nil
	}

	cacheStore := initCacheFromConfig(ctx, cmd, config.New())
	if cacheStore != nil {
		eng.WithCache(cacheStore)
		defer func() {
			eng.WithCache(nil)
			if closeErr := cacheStore.Close(); closeErr != nil {
				log.Debug().Ctx(ctx).Err(closeErr).Msg("failed to close cache store")
			}
		}()
	}

	resources = prepareRecommendationResources(ctx, clients, cacheStore, resources)

	// A recommendation that is already dismissed or snoozed is excluded from
	// the default query, so only then ask the plugins to include it, with its
	// id taken out of the exclusions. The default query otherwise shares its
	// cache key with `cost recommendations`.
	var result *engine.RecommendationsResult
	if slices.Contains(store.GetDismissedIDs(), recommendationID) {
		result, err = eng.GetRecommendationsIncludingID(ctx, resources, recommendationID)
	} else {
		result, err = eng.GetRecommendationsForResources(ctx, resources)
	}
	if err != nil || result == nil {
		log.Debug().Ctx(ctx).Err(err).Msg("no snapshot: recommendations query failed")
		return nil
	}

	for i := range result.Recommendations {
		if result.Recommendations[i].ID == recommendationID {
			rec := result.Recommendations[i]
			return &rec
		}
	}
	log.Debug().Ctx(ctx).
		Int("recommendation_count", len(result.Recommendations)).
		Msg("no snapshot: no recommendation has this id")
	return nil
}

// parseSnoozeDate parses a date string supporting both YYYY-MM-DD and RFC3339 formats.
// Date-only inputs are parsed in the local timezone and set to end-of-day (23:59:59).
func parseSnoozeDate(s string) (time.Time, error) {
	// Try YYYY-MM-DD first (parse in local timezone, set to end-of-day)
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		return t.Add(23*time.Hour + 59*time.Minute + 59*time.Second), nil
	}

	// Try RFC3339
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}

	return time.Time{}, fmt.Errorf("invalid date format %q (expected YYYY-MM-DD or RFC3339)", s)
}

// mustParseDismissalReason parses a reason string, panicking on error.
// Only use when the reason has already been validated.
func mustParseDismissalReason(reason string) pbc.DismissalReason {
	r, err := proto.ParseDismissalReason(reason)
	if err != nil {
		panic(fmt.Sprintf("mustParseDismissalReason: invalid reason %q: %v", reason, err))
	}
	return r
}

// renderDismissResult outputs the dismiss result to the command.
func renderDismissResult(cmd *cobra.Command, result *engine.DismissResult) {
	cmd.Printf("Recommendation %s dismissed.\n", result.RecommendationID)

	if result.PluginDismissed {
		cmd.Printf("  Plugin: %s accepted the dismissal", result.PluginName)
		if result.PluginMessage != "" {
			cmd.Printf(" (%s)", result.PluginMessage)
		}
		cmd.Println()
	}

	if result.LocalPersisted {
		cmd.Println("  Local state updated.")
	}

	if result.Warning != "" {
		cmd.PrintErrf("  Warning: %s\n", result.Warning)
	}
}

// renderSnoozeResult outputs the snooze result to the command.
func renderSnoozeResult(cmd *cobra.Command, result *engine.DismissResult, until time.Time) {
	cmd.Printf("Recommendation %s snoozed until %s.\n",
		result.RecommendationID, until.Format("2006-01-02"))

	if result.PluginDismissed {
		cmd.Printf("  Plugin: %s accepted the snooze", result.PluginName)
		if result.PluginMessage != "" {
			cmd.Printf(" (%s)", result.PluginMessage)
		}
		cmd.Println()
	}

	if result.LocalPersisted {
		cmd.Println("  Local state updated.")
	}

	if result.Warning != "" {
		cmd.PrintErrf("  Warning: %s\n", result.Warning)
	}
}
