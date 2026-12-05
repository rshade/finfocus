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

	"github.com/rshade/ax-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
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

//nolint:paralleltest // Subtests change process-wide environment, cwd, and the Pulumi runner.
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
				require.NoError(t, os.WriteFile(filepath.Join(project, "Pulumi.yaml"), []byte("name: myproj\nruntime: yaml\n"), 0o600))
			}
			switch tt.cwdKind {
			case "selected":
				cwd = project
			case "pulumi":
				require.NoError(t, os.WriteFile(filepath.Join(cwd, "Pulumi.yaml"), []byte("name: wrong-project\nruntime: yaml\n"), 0o600))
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
