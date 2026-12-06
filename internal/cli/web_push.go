package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/webui"
	"github.com/rshade/finfocus/internal/writers"
	pulumiwriter "github.com/rshade/finfocus/internal/writers/pulumi"
)

const (
	pushReasonNoTarget    = "cost push requires a Pulumi Cloud stack and login"
	pushReasonPriceFailed = "the deployed stack could not be priced for Pulumi Cloud; restart the dashboard to retry"
)

// deployedPricer prices the stack's deployed state over a period.
type deployedPricer func(ctx context.Context, period engine.DateRange) ([]engine.OverviewRow, error)

// webPush is one dashboard stack's Pulumi Cloud push. It exists only when the
// server started with --allow-push. The target and its update version are read
// before pricing (FR-014); the deployed state is then priced over the UTC
// month-to-date window, as `finfocus cost push` prices it, and every preview
// and push publishes those rows.
type webPush struct {
	now        func() time.Time
	httpClient *http.Client
	// report publishes availability to the session (Session.SetPushAvailability).
	report func(available bool, reason string)

	mu sync.Mutex
	// unavailable is why push is refused; empty once target and rows are ready.
	unavailable string
	target      *pushTarget
	capture     *deployedCapture
}

// pushTarget is the Pulumi Cloud stack a push writes to. err is a lookup
// failure (such as a 403) that every push request reports.
type pushTarget struct {
	session      esc.Session
	ref          pulumicloud.StackRef
	stackVersion int
	usageProfile string
	err          error
}

// deployedCapture is the priced deployed state a push publishes.
type deployedCapture struct {
	rows   []engine.OverviewRow
	period engine.DateRange
	at     time.Time
}

// enablePush turns on dashboard push for this stack. report receives every
// availability change; a session fed by files, Terraform, or narrowing flags
// is reported unavailable at once.
func (d *webData) enablePush(report func(available bool, reason string)) {
	d.push = &webPush{now: time.Now, report: report, unavailable: webui.PushReasonLoading}
	if reason := d.pushInputReason(); reason != "" {
		d.push.unavailable = reason
	}
	report(false, d.push.unavailable)
}

// pushInputReason says why this session's inputs cannot be published, or "".
func (d *webData) pushInputReason() string {
	switch {
	case d.terraformSource || d.params.terraformPlan != "" || d.params.terraformState != "":
		return "cost push is only available for Pulumi Cloud stacks"
	case d.params.pulumiJSON != "" || d.params.pulumiState != "":
		return "cost push is unavailable for saved plan or state files"
	case len(d.params.filter) > 0:
		return "cost push is unavailable when --filter is set"
	case d.params.fromStr != "" || d.params.toStr != "":
		return "cost push is unavailable when --from or --to is set"
	case d.params.adapter != "":
		return "cost push is unavailable when --adapter is set"
	}
	return ""
}

// initPushTarget resolves the Pulumi Cloud stack and reads its update version
// before the pipeline prices anything. It does nothing when push is off or the
// inputs cannot be published.
func (d *webData) initPushTarget(ctx context.Context) {
	p := d.push
	if p == nil || d.pushInputReason() != "" {
		return
	}
	profile, err := resolveUsageProfile(d.cmd, usageProfileSource(d.params.cfg))
	if err != nil {
		p.fail(err.Error())
		return
	}
	target := &pushTarget{usageProfile: config.UsageProfileLabel(profile)}
	target.session, target.ref, err = resolveDefaultCostPushTarget(
		ctx,
		d.params.stack,
		d.params.projectDir,
		p.httpClient,
	)
	switch {
	case errors.Is(err, writers.ErrPermissionDenied):
		target.err = err
	case err != nil:
		logging.FromContext(ctx).Warn().Ctx(ctx).
			Str("component", "webui").
			Str("operation", "push_target").
			Err(err).
			Msg("cost push unavailable for this stack")
		p.fail(pushReasonNoTarget)
		return
	default:
		meta, metaErr := pulumicloud.NewMetadataClient(target.session, p.httpClient).GetStack(ctx, target.ref)
		if metaErr != nil {
			target.err = pulumiwriter.MapMetadataError(metaErr, target.ref)
		}
		target.stackVersion = meta.Version
	}
	p.mu.Lock()
	p.target = target
	p.mu.Unlock()
}

// capturePushRows prices the deployed state over the UTC month-to-date window
// once the overview is ready. A failure is reported as the reason push is
// unavailable rather than left for each request to discover.
func (d *webData) capturePushRows(ctx context.Context, price deployedPricer) {
	p := d.push
	if p == nil {
		return
	}
	p.mu.Lock()
	target, captured := p.target, p.capture != nil
	p.mu.Unlock()
	if target == nil || captured {
		return
	}
	if target.err != nil {
		// Offer the action so a request reports the lookup error, such as the
		// missing stack write permission, instead of pricing for nothing.
		p.mu.Lock()
		p.unavailable = ""
		p.mu.Unlock()
		p.report(true, "")
		return
	}

	at := p.now().UTC()
	period := utcMTDWindow(at)
	unlock, err := d.lock(ctx)
	if err != nil {
		p.fail(pushReasonPriceFailed)
		return
	}
	rows, err := price(ctx, period)
	unlock()
	if err != nil {
		logging.FromContext(ctx).Warn().Ctx(ctx).
			Str("component", "webui").
			Str("operation", "push_capture").
			Err(err).
			Msg("deployed stack could not be priced for cost push")
		p.fail(pushReasonPriceFailed)
		return
	}

	p.mu.Lock()
	p.capture = &deployedCapture{rows: rows, period: period, at: at}
	p.unavailable = ""
	p.mu.Unlock()
	p.report(true, "")
}

func (p *webPush) fail(reason string) {
	p.mu.Lock()
	p.unavailable = reason
	p.mu.Unlock()
	p.report(false, reason)
}

func (d *webData) pushPreview(ctx context.Context) (writers.WriteResult, error) {
	return d.runPush(ctx, true)
}

func (d *webData) pushExecute(ctx context.Context) (writers.WriteResult, error) {
	return d.runPush(ctx, false)
}

// runPush publishes the captured deployed-state rows through the same builder
// and writer `finfocus cost push` uses.
func (d *webData) runPush(ctx context.Context, dryRun bool) (writers.WriteResult, error) {
	p := d.push
	if p == nil {
		return writers.WriteResult{}, fmt.Errorf("%w: push is not enabled", writers.ErrPushUnavailable)
	}
	p.mu.Lock()
	reason, target, capture := p.unavailable, p.target, p.capture
	p.mu.Unlock()

	if reason == "" && target != nil && target.err != nil {
		return writers.WriteResult{}, target.err
	}
	if reason != "" || target == nil || capture == nil {
		if reason == "" {
			reason = webui.PushReasonLoading
		}
		return writers.WriteResult{}, fmt.Errorf("%w: %s", writers.ErrPushUnavailable, reason)
	}
	pub, err := buildDeployedPublication(
		slices.Clone(capture.rows), capture.period, target.ref, target.stackVersion, target.usageProfile, capture.at,
	)
	if err != nil {
		return writers.WriteResult{}, err
	}
	client := pulumicloud.NewMetadataClient(target.session, p.httpClient)
	return pulumiwriter.NewWriter(client).Write(ctx, pub, writers.WriteOptions{DryRun: dryRun})
}
