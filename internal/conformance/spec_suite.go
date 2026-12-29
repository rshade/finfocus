package conformance

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	plugintesting "github.com/rshade/finfocus-spec/sdk/go/testing"
)

const (
	// specSuiteTestName identifies suite-level skip or error results from the
	// finfocus-spec conformance runner.
	specSuiteTestName = "spec/Suite"
	// optionalSuitePrefix prefixes skipped optional-service suite entries so
	// certification can distinguish optional skips from required probe skips.
	optionalSuitePrefix = "spec/optional/"
	// unknownValue is used when a plugin or test result omits a name.
	unknownValue = "unknown"
)

// optionalServiceSuite pairs a GetPluginInfo capability with its
// finfocus-spec non-*testing.T black-box conformance runner.
type optionalServiceSuite struct {
	name       string
	capability pbc.PluginCapability
	run        func(context.Context, grpc.ClientConnInterface) (*plugintesting.ConformanceResult, error)
}

func optionalServiceSuites() []optionalServiceSuite {
	return []optionalServiceSuite{
		{
			name:       "scorer",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATION_SCORING,
			run:        plugintesting.RunScorerConformanceWithConnContext,
		},
		{
			name:       "allocator",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_ALLOCATION,
			run:        plugintesting.RunAllocatorConformanceWithConnContext,
		},
		{
			name:       "usage_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_USAGE_STATS,
			run:        plugintesting.RunUsageSourceConformanceWithConnContext,
		},
		{
			name:       "policy_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_POLICY_SOURCE,
			run:        plugintesting.RunPolicySourceConformanceWithConnContext,
		},
		{
			name:       "lifecycle_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_LIFECYCLE_SOURCE,
			run:        plugintesting.RunSupportLifecycleSourceConformanceWithConnContext,
		},
		{
			name:       "vulnerability_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_VULNERABILITY_SOURCE,
			run:        plugintesting.RunVulnerabilitySourceConformanceWithConnContext,
		},
		{
			name:       "license_entitlements",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_LICENSE_ENTITLEMENTS,
			run:        plugintesting.RunLicenseEntitlementConformanceWithConnContext,
		},
		{
			name:       "contract_commitments",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_CONTRACT_COMMITMENTS,
			run:        plugintesting.RunContractCommitmentConformanceWithConnContext,
		},
		{
			name:       "invoice_dataset",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_INVOICE_DATA,
			run:        plugintesting.RunInvoiceDatasetConformanceWithConnContext,
		},
		{
			name:       "cost_event_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_COST_EVENT_SOURCE,
			run:        plugintesting.RunCostEventSourceConformanceWithConnContext,
		},
		{
			name:       "cost_parse",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_COST_PARSE,
			run:        plugintesting.RunCostParseBlackBoxConformanceWithConnContext,
		},
		{
			name:       "ownership_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_OWNERSHIP_SOURCE,
			run:        plugintesting.RunOwnershipSourceConformanceWithConnContext,
		},
		{
			name:       "sku_prices",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_SKU_PRICES,
			run:        plugintesting.RunSkuPriceConformanceWithConnContext,
		},
		{
			name:       "unit_metric_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_UNIT_METRIC_SOURCE,
			run:        plugintesting.RunUnitMetricSourceConformanceWithConnContext,
		},
		{
			name:       "scoped_cost_source",
			capability: pbc.PluginCapability_PLUGIN_CAPABILITY_SCOPED_COST_SOURCE,
			run:        plugintesting.RunScopedCostSourceConformanceWithConnContext,
		},
	}
}

// shouldRunSpecSuite determines whether the finfocus-spec conformance suite
// should run for cfg and which level to execute.
//
// When cfg.Categories is non-empty and omits CategorySpec, the spec suite is
// skipped even if cfg.SpecLevel is set. When CategorySpec is explicitly
// requested and cfg.SpecLevel is empty or SpecLevelNone, it defaults to
// ConformanceLevelBasic.
func shouldRunSpecSuite(cfg SuiteConfig) (plugintesting.ConformanceLevel, bool) {
	hasFilter := len(cfg.Categories) > 0
	wantsSpecCategory := slices.Contains(cfg.Categories, CategorySpec)

	if hasFilter && !wantsSpecCategory {
		return 0, false
	}

	switch cfg.SpecLevel {
	case SpecLevelBasic:
		return plugintesting.ConformanceLevelBasic, true
	case SpecLevelStandard:
		return plugintesting.ConformanceLevelStandard, true
	case SpecLevelAdvanced:
		return plugintesting.ConformanceLevelAdvanced, true
	case SpecLevelNone, "":
		if wantsSpecCategory {
			return plugintesting.ConformanceLevelBasic, true
		}
		return 0, false
	default:
		return 0, false
	}
}

// runSpecSuite executes plugintesting.RunConformanceWithConn against conn,
// runs optional-service suites for capabilities advertised in capabilities,
// and maps all results into core TestResults. It does not pass
// WithExpectedName so core's warning-only name checks remain the single set.
// Without a usable probe resource only the optional-service suites run. The
// returned string is the level reached, empty when none was.
func runSpecSuite(
	ctx context.Context,
	conn grpc.ClientConnInterface,
	level plugintesting.ConformanceLevel,
	probe probePlan,
	capabilities []pbc.PluginCapability,
	filter *regexp.Regexp,
	logger zerolog.Logger,
) ([]TestResult, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}

	results, achieved := runCostSourceSpecChecks(conn, level, probe, filter, logger)
	results = append(results, runOptionalServiceSuites(ctx, conn, capabilities, filter, logger)...)

	if ctxErr := ctx.Err(); ctxErr != nil {
		return append(results, specSuiteStopped(ctxErr)), "", nil
	}

	return results, achieved, nil
}

// specSuiteError reports that name's checks could not run. Callers must not
// apply the name filter to it: the checks a filter selects are then missing.
func specSuiteError(name, message string) TestResult {
	return TestResult{
		TestName:  name,
		Category:  CategorySpec,
		Status:    StatusError,
		Error:     message,
		Timestamp: time.Now(),
	}
}

func specSuiteStopped(cause error) TestResult {
	return specSuiteError(specSuiteTestName, fmt.Sprintf(
		"the run was stopped before the spec suite finished, so other failures may only reflect that: %v",
		cause,
	))
}

// runCostSourceSpecChecks runs the level's checks with the probe resource, or
// returns one result when they cannot run: a skip without a usable probe, or an
// error when the spec rejects the probe.
func runCostSourceSpecChecks(
	conn grpc.ClientConnInterface,
	level plugintesting.ConformanceLevel,
	probe probePlan,
	filter *regexp.Regexp,
	logger zerolog.Logger,
) ([]TestResult, string) {
	if probe.source == probeUnavailable {
		if filter != nil && !filter.MatchString(specSuiteTestName) {
			return nil, ""
		}
		return []TestResult{{
			TestName:  specSuiteTestName,
			Category:  CategorySpec,
			Status:    StatusSkip,
			Error:     probe.reason,
			Timestamp: time.Now(),
		}}, ""
	}

	logger.Info().
		Str("level", level.String()).
		Str("provider", probe.resource.Provider).
		Str("resource_type", probe.resource.ResourceType).
		Msg("running finfocus-spec conformance suite")

	specReport, err := plugintesting.RunConformanceWithConn(
		conn, level, plugintesting.WithSampleResource(probe.resource.Descriptor()),
	)
	if err != nil {
		return []TestResult{
			specSuiteError(specSuiteTestName, fmt.Sprintf("spec conformance suite failed: %v", err)),
		}, ""
	}
	return mapSpecResults(specReport, "", filter), achievedSpecLevel(specReport)
}

// achievedSpecLevel returns the level whose checks all passed, or "" when any
// failed. LevelAchieved alone never drops below Basic and does not know which
// level a failed check belongs to, so it would credit a plugin that fails a
// Basic check with Basic.
func achievedSpecLevel(specReport *plugintesting.ConformanceResult) string {
	if specReport.Summary.Failed > 0 {
		return ""
	}
	return specReport.LevelAchievedStr
}

// runOptionalServiceSuites runs each optional-service conformance suite whose
// capability is advertised by the plugin and records a skip result with the
// reason for unadvertised capabilities.
func runOptionalServiceSuites(
	ctx context.Context,
	conn grpc.ClientConnInterface,
	capabilities []pbc.PluginCapability,
	filter *regexp.Regexp,
	logger zerolog.Logger,
) []TestResult {
	var results []TestResult
	for _, svc := range optionalServiceSuites() {
		if !slices.Contains(capabilities, svc.capability) {
			skipName := optionalSuitePrefix + svc.name
			if filter != nil && !filter.MatchString(skipName) {
				continue
			}
			results = append(results, TestResult{
				TestName:  skipName,
				Category:  CategorySpec,
				Status:    StatusSkip,
				Error:     fmt.Sprintf("capability %s not advertised", svc.capability.String()),
				Timestamp: time.Now(),
			})
			continue
		}

		logger.Info().
			Str("service", svc.name).
			Str("capability", svc.capability.String()).
			Msg("running optional-service conformance suite")

		optReport, err := svc.run(ctx, conn)
		if err != nil {
			results = append(results, specSuiteError("spec/"+svc.name, err.Error()))
			continue
		}

		results = append(results, mapSpecResults(optReport, svc.name, filter)...)
	}
	return results
}

// orderedSpecCategories returns the category keys of categories in a stable,
// readable order so report output is deterministic across runs.
func orderedSpecCategories(
	categories map[plugintesting.TestCategory]*plugintesting.CategoryResult,
) []plugintesting.TestCategory {
	preferred := []plugintesting.TestCategory{
		plugintesting.CategorySpecValidation,
		plugintesting.CategoryRPCCorrectness,
		plugintesting.CategoryPerformance,
		plugintesting.CategoryConcurrency,
	}

	seen := make(map[plugintesting.TestCategory]bool, len(categories))
	ordered := make([]plugintesting.TestCategory, 0, len(categories))
	for _, cat := range preferred {
		if _, ok := categories[cat]; ok {
			ordered = append(ordered, cat)
			seen[cat] = true
		}
	}

	extras := make([]string, 0)
	for cat := range categories {
		if !seen[cat] {
			extras = append(extras, string(cat))
		}
	}
	sort.Strings(extras)
	for _, cat := range extras {
		ordered = append(ordered, plugintesting.TestCategory(cat))
	}

	return ordered
}

// mapSpecResults converts a finfocus-spec ConformanceResult into core
// TestResults. When suitePrefix is non-empty (for optional services), names are
// formatted as "spec/<suitePrefix>/<Name>". Otherwise, names use the canonical
// "spec/<Name>" from finfocus-spec v0.8.7+, falling back to
// "spec/<category>/<Method>" (with "#2", "#3" disambiguation) if Name is empty.
func mapSpecResults(
	specReport *plugintesting.ConformanceResult,
	suitePrefix string,
	filter *regexp.Regexp,
) []TestResult {
	if specReport == nil {
		return nil
	}

	var results []TestResult
	ts := specReport.Timestamp
	if ts.IsZero() {
		ts = time.Now()
	}

	for _, cat := range orderedSpecCategories(specReport.Categories) {
		catResult := specReport.Categories[cat]
		if catResult == nil {
			continue
		}
		results = append(results, mapSpecCategoryResults(cat, catResult, suitePrefix, ts, filter)...)
	}

	return results
}

func mapSpecCategoryResults(
	cat plugintesting.TestCategory,
	catResult *plugintesting.CategoryResult,
	suitePrefix string,
	ts time.Time,
	filter *regexp.Regexp,
) []TestResult {
	var results []TestResult
	counts := make(map[string]int, len(catResult.Results))
	for _, res := range catResult.Results {
		baseName := specResultBaseName(cat, suitePrefix, res)
		counts[baseName]++
		name := baseName
		if counts[baseName] > 1 {
			name = fmt.Sprintf("%s#%d", baseName, counts[baseName])
		}

		if filter != nil && !filter.MatchString(name) {
			continue
		}

		mapped := TestResult{
			TestName:  name,
			Category:  CategorySpec,
			Status:    StatusPass,
			Duration:  res.Duration,
			Details:   res.Details,
			Timestamp: ts,
		}
		if !res.Success {
			mapped.Status = StatusFail
			if res.Error != nil {
				mapped.Error = res.Error.Error()
			}
		}

		results = append(results, mapped)
	}
	return results
}

func specResultBaseName(
	cat plugintesting.TestCategory,
	suitePrefix string,
	res plugintesting.TestResult,
) string {
	if res.Name != "" {
		if suitePrefix != "" {
			return fmt.Sprintf("spec/%s/%s", suitePrefix, res.Name)
		}
		return "spec/" + res.Name
	}
	method := res.Method
	if method == "" {
		method = unknownValue
	}
	if suitePrefix != "" {
		return fmt.Sprintf("spec/%s/%s", suitePrefix, method)
	}
	return fmt.Sprintf("spec/%s/%s", string(cat), method)
}

func isOptionalServiceSkip(res TestResult) bool {
	return res.Status == StatusSkip && strings.HasPrefix(res.TestName, optionalSuitePrefix)
}
