package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/registry"
	"github.com/rshade/finfocus/internal/weblog"
	"github.com/rshade/finfocus/internal/webui"
)

// webFlag is the root-local flag that serves the finfocus web UI on
// localhost. Like --mcp, it is defined with cmd.Flags() on the root and is
// never persistent, so no subcommand inherits it.
const webFlag = "web"

// webShutdownTimeout bounds the graceful server drain after interrupt.
const webShutdownTimeout = 5 * time.Second

// goosWindows is the [runtime.GOOS] value for Windows, shared by the browser
// opener and the test helpers that fake platform binaries.
const goosWindows = "windows"

// wslBrowserOpenDelay is how long a WSL session waits before opening the
// browser. The Windows-side localhost relay needs about a second to notice a
// newly bound port, and an earlier open is refused until the user reloads.
//
//nolint:gochecknoglobals // Test seam so the wait does not slow the suite.
var wslBrowserOpenDelay = 1500 * time.Millisecond

// webCompanionFlags are the root-local flags that are only meaningful with
// --web; used without it they are rejected, because a root-local flag would
// otherwise be parsed silently.
//
//nolint:gochecknoglobals // Immutable flag policy table.
var webCompanionFlags = []string{
	"port", "no-browser", flagPulumiJSON, flagPulumiState,
	"stack", "from", "to", "adapter", "filter",
	"allowed-host", "trusted-proxy", "allowed-user", "allow-push", projectedBasisFlag, parseOptionFlag,
}

// webPipelineHook observes the pipeline a web session builds, just before it
// starts. It is the seam the web handlers (T021/T022) use to subscribe SSE
// and REST handlers to pipeline events, and tests use it to inspect the
// session's pipeline.
//
//nolint:gochecknoglobals // Test/wiring seam for the --web entry point.
var webPipelineHook = func(*OverviewPipeline) {}

// startWebSession starts the dashboard. The overview calls it only after
// plugin cleanup. Tests replace it; production uses runWebSession.
//
//nolint:gochecknoglobals // Test seam for the overview web hand-off.
var startWebSession = runWebSession

// webFlagsFromOverview copies the overview's source into the flags runWebSession
// already accepts. The port stays ephemeral and the browser opens.
func webFlagsFromOverview(params overviewParams) *webFlagValues {
	var stacks []string
	if params.stack != "" {
		stacks = []string{params.stack}
	}
	return &webFlagValues{
		web:         true,
		port:        0,
		noBrowser:   false,
		pulumiJSON:  params.pulumiJSON,
		pulumiState: params.pulumiState,
		stack:       stacks,
		from:        params.fromStr,
		to:          params.toStr,
		adapter:     params.adapter,
		filter:      params.filter,
	}
}

// webFlagValues holds the parsed values of the --web root-local flags.
type webFlagValues struct {
	web         bool
	port        int
	noBrowser   bool
	pulumiJSON  string
	pulumiState string
	stack       []string
	from        string
	to          string
	adapter     string
	filter      []string

	parseOptions []string

	allowedHosts []string
	trustedProxy bool
	allowedUsers []string
	allowPush    bool
}

// registerWebFlags defines --web and its companions as root-local flags on
// cmd, writing parsed values into flags. No short forms, to avoid colliding
// with ax-go's mounted flags.
func registerWebFlags(cmd *cobra.Command, flags *webFlagValues) {
	cmd.Flags().BoolVar(&flags.web, webFlag, false,
		"serve the finfocus web UI on localhost and open it in a browser (Pulumi or Terraform projects)")
	cmd.Flags().IntVar(&flags.port, "port", 0,
		"pin the web UI port (0 = kernel-assigned; only valid with --web)")
	cmd.Flags().BoolVar(&flags.noBrowser, "no-browser", false,
		"do not open a browser; print the web UI URL only (only valid with --web)")
	cmd.Flags().StringVar(&flags.pulumiJSON, "pulumi-json", "",
		"path to Pulumi preview JSON; state is still read from the detected project, if available, "+
			"unless --pulumi-state is set (only valid with --web)")
	cmd.Flags().StringVar(&flags.pulumiState, flagPulumiState, "",
		"path to Pulumi state JSON (only valid with --web)")
	cmd.Flags().StringArrayVar(&flags.stack, "stack", nil,
		"Pulumi stack name for auto-detection; with --web, comma-separated or repeated names open one tab per stack "+
			"(only valid with --web)")
	cmd.Flags().StringVar(&flags.from, "from", "",
		"start date (YYYY-MM-DD or RFC3339; with --web, defaults to the first day of the current month) "+
			"(only valid with --web)")
	cmd.Flags().StringVar(&flags.to, "to", "",
		"end date (YYYY-MM-DD or RFC3339, defaults to now) (only valid with --web)")
	cmd.Flags().StringVar(&flags.adapter, "adapter", "",
		"restrict to a specific adapter plugin (only valid with --web)")
	cmd.Flags().StringSliceVar(&flags.filter, "filter", nil,
		"resource filters (only valid with --web)")
	cmd.Flags().StringArrayVar(&flags.parseOptions, parseOptionFlag, nil,
		"parser option as key=value for a project a parser plugin reads, such as CloudFormation; "+
			"repeatable (only valid with --web)")
	cmd.Flags().StringArrayVar(&flags.allowedHosts, "allowed-host", nil,
		"accept this public host name behind an HTTPS proxy on this machine, such as tailscale serve; "+
			"repeatable, exact names only (only valid with --web)")
	cmd.Flags().BoolVar(&flags.trustedProxy, "trusted-proxy", false,
		"admit requests that carry an allowed Tailscale-User-Login without the session token; "+
			"needs --allowed-host and --allowed-user (only valid with --web)")
	cmd.Flags().StringArrayVar(&flags.allowedUsers, "allowed-user", nil,
		"tailnet login admitted by --trusted-proxy; repeatable (only valid with --web)")
	cmd.Flags().BoolVar(&flags.allowPush, "allow-push", false,
		"allow publishing deployed stack costs to Pulumi Cloud from the Overview view (only valid with --web)")
	cmd.Flags().String(projectedBasisFlag, "", projectedBasisFlagHelp+" (only valid with --web)")
}

// validate enforces the --web flag combination rules: --web and --mcp are
// mutually exclusive, and every companion flag requires --web.
func (f *webFlagValues) validate(cmd *cobra.Command) error {
	if f.web {
		if mcp, _ := cmd.Flags().GetBool(mcpFlag); mcp {
			return fmt.Errorf("--%s and --%s are mutually exclusive", webFlag, mcpFlag)
		}
		return webui.ValidateAccess(f.allowedHosts, f.trustedProxy, f.allowedUsers)
	}
	for _, name := range webCompanionFlags {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("--%s is only valid with --%s", name, webFlag)
		}
	}
	return nil
}

// runWebSession is the --web entry point: it validates the source inputs the
// same way `finfocus overview` does, starts the localhost web UI server,
// prints the session URL, opens the browser unless --no-browser, and loads
// overview data through the shared OverviewPipeline until interrupted.
func runWebSession(cmd *cobra.Command, flags *webFlagValues) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := rejectBadAutoInstall(ctx, cmd); err != nil {
		return err
	}
	audit := newAuditContext(ctx, "web", map[string]string{
		auditKeyPulumiState: flags.pulumiState,
		auditKeyPulumiJSON:  flags.pulumiJSON,
	})

	if _, secureErr := registry.SecurePluginsEnabled(); secureErr != nil {
		return toValidationError(ctx, secureErr)
	}

	stacks, stackErr := normalizeStackList(flags.stack)
	if stackErr != nil {
		return toValidationError(ctx, stackErr)
	}
	var stackName string
	if len(stacks) == 1 {
		stackName = stacks[0]
	}
	params := overviewParams{
		pulumiJSON:  flags.pulumiJSON,
		pulumiState: flags.pulumiState,
		stack:       stackName,
		fromStr:     flags.from,
		toStr:       flags.to,
		adapter:     flags.adapter,
		filter:      flags.filter,
		cfg:         config.New(),

		parseOptions: flags.parseOptions,
	}
	if err := validateWebParseOptions(params); err != nil {
		return toValidationError(ctx, err)
	}
	if _, err := validateAndApplyOverviewFilters(nil, params.filter); err != nil {
		return toValidationError(ctx, err)
	}
	if _, err := resolveUsageProfile(cmd, usageProfileSource(params.cfg)); err != nil {
		return toValidationError(ctx, err)
	}
	if _, err := resolveProjectedBasis(cmd, usageProfileSource(params.cfg)); err != nil {
		return toValidationError(ctx, err)
	}
	dateRange, err := resolveOverviewDateRange(flags.from, flags.to, time.Now())
	if err != nil {
		return toValidationError(ctx, fmt.Errorf("invalid date range: %w", err))
	}

	if len(stacks) >= webui.MinTabbedStacks {
		if err = validateStackList(ctx, flags, stacks); err != nil {
			return err
		}
		return runWebStacks(cmd, flags, stacks, params, dateRange, audit)
	}
	projectStack, err := checkWebProjectSource(ctx, params)
	if err != nil {
		return err
	}
	if projectStack != "" && params.stack == "" {
		// The page names this stack for the whole session, so loading must not
		// resolve the workspace selection again later (after a passphrase wait).
		params.stack = projectStack
		params.workspaceStack = true
	}

	stores := openSharedStores(ctx, cmd, params.cfg)
	defer stores.Close(ctx)
	stack := newWebStack(ctx, cmd, params, dateRange, audit, stores, flags.allowPush)
	defer stack.cancel()
	defer stack.session.Close()
	srv, err := listenAndPrintWeb(ctx, cmd, flags, stack.session, projectStack, audit, nil)
	if err != nil {
		return err
	}
	stack.start()

	return serveDashboard(ctx, flags, srv, audit, func() int {
		stack.stop()
		return stack.pipe.Result().RowsEnriched
	})
}

// serveDashboard opens the browser, serves until SIGINT or SIGTERM, then runs
// stop, which shuts the stacks down and reports the rows they priced for the
// audit record.
func serveDashboard(
	ctx context.Context, flags *webFlagValues, srv *webui.Server, audit *auditContext, stop func() int,
) error {
	openBrowserUnlessDisabled(ctx, flags, srv)
	serveErr := srv.ServeUntilInterrupt(ctx)
	rowsEnriched := stop()
	if serveErr != nil {
		audit.logFailure(ctx, serveErr)
		return fmt.Errorf("web server: %w", serveErr)
	}
	audit.logSuccess(ctx, rowsEnriched, 0)
	return nil
}

// checkWebProjectSource validates project detection before opening the server
// and returns the Pulumi stack the dashboard will price: --stack, or the
// workspace's selected stack. Only Pulumi projects need a stack; Terraform
// always plans the detected root, and it and plan or state files return "".
func checkWebProjectSource(ctx context.Context, params overviewParams) (string, error) {
	if params.pulumiState != "" || params.pulumiJSON != "" {
		return "", nil
	}
	source, err := DetectProjectOrParseSource(".")
	if err != nil {
		return "", toValidationError(ctx, fmt.Errorf("find Pulumi or Terraform project: %w", err))
	}
	if source.Kind == ProjectKindTerraform || source.Kind == ProjectKindParse {
		return "", nil
	}
	_, stack, err := detectPulumiProject(ctx, params.stack)
	if err != nil {
		return "", fmt.Errorf("auto-detecting Pulumi project: %w", err)
	}
	return stack, nil
}

// runningUnderWSL reports whether the process runs inside WSL, where the
// default browser is usually on the Windows side.
//
//nolint:gochecknoglobals // Test seam for WSL detection.
var runningUnderWSL = func() bool {
	return os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != ""
}

// openBrowserUnlessDisabled opens the dashboard in the default browser unless
// --no-browser was given. A failure is logged, never fatal: the URL is printed.
func openBrowserUnlessDisabled(ctx context.Context, flags *webFlagValues, srv *webui.Server) {
	if flags.noBrowser {
		return
	}
	waitForBrowserRelay(ctx)
	if browserErr := openWebBrowser(ctx, srv.URL()); browserErr != nil {
		logging.FromContext(ctx).Warn().
			Ctx(ctx).
			Str("component", "cli").
			Str("operation", "web_browser_open").
			Err(browserErr).
			Msg("could not open a browser; use the printed URL")
	}
}

// waitForBrowserRelay pauses under WSL so the Windows localhost relay can
// forward the freshly bound port before the browser connects. It returns early
// when ctx is canceled.
func waitForBrowserRelay(ctx context.Context) {
	if !runningUnderWSL() {
		return
	}
	timer := time.NewTimer(wslBrowserOpenDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

// openWebBrowser opens url in the system default browser via the platform
// opener. It is best-effort: the caller logs and continues on failure.
func openWebBrowser(ctx context.Context, url string) error {
	var name string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		name, args = "open", []string{url}
	case goosWindows:
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	default:
		name, args = "xdg-open", []string{url}
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("opening browser: %w", err)
	}
	// Reap the child in the background; the opener returns immediately.
	go func() { _ = cmd.Wait() }()
	return nil
}

// sessionRowsForPreview clones the final pipeline rows, which the preview's
// changes are applied to under the query gate (webData.appendPreviewRows).
func sessionRowsForPreview(pipe *OverviewPipeline) []engine.OverviewRow {
	rows := pipe.Result().Rows
	return append([]engine.OverviewRow(nil), rows...)
}

// previewWebRows runs the on-demand preview once the pipeline has finished and
// returns a copy of the deployed rows for commitPreview to apply it to.
func previewWebRows(ctx context.Context, pipe *OverviewPipeline, done <-chan struct{}) ([]engine.OverviewRow, error) {
	select {
	case <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if pipe.Engine() == nil {
		return nil, errors.New("overview data unavailable")
	}
	if _, err := pipe.RunPreviewWithError(ctx); err != nil {
		return nil, err
	}
	return sessionRowsForPreview(pipe), nil
}

func bindWebPipeline(
	ctx context.Context,
	pipe *OverviewPipeline,
	session *webui.Session,
	dateRange engine.DateRange,
) {
	log := logging.FromContext(ctx)
	pipe.OnPhase = session.Phase
	pipe.OnDataReady = func(rows []engine.OverviewRow, _ int, stack string) {
		snap := pipe.Result().Snapshot
		session.SetLocationsUnresolved(snap != nil && !snap.LocationsResolved())
		session.SetData(pipe.Engine(), rows, dateRange, stack)
	}
	pipe.OnStateOnly = func(detectErrMsg string) { session.SetStateOnly(detectErrMsg != "") }
	pipe.OnSourceWarning = session.SetSourceWarning
	if pipe.cfg.parser != nil {
		pipe.cfg.parser.reportParser = session.SetParserSource
	}
	pipe.OnRow = session.Row
	pipe.OnProgress = session.Progress
	pipe.OnBudget = session.Budget
	pipe.OnExpansion = session.Expansion
	pipe.OnReady = func(result OverviewPipelineResult) { session.Ready(result.Rows) }
	pipe.OnPassphraseRequired = func() { session.RequirePassphrase(pipe.PassphraseStack()) }
	pipe.OnError = func(phase int, runErr error) {
		// Pulumi errors can include subprocess stderr. Publish and log safe labels.
		message := "Overview loading failed"
		if _, parseFailed := errors.AsType[parserLoadError](runErr); parseFailed {
			message = parserFailureMessage(*pipe.cfg.parser, runErr)
			pipe.cfg.cmd.PrintErrln("ERROR:", runErr)
		} else if rejectedPassphrase(runErr) {
			message = "Unable to decrypt stack. Try the passphrase again."
		}
		session.Error(phase, message)
		log.Warn().Ctx(ctx).Str("component", "cli").Str("operation", "web_pipeline").Int("phase", phase).Msg(message)
	}
}

// listenAndPrintWeb starts the localhost server and prints its session URL.
// stackName is the single-stack dashboard's Pulumi stack, shown as a lone tab;
// the multi-stack root and non-Pulumi inputs pass "".
func listenAndPrintWeb(
	ctx context.Context,
	cmd *cobra.Command,
	flags *webFlagValues,
	session *webui.Session,
	stackName string,
	audit *auditContext,
	compareStacks func(ctx context.Context, a, b string) (engine.StackComparison, error),
) (*webui.Server, error) {
	srv, err := webui.New(webui.Options{
		Port:          flags.port,
		Session:       session,
		Logs:          weblog.HubFromContext(ctx),
		AllowedHosts:  flags.allowedHosts,
		TrustedProxy:  flags.trustedProxy,
		AllowedUsers:  flags.allowedUsers,
		StackName:     stackName,
		AllowPush:     flags.allowPush,
		CompareStacks: compareStacks,
	})
	if err != nil {
		return nil, toValidationError(ctx, err)
	}
	if listenErr := srv.Listen(); listenErr != nil {
		audit.logFailure(ctx, listenErr)
		return nil, listenErr
	}
	if printErr := printWebStartup(cmd, srv, flags.trustedProxy); printErr != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), webShutdownTimeout)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil, fmt.Errorf("printing web UI URL: %w", printErr)
	}
	return srv, nil
}

// trustedProxyWarning is shown at startup in identity mode. The listener is
// loopback, so any local process can send a request with a forged login.
const trustedProxyWarning = "WARNING: --trusted-proxy admits any request from this machine that carries an " +
	"allowed Tailscale-User-Login, with no session token. Any local process can reach the loopback " +
	"port and forge that header, so run this only on a machine whose local users you trust."

// printWebStartup prints the session URL, and in trusted-proxy mode the
// spoofing warning (stderr) and the token-free proxy URL (stdout). Without
// trusted-proxy the output is the single token URL line, as before.
func printWebStartup(cmd *cobra.Command, srv *webui.Server, trustedProxy bool) error {
	if _, err := fmt.Fprintln(cmd.OutOrStdout(), srv.URL()); err != nil {
		return err
	}
	if !trustedProxy {
		return nil
	}
	if _, err := fmt.Fprintln(cmd.ErrOrStderr(), trustedProxyWarning); err != nil {
		return err
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), srv.ProxyURL())
	return err
}

// wireConfigEditor serves the configuration page from the global and project
// files. Audit records name the tier and the keys that changed.
func wireConfigEditor(ctx context.Context, options *webui.SessionOptions, cmd *cobra.Command, audit *auditContext) {
	flagValue, _ := cmd.Flags().GetString("project-dir")
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	projectDir := config.ResolveProjectDir(ctx, flagValue, cwd)
	globalPath := filepath.Join(config.ResolveConfigDir(), "config.hujson")
	options.ConfigView = func(context.Context) (config.Page, error) {
		return config.BuildPage(globalPath, projectDir)
	}
	options.ConfigPreview = func(_ context.Context, request config.WriteRequest) (config.PatchResult, error) {
		return applyConfigWrite(globalPath, projectDir, request, true)
	}
	options.ConfigSave = func(saveCtx context.Context, request config.WriteRequest) (config.PatchResult, error) {
		result, saveErr := applyConfigWrite(globalPath, projectDir, request, false)
		if saveErr != nil {
			return result, saveErr
		}
		keys := make([]string, len(result.Diff))
		for i, entry := range result.Diff {
			keys[i] = entry.Key
		}
		audit.logConfigSave(saveCtx, request.Tier, keys)
		return result, nil
	}
}

func applyConfigWrite(
	globalPath, projectDir string,
	request config.WriteRequest,
	dryRun bool,
) (config.PatchResult, error) {
	path, err := config.TierPath(globalPath, projectDir, request.Tier)
	if err != nil {
		return config.PatchResult{}, err
	}
	return config.PatchFile(path, request.Tier, request.BaseVersion, request.Changes, dryRun)
}

func webSessionOptions(
	pipeCtx context.Context,
	data *webData,
	pipe *OverviewPipeline,
	pipeDone <-chan struct{},
	passphrases chan<- string,
) webui.SessionOptions {
	return webui.SessionOptions{
		HistoricalCarbon:       sessionCarbonQuery(queryHistoricalCarbon, data),
		EstimateResources:      data.estimateResources,
		QueryEngine:            data.queryEngine,
		ActualCosts:            data.actualCosts,
		Recommendations:        data.recommendations,
		RecommendationHistory:  data.recommendationHistory,
		Trends:                 data.tableTrends,
		CostBlame:              data.costBlame,
		Forecast:               data.forecast,
		Cluster:                data.cluster,
		PolicyCheck:            data.policyCheck,
		Policies:               data.overviewPolicies,
		ClusterPolicy:          data.clusterPolicy,
		HistoryView:            data.historyView,
		HistoryDiff:            data.historyDiff,
		HistoryResource:        data.historyResource,
		AssetRegister:          data.assetRegister,
		DailyPoints:            data.dailyPoints,
		AnomalyRecommendations: data.anomalyRecommendations,
		PushPreview:            data.pushPreview,
		PushExecute:            data.pushExecute,
		Preview: func(previewCtx context.Context) ([]engine.OverviewRow, error) {
			pipe.emitPhase(OverviewPhaseRunPreview, overviewPhaseRunPreviewName)
			rows, previewErr := previewWebRows(previewCtx, pipe, pipeDone)
			if previewErr != nil {
				return nil, previewErr
			}
			merged, commitErr := data.commitPreview(previewCtx, pipe.Result(), rows)
			if commitErr != nil {
				return nil, commitErr
			}
			pipe.RefreshFallbackBudget(previewCtx, merged)
			return merged, nil
		},
		SubmitPassphrase: func(requestCtx context.Context, pw string) error {
			select {
			case passphrases <- pw:
				return nil
			case <-requestCtx.Done():
				return requestCtx.Err()
			case <-pipeCtx.Done():
				return pipeCtx.Err()
			}
		},
	}
}
