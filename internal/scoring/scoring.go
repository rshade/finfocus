package scoring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	gproto "google.golang.org/protobuf/proto"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/logging"
)

const (
	// MaxConcurrentBatches bounds how many scorer calls run at once.
	MaxConcurrentBatches = 8

	// DefaultProbeBatchSize is the size of the first call, made before the scorer has
	// reported its max_batch_size. Batches of 5 to 80 scored equally well in the probe.
	DefaultProbeBatchSize = 20

	maxWarningDetail = 160
	calibrationRank  = "ranking_only"
	calibrationProb  = "probability"
	calibrationNone  = "unspecified"
)

// Scorer is the client side of finfocus.v1.RecommendationScorerService.
type Scorer interface {
	ScoreRecommendations(
		ctx context.Context,
		in *pbc.ScoreRecommendationsRequest,
		opts ...grpc.CallOption,
	) (*pbc.ScoreRecommendationsResponse, error)
}

// Options configures a Service.
type Options struct {
	// IdentifierMode is "pseudonymized" (default), "omitted" or "raw".
	IdentifierMode string
	// FieldAllowlist limits the recommendation fields sent. Empty sends all fields.
	FieldAllowlist []string
	// Timeout bounds each scorer call. Zero means the configured default.
	Timeout time.Duration
	// ProbeBatchSize overrides DefaultProbeBatchSize.
	ProbeBatchSize int
	// AdvertisedMaxBatchSize comes from GetPluginInfo metadata, when valid.
	AdvertisedMaxBatchSize int32
	AdvertisedSignals      []pbc.ScoreSignal
	// Cache stores extracted scores. Nil or disabled turns caching off.
	Cache cache.Cache
	// ScorerName and PluginVersion key the score cache.
	ScorerName    string
	PluginVersion string
	// SettingsDigest is the scorer client's delivered-settings digest.
	// Empty keeps the historical key so an unchanged plugin still hits.
	SettingsDigest string
	// Review sets the "needs review" thresholds.
	Review ReviewPolicy
}

// OptionsFromConfig builds Options from resolved scoring configuration.
func OptionsFromConfig(cfg config.ResolvedScoring, store cache.Cache, pluginVersion string) Options {
	return Options{
		IdentifierMode: cfg.IdentifierMode,
		FieldAllowlist: cfg.FieldAllowlist,
		Timeout:        time.Duration(cfg.TimeoutSeconds) * time.Second,
		Cache:          store,
		ScorerName:     cfg.Plugin,
		PluginVersion:  pluginVersion,
		Review:         NewReviewPolicy(cfg),
	}
}

// Service scores recommendations through a scorer plugin.
type Service struct {
	scorer Scorer
	opts   Options
}

// New returns a Service. The caller has already checked that the plugin advertises
// PLUGIN_CAPABILITY_RECOMMENDATION_SCORING.
func New(scorer Scorer, opts Options) *Service {
	if opts.IdentifierMode == "" {
		opts.IdentifierMode = config.ScoringIdentifierPseudonymized
	}
	if opts.Timeout <= 0 {
		opts.Timeout = time.Duration(config.DefaultScoringTimeoutSeconds) * time.Second
	}
	if opts.ProbeBatchSize <= 0 {
		opts.ProbeBatchSize = DefaultProbeBatchSize
	}
	return &Service{scorer: scorer, opts: opts}
}

// Outcome is the result of a scoring run.
type Outcome struct {
	// Summary describes what happened. It is always set.
	Summary *engine.ScoringSummary
	// Requests holds the exact requests that would be sent. It is filled only for a dry run.
	Requests []*pbc.ScoreRecommendationsRequest
}

type item struct {
	index int
	hash  string
	rec   engine.Recommendation
}

type modelInfo struct {
	Name             string            `json:"name,omitempty"`
	Model            string            `json:"model,omitempty"`
	Models           []string          `json:"models,omitempty"`
	Calibration      string            `json:"calibration,omitempty"`
	MaxBatchSize     int32             `json:"max_batch_size,omitempty"`
	SupportedSignals []pbc.ScoreSignal `json:"supported_signals,omitempty"`
}

type cacheIdentity struct {
	Name             string            `json:"name"`
	Model            string            `json:"model"`
	Models           []string          `json:"models"`
	Calibration      string            `json:"calibration"`
	SupportedSignals []pbc.ScoreSignal `json:"supported_signals"`
}

type cachedScores struct {
	ValidUntil           *time.Time `json:"valid_until,omitempty"`
	Risk                 *float64   `json:"risk,omitempty"`
	FalsePositive        *float64   `json:"false_positive,omitempty"`
	WorthActing          *float64   `json:"worth_acting,omitempty"`
	Priority             *float64   `json:"priority,omitempty"`
	InsufficientEvidence *float64   `json:"insufficient_evidence,omitempty"`
}

type run struct {
	svc     *Service
	recs    []engine.Recommendation
	summary *engine.ScoringSummary

	mu         sync.Mutex
	warnings   map[string]int
	groups     map[string]string
	batchCount int
	model      modelInfo
	sessionID  string
	ids        *identifiers
	omitted    []string
}

// Score rates the active recommendations in recs and stores the scores on them in place.
// It never removes, hides, dismisses or reorders recommendations, and it never returns an
// error for scorer trouble: failures are reported in Outcome.Summary.Warnings and the
// affected recommendations stay unscored. With dryRun set it sends nothing and returns
// the exact requests instead, after serving what it can from the cache.
func (s *Service) Score(ctx context.Context, recs []engine.Recommendation, dryRun bool) (*Outcome, error) {
	ids, err := newIdentifiers(s.opts.IdentifierMode)
	if err != nil {
		return nil, err
	}
	sessionID, err := newSessionID()
	if err != nil {
		return nil, err
	}
	r := &run{
		svc:       s,
		recs:      recs,
		summary:   &engine.ScoringSummary{Scorer: s.opts.ScorerName},
		warnings:  map[string]int{},
		groups:    map[string]string{},
		ids:       ids,
		sessionID: sessionID,
		omitted:   omittedFields(s.opts.FieldAllowlist),
	}
	outcome := &Outcome{Summary: r.summary}

	items := r.eligible()
	if len(items) == 0 {
		r.finish()
		return outcome, nil
	}

	r.loadModel()
	pending := r.serveFromCache(items)
	if len(pending) > 0 {
		if dryRun {
			reqs, buildErr := r.buildAll(pending)
			if buildErr != nil {
				return nil, buildErr
			}
			outcome.Requests = reqs
		} else {
			r.execute(ctx, pending)
		}
	}
	r.finish()
	return outcome, nil
}

func (r *run) warn(msg string) {
	r.mu.Lock()
	r.warnings[msg]++
	r.mu.Unlock()
}

func (r *run) eligible() []item {
	hashIDs := &identifiers{mode: config.ScoringIdentifierRaw}
	seen := map[string]bool{}
	var items []item
	var noID, dupID, unconvertible int

	for i, rec := range r.recs {
		if rec.Status == engine.RecommendationStatusDismissed || rec.Status == engine.RecommendationStatusSnoozed {
			continue
		}
		r.summary.Requested++
		if rec.ID == "" {
			noID++
			continue
		}
		if seen[rec.ID] {
			dupID++
			continue
		}
		seen[rec.ID] = true

		msg, ok := toProto(rec, hashIDs)
		if !ok {
			unconvertible++
			continue
		}
		prepareHashMessage(msg)
		items = append(items, item{index: i, hash: r.contentHash(msg), rec: rec})
	}

	if noID > 0 {
		r.warn(fmt.Sprintf("%d recommendation(s) have no id and were left unscored", noID))
	}
	if dupID > 0 {
		r.warn(fmt.Sprintf("%d recommendation(s) repeat an id already scored and were left unscored", dupID))
	}
	if unconvertible > 0 {
		r.warn(fmt.Sprintf("%d recommendation(s) could not be converted and were left unscored", unconvertible))
	}
	return items
}

func prepareHashMessage(msg *pbc.Recommendation) {
	msg.Id = ""

	if resource := msg.GetResource(); resource != nil {
		if support := resource.GetSupportLifecycle(); support != nil {
			support.AsOf = nil
		}
		if vulnerabilities := resource.GetVulnerabilities(); vulnerabilities != nil {
			vulnerabilities.AsOf = nil
		}
	}
}

func (r *run) contentHash(msg *pbc.Recommendation) string {
	data, err := gproto.MarshalOptions{Deterministic: true}.Marshal(msg)
	if err != nil {
		return ""
	}
	data = append(data, []byte("\x00"+r.svc.opts.IdentifierMode+"\x00"+strings.Join(r.omitted, ","))...)
	sum := sha256Sum(data)
	return hex.EncodeToString(sum[:16])
}

func (r *run) cacheEnabled() bool {
	c := r.svc.opts.Cache
	return c != nil && c.IsEnabled() && r.svc.opts.ScorerName != ""
}

// Signal order carries no meaning. Sort a copy to leave plugin data untouched.
func sortedSignals(signals []pbc.ScoreSignal) []pbc.ScoreSignal {
	ordered := slices.Clone(signals)
	slices.Sort(ordered)
	return ordered
}

func (r *run) loadModel() {
	if !r.cacheEnabled() {
		return
	}
	entry, err := r.svc.opts.Cache.Get(r.modelKey())
	if err != nil || entry == nil {
		return
	}
	var info modelInfo
	if json.Unmarshal(entry.Data, &info) == nil {
		advertised := r.svc.opts.AdvertisedSignals
		if len(advertised) > 0 && !slices.Equal(sortedSignals(info.SupportedSignals), sortedSignals(advertised)) {
			return
		}
		r.model = info
	}
}

func (r *run) storeModel() {
	if !r.cacheEnabled() {
		return
	}
	data, err := json.Marshal(r.model)
	if err != nil {
		return
	}
	_ = r.svc.opts.Cache.Set(r.modelKey(), data)
}

func (r *run) modelKey() string {
	key := cache.BuildScoreModelKey(r.svc.opts.ScorerName, r.svc.opts.PluginVersion)
	return key + scoreDigestSuffix(r.svc.opts.SettingsDigest)
}

func (r *run) scoreKey(hash string) string {
	identity, _ := json.Marshal(cacheIdentity{r.model.Name, r.model.Model, r.model.Models,
		r.model.Calibration, r.model.SupportedSignals})
	digest := sha256Sum(identity)
	key := cache.BuildScoreKey(r.svc.opts.ScorerName, r.svc.opts.PluginVersion, hex.EncodeToString(digest[:16]), hash)
	return key + scoreDigestSuffix(r.svc.opts.SettingsDigest)
}

func scoreDigestSuffix(digest string) string {
	if digest == "" {
		return ""
	}
	return "/penv-" + strings.ReplaceAll(digest, "/", "_")
}

func (r *run) serveFromCache(items []item) []item {
	if !r.cacheEnabled() || r.model.Name == "" {
		return items
	}
	var pending []item
	for _, it := range items {
		entry, err := r.svc.opts.Cache.Get(r.scoreKey(it.hash))
		if err != nil || entry == nil {
			pending = append(pending, it)
			continue
		}
		var cached cachedScores
		if json.Unmarshal(entry.Data, &cached) != nil {
			pending = append(pending, it)
			continue
		}
		if cached.ValidUntil != nil && !time.Now().Before(*cached.ValidUntil) {
			pending = append(pending, it)
			continue
		}
		r.recs[it.index].Scores = &engine.RecommendationScores{
			Risk:                 cached.Risk,
			FalsePositive:        cached.FalsePositive,
			WorthActing:          cached.WorthActing,
			Priority:             cached.Priority,
			InsufficientEvidence: cached.InsufficientEvidence,
		}
		r.summary.FromCache++
		r.summary.Scored++
	}
	if r.summary.FromCache > 0 {
		r.summary.Model = r.model.Model
		r.summary.Models = slices.Clone(r.model.Models)
		r.summary.Calibration = r.model.Calibration
	}
	return pending
}

func (r *run) batchSize() int {
	if r.svc.opts.AdvertisedMaxBatchSize > 0 && (r.model.MaxBatchSize <= 0 ||
		r.svc.opts.AdvertisedMaxBatchSize < r.model.MaxBatchSize) {
		return int(r.svc.opts.AdvertisedMaxBatchSize)
	}
	if r.model.MaxBatchSize > 0 {
		return int(r.model.MaxBatchSize)
	}
	return r.svc.opts.ProbeBatchSize
}

func chunk(items []item, size int) [][]item {
	if size < 1 {
		size = 1
	}
	var out [][]item
	for len(items) > 0 {
		n := min(size, len(items))
		out = append(out, items[:n])
		items = items[n:]
	}
	return out
}

func (r *run) buildRequest(items []item) (*pbc.ScoreRecommendationsRequest, error) {
	req := &pbc.ScoreRecommendationsRequest{
		IdentifierMode: identifierModeProto(r.svc.opts.IdentifierMode),
		SessionId:      r.sessionID,
		OmittedFields:  slices.Clone(r.omitted),
	}
	for i, it := range items {
		msg, ok := toProto(it.rec, r.ids)
		if !ok {
			return nil, errors.New("recommendation without id reached request building")
		}
		if r.svc.opts.IdentifierMode != config.ScoringIdentifierRaw {
			msg.Id = fmt.Sprintf("rec-%d", i)
		}
		applyAllowlist(msg, r.svc.opts.FieldAllowlist)
		req.Recommendations = append(req.Recommendations, msg)
	}
	return req, nil
}

func (r *run) buildAll(items []item) ([]*pbc.ScoreRecommendationsRequest, error) {
	var reqs []*pbc.ScoreRecommendationsRequest
	for _, group := range chunk(items, r.batchSize()) {
		req, err := r.buildRequest(group)
		if err != nil {
			return nil, err
		}
		reqs = append(reqs, req)
	}
	return reqs, nil
}

func (r *run) call(
	ctx context.Context,
	req *pbc.ScoreRecommendationsRequest,
) (*pbc.ScoreRecommendationsResponse, error) {
	callCtx, cancel := context.WithTimeout(ctx, r.svc.opts.Timeout)
	defer cancel()
	resp, err := r.svc.scorer.ScoreRecommendations(callCtx, req)
	if err != nil {
		return nil, err
	}
	if validateErr := pluginsdk.ValidateScoreRecommendationsResponse(req, resp); validateErr != nil {
		return nil, fmt.Errorf("invalid scorer response: %w", validateErr)
	}
	return resp, nil
}

func (r *run) execute(ctx context.Context, pending []item) {
	log := logging.FromContext(ctx)

	first, rest := r.probe(ctx, pending)
	if first == nil {
		return
	}

	sem := make(chan struct{}, MaxConcurrentBatches)
	var wg sync.WaitGroup
	for _, group := range chunk(rest, r.batchSize()) {
		wg.Add(1)
		sem <- struct{}{}
		go func(group []item) {
			defer wg.Done()
			defer func() { <-sem }()
			r.callBatch(ctx, group)
		}(group)
	}
	wg.Wait()
	r.storeModel()

	log.Debug().Ctx(ctx).Str("component", "scoring").
		Int("scored", r.summary.Scored).Int("requested", r.summary.Requested).
		Msg("scoring complete")
}

func (r *run) callBatch(ctx context.Context, group []item) {
	req, err := r.buildRequest(group)
	if err != nil {
		r.warn(err.Error())
		return
	}
	resp, callErr := r.call(ctx, req)
	if pluginsdk.IsBatchTooLarge(callErr) && len(group) > 1 {
		r.retryBatch(ctx, group)
		return
	}
	if callErr != nil {
		r.failBatch(ctx, len(group), callErr)
		return
	}
	r.apply(group, resp)
}

func (r *run) retryBatch(ctx context.Context, group []item) {
	mid := len(group) / 2 //nolint:mnd // the contract asks for one half-size retry
	for _, half := range [][]item{group[:mid], group[mid:]} {
		req, err := r.buildRequest(half)
		if err != nil {
			r.warn(err.Error())
			continue
		}
		resp, callErr := r.call(ctx, req)
		if callErr != nil {
			r.failBatch(ctx, len(half), callErr)
			continue
		}
		r.apply(half, resp)
	}
}

// probe makes the first call. Before the scorer has reported max_batch_size, the batch
// may be too large; only BATCH_TOO_LARGE permits a smaller probe. It returns the response
// and the items not yet sent, or nil when the scorer could not be used.
func (r *run) probe(ctx context.Context, pending []item) (*pbc.ScoreRecommendationsResponse, []item) {
	size := min(r.batchSize(), len(pending))
	var lastErr error
	const legacyProbeAttempts = 6
	attempts := 2
	// Without metadata, retain bounded discovery for small legacy limits.
	if r.svc.opts.AdvertisedMaxBatchSize == 0 {
		attempts = legacyProbeAttempts
	}
	for range attempts {
		req, err := r.buildRequest(pending[:size])
		if err != nil {
			r.warn(err.Error())
			return nil, nil
		}
		resp, callErr := r.call(ctx, req)
		if callErr == nil {
			r.apply(pending[:size], resp)
			r.mu.Lock()
			r.model.MaxBatchSize = resp.GetMaxBatchSize()
			r.mu.Unlock()
			return resp, pending[size:]
		}
		lastErr = callErr
		if !pluginsdk.IsBatchTooLarge(callErr) || size == 1 {
			break
		}
		size = max(1, size/2) //nolint:mnd // halve the rejected probe
	}
	r.failBatch(ctx, len(pending), lastErr)
	return nil, nil
}

func (r *run) failBatch(ctx context.Context, count int, err error) {
	logging.FromContext(ctx).Warn().Ctx(ctx).Str("component", "scoring").Err(err).
		Int("recommendations", count).Msg("scorer call failed; recommendations left unscored")

	detail := err.Error()
	if st, ok := status.FromError(err); ok {
		detail = st.Code().String()
		if msg := st.Message(); msg != "" {
			detail += ": " + msg
		}
	}
	if len(detail) > maxWarningDetail {
		detail = detail[:maxWarningDetail] + "..."
	}
	r.warn(fmt.Sprintf("scorer call failed (%s); affected recommendations are unscored", detail))
}

func calibrationName(c pbc.ScoreCalibration) string {
	switch c {
	case pbc.ScoreCalibration_SCORE_CALIBRATION_PROBABILITY:
		return calibrationProb
	case pbc.ScoreCalibration_SCORE_CALIBRATION_RANKING_ONLY:
		return calibrationRank
	case pbc.ScoreCalibration_SCORE_CALIBRATION_UNSPECIFIED:
		return calibrationNone
	default:
		return calibrationNone
	}
}

func (r *run) apply(group []item, resp *pbc.ScoreRecommendationsResponse) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.batchCount++
	batch := r.batchCount
	r.recordScorerInfo(resp)

	itemErrors := map[string]int{}
	for i, it := range group {
		res := resp.GetResults()[i]
		if res.GetError() != nil {
			itemErrors[fmt.Sprintf("code %d", res.GetError().GetCode())]++
			continue
		}
		scores := res.GetScores()
		out := &engine.RecommendationScores{
			Risk:                 scores.Risk,
			FalsePositive:        scores.FalsePositive,
			WorthActing:          scores.WorthActing,
			Priority:             scores.Priority,
			InsufficientEvidence: scores.InsufficientEvidence,
		}
		if gid := scores.GetDuplicateGroupId(); gid != "" {
			out.DuplicateGroupID = r.groupID(batch, gid, resp.GetSessionId() == r.sessionID)
		}
		r.recs[it.index].Scores = out
		r.summary.Scored++
		r.storeScores(it, out, resp.GetScorer())
	}
	for code, n := range itemErrors {
		r.warnings[fmt.Sprintf("scorer could not score %d recommendation(s) (%s)", n, code)]++
	}
}

func (r *run) recordScorerInfo(resp *pbc.ScoreRecommendationsResponse) {
	r.summary.Model = resp.GetScorer().GetModel()
	r.summary.Calibration = calibrationName(resp.GetScorer().GetCalibration())
	r.model.Model = resp.GetScorer().GetModel()
	r.model.Name = resp.GetScorer().GetName()
	r.model.Models = slices.Clone(resp.GetScorer().GetModels())
	if len(r.model.Models) == 0 && r.model.Model != "" {
		r.model.Models = []string{r.model.Model}
	}
	r.model.Calibration = r.summary.Calibration
	r.model.SupportedSignals = sortedSignals(resp.GetSupportedSignals())
	if r.summary.Scorer == "" {
		r.summary.Scorer = resp.GetScorer().GetName()
	}
	for _, model := range r.model.Models {
		if !slices.Contains(r.summary.Models, model) {
			r.summary.Models = append(r.summary.Models, model)
		}
	}
	requestIDs := resp.GetScorer().GetProviderRequestIds()
	legacyID := resp.GetScorer().GetProviderRequestId() //nolint:staticcheck // read older scorers' single request id
	if len(requestIDs) == 0 && legacyID != "" {
		requestIDs = []string{legacyID}
	}
	r.summary.ProviderRequestIDs = append(r.summary.ProviderRequestIDs, requestIDs...)
}

func (r *run) groupID(batch int, id string, sessionEchoed bool) string {
	key := fmt.Sprintf("%d/%s", batch, id)
	if sessionEchoed {
		key = "session/" + id
	}
	if _, ok := r.groups[key]; !ok {
		r.groups[key] = fmt.Sprintf("dup-%d", len(r.groups)+1)
	}
	return r.groups[key]
}

func (r *run) storeScores(it item, scores *engine.RecommendationScores, scorer *pbc.ScorerInfo) {
	if !r.cacheEnabled() {
		return
	}
	if validity := scorer.GetValidFor(); validity != nil && validity.AsDuration() == 0 {
		return
	}
	var validUntil *time.Time
	if validity := scorer.GetValidFor(); validity != nil {
		until := time.Now().Add(validity.AsDuration())
		validUntil = &until
	}
	data, err := json.Marshal(cachedScores{
		ValidUntil:           validUntil,
		Risk:                 scores.Risk,
		FalsePositive:        scores.FalsePositive,
		WorthActing:          scores.WorthActing,
		Priority:             scores.Priority,
		InsufficientEvidence: scores.InsufficientEvidence,
	})
	if err != nil {
		return
	}
	_ = r.svc.opts.Cache.Set(r.scoreKey(it.hash), data)
}

func (r *run) finish() {
	r.svc.opts.Review.Mark(r.recs)
	r.summary.Unscored = r.summary.Requested - r.summary.Scored

	msgs := make([]string, 0, len(r.warnings))
	for msg := range r.warnings {
		msgs = append(msgs, msg)
	}
	sort.Strings(msgs)
	if len(msgs) > 0 {
		r.summary.Warnings = msgs
	}
}

func sha256Sum(data []byte) [32]byte { return sha256.Sum256(data) }
