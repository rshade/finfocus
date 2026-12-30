package engine

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/resourcetype"
)

// overviewConcurrencyLimit is the maximum number of concurrent enrichment goroutines.
const overviewConcurrencyLimit = 10

// overviewEnricher is the subset of Engine methods used by the enrichment
// helpers. *Engine satisfies this interface automatically; it exists solely
// to enable lightweight test doubles without modifying the public API.
type overviewEnricher interface {
	GetActualCostWithOptionsAndErrors(ctx context.Context, request ActualCostRequest) (*CostResultWithErrors, error)
	GetProjectedCostWithErrors(ctx context.Context, resources []ResourceDescriptor) (*CostResultWithErrors, error)
	GetRecommendationsForResources(ctx context.Context, resources []ResourceDescriptor) (*RecommendationsResult, error)
}

// EnrichOverviewRow enriches a single OverviewRow by fetching actual costs,
// projected costs, and recommendations from the engine concurrently (up to 4
// goroutines per call for updating/replacing rows). When used with
// EnrichOverviewRows' worker pool, the maximum concurrent goroutines is
// approximately overviewConcurrencyLimit * 4. A failed actual or projected
// lookup is recorded in row.ActualError or row.ProjectedError, whether the
// engine returned an error or a plugin reported one on the result (a timeout,
// a failed call, a validation failure), so the other side still counts.
// row.Error summarizes them with the actual error taking precedence. A
// resource with no price data is not an error. Recommendation failures are
// logged but do not set any error.
func EnrichOverviewRow(ctx context.Context, row *OverviewRow, eng *Engine, dateRange DateRange) {
	enrichOverviewRow(ctx, row, eng, dateRange)
}

// enrichOverviewRow is the internal implementation of EnrichOverviewRow that
// accepts the overviewEnricher interface, enabling test doubles.
func enrichOverviewRow(ctx context.Context, row *OverviewRow, eng overviewEnricher, dateRange DateRange) {
	log := logging.FromContext(ctx)
	log.Debug().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "enrich_overview_row").
		Str("urn", row.URN).
		Str("status", row.Status.String()).
		Msg("enriching overview row")

	resource, actualResource, projectedResource := overviewRowDescriptors(*row)

	// Run enrichment calls concurrently. Each writes to distinct fields on the
	// row (ActualCost; ProjectedCost and BaselineProjectedCost; Recommendations).
	// Errors are captured in local variables and merged after all goroutines
	// complete, with actual cost errors taking precedence over projected.
	var wg sync.WaitGroup
	var actualErr, projectedErr *OverviewRowError

	// Fetch actual costs (skip for resources being created - they have no history)
	if row.Status != StatusCreating {
		wg.Go(func() {
			actualErr = enrichActualCost(ctx, row, eng, actualResource, dateRange)
		})
	}

	wg.Go(func() {
		projectedErr = enrichProjection(ctx, row, eng, resource, projectedResource)
	})

	// Fetch recommendations
	wg.Go(func() {
		enrichRecommendations(ctx, row, eng, resource)
	})

	// wg.Wait() establishes a happens-before edge: all goroutine writes to
	// actualErr, projectedErr, and the distinct row fields are visible after
	// this point.
	wg.Wait()

	finishOverviewRow(ctx, row, eng, actualResource, actualErr, projectedErr, dateRange)
}

// overviewRowDescriptors builds the descriptors a row is priced with, in this
// order: the current properties (baseline price and recommendations), the
// actual-cost identity, and the projected properties.
func overviewRowDescriptors(row OverviewRow) (ResourceDescriptor, ResourceDescriptor, ResourceDescriptor) {
	provider := overviewRowProvider(row)
	current := ResourceDescriptor{
		Type:       row.Type,
		ID:         row.URN,
		Provider:   provider,
		Properties: propertiesWithRefTags(row.Properties, currentRefTags(row)),
	}
	projected := ResourceDescriptor{
		Type:       row.Type,
		ID:         row.URN,
		Provider:   provider,
		Properties: propertiesWithRefTags(projectedPropertiesForRow(row), row.RefTags),
	}
	return current, actualResourceForRow(row), projected
}

// enrichProjection prices the row's projected properties and, for an update, a
// replacement, or an unchanged row whose referenced resource changes, also its
// current properties, so delta math can use
// projected(new) - projected(current) and avoid month-to-date extrapolation
// noise for unchanged pricing. It returns the projected lookup's error.
func enrichProjection(
	ctx context.Context,
	row *OverviewRow,
	eng overviewEnricher,
	current, projected ResourceDescriptor,
) *OverviewRowError {
	var wg sync.WaitGroup
	var projectedErr *OverviewRowError
	wg.Go(func() {
		projectedErr = enrichProjectedCost(ctx, row, eng, projected)
	})
	if !row.BaselineUnavailable && row.pricedBeforeChange() {
		wg.Go(func() {
			enrichBaselineProjectedCost(ctx, row, eng, current)
		})
	}
	wg.Wait()
	settleReferencedPrices(row)
	return projectedErr
}

// finishOverviewRow records each lookup's error, applies the projected basis,
// and derives drift and warnings from the row's prices.
func finishOverviewRow(
	ctx context.Context,
	row *OverviewRow,
	eng overviewEnricher,
	actualResource ResourceDescriptor,
	actualErr, projectedErr *OverviewRowError,
	dateRange DateRange,
) {
	// Each side keeps its own error; row.Error is the actual-first summary.
	row.ActualError = actualErr
	row.ProjectedError = projectedErr
	applyOverviewBasis(ctx, row, eng, actualResource)
	findBilledCurrentPrice(ctx, row, eng, actualResource)
	if actualErr != nil {
		row.Error = actualErr
	} else if projectedErr != nil {
		row.Error = projectedErr
	}

	// Calculate cost drift when both actual and projected data exist
	if row.ActualCost != nil && row.ProjectedCost != nil {
		enrichCostDrift(row, dateRange)
	}
	deriveWarnings(row)
}

// deriveWarnings fills row.Warnings from drift, fetch errors, creating status,
// a calculated actual cost, and a state or plugin estimate. estimate is last
// because the TUI shows only the first name plus a count, and "estimate+1" does
// not fit its column. calc is before it: "calc" and "calc+1" both fit. stale
// stays unset until cache age exists. The estimate flag and the calculated
// amount are stored on the row: this clears the list, and a preview calls it
// again.
func deriveWarnings(row *OverviewRow) {
	if row == nil {
		return
	}
	row.Warnings = nil
	if row.CostDrift != nil && row.CostDrift.IsWarning {
		row.Warnings = append(row.Warnings, WarnDrift)
	}
	if row.Error != nil {
		row.Warnings = append(row.Warnings, WarnError)
	}
	if row.Status == StatusCreating {
		row.Warnings = append(row.Warnings, WarnNew)
	}
	if row.ActualCost != nil && row.ActualCost.CalculatedCost != 0 {
		row.Warnings = append(row.Warnings, WarnCalculated)
	}
	if row.actualFromEstimate {
		row.Warnings = append(row.Warnings, WarnEstimate)
	}
}

// actualResourceForRow copies the identity keys cost actual already sends
// (cloud id, URN, created time) onto the actual-cost descriptor. The ARN is
// pulumi:arn, stamped by ingest.StampOwnARN before inputs and outputs merge.
// This does not read the merged "arn" key: an input of that name belongs to
// another resource. Overview state rows keep the cloud id on ResourceID.
func actualResourceForRow(row OverviewRow) ResourceDescriptor {
	props := cloneProperties(row.Properties)
	if props == nil {
		props = map[string]any{}
	}
	if row.ResourceID != "" {
		setPropertyIfEmpty(props, PropertyPulumiCloudID, row.ResourceID)
	}
	if row.URN != "" {
		setPropertyIfEmpty(props, PropertyPulumiURN, row.URN)
	}
	if row.CreatedAt != nil {
		setPropertyIfEmpty(props, PropertyPulumiCreated, row.CreatedAt.UTC().Format(time.RFC3339))
	}
	// The deployed references' properties, so an estimated actual prices the
	// same resource the projection does.
	for key, value := range row.BaselineRefTags {
		if isRefInputsKey(key) {
			props[key] = value
		}
	}
	return ResourceDescriptor{
		Type:       row.Type,
		ID:         row.URN,
		Provider:   overviewRowProvider(row),
		Properties: props,
	}
}

func setPropertyIfEmpty(props map[string]any, key, value string) {
	if existing, ok := props[key].(string); !ok || existing == "" {
		props[key] = value
	}
}

// currentRefTags are the tags for the row's current properties: the deployed
// resolution, or the preview's for a create, which has no deployed state.
func currentRefTags(row OverviewRow) map[string]any {
	if row.Status == StatusCreating {
		return row.RefTags
	}
	return row.BaselineRefTags
}

// propertiesWithRefTags returns props with the row's resolved ref.* tags added.
// Without tags it returns props itself; with them it returns a copy, so the
// row's own properties never carry the tags.
func propertiesWithRefTags(props, tags map[string]any) map[string]any {
	if len(tags) == 0 {
		return props
	}
	merged := cloneProperties(props)
	if merged == nil {
		merged = make(map[string]any, len(tags))
	}
	maps.Copy(merged, tags)
	return merged
}

func projectedPropertiesForRow(row OverviewRow) map[string]any {
	if len(row.ProjectedProperties) > 0 {
		return row.ProjectedProperties
	}
	return row.Properties
}

// enrichBaselineProjectedCost fetches projected cost using current-state
// properties and stores it in row.BaselineProjectedCost. Failures are logged
// at debug level and treated as non-fatal; delta math falls back when absent.
func enrichBaselineProjectedCost(
	ctx context.Context,
	row *OverviewRow,
	eng overviewEnricher,
	resource ResourceDescriptor,
) {
	log := logging.FromContext(ctx)

	result, err := eng.GetProjectedCostWithErrors(ctx, []ResourceDescriptor{resource})
	if err != nil {
		log.Debug().
			Ctx(ctx).
			Str("urn", row.URN).
			Err(err).
			Msg("failed to fetch baseline projected cost")
		return
	}
	if result == nil || len(result.Results) == 0 {
		return
	}
	costResult := result.Results[0]
	if costResult.Error != nil ||
		strings.HasPrefix(costResult.Notes, "ERROR:") ||
		strings.HasPrefix(costResult.Notes, "VALIDATION:") {
		return
	}
	row.BaselineProjectedCost = &ProjectedCostData{
		MonthlyCost: costResult.Monthly,
		Currency:    costResult.Currency,
		Breakdown:   costResult.PluginBreakdown(),
	}
	if row.BaselineProjectedCost.Currency == "" {
		row.BaselineProjectedCost.Currency = defaultCurrency
	}
}

// actualRequestStart returns the start of the actual-cost window for a row.
// Plugins trust an explicit start over the resource's creation time, so a
// resource created mid-window must start there or it is charged for hours it
// did not exist. A creation time outside (Start, End] leaves the window as is,
// and so does an imported resource, whose timestamp is the import time.
func actualRequestStart(row *OverviewRow, dateRange DateRange) time.Time {
	createdAt := row.CreatedAt
	if row.External {
		return dateRange.Start
	}
	if createdAt != nil && createdAt.After(dateRange.Start) && !createdAt.After(dateRange.End) {
		return *createdAt
	}
	return dateRange.Start
}

// markEstimatedActual records that a row's actual cost is an estimate, core's
// own from state or the plugin's, and why.
func markEstimatedActual(row *OverviewRow, cost CostResult, errs []ErrorDetail) {
	switch {
	case cost.Adapter == adapterEstimate:
		row.actualFromEstimate = true
		row.EstimateReason = stateEstimateReason(errs)
	case cost.PluginEstimated:
		row.actualFromEstimate = true
		row.EstimateReason = notePluginEstimate
	}
}

// enrichActualCost fetches actual cost data for a row. It writes to
// row.ActualCost directly and returns any classified error instead of
// writing to row.Error, enabling the caller to merge errors
// deterministically when running enrichment calls concurrently.
func enrichActualCost(
	ctx context.Context,
	row *OverviewRow,
	eng overviewEnricher,
	resource ResourceDescriptor,
	dateRange DateRange,
) *OverviewRowError {
	log := logging.FromContext(ctx)

	request := ActualCostRequest{
		Resources: []ResourceDescriptor{resource},
		From:      actualRequestStart(row, dateRange),
		To:        dateRange.End,
	}

	result, err := eng.GetActualCostWithOptionsAndErrors(ctx, request)
	if err != nil {
		log.Warn().
			Ctx(ctx).
			Str("urn", row.URN).
			Err(err).
			Msg("failed to fetch actual cost")
		return classifyError(row.URN, err)
	}

	row.actualFromEstimate = false
	row.EstimateReason = ""
	if result != nil && len(result.Results) > 0 {
		costResult := result.Results[0]
		// A result with an error carries no cost. A failed fetch is reported so the
		// row is marked; a resource with no price data is not a failure.
		if costResultHasError(costResult) {
			log.Debug().
				Ctx(ctx).
				Str("urn", row.URN).
				Str("notes", costResult.Notes).
				Msg("skipping actual cost result with error")
			return costResultFailure(row.URN, costResult)
		}
		row.ActualCost = &ActualCostData{
			MTDCost:        costResult.TotalCost,
			Currency:       costResult.Currency,
			Period:         dateRange,
			BilledCost:     costResult.BilledCost,
			CalculatedCost: costResult.CalculatedCost,
			EstimatedCost:  costResult.EstimatedCost,
			BilledThrough:  costResult.BilledThrough,
		}
		if row.ActualCost.Currency == "" {
			row.ActualCost.Currency = defaultCurrency
		}
		if request.From.After(dateRange.Start) {
			row.ActualCost.BilledDays = request.To.Sub(request.From).Hours() / hoursPerDay
		}
		markEstimatedActual(row, costResult, result.Errors)
	}

	return nil
}

// stateEstimateReason is the plugin status message that led to a state
// estimate. Other error text stays off the row.
func stateEstimateReason(errs []ErrorDetail) string {
	for _, detail := range errs {
		if detail.Error == nil || isNoActualCostData(detail.Error) {
			continue
		}
		var rpc *pluginRPCError
		if errors.As(detail.Error, &rpc) && rpc.st != nil && rpc.st.Message() != "" {
			return rpc.st.Message()
		}
	}
	return ""
}

// enrichProjectedCost fetches projected cost data for a row. It writes to
// row.ProjectedCost directly and returns any classified error instead of
// writing to row.Error, enabling the caller to merge errors
// deterministically when running enrichment calls concurrently.
func enrichProjectedCost(
	ctx context.Context,
	row *OverviewRow,
	eng overviewEnricher,
	resource ResourceDescriptor,
) *OverviewRowError {
	log := logging.FromContext(ctx)
	// A row can be priced again after a preview, so drop the last explanation.
	row.AvailableLicenses = nil
	row.Unpriced, row.PricingFailure, row.FailureDeclines = nil, nil, nil

	result, err := eng.GetProjectedCostWithErrors(ctx, []ResourceDescriptor{resource})
	if err != nil {
		log.Warn().
			Ctx(ctx).
			Str("urn", row.URN).
			Err(err).
			Msg("failed to fetch projected cost")
		return classifyError(row.URN, err)
	}

	if result != nil && len(result.Results) > 0 {
		costResult := result.Results[0]
		if costResultHasError(costResult) {
			log.Debug().
				Ctx(ctx).
				Str("urn", row.URN).
				Str("notes", costResult.Notes).
				Msg("skipping projected cost result with error")
			return recordUnpriced(row, costResult, result.Errors)
		}
		row.ProjectedCost = &ProjectedCostData{
			MonthlyCost:          costResult.Monthly,
			Currency:             costResult.Currency,
			Breakdown:            costResult.PluginBreakdown(),
			PricingCategory:      costResult.PricingCategory,
			License:              costResult.License,
			SupportLifecycle:     costResult.SupportLifecycle,
			SpotInterruptionRisk: costResult.SpotInterruptionRisk,

			OnDemandEquivalentMonthly: costResult.OnDemandEquivalentMonthly,
			SpotSavingsPercent:        costResult.SpotSavingsPercent,
		}
		if row.ProjectedCost.Currency == "" {
			row.ProjectedCost.Currency = defaultCurrency
		}
		// Debug log when projected cost is $0 to help investigate intermittent $0.00 TUI costs (#723).
		if costResult.Monthly == 0 {
			log.Debug().
				Ctx(ctx).
				Str("component", "engine").
				Str("operation", "enrich_projected_cost").
				Str("urn", row.URN).
				Str("resource_type", row.Type).
				Str("adapter", costResult.Adapter).
				Str("notes", costResult.Notes).
				Msg("projected cost is $0.00: possible missing SKU/region or unpriced resource type")
		}
	}

	return nil
}

// enrichRecommendations fetches recommendations for a row.
func enrichRecommendations(ctx context.Context, row *OverviewRow, eng overviewEnricher, resource ResourceDescriptor) {
	log := logging.FromContext(ctx)

	result, err := eng.GetRecommendationsForResources(ctx, []ResourceDescriptor{resource})
	if err != nil {
		log.Warn().
			Ctx(ctx).
			Str("urn", row.URN).
			Err(err).
			Msg("failed to fetch recommendations")
		return // recommendations are optional, don't set error
	}

	if result != nil && len(result.Recommendations) > 0 {
		row.Recommendations = result.Recommendations
	}
}

// enrichCostDrift calculates cost drift for a row that has both actual and projected costs.
// It uses the elapsed runtime window (fractional days) between an effective start time and
// dateRange.End as the extrapolation denominator.
//
// Effective start time is dateRange.Start unless CreatedAt is within the window, in which
// case CreatedAt is used. This avoids treating pre-creation time as zero spend and fixes
// early-month bias caused by integer day-of-month rounding.
//
// A row whose price moves with a resource it references is compared with its
// current price: the spend so far says nothing about the new one. It has no
// drift when that price is not known.
func enrichCostDrift(row *OverviewRow, dateRange DateRange) {
	refTime := dateRange.End
	daysInMonth := daysInCurrentMonth(refTime)
	elapsedDays := driftElapsedDays(dateRange.Start, refTime, row.CreatedAt)

	expected, ok := row.spendPrice()
	if !ok {
		return
	}
	drift, err := CalculateCostDriftWithElapsedDays(
		row.ActualCost.MTDCost,
		expected,
		elapsedDays,
		daysInMonth,
	)
	if err != nil {
		// Insufficient data (e.g., early in month) - skip drift
		return
	}
	row.CostDrift = drift
}

// driftElapsedDays returns the elapsed time in days used for drift math.
// It uses windowStart unless createdAt is within the window and before refTime.
// Returns 0 when the effective interval is empty or invalid.
func driftElapsedDays(windowStart, refTime time.Time, createdAt *time.Time) float64 {
	effectiveStart := windowStart
	if createdAt != nil && createdAt.After(effectiveStart) && createdAt.Before(refTime) {
		effectiveStart = *createdAt
	}
	if !effectiveStart.Before(refTime) {
		return 0
	}
	return refTime.Sub(effectiveStart).Hours() / hoursPerDay
}

// daysInCurrentMonth returns the number of days in the month of the given time.
func daysInCurrentMonth(t time.Time) int {
	y, m, _ := t.Date()
	return time.Date(y, m+1, 0, 0, 0, 0, 0, t.Location()).Day()
}

// costResultHasError reports whether a plugin result carries an error instead of
// a cost: a structured error, or an ERROR: or VALIDATION: note.
func costResultHasError(result CostResult) bool {
	return result.Error != nil ||
		strings.HasPrefix(result.Notes, "ERROR:") ||
		strings.HasPrefix(result.Notes, "VALIDATION:")
}

// recordUnpriced marks why a result with an error left the row without a
// projected price, and returns the row error when the lookup itself failed.
func recordUnpriced(row *OverviewRow, result CostResult, errs []ErrorDetail) *OverviewRowError {
	failure := costResultFailure(row.URN, result)
	if failure == nil {
		row.ProjectedPricingFailed = listPriceFailed(&result, errs)
		if coverageCounts(row) {
			recordReasons(row, result)
		}
	}
	return failure
}

// recordReasons keeps a placeholder's explanation on the row. A failed call is
// not a decline, so it is kept apart from Unpriced.
func recordReasons(row *OverviewRow, result CostResult) {
	var declines []string
	for _, decline := range result.Declines {
		declines = append(declines, unpricedDeclinePrefix+decline)
	}
	if row.ProjectedPricingFailed {
		row.PricingFailure, row.FailureDeclines = result.PluginFailure, declines
		return
	}
	row.Unpriced = declines
}

// costResultFailure returns the row error for a result with an error, or nil
// when the result only says nothing could be priced. The engine reports a plugin
// that failed or timed out as a result error rather than a returned error, so
// without this the Warn column never shows `error` for them. NO_COST_DATA means
// no plugin has a price for the type (an IAM role, for example); that is not a
// failed fetch and is not marked.
func costResultFailure(urn string, result CostResult) *OverviewRowError {
	if result.Error != nil && result.Error.Code == ErrCodeNoCostData {
		return nil
	}
	message := result.Notes
	if result.Error != nil && result.Error.Message != "" {
		message = result.Error.Message
	}
	if message == "" && result.Error != nil {
		message = result.Error.Code
	}
	if message == "" {
		message = "cost fetch failed"
	}
	failure := classifyError(urn, errors.New(message))
	if result.Error != nil && result.Error.Code == ErrCodeTimeoutError {
		failure.ErrorType = ErrorTypeNetwork
		failure.Retryable = true
	}
	return failure
}

// classifyError converts a Go error into an OverviewRowError with an appropriate ErrorType.
// It uses substring matching intentionally: upstream plugins and gRPC do not expose typed
// or sentinel errors for auth/network/rate-limit conditions, so [errors.Is]/[errors.As] checks
// would be dead code.
func classifyError(urn string, err error) *OverviewRowError {
	msg := err.Error()
	errType := ErrorTypeUnknown

	// Check sentinel errors first (typed checks are more reliable than substring matching).
	// context.Canceled and context.DeadlineExceeded use "canceled" and "deadline" which
	// don't match the existing substring patterns ("timeout", "connection", "network").
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		errType = ErrorTypeNetwork
	default:
		lower := strings.ToLower(msg)
		switch {
		case strings.Contains(lower, "auth") || strings.Contains(lower, "permission") || strings.Contains(lower, "forbidden"):
			errType = ErrorTypeAuth
		case strings.Contains(lower, "connection") || strings.Contains(lower, "network") || strings.Contains(lower, "timeout"):
			errType = ErrorTypeNetwork
		case strings.Contains(lower, "rate") || strings.Contains(lower, "throttle") || strings.Contains(lower, "too many"):
			errType = ErrorTypeRateLimit
		}
	}

	// Truncate message if too long (rune-safe to avoid splitting multi-byte characters)
	if len(msg) > maxMessageLen {
		runes := []rune(msg)
		if len(runes) > maxMessageLen {
			msg = string(runes[:maxMessageLen])
		}
	}

	return &OverviewRowError{
		URN:       urn,
		ErrorType: errType,
		Message:   msg,
		Retryable: errType == ErrorTypeNetwork || errType == ErrorTypeRateLimit,
	}
}

// ExtractProviderFromResourceType returns the provider name extracted from resourceType,
// or an empty string if no provider can be determined.
func ExtractProviderFromResourceType(resourceType string) string {
	return resourcetype.ExtractProvider(resourceType)
}

// enrichWorker consumes row indices from the jobs channel, enriches each corresponding
// OverviewRow in place, and optionally sends progress updates; it exits when the jobs
// channel is closed or the context is cancelled.
//
// Parameters:
//   - ctx: context to observe cancellation and deadlines.
//   - jobs: channel providing indices of rows to process.
//   - rows: slice of OverviewRow to be updated in place by index.
//   - eng: engine used to perform enrichment operations.
//   - dateRange: date range passed to enrichment functions.
//   - progressChan: optional channel to receive OverviewRowUpdate values for each
//     completed row; may be nil to disable progress reporting.
func enrichWorker(
	ctx context.Context,
	jobs <-chan int,
	rows []OverviewRow,
	eng *Engine,
	dateRange DateRange,
	progressChan chan<- OverviewRowUpdate,
) {
	for idx := range jobs {
		if ctx.Err() != nil {
			return
		}

		EnrichOverviewRow(ctx, &rows[idx], eng, dateRange)

		if progressChan != nil {
			select {
			case progressChan <- OverviewRowUpdate{Index: idx, Row: rows[idx]}:
			case <-ctx.Done():
			}
		}
	}
}

// EnrichOverviewRows concurrently enriches each OverviewRow in rows with cost and recommendation data.
// It runs a fixed-size worker pool (capped by overviewConcurrencyLimit or the number of rows), respects
// context cancellation, and records any per-row failures in each row's Error field without returning an error.
// If progressChan is non-nil, the function sends OverviewRowUpdate messages as rows are processed and closes
// progressChan before returning.
//
// Parameters:
//   - ctx: the context to observe for cancellation and logging.
//   - rows: the slice of OverviewRow to enrich; enrichment is performed in-place and the same slice is returned.
//   - eng: the Engine used to fetch costs and recommendations.
//   - dateRange: the date range used for cost calculations.
//   - progressChan: optional channel that receives progress updates for each enriched row; may be nil.
//
// Returns:
//
//	The input slice of OverviewRow populated with enrichment results (ActualCost, ProjectedCost, Recommendations,
//	CostDrift) and any per-row Error values set for partial failures.
func EnrichOverviewRows(
	ctx context.Context,
	rows []OverviewRow,
	eng *Engine,
	dateRange DateRange,
	progressChan chan<- OverviewRowUpdate,
) []OverviewRow {
	enrichStart := time.Now()
	log := logging.FromContext(ctx)
	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "enrich_overview_rows").
		Int("row_count", len(rows)).
		Msg("starting concurrent row enrichment")

	numWorkers := min(len(rows), overviewConcurrencyLimit)

	jobs := make(chan int, len(rows))
	var wg sync.WaitGroup

	// Start fixed number of workers.
	for range numWorkers {
		wg.Go(func() {
			enrichWorker(ctx, jobs, rows, eng, dateRange, progressChan)
		})
	}

	// Send all jobs to the worker pool.
sendLoop:
	for i := range rows {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break sendLoop
		}
	}
	close(jobs)

	// Wait for all workers to finish before returning, then close the
	// progress channel synchronously.
	wg.Wait()
	if progressChan != nil {
		close(progressChan)
	}

	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "enrich_overview_rows").
		Int("row_count", len(rows)).
		Int64("elapsed_ms", time.Since(enrichStart).Milliseconds()).
		Msg("row enrichment complete")

	return rows
}

func overviewRowProvider(row OverviewRow) string {
	if row.Provider != "" {
		return row.Provider
	}
	return resourcetype.ExtractProvider(row.Type)
}
