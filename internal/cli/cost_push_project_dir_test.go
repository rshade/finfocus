package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/writers"
)

// costPushCloudTransport keeps Cloud discovery and metadata requests local.
type costPushCloudTransport struct {
	target    *url.URL
	transport http.RoundTripper
}

func (c costPushCloudTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	local := req.Clone(req.Context())
	local.URL.Scheme = c.target.Scheme
	local.URL.Host = c.target.Host
	return c.transport.RoundTrip(local)
}

type costPushProjectRunner struct {
	scriptedPulumi

	dirs []string
}

func (r *costPushProjectRunner) Run(
	ctx context.Context, dir, name string, env []string, args ...string,
) ([]byte, []byte, error) {
	r.dirs = append(r.dirs, dir)
	if slices.Equal(args, []string{"stack", "ls", "--json"}) {
		return []byte(`[{"name":"myorg/dev","current":true}]`), nil, nil
	}
	return r.scriptedPulumi.Run(ctx, dir, name, env, args...)
}

// Subtests change process-wide environment, cwd, and the Pulumi runner.
func TestCostPushProjectDir(t *testing.T) {
	state, err := os.ReadFile(overviewFixture(t, "state-no-changes.json"))
	require.NoError(t, err)

	for _, tt := range []struct {
		name        string
		flag        string
		cwdKind     string
		projectKind string
		current     bool
		wantErr     bool
		errContains string
	}{
		{name: "relative project", flag: "relative"},
		{name: "absolute project", flag: "absolute"},
		{name: "nested project directory", flag: "nested"},
		{name: "flag overrides working Pulumi project", flag: "relative", cwdKind: "pulumi"},
		{name: "flag overrides working Terraform root", flag: "relative", cwdKind: "terraform"},
		{name: "current stack in selected project", flag: "relative", current: true},
		{name: "no flag keeps working directory", cwdKind: "selected"},
		{
			name: "missing project does not fall back to cwd", flag: "relative", cwdKind: "pulumi",
			projectKind: "missing", wantErr: true, errContains: "pulumi project required for cost push",
		},
		{
			name: "Terraform target is rejected", flag: "relative", cwdKind: "pulumi",
			projectKind: "terraform", wantErr: true, errContains: "cost push supports Pulumi Cloud stacks only",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FINFOCUS_HOME", t.TempDir())
			t.Setenv(config.HistoryEnvEnabled, "false")
			t.Setenv("PULUMI_HOME", t.TempDir())
			t.Setenv("PULUMI_BACKEND_URL", "https://api.pulumi.com")
			t.Setenv("PULUMI_ACCESS_TOKEN", "test-token")
			// This variable selects configuration, not the infrastructure project.
			t.Setenv("FINFOCUS_PROJECT_DIR", t.TempDir())

			base := t.TempDir()
			project := filepath.Join(base, "infra")
			cwd := filepath.Join(base, "work")
			require.NoError(t, os.MkdirAll(filepath.Join(project, "nested"), 0o700))
			require.NoError(t, os.MkdirAll(cwd, 0o700))
			switch tt.projectKind {
			case "missing":
			case "terraform":
				require.NoError(t, os.WriteFile(filepath.Join(project, "main.tf"), []byte("terraform {}\n"), 0o600))
			default:
				require.NoError(
					t,
					os.WriteFile(filepath.Join(project, "Pulumi.yaml"), []byte("name: myproj\nruntime: yaml\n"), 0o600),
				)
			}
			switch tt.cwdKind {
			case "selected":
				cwd = project
			case "pulumi":
				require.NoError(
					t,
					os.WriteFile(
						filepath.Join(cwd, "Pulumi.yaml"),
						[]byte("name: wrong-project\nruntime: yaml\n"),
						0o600,
					),
				)
			case "terraform":
				require.NoError(t, os.WriteFile(filepath.Join(cwd, "main.tf"), []byte("terraform {}\n"), 0o600))
			}
			t.Chdir(cwd)
			installFakePulumi(t)
			runner := &costPushProjectRunner{scriptedPulumi: scriptedPulumi{export: state}}
			t.Cleanup(pulumidetect.SetRunnerForTest(runner))

			cloud := newFakePulumiCloudServer(t, 42, nil)
			target, parseErr := url.Parse(cloud.server.URL)
			require.NoError(t, parseErr)
			client := &http.Client{Transport: costPushCloudTransport{
				target: target, transport: cloud.server.Client().Transport,
			}}
			args := []string{"cost", "push", "--dry-run", "--output", "json"}
			if !tt.current {
				args = append(args, "--stack", "myorg/myproj/dev")
			}
			switch tt.flag {
			case "relative":
				args = append(args, "--project-dir", filepath.Join("..", "infra"))
			case "absolute":
				args = append(args, "--project-dir", project)
			case "nested":
				args = append(args, "--project-dir", filepath.Join("..", "infra", "nested"))
			}

			code, stdout, stderr := runCostPushForTest(t, args, costPushDeps{httpClient: client})
			assert.Zero(t, cloud.writeCount(), "dry-run must not publish")
			if tt.wantErr {
				assert.Equal(t, ax.ExitValidation, code, "stderr: %s", stderr)
				assert.Contains(t, stderr, tt.errContains)
				assert.Empty(t, runner.dirs, "invalid projects must not load state")
				return
			}
			require.Zero(t, code, "stdout: %s; stderr: %s", stdout, stderr)
			var result writers.WriteResult
			require.NoError(t, json.Unmarshal([]byte(stdout), &result))
			assert.Equal(t, "myorg/myproj/dev", result.Stack)
			assert.True(t, result.DryRun)
			require.NotEmpty(t, runner.dirs, "the deployed state must be gathered")
			wantDir, evalErr := filepath.EvalSymlinks(project)
			require.NoError(t, evalErr)
			for _, dir := range runner.dirs {
				gotDir, dirErr := filepath.EvalSymlinks(dir)
				require.NoError(t, dirErr)
				assert.Equal(t, wantDir, gotDir, "Pulumi must run in the selected project")
			}
		})
	}
}

// Subtests change process-wide environment and cwd.
func TestCostPushProjectDirBindsSelectedStackESC(t *testing.T) {
	for _, tt := range []struct {
		name        string
		useFlag     bool
		wantProject string
	}{
		{name: "flag selects the project's stack environments", useFlag: true, wantProject: "proj-b"},
		{name: "no flag keeps the working project's environments", wantProject: "proj-a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FINFOCUS_HOME", t.TempDir())
			t.Setenv("FINFOCUS_PROJECT_DIR", "")

			base := t.TempDir()
			dirs := map[string]string{"proj-a": filepath.Join(base, "a"), "proj-b": filepath.Join(base, "b")}
			for name, dir := range dirs {
				require.NoError(t, os.MkdirAll(dir, 0o700))
				require.NoError(t, os.WriteFile(
					filepath.Join(dir, "Pulumi.yaml"), []byte("name: "+name+"\nruntime: yaml\n"), 0o600,
				))
				require.NoError(t, os.WriteFile(
					filepath.Join(dir, "Pulumi.dev.yaml"), []byte("environment:\n  - "+name+"-env\n"), 0o600,
				))
			}
			t.Chdir(dirs["proj-a"])

			cloud := newFakePulumiCloudServer(t, 42, nil)
			now := time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)
			var stackCtx pulumidetect.StackContext
			deps := costPushDeps{
				now:        func() time.Time { return now },
				httpClient: cloud.server.Client(),
				resolveTarget: func(context.Context, string) (esc.Session, pulumicloud.StackRef, error) {
					return esc.Session{Backend: cloud.server.URL, Token: "t", Org: "myorg"},
						pulumicloud.StackRef{Org: "myorg", Project: tt.wantProject, Stack: "dev"}, nil
				},
				gatherState: func(
					ctx context.Context, _ *cobra.Command, _ overviewParams, period engine.DateRange,
				) (costPushGatherResult, error) {
					src, ok := esc.SourceFromContext(ctx)
					require.True(t, ok, "pricing must receive an ESC source")
					stackCtx = src.Options().Stack
					return costPushGatherResult{
						rows:   sampleDeployedRows(period),
						labels: publicationLabels{usageProfile: "default", projectedBasis: "list"},
					}, nil
				},
			}
			args := []string{"cost", "push", "--dry-run", "--output", "json", "--stack", "dev"}
			if tt.useFlag {
				args = append(args, "--project-dir", dirs["proj-b"])
			}

			code, stdout, stderr := runCostPushForTest(t, args, deps)
			require.Zero(t, code, "stdout: %s; stderr: %s", stdout, stderr)
			assert.Equal(t, tt.wantProject, stackCtx.ProjectName)
			assert.Equal(t, "dev", stackCtx.Stack)
			assert.Equal(t, []string{tt.wantProject + "-env"}, stackCtx.Environment.Imports)
		})
	}
}
