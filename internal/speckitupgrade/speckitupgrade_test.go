package speckitupgrade_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const (
	managedFile = ".claude/skills/speckit-plan/SKILL.md"
	branch      = "chore/speckit-1.6.0"
)

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the upgrade automation runs in bash on Linux and macOS")
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// run executes a command in dir with the stubs first on PATH and no user Git config.
func run(t *testing.T, dir string, env []string, name string, args ...string) (string, error) {
	t.Helper()
	bin, err := filepath.Abs(filepath.Join("testdata", "bin"))
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := run(t, dir, nil, "git", args...)
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(out)
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(data)
}

func TestUpgradeScript(t *testing.T) {
	t.Parallel()
	skipOnWindows(t)
	script, err := filepath.Abs("../../scripts/upgrade-speckit.sh")
	require.NoError(t, err)

	tests := []struct {
		name     string
		change   func(t *testing.T, repo string)
		failKey  string
		wantKeys string
		wantErr  string
	}{
		{
			name:     "unchanged files pass and the default integration goes first",
			change:   func(*testing.T, string) {},
			wantKeys: "kimi\nclaude\ncodex\n",
		},
		{
			name: "an edited managed file fails",
			change: func(t *testing.T, repo string) {
				t.Helper()
				writeFile(t, repo, managedFile, "edited\n")
			},
			wantKeys: "kimi\nclaude\ncodex\n",
			wantErr:  managedFile,
		},
		{
			name: "a missing managed file fails",
			change: func(t *testing.T, repo string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(repo, filepath.FromSlash(managedFile))))
			},
			wantKeys: "kimi\nclaude\ncodex\n",
			wantErr:  managedFile,
		},
		{
			name:     "a failed integration upgrade stops the script",
			change:   func(*testing.T, string) {},
			failKey:  "claude",
			wantKeys: "kimi\nclaude\n",
			wantErr:  "exit status 1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			git(t, repo, "init", "-q")
			writeFile(t, repo, ".specify/integration.json",
				`{"default_integration":"kimi","installed_integrations":["claude","kimi","codex"]}`)
			writeFile(t, repo, managedFile, "generated\n")
			digest := sha256.Sum256([]byte("generated\n"))
			manifest, marshalErr := json.Marshal(map[string]any{
				"files": map[string]string{managedFile: hex.EncodeToString(digest[:])},
			})
			require.NoError(t, marshalErr)
			writeFile(t, repo, ".specify/integrations/claude.manifest.json", string(manifest))
			tt.change(t, repo)

			log := filepath.Join(t.TempDir(), "log")
			out, runErr := run(t, repo, []string{"STUB_LOG=" + log, "STUB_FAIL_KEY=" + tt.failKey}, "bash", script)

			assert.Equal(t, tt.wantKeys, readLog(t, log))
			if tt.wantErr == "" {
				require.NoError(t, runErr, out)
				return
			}
			require.Error(t, runErr, out)
			assert.Contains(t, out+runErr.Error(), tt.wantErr)
		})
	}
}

// stepScript returns the shell that one step of the upgrade workflow runs.
func stepScript(t *testing.T, job, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../.github/workflows/speckit-upgrade.yml")
	require.NoError(t, err)
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string `yaml:"name"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(data, &workflow))
	for _, step := range workflow.Jobs[job].Steps {
		if step.Name == name {
			return step.Run
		}
	}
	require.Failf(t, "step not found", "job %s has no step named %s", job, name)
	return ""
}

func TestCompareStep(t *testing.T) {
	t.Parallel()
	skipOnWindows(t)
	script := stepScript(t, "generate", "Compare the pinned and generated versions")
	// Only the owner prefix keeps a fork's branch of the same name out of the count.
	const lookup = "api repos/rshade/finfocus/pulls?head=rshade:" + branch + "&base=main&state=all"

	tests := []struct {
		name       string
		generated  string
		pulls      string
		wantLookup bool
		wantNeeded string
	}{
		{"a new version is needed", "1.5.1", "0", true, "true"},
		{"an open or closed pull request skips the version", "1.5.1", "1", true, "false"},
		{"matching versions need nothing", "1.6.0", "0", false, "false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo, temp := t.TempDir(), t.TempDir()
			writeFile(t, repo, "mise.toml", "\"pipx:specify-cli\" = \"1.6.0\"\n")
			writeFile(t, repo, ".specify/init-options.json", `{"speckit_version":"`+tt.generated+`"}`)
			log, output := filepath.Join(temp, "log"), filepath.Join(temp, "output")

			out, err := run(t, repo, []string{
				"STUB_LOG=" + log, "STUB_PR_COUNT=" + tt.pulls, "GITHUB_OUTPUT=" + output,
				"GITHUB_REPOSITORY=rshade/finfocus", "GITHUB_REPOSITORY_OWNER=rshade",
			}, "bash", "-e", "-o", "pipefail", "-c", script)

			require.NoError(t, err, out)
			assert.Equal(t, tt.wantLookup, strings.Contains(readLog(t, log), lookup))
			assert.Contains(t, readLog(t, output), "needed="+tt.wantNeeded+"\n")
		})
	}
}

// An upgrade renders each token with the agent's own command names. A literal
// name would replace the ones in the Kimi skills.
func TestStatusCommandUsesTokens(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../../.specify/extensions/status/commands/status.md")
	require.NoError(t, err)
	assert.Contains(t, string(source), "__SPECKIT_COMMAND_PLAN__")
	assert.NotRegexp(t, `/speckit[.-]`, string(source))
}

func TestPublishStep(t *testing.T) {
	t.Parallel()
	skipOnWindows(t)
	script := stepScript(t, "publish", "Open a pull request")

	pushBranch := func(content string) func(t *testing.T, repo string) {
		return func(t *testing.T, repo string) {
			t.Helper()
			git(t, repo, "switch", "-q", "-c", branch)
			writeFile(t, repo, managedFile, content)
			git(t, repo, "commit", "-q", "-am", "earlier run")
			git(t, repo, "push", "-q", "origin", branch)
			git(t, repo, "switch", "-q", "main")
			git(t, repo, "branch", "-q", "-D", branch)
		}
	}

	tests := []struct {
		name       string
		patchFile  string
		prepare    func(t *testing.T, repo string)
		wantPR     bool
		wantBranch bool
		wantErr    string
	}{
		{
			name:       "a new version is pushed and opens a pull request",
			patchFile:  managedFile,
			prepare:    func(*testing.T, string) {},
			wantPR:     true,
			wantBranch: true,
		},
		{
			name:      "a pin that moved during the run publishes nothing",
			patchFile: managedFile,
			prepare: func(t *testing.T, repo string) {
				t.Helper()
				writeFile(t, repo, "mise.toml", "\"pipx:specify-cli\" = \"1.7.0\"\n")
				git(t, repo, "commit", "-q", "-am", "bump")
			},
		},
		{
			name:      "a file outside Spec Kit fails",
			patchFile: "README.md",
			prepare:   func(*testing.T, string) {},
			wantErr:   "README.md",
		},
		{
			name:       "a branch left by a failed run is reused",
			patchFile:  managedFile,
			prepare:    pushBranch("new\n"),
			wantPR:     true,
			wantBranch: true,
		},
		{
			name:       "a branch with other content fails",
			patchFile:  managedFile,
			prepare:    pushBranch("unrelated\n"),
			wantBranch: true,
			wantErr:    "already exists with other content",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			remote, repo, temp := t.TempDir(), t.TempDir(), t.TempDir()
			git(t, remote, "init", "-q", "--bare")
			git(t, repo, "init", "-q", "-b", "main")
			git(t, repo, "remote", "add", "origin", remote)
			writeFile(t, repo, "mise.toml", "\"pipx:specify-cli\" = \"1.6.0\"\n")
			writeFile(t, repo, managedFile, "old\n")
			writeFile(t, repo, "README.md", "old\n")
			git(t, repo, "add", "-A")
			git(t, repo, "commit", "-q", "-m", "base")

			writeFile(t, repo, tt.patchFile, "new\n")
			writeFile(t, temp, "speckit.patch", git(t, repo, "diff")+"\n")
			git(t, repo, "checkout", "-q", "--", ".")
			tt.prepare(t, repo)
			before := git(t, repo, "ls-remote", "--heads", "origin", branch)

			log := filepath.Join(temp, "log")
			out, err := run(t, repo, []string{
				"STUB_LOG=" + log, "RUNNER_TEMP=" + temp, "PINNED=1.6.0", "GENERATED=1.5.1",
			}, "bash", "-e", "-o", "pipefail", "-c", script)

			if tt.wantErr == "" {
				require.NoError(t, err, out)
			} else {
				require.Error(t, err, out)
				assert.Contains(t, out, tt.wantErr)
			}
			assert.Equal(t, tt.wantPR, strings.Contains(readLog(t, log), "pr create --base main --head "+branch))
			after := git(t, repo, "ls-remote", "--heads", "origin", branch)
			assert.Equal(t, tt.wantBranch, after != "")
			if before != "" {
				assert.Equal(t, before, after, "an existing branch is never overwritten")
			}
		})
	}
}
