package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/webui"
	"github.com/rshade/finfocus/internal/writers"
)

type pushReport struct {
	available bool
	reason    string
}

// enableTestPush turns on push for data against the fake cloud, with the
// target (update version 42) already resolved, and records every availability
// report.
func enableTestPush(data *webData, cloud *fakePulumiCloudServer, now time.Time) *[]pushReport {
	reports := &[]pushReport{}
	data.enablePush(func(available bool, reason string) {
		*reports = append(*reports, pushReport{available: available, reason: reason})
	})
	data.push.now = func() time.Time { return now }
	data.push.httpClient = cloud.server.Client()
	data.push.target = &pushTarget{
		session:      esc.Session{Backend: cloud.server.URL, Token: "SECRET-TOKEN", Org: "myorg"},
		ref:          pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"},
		stackVersion: 42,
		labels:       publicationLabels{usageProfile: "default", projectedBasis: "list"},
	}
	return reports
}

func fixedRows(rows []engine.OverviewRow) deployedPricer {
	return func(context.Context, engine.DateRange) ([]engine.OverviewRow, error) { return rows, nil }
}

func TestWebAllowPushRequiresWebFlag(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	res := axtest.Run(context.Background(), t, NewRootCmd("0.5.11"), []string{"--allow-push"})
	assert.Equal(t, ax.ExitValidation, res.ExitCode, "stderr: %s", res.Stderr)
	assert.Contains(t, string(res.Stderr), "--allow-push is only valid with --web")
}

func TestWebPushOffDoesNoPushWork(t *testing.T) {
	t.Parallel()

	data := newWebData(&cobra.Command{}, overviewParams{stack: "dev", cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.initPushTarget(context.Background())
	data.capturePushRows(context.Background(), func(context.Context, engine.DateRange) ([]engine.OverviewRow, error) {
		assert.Fail(t, "push capture priced the stack while push is off")
		return nil, nil
	})

	_, err := data.pushPreview(context.Background())
	require.ErrorIs(t, err, writers.ErrPushUnavailable)
	_, err = data.pushExecute(context.Background())
	require.ErrorIs(t, err, writers.ErrPushUnavailable)
}

func TestWebPushPublishesDeployedStateAfterPreview(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 42, map[string]string{"owner": "platform"})
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	period := utcMTDWindow(now)
	deployedRows := []engine.OverviewRow{
		{
			URN:           "urn:pulumi:dev::myproj::aws:ec2/instance:Instance::web",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 100.0, Currency: "USD"},
			ActualCost:    &engine.ActualCostData{MTDCost: 3.25, Currency: "USD", Period: period},
		},
	}

	data := newWebData(&cobra.Command{}, overviewParams{stack: "dev", cfg: config.New()}, period, nil)
	reports := enableTestPush(data, cloud, now)
	data.capturePushRows(context.Background(), fixedRows(deployedRows))
	assert.Equal(t, pushReport{available: true}, (*reports)[len(*reports)-1])

	// A dashboard preview adds an expensive pending resource; push must still
	// publish only the deployed-state snapshot.
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:       "create",
		URN:      "urn:pulumi:dev::myproj::aws:rds/instance:Instance::pending-db",
		Type:     "aws:rds/instance:Instance",
		NewState: &ingest.PulumiState{Inputs: map[string]any{"instanceClass": "db.r5.large"}},
	}}}
	previewRows := append(append([]engine.OverviewRow(nil), deployedRows...), engine.OverviewRow{
		URN:           "urn:pulumi:dev::myproj::aws:rds/instance:Instance::pending-db",
		Type:          "aws:rds/instance:Instance",
		Status:        engine.StatusCreating,
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 500.0, Currency: "USD"},
	})
	_, err := data.commitPreview(context.Background(), OverviewPipelineResult{
		Snapshot: (&stackload.Snapshot{StackName: "dev", StateStatus: stackload.Status{Loaded: true}}).WithPlan(plan),
	}, previewRows)
	require.NoError(t, err)

	previewRes, err := data.pushPreview(context.Background())
	require.NoError(t, err)
	assert.True(t, previewRes.DryRun)
	assert.Equal(t, "100.00 USD", previewRes.Tags["finfocus:projected"])
	assert.Equal(t, "3.25 USD as of 2026-12-01", previewRes.Tags["finfocus:mtd"])
	assert.Equal(t, 0, cloud.writeCount())

	execRes, err := data.pushExecute(context.Background())
	require.NoError(t, err)
	assert.False(t, execRes.DryRun)
	assert.Equal(t, "100.00 USD", cloud.tags["finfocus:projected"])
	assert.Equal(t, "platform", cloud.tags["owner"])

	rawAnnot, err := json.Marshal(cloud.annotation)
	require.NoError(t, err)
	assert.NotContains(t, string(rawAnnot), "pending-db")
	assert.Contains(t, string(rawAnnot), "web")
}

func TestWebPushUnavailableForFilesAndNarrowingFlags(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		params overviewParams
	}{
		{name: "filter set", params: overviewParams{filter: []string{"type=aws:ec2/instance:Instance"}}},
		{name: "from set", params: overviewParams{fromStr: "2026-12-01"}},
		{name: "to set", params: overviewParams{toStr: "2026-12-02"}},
		{name: "adapter set", params: overviewParams{adapter: "aws-public"}},
		{name: "pulumi json set", params: overviewParams{pulumiJSON: "plan.json"}},
		{name: "pulumi state set", params: overviewParams{pulumiState: "state.json"}},
		{name: "terraform plan set", params: overviewParams{terraformPlan: "tfplan.json"}},
		{name: "terraform state set", params: overviewParams{terraformState: "terraform.tfstate"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.params.cfg = &config.Config{}
			data := newWebData(&cobra.Command{}, tc.params, engine.DateRange{}, nil)
			var reports []pushReport
			data.enablePush(func(available bool, reason string) {
				reports = append(reports, pushReport{available: available, reason: reason})
			})
			require.Len(t, reports, 1)
			assert.False(t, reports[0].available)
			assert.Contains(t, reports[0].reason, "cost push")

			data.initPushTarget(context.Background())
			data.capturePushRows(context.Background(), fixedRows(nil))

			_, err := data.pushPreview(context.Background())
			require.ErrorIs(t, err, writers.ErrPushUnavailable)
			_, err = data.pushExecute(context.Background())
			require.ErrorIs(t, err, writers.ErrPushUnavailable)
		})
	}
}

func TestWebPushReportsCaptureFailure(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	cloud := newFakePulumiCloudServer(t, 42, nil)
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	data := newWebData(&cobra.Command{}, overviewParams{stack: "dev", cfg: config.New()}, engine.DateRange{}, nil)
	reports := enableTestPush(data, cloud, now)

	data.capturePushRows(context.Background(), func(context.Context, engine.DateRange) ([]engine.OverviewRow, error) {
		return nil, errors.New("plugin crashed")
	})

	last := (*reports)[len(*reports)-1]
	assert.False(t, last.available)
	assert.Equal(t, pushReasonPriceFailed, last.reason)
	_, err := data.pushPreview(context.Background())
	require.ErrorIs(t, err, writers.ErrPushUnavailable)
	assert.Contains(t, err.Error(), pushReasonPriceFailed)
}

func TestWebPushTargetErrorSkipsPricing(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	cloud := newFakePulumiCloudServer(t, 42, nil)
	data := newWebData(&cobra.Command{}, overviewParams{stack: "dev", cfg: config.New()}, engine.DateRange{}, nil)
	reports := enableTestPush(data, cloud, time.Now())
	data.push.target.err = writers.ErrPermissionDenied

	data.capturePushRows(context.Background(), func(context.Context, engine.DateRange) ([]engine.OverviewRow, error) {
		assert.Fail(t, "push capture priced a stack it cannot write")
		return nil, nil
	})

	assert.Equal(t, pushReport{available: true}, (*reports)[len(*reports)-1])
	_, err := data.pushPreview(context.Background())
	require.ErrorIs(t, err, writers.ErrPermissionDenied)
	_, err = data.pushExecute(context.Background())
	require.ErrorIs(t, err, writers.ErrPermissionDenied)
}

// TestWebPushParityWithCLICostPush runs both paths from the same clock and
// the same pricing function. The clock is in a zone ahead of UTC where the
// local month (December) differs from the UTC month (November), so a web path
// that priced over the dashboard's local window would publish other numbers.
func TestWebPushParityWithCLICostPush(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	now := time.Date(2026, 12, 1, 5, 0, 0, 0, time.FixedZone("UTC+10", 10*60*60))
	wantPeriod := engine.DateRange{
		Start: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC),
	}
	price := func(period engine.DateRange) []engine.OverviewRow {
		assert.Equal(t, wantPeriod, period)
		return sampleDeployedRows(period)
	}

	cloud := newFakePulumiCloudServer(t, 42, map[string]string{"env": "dev"})
	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
			return esc.Session{Backend: cloud.server.URL, Token: "SECRET-TOKEN", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(
			_ context.Context, _ *cobra.Command, _ overviewParams, period engine.DateRange,
		) (costPushGatherResult, error) {
			return costPushGatherResult{
				rows:   price(period),
				labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
			}, nil
		},
	}
	code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push", "--output", "json"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	var cliRes writers.WriteResult
	require.NoError(t, json.Unmarshal([]byte(stdout), &cliRes))
	cliAnnotation := cloud.annotation

	localDates := engine.DateRange{
		Start: time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()),
		End:   now,
	}
	require.NotEqual(t, wantPeriod.Start, localDates.Start.UTC(), "the clock must split local and UTC months")

	cloudWeb := newFakePulumiCloudServer(t, 42, map[string]string{"env": "dev"})
	data := newWebData(&cobra.Command{}, overviewParams{stack: "dev", cfg: config.New()}, localDates, nil)
	enableTestPush(data, cloudWeb, now)
	data.capturePushRows(
		context.Background(),
		func(_ context.Context, period engine.DateRange) ([]engine.OverviewRow, error) {
			return price(period), nil
		},
	)

	webRes := postWebPush(t, data, localDates)
	assert.Equal(t, cliRes.Tags, webRes.Tags)
	assert.Equal(t, "1.65 USD as of 2026-11-30", webRes.Tags["finfocus:mtd"])
	assert.Equal(t, cliRes.AnnotationBytes, webRes.AnnotationBytes)
	assert.Equal(t, cliRes.ProjectedCoverage, webRes.ProjectedCoverage)
	assert.Equal(t, cliRes.ActualCoverage, webRes.ActualCoverage)
	assert.Equal(t, cliRes.Outcomes, webRes.Outcomes)
	assert.Equal(t, cliAnnotation, cloudWeb.annotation)
}

// postWebPush serves data's session and confirms a push over HTTP.
func postWebPush(t *testing.T, data *webData, dates engine.DateRange) writers.WriteResult {
	t.Helper()
	pipe := newOverviewPipeline(overviewPipelineConfig{})
	opts := webSessionOptions(context.Background(), data, pipe, make(chan struct{}), make(chan string))
	sess := webui.NewSession(context.Background(), opts)
	sess.SetPushAvailability(true, "")
	sess.SetData(nil, nil, dates, "dev")
	sess.Ready(nil)

	srv, err := webui.New(webui.Options{Session: sess, AllowPush: true})
	require.NoError(t, err)
	require.NoError(t, srv.Listen())
	serveDone := make(chan error, 1)
	go func() { serveDone <- srv.Serve() }()
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
		<-serveDone
	})

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	bootResp, err := noRedirect.Get(srv.URL())
	require.NoError(t, err)
	_ = bootResp.Body.Close()

	req, err := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/overview/push", strings.NewReader(`{}`))
	require.NoError(t, err)
	for _, c := range bootResp.Cookies() {
		req.AddCookie(c)
	}
	req.Header.Set("Origin", srv.BaseURL())
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var res writers.WriteResult
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&res))
	return res
}

func TestWebPushInitTargetAndPriceDeployedState(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)
	require.NoError(
		t,
		os.WriteFile(filepath.Join(project, "Pulumi.yaml"), []byte("name: myproj\nruntime: yaml\n"), 0o600),
	)
	require.NoError(t, os.WriteFile(filepath.Join(project, "Pulumi.dev.yaml"), []byte("{}\n"), 0o600))

	cloud := newFakePulumiCloudServer(t, 77, nil)
	t.Setenv("PULUMI_BACKEND_URL", cloud.server.URL)
	t.Setenv("PULUMI_ACCESS_TOKEN", "SECRET-TOKEN")

	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	data := newWebData(&cobra.Command{}, overviewParams{stack: "myorg/dev", cfg: config.New()}, utcMTDWindow(now), nil)
	data.enablePush(func(bool, string) {})
	data.push.now = func() time.Time { return now }
	data.push.httpClient = cloud.server.Client()

	data.initPushTarget(context.Background())
	require.NotNil(t, data.push.target)
	require.NoError(t, data.push.target.err)
	assert.Equal(t, 77, data.push.target.stackVersion)

	// The startup preview loaded a plan, but push prices the deployed state.
	snapshot := (&stackload.Snapshot{
		State: []engine.StateResource{{
			URN:  "urn:pulumi:dev::myproj::pulumi:pulumi:Stack::myproj-dev",
			Type: "pulumi:pulumi:Stack",
		}},
		StateStatus: stackload.Status{Loaded: true},
	}).WithPlan(&ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:       "create",
		URN:      "urn:pulumi:dev::myproj::aws:rds/instance:Instance::pending-db",
		NewState: &ingest.PulumiState{Type: "aws:rds/instance:Instance"},
	}}})
	pipe := newOverviewPipeline(overviewPipelineConfig{params: overviewParams{cfg: &config.Config{}}})
	data.capturePushRows(
		context.Background(),
		func(ctx context.Context, period engine.DateRange) ([]engine.OverviewRow, error) {
			return pipe.PriceDeployedRows(ctx, snapshot, []*pluginhost.Client(nil), engine.New(nil, nil), period)
		},
	)

	preview, err := data.pushPreview(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 77, preview.StackVersion)
	assert.Equal(t, "0.00 USD", preview.Tags["finfocus:projected"])
	assert.Equal(t, 0, cloud.writeCount())
}

// TestPriceDeployedRowsMatchesStateOnlyRun pins the dashboard's push pricing to
// the steps a state-only Run takes: the same enrichment window, the dismissal
// pass, then expansion, in that order.
func TestPriceDeployedRowsMatchesStateOnlyRun(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	period := utcMTDWindow(time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC))
	snapshot := &stackload.Snapshot{
		StackName: "dev",
		State: []engine.StateResource{
			{
				URN:    "urn:pulumi:dev::myproj::aws:ec2/instance:Instance::web",
				Type:   "aws:ec2/instance:Instance",
				Custom: true,
			},
			{URN: "urn:pulumi:dev::myproj::aws:s3/bucket:Bucket::assets", Type: "aws:s3/bucket:Bucket", Custom: true},
		},
		StateStatus: stackload.Status{Loaded: true},
	}

	var steps []string
	enrich := func(
		_ context.Context, rows []engine.OverviewRow, _ *engine.Engine,
		dates engine.DateRange, ch chan<- engine.OverviewRowUpdate,
	) []engine.OverviewRow {
		steps = append(steps, "enrich")
		assert.Equal(t, period, dates)
		for i := range rows {
			rows[i].ProjectedCost = &engine.ProjectedCostData{MonthlyCost: float64(10 * (i + 1)), Currency: "USD"}
			if ch != nil {
				ch <- engine.OverviewRowUpdate{Index: i, Row: rows[i]}
			}
		}
		if ch != nil {
			close(ch)
		}
		return rows
	}
	expand := func(
		_ context.Context, rows []engine.OverviewRow, _ []*pluginhost.Client,
		_ engine.ResourcePricer, _ *config.Config,
	) ([]engine.OverviewRow, []string) {
		steps = append(steps, "expand")
		return append(rows, engine.OverviewRow{
			URN: "urn:pulumi:dev::myproj::kubernetes:core/v1:Pod::api", Type: "kubernetes:core/v1:Pod",
			ExpansionSource: engine.ExpansionSourceProjected,
		}), []string{"expanded"}
	}
	cfg := overviewPipelineConfig{
		params:    overviewParams{stateOnly: true, cfg: &config.Config{}},
		dateRange: period,
		loader: func(ctx context.Context, _ *OverviewPipeline) (*OverviewPipelineData, error) {
			rows, err := snapshot.Rows(ctx)
			return &OverviewPipelineData{Rows: rows, Snapshot: snapshot, IsStateOnly: true}, err
		},
		openPlugins:    fakeOpenPlugins,
		newEngine:      fakeNewEngine,
		enrichRows:     enrich,
		expandClusters: expand,
		dismissalRows:  true,
	}

	run := newOverviewPipeline(cfg)
	require.NoError(t, run.Run(context.Background()))
	want := run.Result().Rows
	require.Equal(t, []string{"enrich", "expand"}, steps)

	steps = nil
	quiet := newOverviewPipeline(cfg)
	quiet.OnExpansion = func([]engine.OverviewRow, []string) { assert.Fail(t, "deployed pricing emitted an expansion event") }
	got, err := quiet.PriceDeployedRows(context.Background(), snapshot, nil, engine.New(nil, nil), period)
	require.NoError(t, err)
	assert.Equal(t, []string{"enrich", "expand"}, steps)
	assert.Equal(t, want, got)
}
