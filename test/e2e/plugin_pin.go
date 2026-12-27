package e2e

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
)

const awsPublicPlugin = "aws-public"

// e2eHomeMarker marks a FINFOCUS_HOME that this run created and installed.
// A developer home does not have it, so a pre-set FINFOCUS_HOME is not used.
const e2eHomeMarker = ".finfocus-e2e-managed"

// awsPublicInstallSpec is the plugin install specifier for the pinned
// aws-public release. version is E2E_AWS_PUBLIC_VERSION. The Makefile is the
// only place that chooses the number; an empty value is an error.
func awsPublicInstallSpec(version string) (string, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return "", errors.New("E2E_AWS_PUBLIC_VERSION is empty; set it from the Makefile pin")
	}
	if strings.ContainsAny(version, " \t@/") {
		return "", fmt.Errorf("E2E_AWS_PUBLIC_VERSION %q is not a version", version)
	}
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return awsPublicPlugin + "@" + version, nil
}

// versionsEqual reports whether a plugin list version is the requested pin.
// plugin list reports the install directory name, which may or may not have a
// leading v (#1834).
func versionsEqual(listed, want string) bool {
	return strings.TrimPrefix(listed, "v") == strings.TrimPrefix(want, "v")
}

// setEnv returns base with each key in overrides replaced. The replacement is
// the first entry for that key, and later duplicates are dropped, because
// getenv returns the first value.
func setEnv(base []string, overrides ...string) []string {
	want := make(map[string]string, len(overrides))
	order := make([]string, 0, len(overrides))
	for _, ov := range overrides {
		key, val, ok := strings.Cut(ov, "=")
		if !ok || key == "" {
			continue
		}
		if _, seen := want[key]; !seen {
			order = append(order, key)
		}
		want[key] = val
	}
	out := make([]string, 0, len(base)+len(order))
	written := make(map[string]bool, len(want))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			out = append(out, entry)
			continue
		}
		if _, replace := want[key]; !replace {
			out = append(out, entry)
			continue
		}
		if written[key] {
			continue
		}
		out = append(out, key+"="+want[key])
		written[key] = true
	}
	for _, key := range order {
		if !written[key] {
			out = append(out, key+"="+want[key])
		}
	}
	return out
}

func parsePluginListOutput(output string) ([]PluginInfo, error) {
	start := strings.Index(output, "[")
	end := strings.LastIndex(output, "]")
	if start < 0 || end < start {
		return nil, fmt.Errorf("plugin list JSON: no array in %q", trimOutput(output))
	}
	var plugins []PluginInfo
	if err := json.Unmarshal([]byte(output[start:end+1]), &plugins); err != nil {
		return nil, fmt.Errorf("plugin list JSON: %w", err)
	}
	return plugins, nil
}

func trimOutput(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 400 {
		return s[:400] + "..."
	}
	return s
}

func pluginCLICommand(ctx context.Context, binary, home string, args ...string) *exec.Cmd {
	cmd := newCommand(ctx, binary, args...)
	if home != "" {
		cmd.Env = setEnv(os.Environ(), "FINFOCUS_HOME="+home)
	}
	return cmd
}

func runPluginCLI(ctx context.Context, binary, home string, args ...string) error {
	_, err := runPluginCLIOutput(ctx, binary, home, args...)
	return err
}

func runPluginCLIOutput(ctx context.Context, binary, home string, args ...string) (string, error) {
	cmd := pluginCLICommand(ctx, binary, home, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("finfocus %s: %w\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String(), nil
}

// pluginVersion returns the installed version of name inside home.
// home is the FINFOCUS_HOME passed to finfocus. An empty home inherits the
// process environment.
func pluginVersion(ctx context.Context, binary, home, name string) (string, bool, error) {
	out, err := runPluginCLIOutput(ctx, binary, home, "plugin", "list", "--output", "json")
	if err != nil {
		return "", false, err
	}
	plugins, err := parsePluginListOutput(out)
	if err != nil {
		return "", false, err
	}
	for _, p := range plugins {
		if p.Name == name {
			return p.Version, true, nil
		}
	}
	return "", false, nil
}

func writeManagedMarker(home, version string) error {
	return os.WriteFile(filepath.Join(home, e2eHomeMarker), []byte(version+"\n"), 0o644)
}

func managedHomeVersion(home string) (string, bool) {
	if home == "" {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(home, e2eHomeMarker))
	if err != nil {
		return "", false
	}
	version := strings.TrimSpace(string(data))
	if version == "" {
		return "", false
	}
	return version, true
}

// useExistingE2EHome reports whether home is a managed e2e home for version.
// A developer directory, including one named by FINFOCUS_HOME, is not.
func useExistingE2EHome(home, version string) bool {
	got, ok := managedHomeVersion(home)
	if !ok {
		return false
	}
	spec, err := awsPublicInstallSpec(version)
	if err != nil {
		return false
	}
	want := strings.TrimPrefix(spec, awsPublicPlugin+"@")
	return versionsEqual(got, want)
}

// RunPinnedHome installs the pinned aws-public into a temporary home, then
// runs the tests. A managed home already prepared for this version is reused
// so every test package in one `go test ./...` shares it. The caller owns
// os.Exit with the returned code.
func RunPinnedHome(run func() int) int {
	version := os.Getenv("E2E_AWS_PUBLIC_VERSION")
	if _, err := awsPublicInstallSpec(version); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: %v\n", err)
		return 1
	}
	home := os.Getenv("FINFOCUS_HOME")
	owned := !useExistingE2EHome(home, version)
	if owned {
		var err error
		home, err = os.MkdirTemp("", "finfocus-e2e-home-")
		if err != nil {
			fmt.Fprintf(os.Stderr, "e2e: %v\n", err)
			return 1
		}
		defer func() { _ = os.RemoveAll(home) }()
		if err := os.Setenv("FINFOCUS_HOME", home); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: %v\n", err)
			return 1
		}
	}
	binary := findFinFocusBinary()
	if binary == "" {
		fmt.Fprintf(os.Stderr, "e2e: finfocus binary not found - run 'make build' first\n")
		return 1
	}
	ctx := context.Background()
	if err := ensurePinnedAWSPublic(ctx, binary, home, version); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: aws-public install failed: %v\n", err)
		return 1
	}
	if err := installExtraPlugin(ctx, binary, home); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: extra plugin install failed: %v\n", err)
		return 1
	}
	return run()
}

func ensurePinnedAWSPublic(ctx context.Context, binary, home, version string) error {
	spec, err := awsPublicInstallSpec(version)
	if err != nil {
		return err
	}
	want := strings.TrimPrefix(spec, awsPublicPlugin+"@")
	got, ok, err := pluginVersion(ctx, binary, home, awsPublicPlugin)
	if err != nil {
		return err
	}
	if ok && versionsEqual(got, want) {
		fmt.Fprintf(os.Stderr, "e2e: FINFOCUS_HOME=%s\n", home)
		fmt.Fprintf(os.Stderr, "e2e: aws-public %s\n", got)
		return writeManagedMarker(home, want)
	}
	if err := installPinnedAWSPublic(ctx, binary, home, version); err != nil {
		return err
	}
	return writeManagedMarker(home, want)
}

// installPinnedAWSPublic installs aws-public at version into home and checks
// that plugin list reports that version. A failure includes the installer
// output so the run stops with the reason.
func installPinnedAWSPublic(ctx context.Context, binary, home, version string) error {
	spec, err := awsPublicInstallSpec(version)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "e2e: FINFOCUS_HOME=%s\n", home)
	fmt.Fprintf(os.Stderr, "e2e: installing %s\n", spec)
	if err := runPluginCLI(ctx, binary, home, "plugin", "install", spec, "--force"); err != nil {
		return err
	}
	got, ok, err := pluginVersion(ctx, binary, home, awsPublicPlugin)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("aws-public install reported success but plugin list has no aws-public")
	}
	want := strings.TrimPrefix(spec, awsPublicPlugin+"@")
	if !versionsEqual(got, want) {
		return fmt.Errorf("aws-public version is %s, want %s", got, want)
	}
	fmt.Fprintf(os.Stderr, "e2e: aws-public %s\n", got)
	return nil
}

// installExtraPlugin installs E2E_EXTRA_PLUGINS into home when that variable
// is set. aws-public is rejected so the Makefile pin stays the only source.
func installExtraPlugin(ctx context.Context, binary, home string) error {
	spec := strings.TrimSpace(os.Getenv("E2E_EXTRA_PLUGINS"))
	if spec == "" {
		return nil
	}
	if strings.ContainsAny(spec, " \t\n") {
		return fmt.Errorf("E2E_EXTRA_PLUGINS %q must be one plugin specifier", spec)
	}
	if spec == awsPublicPlugin || strings.HasPrefix(spec, awsPublicPlugin+"@") {
		return errors.New("aws-public comes from E2E_AWS_PUBLIC_VERSION, not -install-plugin")
	}
	fmt.Fprintf(os.Stderr, "e2e: installing %s\n", spec)
	return runPluginCLI(ctx, binary, home, "plugin", "install", spec, "--force")
}
