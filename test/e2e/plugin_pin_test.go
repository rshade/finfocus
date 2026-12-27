package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAWSPublicInstallSpec(t *testing.T) {
	t.Parallel()
	spec, err := awsPublicInstallSpec("v0.3.5")
	require.NoError(t, err)
	assert.Equal(t, "aws-public@v0.3.5", spec)

	overridden, err := awsPublicInstallSpec("0.3.0")
	require.NoError(t, err)
	assert.Equal(t, "aws-public@v0.3.0", overridden)

	_, err = awsPublicInstallSpec("  ")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "E2E_AWS_PUBLIC_VERSION")

	_, err = awsPublicInstallSpec("v0.3.5 latest")
	require.Error(t, err)
}

func TestVersionsEqualIgnoresLeadingV(t *testing.T) {
	t.Parallel()
	assert.True(t, versionsEqual("v0.3.5", "0.3.5"))
	assert.True(t, versionsEqual("0.3.5", "v0.3.5"))
	assert.False(t, versionsEqual("v0.3.0", "v0.3.5"))
	assert.False(t, versionsEqual("v0.3.5", "v0.3.50"))
}

func TestPluginNameMatchIsExact(t *testing.T) {
	t.Parallel()
	const output = "Logging to: /tmp/finfocus.log\n" +
		`[{"name":"aws-public-extra","version":"v0.3.5"},{"name":"aws-public","version":"v0.3.0"}]`
	plugins, err := parsePluginListOutput(output)
	require.NoError(t, err)
	var got PluginInfo
	var ok bool
	for _, p := range plugins {
		if p.Name == awsPublicPlugin {
			got = p
			ok = true
		}
	}
	require.True(t, ok)
	assert.Equal(t, "v0.3.0", got.Version)
	assert.False(t, versionsEqual(got.Version, "v0.3.5"))
}

func TestSetEnvReplacesFirstDuplicate(t *testing.T) {
	t.Parallel()
	got := setEnv(
		[]string{"FINFOCUS_HOME=/home/dev/.finfocus", "PATH=/usr/bin", "FINFOCUS_HOME=/tmp/other"},
		"FINFOCUS_HOME=/tmp/e2e-home",
	)
	assert.Equal(t, []string{"FINFOCUS_HOME=/tmp/e2e-home", "PATH=/usr/bin"}, got)

	added := setEnv([]string{"PATH=/usr/bin"}, "FINFOCUS_HOME=/tmp/e2e-home")
	assert.Equal(t, []string{"PATH=/usr/bin", "FINFOCUS_HOME=/tmp/e2e-home"}, added)
}

func TestPluginPinIsNotHardcoded(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("plugin_pin.go")
	require.NoError(t, err)
	assert.NotContains(t, string(src), "v0.")
	assert.Contains(t, string(src), "E2E_AWS_PUBLIC_VERSION")
}

// The script is written and executed, and the test sets the process home.
func TestInstallPinnedAWSPublic_UsesHomeAndStopsOnFailure(t *testing.T) {
	record := t.TempDir()
	script := filepath.Join(record, "finfocus")
	body := `#!/bin/sh
printf '%s\n' "$@" > "` + record + `/args"
printf '%s\n' "$FINFOCUS_HOME" > "` + record + `/home"
if [ "$1" = "plugin" ] && [ "$2" = "list" ]; then
  cat "` + record + `/list"
  exit 0
fi
if [ -f "` + record + `/fail" ]; then
  echo "release has no assets" >&2
  exit 1
fi
exit 0
`
	require.NoError(t, os.WriteFile(script, []byte(body), 0o755))
	t.Setenv("FINFOCUS_HOME", "/tmp/developer-finfocus")

	home := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(record, "fail"), []byte("1"), 0o644))
	err := installPinnedAWSPublic(context.Background(), script, home, "v0.3.5")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "release has no assets")
	args, readErr := os.ReadFile(filepath.Join(record, "args"))
	require.NoError(t, readErr)
	assert.Contains(t, string(args), "aws-public@v0.3.5")
	assert.Contains(t, string(args), "--force")
	seen, readErr := os.ReadFile(filepath.Join(record, "home"))
	require.NoError(t, readErr)
	assert.Equal(t, home, strings.TrimSpace(string(seen)))
	assert.NotEqual(t, "/tmp/developer-finfocus", strings.TrimSpace(string(seen)))

	require.NoError(t, os.Remove(filepath.Join(record, "fail")))
	require.NoError(t, os.WriteFile(filepath.Join(record, "list"),
		[]byte(`[{"name":"aws-public","version":"v0.3.0"}]`), 0o644))
	err = installPinnedAWSPublic(context.Background(), script, home, "v0.3.5")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "version is v0.3.0")
	assert.Contains(t, err.Error(), "want v0.3.5")

	require.NoError(t, os.WriteFile(filepath.Join(record, "list"),
		[]byte("Logging to: /tmp/finfocus.log\n"+`[{"name":"aws-public","version":"0.3.5"}]`), 0o644))
	require.NoError(t, installPinnedAWSPublic(context.Background(), script, home, "v0.3.5"))
}

func TestUseExistingE2EHomeRequiresMarker(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	assert.False(t, useExistingE2EHome(home, "v0.3.5"))
	assert.False(t, useExistingE2EHome("", "v0.3.5"))
	require.NoError(t, writeManagedMarker(home, "v0.3.0"))
	assert.False(t, useExistingE2EHome(home, "v0.3.5"))
	assert.True(t, useExistingE2EHome(home, "0.3.0"))
}

func TestInstallExtraPluginInstallsSpecifier(t *testing.T) {
	record := t.TempDir()
	script := filepath.Join(record, "finfocus")
	body := `#!/bin/sh
printf '%s\n' "$@" > "` + record + `/args"
exit 0
`
	require.NoError(t, os.WriteFile(script, []byte(body), 0o755))
	t.Setenv("E2E_EXTRA_PLUGINS", "github.com/rshade/finfocus-plugin-aws-costexplorer")
	require.NoError(t, installExtraPlugin(context.Background(), script, t.TempDir()))
	args, err := os.ReadFile(filepath.Join(record, "args"))
	require.NoError(t, err)
	assert.Contains(t, string(args), "github.com/rshade/finfocus-plugin-aws-costexplorer")
	assert.Contains(t, string(args), "--force")
}

func TestInstallExtraPluginRejectsAWSPublic(t *testing.T) {
	t.Setenv("E2E_EXTRA_PLUGINS", "aws-public@v0.0.1")
	err := installExtraPlugin(context.Background(), "finfocus", t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "E2E_AWS_PUBLIC_VERSION")
}
