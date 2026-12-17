package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/writers"
)

type fakePulumiCloudServer struct {
	mu           sync.Mutex
	stackVersion int
	inProgress   bool
	tags         map[string]string
	annotation   map[string]any
	annotQuery   string
	requests     []string
	failTag      map[string]int
	failAnnot    int
	server       *httptest.Server
}

func newFakePulumiCloudServer(t *testing.T, version int, initialTags map[string]string) *fakePulumiCloudServer {
	t.Helper()
	f := &fakePulumiCloudServer{
		stackVersion: version,
		tags:         maps.Clone(initialTags),
		failTag:      map[string]int{},
	}
	if f.tags == nil {
		f.tags = map[string]string{}
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakePulumiCloudServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/user":
		_, _ = w.Write([]byte(`{"githubLogin":"tester"}`))
	case r.Method == http.MethodGet &&
		strings.HasPrefix(r.URL.Path, "/api/stacks/") &&
		!strings.Contains(r.URL.Path, "/tags") &&
		!strings.Contains(r.URL.Path, "/annotations"):
		f.handleGetStack(w)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tags"),
		r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/tags/"):
		f.handleSetTag(w, r)
	case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/tags/"):
		f.handleDeleteTag(w, r)
	case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/annotations/finfocus-cost"):
		f.handleUpsertAnnotation(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakePulumiCloudServer) handleGetStack(w http.ResponseWriter) {
	resp := map[string]any{
		"orgName":     "myorg",
		"projectName": "myproj",
		"stackName":   "dev",
		"version":     f.stackVersion,
		"tags":        maps.Clone(f.tags),
	}
	if f.inProgress {
		resp["currentOperation"] = map[string]any{"kind": "update", "author": "tester", "started": 1700000000}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (f *fakePulumiCloudServer) handleSetTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if code := f.failTag[body.Name]; code != 0 {
		w.WriteHeader(code)
		_, _ = w.Write([]byte("SECRET_BACKEND_ERROR_BODY"))
		return
	}
	f.tags[body.Name] = body.Value
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakePulumiCloudServer) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if code := f.failTag[name]; code != 0 {
		w.WriteHeader(code)
		_, _ = w.Write([]byte("SECRET_BACKEND_ERROR_BODY"))
		return
	}
	if _, ok := f.tags[name]; !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	delete(f.tags, name)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakePulumiCloudServer) handleUpsertAnnotation(w http.ResponseWriter, r *http.Request) {
	if f.failAnnot != 0 {
		w.WriteHeader(f.failAnnot)
		_, _ = w.Write([]byte("SECRET_BACKEND_ERROR_BODY"))
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if uerr := json.Unmarshal(raw, &f.annotation); uerr != nil {
		http.Error(w, uerr.Error(), http.StatusBadRequest)
		return
	}
	f.annotQuery = r.URL.RawQuery
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakePulumiCloudServer) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, req := range f.requests {
		if !strings.HasPrefix(req, "GET ") {
			count++
		}
	}
	return count
}

func runCostPushForTest(t *testing.T, args []string, deps costPushDeps) (int, string, string) {
	t.Helper()
	root := NewRootCmd("0.5.11")
	pushCmd := findSubcommand(root, []string{cmdNameCost, "push"})
	require.NotNil(t, pushCmd)
	pushCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return runCostPush(cmd, deps)
	}
	res := axtest.Run(context.Background(), t, root, args)
	return res.ExitCode, string(res.Stdout), string(res.Stderr)
}

func sampleDeployedRows(period engine.DateRange) []engine.OverviewRow {
	return []engine.OverviewRow{
		{
			URN:           "urn:pulumi:dev::myproj::aws:ec2/instance:Instance::web",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 173.61, Currency: "USD"},
			ActualCost:    &engine.ActualCostData{MTDCost: 1.65, Currency: "USD", Period: period},
		},
		{
			URN:    "urn:pulumi:dev::myproj::aws:s3/bucket:Bucket::assets",
			Type:   "aws:s3/bucket:Bucket",
			Status: engine.StatusActive,
		},
		{
			URN:    "urn:pulumi:dev::myproj::pulumi:pulumi:Stack::myproj-dev",
			Type:   "pulumi:pulumi:Stack",
			Status: engine.StatusActive,
		},
	}
}

func TestCostPushPublishesTagsAndAnnotationMatchingOverview(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 42, map[string]string{"owner": "platform"})
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	period := utcMTDWindow(now)
	rows := sampleDeployedRows(period)

	var gotStackFlag, gotProfileFlag string
	var gotStateOnly bool
	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(_ context.Context, stackFlag string) (esc.Session, pulumicloud.StackRef, error) {
			gotStackFlag = stackFlag
			return esc.Session{Backend: cloud.server.URL, Token: "SECRET-TOKEN", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(_ context.Context, cmd *cobra.Command, _ overviewParams, _ engine.DateRange) (costPushGatherResult, error) {
			gotStateOnly = true
			gotProfileFlag, _ = cmd.Flags().GetString("profile")
			return costPushGatherResult{
				rows:   rows,
				labels: publicationLabels{usageProfile: "prod", projectedBasis: "list"},
			}, nil
		},
	}

	code, stdout, stderr := runCostPushForTest(
		t,
		[]string{"cost", "push", "--stack", "dev", "--profile", "prod", "--output", "json"},
		deps,
	)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.True(t, gotStateOnly)
	assert.Equal(t, "dev", gotStackFlag)
	assert.Equal(t, "prod", gotProfileFlag)

	var res writers.WriteResult
	require.NoError(t, json.Unmarshal([]byte(stdout), &res))
	assert.Equal(t, "myorg/myproj/dev", res.Stack)
	assert.Equal(t, 42, res.StackVersion)
	assert.Equal(t, "prod", res.UsageProfile)
	assert.Equal(t, "USD", res.Currency)
	assert.False(t, res.DryRun)

	// Verify cent-for-cent and count-for-count parity with overview.
	overview := engine.ComputeOverviewResult(rows, now.Day())
	assert.Equal(t, overview.Summary.ProjectedCoverage, res.ProjectedCoverage)
	assert.Equal(t, overview.Summary.ActualCoverage, res.ActualCoverage)
	assert.Equal(t, "173.61 USD", cloud.tags["finfocus:projected"])
	assert.Equal(t, "1.65 USD as of 2026-12-01", cloud.tags["finfocus:mtd"])
	assert.Equal(t, "1", cloud.tags["finfocus:unpriced"])
	assert.Equal(t, "platform", cloud.tags["owner"], "non-finfocus tags must remain intact")
	assert.Equal(t, "source=finfocus&version=1", cloud.annotQuery)
	require.NotNil(t, cloud.annotation)
	assert.Len(t, cloud.annotation["resources"], 3)
}

func TestCostPushTextAndFormatJSON(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 7, nil)
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	period := utcMTDWindow(now)
	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
			return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
			return costPushGatherResult{
				rows:   sampleDeployedRows(period),
				labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
			}, nil
		},
	}

	code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Contains(t, stdout, "myorg/myproj/dev")
	assert.Contains(t, stdout, "finfocus:projected")
	assert.Contains(t, stdout, "173.61 USD")
	assert.Contains(t, stdout, "finfocus-cost")
	assert.Contains(t, stdout, "written")

	code, stdout, stderr = runCostPushForTest(t, []string{"cost", "push", "--format", "json"}, deps)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.True(t, json.Valid([]byte(stdout)))
}

//nolint:paralleltest // Subtests inherit process-wide FINFOCUS_HOME/Chdir isolation from parent.
func TestCostPushRefusesPreviewAndFileFlags(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	for _, flag := range []string{"--pulumi-json", "--pulumi-state", "--terraform-state"} {
		t.Run(flag, func(t *testing.T) {
			res := axtest.Run(
				context.Background(),
				t,
				NewRootCmd("0.5.11"),
				[]string{"cost", "push", flag, "file.json"},
			)
			assert.Equal(t, ax.ExitValidation, res.ExitCode, "stderr: %s", res.Stderr)
		})
	}
}

func TestCostPush60ResourceScaleUnderBudget(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cloud := newFakePulumiCloudServer(t, 12, nil)
	now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
	period := utcMTDWindow(now)

	rows := make([]engine.OverviewRow, 0, 60)
	for i := range 60 {
		rows = append(rows, engine.OverviewRow{
			URN:           fmt.Sprintf("urn:pulumi:dev::myproj::aws:ec2/instance:Instance::res-%02d", i),
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10.0, Currency: "USD"},
			ActualCost:    &engine.ActualCostData{MTDCost: 0.5, Currency: "USD", Period: period},
		})
	}

	deps := costPushDeps{
		now:        func() time.Time { return now },
		httpClient: cloud.server.Client(),
		resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
			return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
				pulumicloud.StackRef{Org: "myorg", Project: "myproj", Stack: "dev"}, nil
		},
		gatherState: func(context.Context, *cobra.Command, overviewParams, engine.DateRange) (costPushGatherResult, error) {
			return costPushGatherResult{
				rows:   rows,
				labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
			}, nil
		},
	}

	start := time.Now()
	code, stdout, stderr := runCostPushForTest(t, []string{"cost", "push", "--output", "json"}, deps)
	elapsed := time.Since(start)

	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Less(t, elapsed, 60*time.Second)

	var res writers.WriteResult
	require.NoError(t, json.Unmarshal([]byte(stdout), &res))
	assert.Equal(t, 60, res.ProjectedCoverage.Priced)
	assert.Equal(t, "600.00 USD", cloud.tags["finfocus:projected"])
	resources, ok := cloud.annotation["resources"].([]any)
	require.True(t, ok)
	assert.Len(t, resources, 60)
}

func TestRenderCostPushText_PrintsTheBasisNote(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	require.NoError(t, renderCostPushText(&out, writers.WriteResult{
		Stack: "myorg/myproj/dev", ProjectedBasis: "billed", EffectiveBasis: "mixed",
		BasisNote: "Total mixes bases: 2 billed, 1 list price.",
	}))

	assert.Contains(t, out.String(), "basis billed (effective mixed)")
	assert.Contains(t, out.String(), "Total mixes bases: 2 billed, 1 list price.")
}
