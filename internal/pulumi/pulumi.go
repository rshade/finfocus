package pulumi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/rshade/finfocus/internal/logging"
)

// Default timeouts for Pulumi CLI commands.
const (
	DefaultPreviewTimeout = 5 * time.Minute
	DefaultExportTimeout  = 60 * time.Second
	DefaultConfigTimeout  = 30 * time.Second

	pulumiProjectYAML = "Pulumi.yaml"
	pulumiProjectYML  = "Pulumi.yml"
)

// PreviewOptions configures a Pulumi preview command execution.
type PreviewOptions struct {
	ProjectDir string        // Directory containing Pulumi.yaml.
	Stack      string        // Specific stack name (empty = current).
	Timeout    time.Duration // Max execution time (default: 5 minutes).
	Passphrase *string       // PULUMI_CONFIG_PASSPHRASE injected into subprocess env only (nil = inherit parent env; non-nil = inject, even if empty).
}

// ExportOptions configures a Pulumi stack export command execution.
type ExportOptions struct {
	ProjectDir string        // Directory containing Pulumi.yaml.
	Stack      string        // Specific stack name (empty = current).
	Timeout    time.Duration // Max execution time (default: 60 seconds).
	Passphrase *string       // PULUMI_CONFIG_PASSPHRASE injected into subprocess env only (nil = inherit parent env; non-nil = inject, even if empty).
}

// ConfigOptions configures a Pulumi config command execution.
type ConfigOptions struct {
	ProjectDir string        // Directory containing Pulumi.yaml.
	Stack      string        // Specific stack name (empty = current).
	Timeout    time.Duration // Max execution time (default: 30 seconds).
}

// StackInfo represents a single stack from pulumi stack ls --json.
type StackInfo struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	URL     string `json:"url"`
}

// CommandRunner executes an external command and returns its stdout, stderr, and error.
// extraEnv entries (e.g. "KEY=value") are appended to the subprocess environment only;
// they do not mutate the parent process environment.
// This interface enables testing without spawning real subprocesses.
type CommandRunner interface {
	Run(
		ctx context.Context,
		dir string,
		name string,
		extraEnv []string,
		args ...string,
	) (stdout []byte, stderr []byte, err error)
}

// execRunner is the default CommandRunner that uses [exec.CommandContext].
type execRunner struct{}

func (r *execRunner) Run(
	ctx context.Context, dir string, name string, extraEnv []string, args ...string,
) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), extraEnv...)
	configureChild(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// Runner is the package-level CommandRunner. Replace in tests with a mock.
var Runner CommandRunner = &execRunner{} //nolint:gochecknoglobals // Required for test injection
var runnerMu sync.Mutex                  //nolint:gochecknoglobals // Guards package-level Runner access.

func getRunner() CommandRunner {
	runnerMu.Lock()
	defer runnerMu.Unlock()
	return Runner
}

func setRunner(r CommandRunner) {
	runnerMu.Lock()
	defer runnerMu.Unlock()
	Runner = r
}

// SetRunnerForTest replaces Runner with r and returns a function that restores
// the original. Callers should defer (or t.Cleanup) the returned function.
// This avoids cross-package reassignment of the Runner variable.
func SetRunnerForTest(r CommandRunner) func() {
	orig := getRunner()
	setRunner(r)
	return func() { setRunner(orig) }
}

// FindBinary locates the `pulumi` executable using the system PATH and returns its full path.
// If the executable cannot be found, it returns the error produced by NotFoundError.
func FindBinary() (string, error) {
	path, err := exec.LookPath("pulumi")
	if err != nil {
		return "", NotFoundError()
	}
	return path, nil
}

// FindProject searches upward from dir for a Pulumi project file (Pulumi.yaml or Pulumi.yml)
// and returns the directory that contains the first match. If no project file is found when
// walking up to the filesystem root, it returns an empty string and ErrNoProject.
func FindProject(dir string) (string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolving absolute path: %w", err)
	}

	current := absDir
	for {
		for _, name := range []string{pulumiProjectYAML, pulumiProjectYML} {
			candidate := filepath.Join(current, name)
			if _, statErr := os.Stat(candidate); statErr == nil {
				return current, nil
			}
		}

		parent := filepath.Dir(current)
		if parent == current {
			// Reached filesystem root.
			return "", ErrNoProject
		}
		current = parent
	}
}

// pulumiProjectFile is the minimal structure of Pulumi.yaml/Pulumi.yml needed
// to extract the project name and the optional backend URL.
type pulumiProjectFile struct {
	Name    string         `yaml:"name"`
	Runtime projectRuntime `yaml:"runtime"`
	Backend pulumiBackend  `yaml:"backend"`
}

// projectRuntime reads the runtime name from either spelling Pulumi accepts:
// a bare string, or a mapping with a name key and options.
type projectRuntime string

// UnmarshalYAML reads the runtime as a bare string or as a mapping's name key,
// and leaves it empty for any other node kind.
func (r *projectRuntime) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		*r = projectRuntime(node.Value)
	case yaml.DocumentNode, yaml.SequenceNode, yaml.AliasNode:
	case yaml.MappingNode:
		var mapped struct {
			Name string `yaml:"name"`
		}
		if err := node.Decode(&mapped); err != nil {
			return err
		}
		*r = projectRuntime(mapped.Name)
	}
	return nil
}

type pulumiBackend struct {
	URL string `yaml:"url"`
}

var errProjectDirRequired = errors.New("project directory must not be empty")

// GetProjectName reads the project name from the Pulumi.yaml (or Pulumi.yml)
// file in the given directory. Returns empty string and error if the file
// cannot be read or parsed, or if the name field is empty. Only missing-file
// errors are ignored (the loop tries the next candidate); permission and IO
// errors are returned with the candidate path.
func GetProjectName(projectDir string) (string, error) {
	proj, err := readProjectFile(projectDir)
	if err != nil {
		return "", err
	}
	return proj.Name, nil
}

// GetProjectRuntime reads the runtime name (for example "nodejs" or "go")
// from the project file in projectDir.
func GetProjectRuntime(projectDir string) (string, error) {
	proj, err := readProjectFile(projectDir)
	if err != nil {
		return "", err
	}
	return string(proj.Runtime), nil
}

func readProjectFile(projectDir string) (pulumiProjectFile, error) {
	if strings.TrimSpace(projectDir) == "" {
		return pulumiProjectFile{}, errProjectDirRequired
	}
	for _, name := range []string{pulumiProjectYAML, pulumiProjectYML} {
		candidate := filepath.Join(projectDir, name)
		data, err := os.ReadFile(candidate)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return pulumiProjectFile{}, fmt.Errorf("reading %s: %w", candidate, err)
		}
		var proj pulumiProjectFile
		if yamlErr := yaml.Unmarshal(data, &proj); yamlErr != nil {
			return pulumiProjectFile{}, fmt.Errorf("parsing %s: %w", candidate, yamlErr)
		}
		if proj.Name == "" {
			return pulumiProjectFile{}, fmt.Errorf("%s has no 'name' field", candidate)
		}
		return proj, nil
	}
	return pulumiProjectFile{}, fmt.Errorf("no Pulumi.yaml or Pulumi.yml found in %s", projectDir)
}

// ListStacks returns the stacks of the project at projectDir by running
// `pulumi stack ls --json`. Each entry carries the stack name and whether it is
// the current selection. A canceled context is preserved in the returned error.
func ListStacks(ctx context.Context, projectDir string) ([]StackInfo, error) {
	log := logging.FromContext(ctx)
	log.Debug().
		Ctx(ctx).
		Str("component", "pulumi").
		Str("operation", "list_stacks").
		Str("project_dir", projectDir).
		Msg("listing Pulumi stacks")

	stdout, stderr, err := getRunner().Run(ctx, projectDir, "pulumi", nil, "stack", "ls", "--json")
	if err != nil {
		// A canceled command kills the process. Wait then reports "signal: killed"
		// and does not wrap the context error, so callers would treat the kill as
		// a stack-loading failure. Preserve the cancellation when the context is done.
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("running pulumi stack ls: %w", cerr)
		}
		return nil, fmt.Errorf("running pulumi stack ls: %w: %s", err, strings.TrimSpace(string(stderr)))
	}

	var stacks []StackInfo
	if unmarshalErr := json.Unmarshal(stdout, &stacks); unmarshalErr != nil {
		return nil, fmt.Errorf("parsing pulumi stack ls output: %w", unmarshalErr)
	}
	return stacks, nil
}

// ValidateStacks reports every requested stack name that is not in available.
// A name is trimmed first, and a fully qualified reference (org/project/stack)
// matches its bare stack name, as the stack settings lookup does. The error
// wraps ErrStackNotFound and lists the available names.
func ValidateStacks(requested []string, available []StackInfo) error {
	known := make(map[string]struct{}, len(available))
	names := make([]string, 0, len(available))
	for _, stack := range available {
		known[stack.Name] = struct{}{}
		names = append(names, stack.Name)
	}
	var unknown []string
	for _, name := range requested {
		name = strings.TrimSpace(name)
		if _, ok := known[name]; ok {
			continue
		}
		if idx := strings.LastIndexAny(name, `/\`); idx >= 0 && idx < len(name)-1 {
			if _, ok := known[name[idx+1:]]; ok {
				continue
			}
		}
		unknown = append(unknown, name)
	}
	if len(unknown) == 0 {
		return nil
	}
	if len(names) == 0 {
		return fmt.Errorf("%w: %s; no stacks found in this project", ErrStackNotFound, strings.Join(unknown, ", "))
	}
	return fmt.Errorf("%w: %s (available: %s)",
		ErrStackNotFound, strings.Join(unknown, ", "), strings.Join(names, ", "))
}

// GetCurrentStack returns the name of the currently selected Pulumi stack for the project
// at projectDir by running `pulumi stack ls --json`. Returns NoCurrentStackError if no
// stack is marked current, or an error if the command fails or output cannot be parsed.
func GetCurrentStack(ctx context.Context, projectDir string) (string, error) {
	log := logging.FromContext(ctx)
	stacks, err := ListStacks(ctx, projectDir)
	if err != nil {
		return "", err
	}

	var available []string
	for _, s := range stacks {
		available = append(available, s.Name)
		if s.Current {
			log.Debug().
				Ctx(ctx).
				Str("component", "pulumi").
				Str("stack", s.Name).
				Msg("found current stack")
			return s.Name, nil
		}
	}

	return "", NoCurrentStackError(available)
}

// pulumiCmdConfig holds the configuration for running a Pulumi CLI command.
type pulumiCmdConfig struct {
	projectDir     string
	stack          string
	timeout        time.Duration
	defaultTimeout time.Duration
	args           []string
	extraEnv       []string // injected into subprocess env only, never os.Setenv
	operation      string
	logMessage     string
	wrapErr        func(string) error
}

// runPulumiCommand executes a Pulumi CLI invocation described by cfg and returns the
// command's stdout. It enforces a context deadline, emits structured logs, and maps
// stderr to a wrapped error via cfg.wrapErr when the command fails.
func runPulumiCommand(ctx context.Context, cfg pulumiCmdConfig) ([]byte, error) {
	log := logging.FromContext(ctx)

	timeout := cfg.timeout
	if timeout == 0 {
		timeout = cfg.defaultTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := append([]string{}, cfg.args...)
	if cfg.stack != "" {
		args = append(args, "--stack", cfg.stack)
	}

	log.Info().
		Ctx(ctx).
		Str("component", "pulumi").
		Str("operation", cfg.operation).
		Str("project_dir", cfg.projectDir).
		Str("stack", cfg.stack).
		Msg(cfg.logMessage)

	stdout, stderr, err := getRunner().Run(ctx, cfg.projectDir, "pulumi", cfg.extraEnv, args...)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf(
				"pulumi %s timed out after %s: %w", cfg.operation, timeout, ctx.Err(),
			)
		}
		if ctx.Err() == context.Canceled {
			return nil, fmt.Errorf("pulumi %s canceled: %w", cfg.operation, ctx.Err())
		}
		return nil, cfg.wrapErr(string(stderr))
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "pulumi").
		Int("output_bytes", len(stdout)).
		Msgf("pulumi %s completed", cfg.operation)

	return stdout, nil
}

// Preview runs `pulumi preview --json --show-sames` for the project at opts.ProjectDir and
// returns the raw JSON output bytes. Unchanged resources are listed because their current
// declaration may have moved. Errors are wrapped by PreviewError; context cancellation and
// timeout produce descriptive errors.
func Preview(ctx context.Context, opts PreviewOptions) ([]byte, error) {
	var extraEnv []string
	if opts.Passphrase != nil {
		extraEnv = []string{"PULUMI_CONFIG_PASSPHRASE=" + *opts.Passphrase}
	}
	return runPulumiCommand(ctx, pulumiCmdConfig{
		projectDir:     opts.ProjectDir,
		stack:          opts.Stack,
		timeout:        opts.Timeout,
		defaultTimeout: DefaultPreviewTimeout,
		args:           []string{"preview", "--json", "--show-sames"},
		extraEnv:       extraEnv,
		operation:      "preview",
		logMessage:     "running pulumi preview --json (this may take a moment)...",
		wrapErr:        PreviewError,
	})
}

// StackExport runs `pulumi stack export` for the project at opts.ProjectDir and returns the
// exported stack state as raw JSON bytes. Errors are wrapped by ExportError; context
// cancellation and timeout produce descriptive errors.
func StackExport(ctx context.Context, opts ExportOptions) ([]byte, error) {
	var extraEnv []string
	if opts.Passphrase != nil {
		extraEnv = []string{"PULUMI_CONFIG_PASSPHRASE=" + *opts.Passphrase}
	}
	return runPulumiCommand(ctx, pulumiCmdConfig{
		projectDir:     opts.ProjectDir,
		stack:          opts.Stack,
		timeout:        opts.Timeout,
		defaultTimeout: DefaultExportTimeout,
		args:           []string{"stack", "export"},
		extraEnv:       extraEnv,
		operation:      "stack export",
		logMessage:     "running pulumi stack export...",
		wrapErr:        ExportError,
	})
}

// Config runs `pulumi config --json` for the project at opts.ProjectDir and returns the raw
// JSON: a map from each configuration key to its value and whether it is a secret. Secret
// values stay encrypted. Errors are wrapped by ConfigError.
func Config(ctx context.Context, opts ConfigOptions) ([]byte, error) {
	return runPulumiCommand(ctx, pulumiCmdConfig{
		projectDir:     opts.ProjectDir,
		stack:          opts.Stack,
		timeout:        opts.Timeout,
		defaultTimeout: DefaultConfigTimeout,
		args:           []string{"config", "--json"},
		operation:      "config",
		logMessage:     "running pulumi config --json...",
		wrapErr:        ConfigError,
	})
}
