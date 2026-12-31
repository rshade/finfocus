package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	plugintesting "github.com/rshade/finfocus-spec/sdk/go/testing"
)

func TestShouldRunSpecSuite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		cfg       SuiteConfig
		wantRun   bool
		wantLevel plugintesting.ConformanceLevel
	}{
		{
			name:    "default none without category does not run",
			cfg:     SuiteConfig{},
			wantRun: false,
		},
		{
			name:    "explicit none does not run",
			cfg:     SuiteConfig{SpecLevel: SpecLevelNone},
			wantRun: false,
		},
		{
			name:      "explicit basic runs basic",
			cfg:       SuiteConfig{SpecLevel: SpecLevelBasic},
			wantRun:   true,
			wantLevel: plugintesting.ConformanceLevelBasic,
		},
		{
			name:      "explicit standard runs standard",
			cfg:       SuiteConfig{SpecLevel: SpecLevelStandard},
			wantRun:   true,
			wantLevel: plugintesting.ConformanceLevelStandard,
		},
		{
			name:      "explicit advanced runs advanced",
			cfg:       SuiteConfig{SpecLevel: SpecLevelAdvanced},
			wantRun:   true,
			wantLevel: plugintesting.ConformanceLevelAdvanced,
		},
		{
			name:      "category spec with default level defaults to basic",
			cfg:       SuiteConfig{Categories: []Category{CategorySpec}},
			wantRun:   true,
			wantLevel: plugintesting.ConformanceLevelBasic,
		},
		{
			name:      "category spec with explicit standard runs standard",
			cfg:       SuiteConfig{Categories: []Category{CategorySpec}, SpecLevel: SpecLevelStandard},
			wantRun:   true,
			wantLevel: plugintesting.ConformanceLevelStandard,
		},
		{
			name:    "category protocol without spec skips spec suite even when level set",
			cfg:     SuiteConfig{Categories: []Category{CategoryProtocol}, SpecLevel: SpecLevelStandard},
			wantRun: false,
		},
		{
			name:    "invalid spec level does not run",
			cfg:     SuiteConfig{SpecLevel: SpecLevel("bogus")},
			wantRun: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			level, ok := shouldRunSpecSuite(tc.cfg)
			assert.Equal(t, tc.wantRun, ok)
			if tc.wantRun {
				assert.Equal(t, tc.wantLevel, level)
			}
		})
	}
}

func TestMapSpecResults(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	specReport := &plugintesting.ConformanceResult{
		Timestamp: ts,
		//nolint:exhaustive // test fixture intentionally populates only two categories
		Categories: map[plugintesting.TestCategory]*plugintesting.CategoryResult{
			plugintesting.CategoryRPCCorrectness: {
				Name: plugintesting.CategoryRPCCorrectness,
				Results: []plugintesting.TestResult{
					{
						Name:     "RPCCorrectness_NameRPC",
						Method:   "Name",
						Success:  true,
						Duration: 5 * time.Millisecond,
						Details:  "ok",
					},
					{
						Method:   "GetActualCost",
						Success:  true,
						Duration: 10 * time.Millisecond,
					},
					{
						Method:   "GetActualCost",
						Success:  false,
						Error:    errors.New("provenance mismatch"),
						Duration: 12 * time.Millisecond,
					},
					{
						Method:  "",
						Success: false,
					},
				},
			},
			plugintesting.CategorySpecValidation: {
				Name: plugintesting.CategorySpecValidation,
				Results: []plugintesting.TestResult{
					{
						Name:     "SpecValidation_ValidPricingSpec",
						Method:   "GetPricingSpec",
						Success:  true,
						Duration: 3 * time.Millisecond,
					},
				},
			},
		},
	}

	t.Run("nil report", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, mapSpecResults(nil, "", nil))
	})

	t.Run("canonical names, fallback order, and duplicate disambiguation", func(t *testing.T) {
		t.Parallel()
		results := mapSpecResults(specReport, "", nil)
		require.Len(t, results, 5)

		assert.Equal(t, "spec/SpecValidation_ValidPricingSpec", results[0].TestName)
		assert.Equal(t, CategorySpec, results[0].Category)
		assert.Equal(t, StatusPass, results[0].Status)
		assert.Equal(t, ts, results[0].Timestamp)

		assert.Equal(t, "spec/RPCCorrectness_NameRPC", results[1].TestName)
		assert.Equal(t, StatusPass, results[1].Status)
		assert.Equal(t, "ok", results[1].Details)

		assert.Equal(t, "spec/rpc_correctness/GetActualCost", results[2].TestName)
		assert.Equal(t, StatusPass, results[2].Status)

		assert.Equal(t, "spec/rpc_correctness/GetActualCost#2", results[3].TestName)
		assert.Equal(t, StatusFail, results[3].Status)
		assert.Equal(t, "provenance mismatch", results[3].Error)

		assert.Equal(t, "spec/rpc_correctness/unknown", results[4].TestName)
		assert.Equal(t, StatusFail, results[4].Status)
		assert.Empty(t, results[4].Error)
	})

	t.Run("optional suite prefix", func(t *testing.T) {
		t.Parallel()
		results := mapSpecResults(specReport, "allocator", regexp.MustCompile(`RPCCorrectness_NameRPC$`))
		require.Len(t, results, 1)
		assert.Equal(t, "spec/allocator/RPCCorrectness_NameRPC", results[0].TestName)
	})

	t.Run("regex filter applies to mapped names", func(t *testing.T) {
		t.Parallel()
		re := regexp.MustCompile(`GetActualCost#2$`)
		results := mapSpecResults(specReport, "", re)
		require.Len(t, results, 1)
		assert.Equal(t, "spec/rpc_correctness/GetActualCost#2", results[0].TestName)
	})
}

func TestNewSuite_InvalidSpecLevel(t *testing.T) {
	t.Parallel()

	_, err := NewSuite(SuiteConfig{
		PluginPath: "/path/to/plugin",
		SpecLevel:  SpecLevel("invalid"),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid spec level")
}

func TestRunSpecSuite_WithMockPlugin(t *testing.T) {
	t.Parallel()

	conn := dialSpecPlugin(t, plugintesting.NewMockPlugin())

	plan := mockProbePlan()

	results, achieved, err := runSpecSuite(
		context.Background(),
		conn,
		plugintesting.ConformanceLevelBasic,
		plan,
		nil,
		nil,
		zerolog.Nop(),
	)
	require.NoError(t, err)
	assert.Equal(t, plugintesting.ConformanceLevelBasic.String(), achieved)
	require.NotEmpty(t, results)
	assert.Zero(t, calculateSummary(results).Failed)

	var optionalSkips int
	var hasCanonicalName bool
	for _, r := range results {
		assert.Equal(t, CategorySpec, r.Category)
		assert.Contains(t, r.TestName, "spec/")
		// WithExpectedName must not be passed, so spec name-consistency checks do not run.
		assert.NotContains(t, r.TestName, "NameMatches")
		if isOptionalServiceSkip(r) {
			optionalSkips++
			assert.Contains(t, r.Error, "not advertised")
		}
		if r.TestName == "spec/RPCCorrectness_NameRPC" {
			hasCanonicalName = true
		}
	}
	assert.True(t, hasCanonicalName, "expected canonical TestResult.Name from finfocus-spec v0.8.7+")
	assert.Len(t, optionalServiceSuites(), optionalSkips)

	// Verify table, JSON, and JUnit outputs include SpecLevel and spec results.
	report := &SuiteReport{
		SuiteName: "conformance",
		Plugin: PluginUnderTest{
			Path:            "/fake/plugin",
			Name:            "mock-plugin",
			Version:         "1.0.0",
			ProtocolVersion: ProtocolVersion,
			CommMode:        CommModeTCP,
		},
		Results:   results,
		Summary:   calculateSummary(results),
		SpecLevel: achieved,
		Timestamp: time.Now(),
	}

	var tableBuf bytes.Buffer
	require.NoError(t, report.WriteTable(&tableBuf))
	assert.Contains(t, tableBuf.String(), "Spec Level: "+achieved)
	assert.Contains(t, tableBuf.String(), "spec/RPCCorrectness_NameRPC")

	var jsonBuf bytes.Buffer
	require.NoError(t, report.WriteJSON(&jsonBuf))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(jsonBuf.Bytes(), &parsed))
	assert.Equal(t, achieved, parsed["spec_level"])

	var junitBuf bytes.Buffer
	require.NoError(t, report.WriteJUnit(&junitBuf))
	assert.Contains(t, junitBuf.String(), `name="spec.level"`)
	assert.Contains(t, junitBuf.String(), `classname="spec"`)
}

func TestRunOptionalServiceSuites_AdvertisedCapabilityRuns(t *testing.T) {
	t.Parallel()

	conn := dialSpecPlugin(t, plugintesting.NewMockPlugin())

	// Advertise allocation without registering AllocatorService: the runner must
	// execute and report check failures instead of skipping.
	results := runOptionalServiceSuites(
		context.Background(),
		conn,
		[]pbc.PluginCapability{pbc.PluginCapability_PLUGIN_CAPABILITY_ALLOCATION},
		nil,
		zerolog.Nop(),
	)

	var sawAllocatorResult bool
	var skipped int
	for _, r := range results {
		if isOptionalServiceSkip(r) {
			skipped++
			continue
		}
		if strings.HasPrefix(r.TestName, "spec/allocator/") {
			sawAllocatorResult = true
		}
	}
	assert.True(t, sawAllocatorResult, "expected allocator suite results when capability is advertised")
	assert.Equal(t, len(optionalServiceSuites())-1, skipped)
}

type failingNamePlugin struct {
	*plugintesting.MockPlugin
}

func (failingNamePlugin) Name(context.Context, *pbc.NameRequest) (*pbc.NameResponse, error) {
	return nil, status.Error(codes.Internal, "name failed")
}

// mockProbePlan names a resource type the SDK mock returns a pricing spec for.
func mockProbePlan() probePlan {
	plan := defaultProbePlan()
	plan.resource.ResourceType = "ec2"
	return plan
}

func dialSpecPlugin(
	t *testing.T,
	impl pbc.CostSourceServiceServer,
	register ...func(*grpc.Server),
) *grpc.ClientConn {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	pbc.RegisterCostSourceServiceServer(srv, impl)
	for _, add := range register {
		add(srv)
	}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestRunSpecSuite_FailedCheckAchievesNoLevel(t *testing.T) {
	t.Parallel()

	for _, level := range []plugintesting.ConformanceLevel{
		plugintesting.ConformanceLevelBasic,
		plugintesting.ConformanceLevelStandard,
	} {
		t.Run(level.String(), func(t *testing.T) {
			t.Parallel()
			conn := dialSpecPlugin(t, failingNamePlugin{plugintesting.NewMockPlugin()})
			results, achieved, err := runSpecSuite(
				t.Context(), conn, level, mockProbePlan(), nil, nil, zerolog.Nop(),
			)
			require.NoError(t, err)
			assert.Positive(t, calculateSummary(results).Failed)
			assert.Empty(t, achieved, "the Name check is a Basic check, so no level was reached")
		})
	}
}

type cancelingAllocator struct {
	pbc.UnimplementedAllocatorServiceServer

	cancel context.CancelFunc
}

func (a cancelingAllocator) Allocate(context.Context, *pbc.AllocateRequest) (*pbc.AllocateResponse, error) {
	a.cancel()
	return nil, status.Error(codes.Canceled, "stopped")
}

func TestRunSpecSuite_StoppedRunIsReported(t *testing.T) {
	t.Parallel()

	for name, plan := range map[string]probePlan{
		"probe":    mockProbePlan(),
		"no probe": {source: probeUnavailable, reason: "no probe"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			conn := dialSpecPlugin(t, plugintesting.NewMockPlugin(), func(srv *grpc.Server) {
				pbc.RegisterAllocatorServiceServer(srv, cancelingAllocator{cancel: cancel})
			})
			results, achieved, err := runSpecSuite(
				ctx, conn, plugintesting.ConformanceLevelBasic, plan,
				[]pbc.PluginCapability{pbc.PluginCapability_PLUGIN_CAPABILITY_ALLOCATION},
				regexp.MustCompile("matches nothing"), zerolog.Nop(),
			)
			require.NoError(t, err)
			assert.Empty(t, achieved)
			require.Len(t, results, 1, "a filter must not hide that the run was stopped")
			assert.Equal(t, specSuiteTestName, results[0].TestName)
			assert.Equal(t, StatusError, results[0].Status)
			assert.Contains(t, results[0].Error, "stopped before the spec suite finished")

			report := &SuiteReport{Results: results, Summary: calculateSummary(results)}
			for format, write := range map[string]func(io.Writer) error{
				"table": report.WriteTable, "json": report.WriteJSON, "junit": report.WriteJUnit,
			} {
				var out bytes.Buffer
				require.NoError(t, write(&out), format)
				assert.Contains(t, out.String(), specSuiteTestName, format)
				assert.Contains(t, out.String(), "the run was stopped before the spec suite finished", format)
			}
		})
	}
}

// Not parallel: it breaks the process-wide temporary directory, which the
// cost-parse suite needs for its checks.
func TestRunSpecSuite_FilterKeepsOptionalSuiteError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv("TMPDIR", missing)
	t.Setenv("TMP", missing)
	t.Setenv("TEMP", missing)

	results, _, err := runSpecSuite(
		t.Context(), dialSpecPlugin(t, plugintesting.NewMockPlugin()),
		plugintesting.ConformanceLevelBasic, mockProbePlan(),
		[]pbc.PluginCapability{pbc.PluginCapability_PLUGIN_CAPABILITY_COST_PARSE},
		regexp.MustCompile("^spec/cost_parse/"), zerolog.Nop(),
	)
	require.NoError(t, err)
	require.Len(t, results, 1, "a filter must not hide that the selected suite could not run")
	assert.Equal(t, "spec/cost_parse", results[0].TestName)
	assert.Equal(t, StatusError, results[0].Status)
}

func TestRunSpecSuite_OptionalSuitesRunWithoutCostSourceChecks(t *testing.T) {
	t.Parallel()

	rejected := defaultProbePlan()
	rejected.resource.Provider = "oci"
	tests := map[string]struct {
		plan       probePlan
		wantStatus Status
		wantError  string
	}{
		"no usable probe": {
			plan:       probePlan{source: probeUnavailable, reason: "plugin lists providers [kubernetes]"},
			wantStatus: StatusSkip,
			wantError:  "kubernetes",
		},
		"probe the spec rejects": {plan: rejected, wantStatus: StatusError, wantError: "oci"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			results, achieved, err := runSpecSuite(
				t.Context(), dialSpecPlugin(t, plugintesting.NewMockPlugin()),
				plugintesting.ConformanceLevelBasic, tc.plan,
				[]pbc.PluginCapability{pbc.PluginCapability_PLUGIN_CAPABILITY_ALLOCATION}, nil, zerolog.Nop(),
			)
			require.NoError(t, err)
			assert.Empty(t, achieved)
			require.NotEmpty(t, results)
			assert.Equal(t, specSuiteTestName, results[0].TestName)
			assert.Equal(t, tc.wantStatus, results[0].Status)
			assert.Contains(t, results[0].Error, tc.wantError)
			assert.True(t, slices.ContainsFunc(results, func(r TestResult) bool {
				return strings.HasPrefix(r.TestName, "spec/allocator/")
			}), "an advertised optional suite needs no probe resource")
		})
	}
}

type recordingPlugin struct {
	*plugintesting.MockPlugin

	types *sync.Map
}

func (p recordingPlugin) GetProjectedCost(
	ctx context.Context,
	req *pbc.GetProjectedCostRequest,
) (*pbc.GetProjectedCostResponse, error) {
	p.types.Store(req.GetResource().GetResourceType(), true)
	return p.MockPlugin.GetProjectedCost(ctx, req)
}

func TestRunSpecSuite_SendsTheProbeResource(t *testing.T) {
	t.Parallel()

	plan := mockProbePlan()
	plan.resource.ResourceType = "s3"
	types := &sync.Map{}
	_, _, err := runSpecSuite(
		t.Context(), dialSpecPlugin(t, recordingPlugin{plugintesting.NewMockPlugin(), types}),
		plugintesting.ConformanceLevelBasic, plan, nil, nil, zerolog.Nop(),
	)
	require.NoError(t, err)
	_, sentProbe := types.Load("s3")
	_, sentDefault := types.Load("ec2")
	assert.True(t, sentProbe)
	assert.False(t, sentDefault, "the SDK's default sample must not replace the probe")
}

// TestOptionalServiceSuites_ClassifyEveryCapability fails when a finfocus-spec
// bump adds a capability, until it gets a suite or joins the CostSource list.
func TestOptionalServiceSuites_ClassifyEveryCapability(t *testing.T) {
	t.Parallel()

	costSource := []pbc.PluginCapability{
		pbc.PluginCapability_PLUGIN_CAPABILITY_UNSPECIFIED,
		pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS,
		pbc.PluginCapability_PLUGIN_CAPABILITY_ACTUAL_COSTS,
		pbc.PluginCapability_PLUGIN_CAPABILITY_CARBON,
		pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATIONS,
		pbc.PluginCapability_PLUGIN_CAPABILITY_DRY_RUN,
		pbc.PluginCapability_PLUGIN_CAPABILITY_BUDGETS,
		pbc.PluginCapability_PLUGIN_CAPABILITY_ENERGY,
		pbc.PluginCapability_PLUGIN_CAPABILITY_WATER,
		pbc.PluginCapability_PLUGIN_CAPABILITY_PRICING_SPEC,
		pbc.PluginCapability_PLUGIN_CAPABILITY_ESTIMATE_COST,
		pbc.PluginCapability_PLUGIN_CAPABILITY_DISMISS_RECOMMENDATIONS,
		pbc.PluginCapability_PLUGIN_CAPABILITY_BATCH_COST,
		pbc.PluginCapability_PLUGIN_CAPABILITY_RESOLVE_RESOURCE_TYPES,
		pbc.PluginCapability_PLUGIN_CAPABILITY_HISTORICAL_CARBON,
		pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATION_HISTORY,
	}
	for value, name := range pbc.PluginCapability_name {
		capability := pbc.PluginCapability(value)
		hasSuite := slices.ContainsFunc(optionalServiceSuites(), func(s optionalServiceSuite) bool {
			return s.capability == capability
		})
		assert.NotEqual(t, slices.Contains(costSource, capability), hasSuite,
			"%s must have exactly one of an optional suite and a CostSource classification", name)
	}
}

func TestRunSpecSuiteIfEnabled_ReportsDiscoveryFailure(t *testing.T) {
	t.Parallel()

	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	for name, tc := range map[string]struct {
		ctx  context.Context
		want string
	}{
		"plugin error": {t.Context(), "discovery refused"},
		"stopped run":  {stopped, "the run was stopped before the spec suite finished"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			suite := &Suite{
				config: SuiteConfig{SpecLevel: SpecLevelBasic},
				filter: regexp.MustCompile("matches nothing"),
			}
			results, achieved := suite.runSpecSuiteIfEnabled(
				tc.ctx, nil, defaultProbePlan(), nil, errors.New("discovery refused"),
			)
			assert.Empty(t, achieved)
			require.Len(t, results, 1)
			assert.Equal(t, StatusError, results[0].Status)
			assert.Contains(t, results[0].Error, tc.want)
		})
	}
}

func TestLicenseEntitlementConformanceRunsWhenAdvertised(t *testing.T) {
	t.Parallel()
	conn := dialSpecPlugin(t, plugintesting.NewMockPlugin())
	results := runOptionalServiceSuites(
		t.Context(),
		conn,
		[]pbc.PluginCapability{pbc.PluginCapability_PLUGIN_CAPABILITY_LICENSE_ENTITLEMENTS},
		nil,
		zerolog.Nop(),
	)
	for _, r := range results {
		if strings.HasPrefix(r.TestName, "spec/license_entitlements/") && !isOptionalServiceSkip(r) {
			return
		}
	}
	assert.Fail(t, "advertised license entitlement service did not run")
}
