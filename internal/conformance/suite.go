package conformance

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/rs/zerolog"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/pluginhost"
)

// Suite is the main conformance test suite orchestrator.
type Suite struct {
	config    SuiteConfig
	logger    zerolog.Logger
	testCases []TestCase
	filter    *regexp.Regexp
}

// NewSuite creates a new conformance test suite with the given configuration.
func NewSuite(cfg SuiteConfig) (*Suite, error) {
	// Validate required fields
	if cfg.PluginPath == "" {
		return nil, errors.New("plugin path is required")
	}

	if err := cfg.Probe.Validate(); err != nil {
		return nil, err
	}

	// Apply defaults
	if cfg.CommMode == "" {
		cfg.CommMode = CommModeTCP
	} else if !IsValidCommMode(string(cfg.CommMode)) {
		return nil, fmt.Errorf("invalid comm mode: %s", cfg.CommMode)
	}

	if cfg.Verbosity == "" {
		cfg.Verbosity = VerbosityNormal
	} else if !IsValidVerbosity(string(cfg.Verbosity)) {
		return nil, fmt.Errorf("invalid verbosity: %s", cfg.Verbosity)
	}

	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultSuiteTimeout
	}

	if cfg.SpecLevel == "" {
		cfg.SpecLevel = SpecLevelNone
	} else if !IsValidSpecLevel(string(cfg.SpecLevel)) {
		return nil, fmt.Errorf("invalid spec level: %s", cfg.SpecLevel)
	}

	// Compile test filter regex if provided
	var filter *regexp.Regexp
	if cfg.TestFilter != "" {
		var err error
		filter, err = regexp.Compile(cfg.TestFilter)
		if err != nil {
			return nil, fmt.Errorf("invalid test filter regex: %w", err)
		}
	}

	// Initialize logger - use zerolog.Nop() if disabled or not explicitly configured.
	// A zero-value zerolog.Logger has TraceLevel (0), while properly configured
	// loggers typically have InfoLevel or above. If the level is TraceLevel,
	// assume the logger wasn't explicitly configured and use Nop() instead.
	logger := cfg.Logger
	if logger.GetLevel() == zerolog.Disabled || logger.GetLevel() == zerolog.TraceLevel {
		logger = zerolog.Nop()
	}

	suite := &Suite{
		config: cfg,
		logger: logger,
		filter: filter,
	}

	// Register default test cases
	suite.registerDefaultTests()

	return suite, nil
}

// registerDefaultTests registers all built-in conformance test cases.
func (s *Suite) registerDefaultTests() {
	s.testCases = []TestCase{
		// Protocol tests
		{
			Name:            "Name_ReturnsPluginIdentifier",
			Category:        CategoryProtocol,
			Description:     "Verifies plugin returns its identifier via Name RPC",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodName},
			TestFunc:        testNameReturnsIdentifier,
		},
		{
			Name:            "Name_ReturnsProtocolVersion",
			Category:        CategoryProtocol,
			Description:     "Verifies plugin returns protocol version via Name RPC",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodName},
			TestFunc:        testNameReturnsProtocolVersion,
		},
		{
			Name:            "GetProjectedCost_ValidResource",
			Category:        CategoryProtocol,
			Description:     "Verifies GetProjectedCost returns cost for valid resource",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodGetProjectedCost},
			Probe:           ProbeSupportedType,
			TestFunc:        testGetProjectedCostValid,
		},
		{
			Name:            "GetProjectedCost_InvalidResource",
			Category:        CategoryError,
			Description:     "Verifies GetProjectedCost returns NotFound for unsupported resource",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodGetProjectedCost},
			TestFunc:        testGetProjectedCostInvalid,
		},
		{
			Name:            "GetProjectedCost_PermissionDenied",
			Category:        CategoryError,
			Description:     "Verifies GetProjectedCost returns PermissionDenied for forbidden resource",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodGetProjectedCost},
			Probe:           ProbeSentinelType,
			TestFunc:        testGetProjectedCostPermissionDenied,
		},
		{
			Name:            "GetProjectedCost_InternalError",
			Category:        CategoryError,
			Description:     "Verifies GetProjectedCost returns Internal for internal errors",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodGetProjectedCost},
			Probe:           ProbeSentinelType,
			TestFunc:        testGetProjectedCostInternal,
		},
		{
			Name:            "GetProjectedCost_Unavailable",
			Category:        CategoryError,
			Description:     "Verifies GetProjectedCost returns Unavailable when service is down",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodGetProjectedCost},
			Probe:           ProbeSentinelType,
			TestFunc:        testGetProjectedCostUnavailable,
		},
		// Context tests
		{
			Name:            "Context_Cancellation",
			Category:        CategoryContext,
			Description:     "Verifies plugin respects context cancellation",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodGetProjectedCost},
			TestFunc:        testContextCancellation,
		},
		// Performance tests
		{
			Name:            "Timeout_Respected",
			Category:        CategoryPerformance,
			Description:     "Verifies plugin responds within timeout limits",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodName},
			TestFunc:        testTimeoutRespected,
		},
		{
			Name:            "Batch_Handling",
			Category:        CategoryPerformance,
			Description:     "Verifies plugin handles multiple sequential requests",
			Timeout:         DefaultTimeout * batchTestTimeoutMultiplier,
			RequiredMethods: []string{methodGetProjectedCost},
			Probe:           ProbeSupportedType,
			TestFunc:        testBatchHandling,
		},
	}
	s.testCases = append(s.testCases, nameTestCases()...)
	s.testCases = append(s.testCases, specVersionTestCases()...)
}

// nameTestCases are the advisory plugin name checks. They only pass or warn.
func nameTestCases() []TestCase {
	return []TestCase{
		{
			Name:            "Name_MatchesInstallName",
			Category:        CategoryProtocol,
			Description:     "Warns when the plugin reports a name other than its install name",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodName},
			TestFunc:        testNameMatchesInstallName,
		},
		{
			Name:            "Name_MatchesPluginInfo",
			Category:        CategoryProtocol,
			Description:     "Warns when Name and GetPluginInfo report different names",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodName},
			TestFunc:        testNameMatchesPluginInfo,
		},
		{
			Name:            "Name_IsCanonicalForm",
			Category:        CategoryProtocol,
			Description:     "Warns when the reported name is not lowercase-hyphenated or carries the binary prefix",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodName},
			TestFunc:        testNameIsCanonicalForm,
		},
	}
}

// GetTestCases returns the filtered list of test cases based on configuration.
func (s *Suite) GetTestCases() []TestCase {
	filtered := make([]TestCase, 0, len(s.testCases))

	for _, tc := range s.testCases {
		// Filter by category
		if len(s.config.Categories) > 0 {
			if !slices.Contains(s.config.Categories, tc.Category) {
				continue
			}
		}

		// Filter by regex
		if s.filter != nil && !s.filter.MatchString(tc.Name) {
			continue
		}

		filtered = append(filtered, tc)
	}

	return filtered
}

// Run executes all conformance tests and returns the report.
func (s *Suite) Run(ctx context.Context) (*SuiteReport, error) {
	// Check context
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Create timeout context for entire suite
	suiteCtx, cancel := context.WithTimeout(ctx, s.config.Timeout)
	defer cancel()

	startTime := time.Now()

	// Get filtered test cases
	testCases := s.GetTestCases()

	s.logger.Info().
		Str("plugin", s.config.PluginPath).
		Str("mode", string(s.config.CommMode)).
		Int("test_count", len(testCases)).
		Msg("starting conformance suite")

	// Create a factory function for connecting to the plugin
	var launcher pluginhost.Launcher = pluginhost.NewProcessLauncher()
	if s.config.CommMode == CommModeStdio {
		launcher = pluginhost.NewStdioLauncher()
	}
	connectFn := func(ctx context.Context) (any, func() error, error) {
		conn, closeFn, err := launcher.Start(ctx, s.config.PluginPath)
		if err != nil {
			return nil, nil, err
		}
		return pbc.NewCostSourceServiceClient(conn), closeFn, nil
	}

	// Initial connection to fetch plugin info for report
	clientRaw, closeFn, err := connectFn(suiteCtx)
	if err != nil {
		return nil, fmt.Errorf("failed to start plugin: %w", err)
	}
	client, ok := clientRaw.(pbc.CostSourceServiceClient)
	if !ok {
		_ = closeFn()
		return nil, errors.New(errInvalidPluginClientType)
	}

	// Fetch plugin info for report
	nameResp, err := client.Name(suiteCtx, &pbc.NameRequest{})
	pluginName := unknownValue
	pluginVersion := unknownValue
	if err == nil {
		pluginName = nameResp.GetName()
	}
	info, discoveryErr := discoverPluginInfo(suiteCtx, client, s.config)
	_ = closeFn() // Close initial connection

	// Create runner
	runner := NewRunner(s.logger, s.config.Verbosity)
	runner.probe = resolveProbe(s.config.Probe, info.GetProviders())
	runner.identity = ResolveExpectedName(s.config.PluginPath, s.config.ExpectedName)
	runner.manifestSpec = ResolveManifestSpecVersion(s.config.PluginPath)

	// Run tests with restart support
	results := runner.RunTests(suiteCtx, testCases, connectFn)

	// Run finfocus-spec conformance suite when enabled, reusing core's launcher
	// so both tcp and stdio modes and process-group cleanup apply.
	specResults, specLevelAchieved := s.runSpecSuiteIfEnabled(
		suiteCtx, launcher, runner.probe, info.GetCapabilities(), discoveryErr,
	)
	results = append(results, specResults...)

	endTime := time.Now()

	// Build report
	report := &SuiteReport{
		SuiteName: "conformance",
		Plugin: PluginUnderTest{
			Path:            s.config.PluginPath,
			Name:            pluginName,
			Version:         pluginVersion,
			ProtocolVersion: ProtocolVersion,
			CommMode:        s.config.CommMode,
		},
		Results:   results,
		Summary:   calculateSummary(results),
		StartTime: startTime,
		EndTime:   endTime,
		TotalTime: endTime.Sub(startTime),
		Timestamp: endTime,
		SpecLevel: specLevelAchieved,
	}

	s.logger.Info().
		Int("total", report.Summary.Total).
		Int("passed", report.Summary.Passed).
		Int("failed", report.Summary.Failed).
		Int("skipped", report.Summary.Skipped).
		Int("errors", report.Summary.Errors).
		Dur("duration", report.TotalTime).
		Msg("conformance suite completed")

	return report, nil
}

// runSpecSuiteIfEnabled runs the finfocus-spec conformance suite using core's
// process launcher when enabled by config and category filters. A discoveryErr
// fails only the spec suite, since which optional suites apply is then unknown.
func (s *Suite) runSpecSuiteIfEnabled(
	ctx context.Context,
	launcher pluginhost.Launcher,
	probe probePlan,
	capabilities []pbc.PluginCapability,
	discoveryErr error,
) ([]TestResult, string) {
	specLevel, enabled := shouldRunSpecSuite(s.config)
	if !enabled {
		return nil, ""
	}
	if err := ctx.Err(); err != nil {
		return []TestResult{specSuiteStopped(err)}, ""
	}
	if discoveryErr != nil {
		return []TestResult{specSuiteError(specSuiteTestName, discoveryErr.Error())}, ""
	}
	specConn, specCloseFn, startErr := launcher.Start(ctx, s.config.PluginPath)
	if startErr != nil {
		return []TestResult{specSuiteError(
			specSuiteTestName, fmt.Sprintf("failed to connect to plugin for spec suite: %v", startErr),
		)}, ""
	}
	specResults, achieved, specErr := runSpecSuite(
		ctx, specConn, specLevel, probe, capabilities, s.filter, s.logger,
	)
	_ = specCloseFn()
	if specErr != nil {
		return []TestResult{specSuiteStopped(specErr)}, ""
	}
	return specResults, achieved
}

// calculateSummary computes aggregate counts from test results.
func calculateSummary(results []TestResult) Summary {
	summary := Summary{
		Total: len(results),
	}

	for _, r := range results {
		switch r.Status {
		case StatusPass:
			summary.Passed++
		case StatusFail:
			summary.Failed++
		case StatusSkip:
			summary.Skipped++
		case StatusError:
			summary.Errors++
		case StatusWarn:
			summary.Warnings++
		default:
			// Unknown status - count as error to surface the issue
			summary.Errors++
		}
	}

	return summary
}
