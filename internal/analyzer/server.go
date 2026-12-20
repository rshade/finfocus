package analyzer

import (
	"context"
	"strings"
	"sync"
	"time"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/resourcetype"
	"github.com/rshade/finfocus/internal/router"
)

const (
	// defaultVersion is used when no version is provided.
	defaultVersion = "0.0.0-dev"

	// analyzerDisplayName is the human-readable name for the analyzer.
	analyzerDisplayName = "FinFocus Analyzer"

	// analyzerDescription provides a description of the analyzer's purpose.
	analyzerDescription = "Provides real-time cost estimation for Pulumi infrastructure resources during preview operations."
)

// zeroCostResult returns an engine.CostResult representing zero cloud cost for an internal Pulumi resource.
// The result uses USD currency, sets monthly and hourly costs to 0, and includes a note indicating the resource is internal.
func zeroCostResult(resourceType, resourceID string) engine.CostResult {
	return engine.CostResult{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Currency:     defaultCurrency,
		Monthly:      0,
		Hourly:       0,
		Notes:        "Internal Pulumi resource (no cloud cost)",
	}
}

// CostCalculator is the interface for calculating projected costs.
//
// This interface abstracts the cost calculation engine, allowing for
// easier testing and decoupling from the concrete engine implementation.
type CostCalculator interface {
	GetProjectedCost(
		ctx context.Context,
		resources []engine.ResourceDescriptor,
	) ([]engine.CostResult, error)

	GetRecommendationsForResources(
		ctx context.Context,
		resources []engine.ResourceDescriptor,
	) (*engine.RecommendationsResult, error)
}

// Server implements the Pulumi Analyzer gRPC service for cost estimation.
//
// The Server processes resources during `pulumi preview` and returns
// cost diagnostics that appear in the Pulumi CLI output. It coordinates
// with the cost calculation engine to estimate resource costs and
// formats the results as AnalyzeDiagnostic messages.
//
// Key behaviors:
//   - All diagnostics use ADVISORY enforcement (never blocks deployments)
//   - Reports both per-resource costs and a stack-level summary
//   - Handles unsupported resources gracefully with informative messages
//   - Caches costs from Analyze() calls for accurate AnalyzeStack() summaries
type Server struct {
	pulumirpc.UnimplementedAnalyzerServer

	calculator CostCalculator
	// typeResolver rewrites resource types the pricing plugins would not match
	// (Terraform-bridged tokens) before pricing. Nil leaves types as they are.
	typeResolver TypeResolver
	version      string

	// Stack context from ConfigureStack RPC
	stackName    string
	projectName  string
	organization string
	dryRun       bool

	// Cost cache for accumulating costs from Analyze() calls
	// Used by AnalyzeStack() to generate accurate stack summaries
	costCacheMu sync.RWMutex
	costCache   map[string]engine.CostResult // URN -> CostResult

	// Configuration for threshold enforcement and summary file
	cfg *config.Config

	// summaryDir is the directory for writing cost summary files.
	// Set via WithSummaryDir(). If empty, summary file writing is skipped.
	summaryDir string

	// historyWriter records analyzer events to the resource history store.
	// Set via WithHistoryWriter(). If nil, history recording is skipped.
	historyWriter *history.Writer

	// Cancellation support
	cancelMu sync.Mutex
	canceled bool
}

// NewServer creates a new Analyzer server with the given cost calculator.
//
// Parameters:
//   - calculator: The cost calculation engine to use for estimating costs
//   - version: The version string for this analyzer plugin
//
// NewServer creates a Server that uses the provided CostCalculator to estimate resource costs.
// If the provided version is empty, it defaults to "0.0.0-dev". The returned Server has its
// NewServer creates a Server configured with the provided CostCalculator and version.
// If the provided version is empty, NewServer uses defaultVersion. The server's internal
// per-resource cost cache is initialized.
// calculator is the CostCalculator implementation used for cost estimation.
// version is the plugin version string; pass an empty string to use the fallback default.
// It returns a pointer to the initialized Server.
func NewServer(calculator CostCalculator, version string) *Server {
	if version == "" {
		version = defaultVersion
	}
	return &Server{
		calculator: calculator,
		version:    version,
		costCache:  make(map[string]engine.CostResult),
	}
}

// TypeResolver rewrites the types of the given descriptors, for example from a
// Terraform-bridged token to the native token a pricing plugin matches. It
// returns descriptors in the same order and must not mutate its input.
type TypeResolver func(context.Context, []engine.ResourceDescriptor) []engine.ResourceDescriptor

// WithTypeResolver sets the resolver applied to each resource before pricing.
// This is a builder method that returns the Server for chaining.
func (s *Server) WithTypeResolver(resolver TypeResolver) *Server {
	s.typeResolver = resolver
	return s
}

// WithConfig sets the configuration for threshold enforcement and summary file writing.
// This is a builder method that returns the Server for chaining.
// If cfg is nil, the server operates without threshold enforcement or summary file writing.
func (s *Server) WithConfig(cfg *config.Config) *Server {
	s.cfg = cfg
	return s
}

// WithSummaryDir sets the directory where the cost summary file will be written
// after each AnalyzeStack call. This is a builder method that returns the Server
// for chaining. If dir is empty, summary file writing is skipped.
func (s *Server) WithSummaryDir(dir string) *Server {
	s.summaryDir = dir
	return s
}

// WithHistoryWriter sets the history writer for recording analyzer events.
// This is a builder method that returns the Server for chaining.
// If writer is nil, history recording is skipped.
func (s *Server) WithHistoryWriter(writer *history.Writer) *Server {
	s.historyWriter = writer
	return s
}

// recordAnalyzerEvent records a resource observation from the Analyze RPC
// to the history store. When DryRun is false, the cloud ID is extracted from
// the resource properties. Fire-and-forget: errors are logged but not propagated.
func (s *Server) recordAnalyzerEvent(ctx context.Context, req *pulumirpc.AnalyzeRequest) {
	log := logging.FromContext(ctx)

	if s.historyWriter == nil {
		log.Debug().Msg("recordAnalyzerEvent: history writer is nil, skipping")
		return
	}

	props := structToMap(req.GetProperties())

	var cloudID string
	if !s.dryRun {
		if id, ok := props["id"].(string); ok && id != "" {
			cloudID = id
		}
	} else {
		log.Debug().Str("urn", req.GetUrn()).Msg("recordAnalyzerEvent: dry run, omitting cloud ID")
	}

	stackCtx := history.StackContext{
		Organization: s.organization,
		Project:      s.projectName,
		Stack:        s.stackName,
	}

	resourceType := req.GetType()
	provider := resourcetype.ExtractProvider(resourceType)

	event := history.AnalyzerResource{
		URN:        req.GetUrn(),
		Type:       resourceType,
		Provider:   provider,
		CloudID:    cloudID,
		Properties: props,
	}

	log.Debug().Str("urn", event.URN).Str("cloud_id", event.CloudID).Msg("recordAnalyzerEvent: recording")
	s.historyWriter.RecordAnalyzerEvent(stackCtx, event)
}

// cacheCost stores a cost result in the cache for later use by AnalyzeStack.
// The key is the URN because resources of different types can share a name.
func (s *Server) cacheCost(urn string, cost engine.CostResult) {
	s.costCacheMu.Lock()
	defer s.costCacheMu.Unlock()
	s.costCache[urn] = cost
}

// cachedCost returns the cost Analyze cached for urn.
func (s *Server) cachedCost(urn string) (engine.CostResult, bool) {
	s.costCacheMu.RLock()
	defer s.costCacheMu.RUnlock()
	cost, ok := s.costCache[urn]
	return cost, ok
}

// getCachedCosts returns all cached costs as a slice.
func (s *Server) getCachedCosts() []engine.CostResult {
	s.costCacheMu.RLock()
	defer s.costCacheMu.RUnlock()
	costs := make([]engine.CostResult, 0, len(s.costCache))
	for _, cost := range s.costCache {
		costs = append(costs, cost)
	}
	return costs
}

// clearCostCache resets the cost cache (called at start of new stack analysis).
func (s *Server) clearCostCache() {
	s.costCacheMu.Lock()
	defer s.costCacheMu.Unlock()
	clear(s.costCache)
}

// Analyze analyzes a single resource and returns cost diagnostics.
//
// This method is called by the Pulumi engine for each resource as it is
// registered during preview. It receives the resource inputs before any
// mutations and returns diagnostics with cost estimates.
//
// All diagnostics use ADVISORY enforcement per FR-005.
func (s *Server) Analyze(
	ctx context.Context,
	req *pulumirpc.AnalyzeRequest,
) (*pulumirpc.AnalyzeResponse, error) {
	log := logging.FromContext(ctx)
	resourceType := req.GetType()
	resourceID := extractResourceID(req.GetUrn())

	// Handle internal Pulumi types (e.g., pulumi:pulumi:Stack, pulumi:providers:aws)
	// These have no cloud cost and should return $0.00
	if router.IsInternalPulumiType(resourceType) {
		cost := zeroCostResult(resourceType, resourceID)
		// Cache the cost for AnalyzeStack summary
		s.cacheCost(req.GetUrn(), cost)
		return &pulumirpc.AnalyzeResponse{
			Diagnostics: []*pulumirpc.AnalyzeDiagnostic{
				CostToDiagnostic(cost, req.GetUrn(), s.version),
			},
		}, nil
	}

	// Convert AnalyzeRequest to ResourceDescriptor
	resource := engine.ResourceDescriptor{
		Type:       resourceType,
		ID:         resourceID,
		Provider:   extractProviderFromRequest(req),
		Properties: withProviderRegion(structToMap(req.GetProperties()), resourceType, req.GetProvider()),
	}

	if s.typeResolver != nil {
		if resolved := s.typeResolver(ctx, []engine.ResourceDescriptor{resource}); len(resolved) == 1 {
			resource = resolved[0]
		}
	}

	// Calculate costs using the engine
	costs, calcErr := s.calculator.GetProjectedCost(ctx, []engine.ResourceDescriptor{resource})
	if calcErr != nil {
		// Record analyzer event even on failure so history captures the cloud ID.
		s.recordAnalyzerEvent(ctx, req)

		// Cache a zero-cost error result so AnalyzeStack can see that the resource
		// was attempted. Without this, failed resources are invisible to the stack summary.
		errResult := engine.CostResult{
			ResourceType: resourceType,
			ResourceID:   resourceID,
			Currency:     defaultCurrency,
			Notes:        "ERROR: " + calcErr.Error(),
		}
		s.cacheCost(req.GetUrn(), errResult)

		// Return a warning diagnostic if cost calculation fails.
		// We intentionally return nil error because we want to continue preview
		// with a warning diagnostic rather than failing the analysis.
		//nolint:nilerr // Intentional: return warning diagnostic instead of error
		return &pulumirpc.AnalyzeResponse{
			Diagnostics: []*pulumirpc.AnalyzeDiagnostic{
				WarningDiagnostic(
					"Cost calculation failed: "+calcErr.Error(),
					req.GetUrn(),
					s.version,
				),
			},
		}, nil
	}

	// Fetch recommendations (graceful failure - don't block costs if recs fail)
	recs, recErr := s.calculator.GetRecommendationsForResources(ctx, []engine.ResourceDescriptor{resource})
	if recErr == nil && recs != nil && len(recs.Recommendations) > 0 {
		log.Debug().
			Ctx(ctx).
			Str("component", "analyzer").
			Str("resource_id", resource.ID).
			Int("recommendation_count", len(recs.Recommendations)).
			Msg("received recommendations for resource")
		costs = engine.MergeRecommendations(costs, recs.Recommendations)
	} else if recErr != nil {
		log.Warn().
			Ctx(ctx).
			Str("component", "analyzer").
			Str("resource_id", resource.ID).
			Err(recErr).
			Msg("failed to fetch recommendations")
	}

	// Build diagnostics and cache costs for AnalyzeStack summary
	diagnostics := make([]*pulumirpc.AnalyzeDiagnostic, 0, len(costs))
	for _, cost := range costs {
		// Cache the cost for later use by AnalyzeStack
		s.cacheCost(req.GetUrn(), cost)
		diag := CostToDiagnostic(cost, req.GetUrn(), s.version)
		diagnostics = append(diagnostics, diag)
	}

	// If no costs returned, add a zero-cost diagnostic
	if len(diagnostics) == 0 {
		cost := engine.CostResult{
			ResourceType: resourceType,
			ResourceID:   resourceID,
			Currency:     defaultCurrency,
			Monthly:      0,
			Hourly:       0,
			Notes:        "No pricing information available",
		}
		// Cache even zero-cost results so they appear in the summary
		s.cacheCost(req.GetUrn(), cost)
		diagnostics = append(diagnostics, CostToDiagnostic(cost, req.GetUrn(), s.version))
	}

	// Record analyzer event to history store (fire-and-forget).
	s.recordAnalyzerEvent(ctx, req)

	return &pulumirpc.AnalyzeResponse{
		Diagnostics: diagnostics,
	}, nil
}

// AnalyzeStack analyzes all resources in a stack and returns cost diagnostics.
//
// This method is called by the Pulumi engine at the end of a successful
// preview or update. It receives the complete list of resources.
//
// Since Analyze() is called for each resource individually and already returns
// per-resource cost diagnostics, AnalyzeStack() returns the stack-level summary.
// A resource that gained cross-resource reference tags is priced again. One
// corrected diagnostic is added when that line's text differs from the line
// Analyze printed for the same URN, including when Analyze cached no cost.
// The summary and the maxMonthlyCost threshold use the repriced cost whether
// or not the corrected line is printed.
//
// All diagnostics use ADVISORY enforcement per FR-005.
func (s *Server) AnalyzeStack(
	ctx context.Context,
	req *pulumirpc.AnalyzeStackRequest,
) (*pulumirpc.AnalyzeResponse, error) {
	log := logging.FromContext(ctx)

	// Analyze prices one resource at a time and cannot see what it references.
	// A resource whose references resolve over the whole stack is priced again
	// with its ref.* tags. The stack summary uses that repriced cost.
	correctedDiagnostics := s.repriceReferenced(ctx, resolveStackRefs(ctx, req.GetResources()))

	// Use costs cached from individual Analyze() calls for accurate summary
	// This avoids re-querying plugins which may return different results
	// due to different property formats between AnalyzeRequest and AnalyzerResource
	cachedCosts := s.getCachedCosts()

	// Build cost summary once — used for diagnostics, threshold evaluation, and file output
	summary := BuildCostSummary(cachedCosts, s.stackName, s.projectName, time.Time{})

	// Build diagnostics list starting with the existing stack summary
	diagnostics := []*pulumirpc.AnalyzeDiagnostic{
		StackSummaryDiagnostic(cachedCosts, s.version),
	}
	diagnostics = append(diagnostics, correctedDiagnostics...)

	// Threshold enforcement (FR-005, FR-006, FR-007)
	// Derive threshold inputs from the canonical CostSummary to avoid duplication
	if s.cfg != nil && s.cfg.Analyzer.MaxMonthlyCost > 0 {
		allFailed := len(cachedCosts) > 0 && summary.ResourceCount == 0

		switch {
		case allFailed:
			// FR-007 exception: all resources failed, total cost unknown — skip threshold
			log.Warn().
				Ctx(ctx).
				Str("component", "analyzer").
				Str("operation", "threshold_evaluation").
				Msg("all resource costs failed, skipping threshold evaluation")
		case summary.MixedCurrencies:
			// FR-013: mixed currencies — skip threshold enforcement
			log.Warn().
				Ctx(ctx).
				Str("component", "analyzer").
				Str("operation", "threshold_evaluation").
				Msg("mixed currencies detected, skipping threshold enforcement")
		default:
			thresholdDiag := ThresholdDiagnostic(
				summary.TotalMonthlyCost,
				s.cfg.Analyzer.MaxMonthlyCost,
				summary.Currency,
				s.version,
			)
			diagnostics = append(diagnostics, thresholdDiag)
		}
	}

	// Write cost summary file (graceful degradation: log warning, don't fail RPC)
	if s.summaryDir != "" {
		if writeErr := WriteCostSummary(summary, s.summaryDir); writeErr != nil {
			log.Warn().
				Ctx(ctx).
				Str("component", "analyzer").
				Str("operation", "write_cost_summary").
				Err(writeErr).
				Msg("failed to write cost summary file")
		}
	}

	// Clear the cost cache after the summary is built and emitted.
	// This prevents costs from leaking into subsequent stack analyses (e.g., re-runs).
	// Must happen AFTER reading the cache to ensure the summary reflects all Analyze() calls.
	s.clearCostCache()

	return &pulumirpc.AnalyzeResponse{
		Diagnostics: diagnostics,
	}, nil
}

// isErrorNote reports whether the provided notes string indicates an error by starting with
// the prefix "VALIDATION:" or "ERROR:". It returns true when the notes begin with either prefix, false otherwise.
func isErrorNote(notes string) bool {
	return strings.HasPrefix(notes, "VALIDATION:") || strings.HasPrefix(notes, "ERROR:")
}

// GetAnalyzerInfo returns metadata about this analyzer.
//
// This method provides information about the policies contained in this
// analyzer, including their enforcement levels and descriptions.
func (s *Server) GetAnalyzerInfo(
	_ context.Context,
	_ *emptypb.Empty,
) (*pulumirpc.AnalyzerInfo, error) {
	policies := []*pulumirpc.PolicyInfo{
		{
			Name:             policyNameCost,
			DisplayName:      "Cost Estimate",
			Description:      "Provides estimated monthly cost for individual resources",
			EnforcementLevel: pulumirpc.EnforcementLevel_ADVISORY,
		},
		{
			Name:             policyNameSum,
			DisplayName:      "Stack Cost Summary",
			Description:      "Provides total estimated monthly cost across all resources in the stack",
			EnforcementLevel: pulumirpc.EnforcementLevel_ADVISORY,
		},
	}

	// Register cost-threshold policy when threshold is configured.
	// EnforcementLevel is always ADVISORY per the Pulumi Analyzer contract — the
	// analyzer never blocks deployments. cfg.Analyzer.Enforcement is reserved for
	// external tooling (CLI exit codes, CI/CD gates) and is not applied here.
	if s.cfg != nil && s.cfg.Analyzer.MaxMonthlyCost > 0 {
		policies = append(policies, &pulumirpc.PolicyInfo{
			Name:             policyNameThreshold,
			DisplayName:      "Cost Threshold",
			Description:      "Enforces maximum monthly cost threshold for the stack",
			EnforcementLevel: pulumirpc.EnforcementLevel_ADVISORY,
		})
	}

	return &pulumirpc.AnalyzerInfo{
		Name:           policyPackName,
		DisplayName:    analyzerDisplayName,
		Version:        s.version,
		Description:    analyzerDescription,
		Policies:       policies,
		SupportsConfig: false,
	}, nil
}

// GetPluginInfo returns generic information about this plugin.
//
// This method returns the plugin version which is used by the Pulumi
// engine for version compatibility checks.
func (s *Server) GetPluginInfo(
	_ context.Context,
	_ *emptypb.Empty,
) (*pulumirpc.PluginInfo, error) {
	return &pulumirpc.PluginInfo{
		Version: s.version,
	}, nil
}

// Handshake establishes connection with the Pulumi engine.
//
// This method is called immediately after the plugin starts. It receives
// the engine's gRPC address and directory information. For the cost
// analyzer, we simply acknowledge the handshake as we don't need to
// make callbacks to the engine.
func (s *Server) Handshake(
	_ context.Context,
	_ *pulumirpc.AnalyzerHandshakeRequest,
) (*pulumirpc.AnalyzerHandshakeResponse, error) {
	// Store engine address if needed for future callbacks (not used in MVP)
	// The handshake is primarily informational - we just acknowledge it
	return &pulumirpc.AnalyzerHandshakeResponse{}, nil
}

// ConfigureStack receives stack context before analysis begins.
//
// This method is called before AnalyzeStack to provide context about
// the stack being analyzed. The information is stored for logging
// and diagnostic purposes.
func (s *Server) ConfigureStack(
	_ context.Context,
	req *pulumirpc.AnalyzerStackConfigureRequest,
) (*pulumirpc.AnalyzerStackConfigureResponse, error) {
	// Store stack context for logging and diagnostic enrichment
	s.stackName = req.GetStack()
	s.projectName = req.GetProject()
	s.organization = req.GetOrganization()
	s.dryRun = req.GetDryRun()

	return &pulumirpc.AnalyzerStackConfigureResponse{}, nil
}

// Cancel signals graceful shutdown of the analyzer.
//
// This method is called when the Pulumi engine is shutting down or
// when the user cancels the operation. It sets the canceled flag
// which can be checked by long-running operations.
func (s *Server) Cancel(
	_ context.Context,
	_ *emptypb.Empty,
) (*emptypb.Empty, error) {
	s.cancelMu.Lock()
	defer s.cancelMu.Unlock()
	s.canceled = true
	return &emptypb.Empty{}, nil
}

// IsCanceled returns true if the Cancel RPC has been called.
//
// This method is thread-safe and can be called concurrently.
func (s *Server) IsCanceled() bool {
	s.cancelMu.Lock()
	defer s.cancelMu.Unlock()
	return s.canceled
}
