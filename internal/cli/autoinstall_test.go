package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/registry"
)

func TestApplyPublicInstall(t *testing.T) {
	t.Parallel()
	aws := registry.RegistryEntry{
		Name: "aws-public", SupportedProviders: []string{"aws"},
		Capabilities: []string{"cost_projection"}, AutoInstall: true,
		Aliases: []string{"finfocus-plugin-aws-public"},
	}
	azure := registry.RegistryEntry{
		Name: "azure-public", SupportedProviders: []string{"azure"},
		Capabilities: []string{"cost_projection", "cost_retrieval"}, AutoInstall: true,
	}

	t.Run("aws", func(t *testing.T) {
		t.Parallel()
		var opts registry.InstallOptions
		installed, lines := applyInstall(t, publicApply{
			providers: []string{"aws"},
			entries:   []registry.RegistryEntry{aws, azure},
			install: func(_ context.Context, name string, got registry.InstallOptions) (registry.InstallResult, error) {
				assert.Equal(t, "aws-public", name)
				opts = got
				return registry.InstallResult{Name: name, Version: "1.2.3"}, nil
			},
		})
		assert.True(t, installed)
		assert.Equal(t, []string{"Installed aws-public v1.2.3 for provider aws"}, lines)
		assert.True(t, opts.CatalogOnly)
		assert.True(t, opts.RequireChecksumFile)
		assert.True(t, opts.FallbackToLatest)
		assert.False(t, opts.SkipChecksum)
		assert.False(t, opts.AcceptMissingChecksum)
	})

	t.Run("already covered", func(t *testing.T) {
		t.Parallel()
		installed, lines := applyInstall(t, publicApply{
			providers: []string{"aws"},
			entries:   []registry.RegistryEntry{aws},
			covered:   map[string]struct{}{"aws": {}},
			install: func(context.Context, string, registry.InstallOptions) (registry.InstallResult, error) {
				t.Fatal("install must not run")
				return registry.InstallResult{}, nil
			},
		})
		assert.False(t, installed)
		assert.Empty(t, lines)
	})

	t.Run("mixed downloads once", func(t *testing.T) {
		t.Parallel()
		calls := 0
		installed, lines := applyInstall(t, publicApply{
			providers: []string{"aws", "azure"},
			entries: []registry.RegistryEntry{
				{Name: "both", SupportedProviders: []string{"aws", "azure"},
					Capabilities: []string{"cost_projection"}, AutoInstall: true},
			},
			install: func(_ context.Context, name string, _ registry.InstallOptions) (registry.InstallResult, error) {
				calls++
				return registry.InstallResult{Name: name, Version: "v9"}, nil
			},
		})
		assert.True(t, installed)
		assert.Equal(t, 1, calls)
		assert.Equal(t, []string{
			"Installed both v9 for provider aws",
			"Installed both v9 for provider azure",
		}, lines)
	})

	t.Run("ambiguous", func(t *testing.T) {
		t.Parallel()
		other := aws
		other.Name = "other-public"
		installed, lines := applyInstall(t, publicApply{
			providers: []string{"aws"},
			entries:   []registry.RegistryEntry{other, aws},
			install: func(context.Context, string, registry.InstallOptions) (registry.InstallResult, error) {
				t.Fatal("install must not run")
				return registry.InstallResult{}, nil
			},
		})
		assert.False(t, installed)
		require.Len(t, lines, 1)
		assert.Contains(t, lines[0], "aws-public, other-public")
		assert.Contains(t, lines[0], "finfocus plugin install")
	})

	t.Run("adapter skips a different plugin", func(t *testing.T) {
		t.Parallel()
		installed, lines := applyInstall(t, publicApply{
			adapter:   "azure-public",
			providers: []string{"aws"},
			entries:   []registry.RegistryEntry{aws},
			install: func(context.Context, string, registry.InstallOptions) (registry.InstallResult, error) {
				t.Fatal("install must not run")
				return registry.InstallResult{}, nil
			},
		})
		assert.False(t, installed)
		assert.Empty(t, lines)
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		installed, lines := applyInstall(t, publicApply{
			providers: []string{"aws", "azure"},
			entries: []registry.RegistryEntry{
				{Name: "both", SupportedProviders: []string{"aws", "azure"},
					Capabilities: []string{"cost_retrieval"}, AutoInstall: true},
			},
			install: func(context.Context, string, registry.InstallOptions) (registry.InstallResult, error) {
				return registry.InstallResult{}, errors.New("checksum mismatch")
			},
		})
		assert.False(t, installed)
		assert.Equal(t, []string{
			"Could not install both for provider aws: checksum mismatch",
			"Could not install both for provider azure: checksum mismatch",
		}, lines)
	})
}

func TestAutoInstallEnabledDefaultOff(t *testing.T) {
	t.Setenv(config.EnvAutoInstall, "")
	config.ResetGlobalConfigForTest()
	t.Cleanup(config.ResetGlobalConfigForTest)

	cmd := &cobra.Command{}
	on, err := autoInstallEnabled(cmd)
	require.NoError(t, err)
	assert.False(t, on)

	cmd.Flags().Bool(autoInstallFlag, false, "")
	require.NoError(t, cmd.Flags().Set(autoInstallFlag, "false"))
	t.Setenv(config.EnvAutoInstall, "true")
	on, err = autoInstallEnabled(cmd)
	require.NoError(t, err)
	assert.False(t, on, "an explicit flag off wins over the environment")
}

func TestAutoInstallRejectsBadEnv(t *testing.T) {
	t.Setenv(config.EnvAutoInstall, "yes")
	cmd := &cobra.Command{}
	err := rejectBadAutoInstall(context.Background(), cmd)
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
	assert.Contains(t, err.Error(), config.EnvAutoInstall)
}

// The plugin directory mode is process-wide through the environment, so this
// test stays sequential. It returns before any download.
func TestAutoInstallCoverageReadFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a mode 000 directory")
	}
	plugins := t.TempDir()
	require.NoError(t, os.Chmod(plugins, 0))
	t.Cleanup(func() { _ = os.Chmod(plugins, 0o700) })
	_, scanErr := registry.ScanInstalledPricingCoverage(plugins, nil)
	require.Error(t, scanErr, "the install path must fail closed before a download")

	t.Setenv("FINFOCUS_PLUGIN_DIR", plugins)
	t.Setenv(config.EnvAutoInstall, "true")
	config.ResetGlobalConfigForTest()
	t.Cleanup(config.ResetGlobalConfigForTest)

	cmd := &cobra.Command{}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	installed, err := installPublicPricingPlugins(context.Background(), cmd, "", []string{"aws"})
	require.NoError(t, err)
	assert.False(t, installed)
	assert.Contains(t, stderr.String(),
		"Could not check installed plugins, so no public pricing plugin was installed")
	assert.NotContains(t, stderr.String(), "Installed ")
}

func TestRunOverviewDelegationCopiesAutoInstallFlag(t *testing.T) {
	t.Setenv(config.EnvAutoInstall, "true")
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	root := NewRootCmd("test")
	root.SetContext(context.Background())
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	require.NoError(t, root.ParseFlags([]string{"--auto-install=false"}))

	original := runDelegatedOverview
	t.Cleanup(func() { runDelegatedOverview = original })
	var changed, value bool
	runDelegatedOverview = func(cmd *cobra.Command, _ []string) error {
		var err error
		changed, value, err = autoInstallFlagValue(cmd)
		return err
	}

	require.NoError(t, runOverviewDelegation(root, nil))
	assert.True(t, changed, "bare finfocus must see an explicit --auto-install")
	assert.False(t, value, "an explicit false wins over FINFOCUS_AUTO_INSTALL")
}

func TestExecuteOverviewRejectsBadAutoInstallBeforeTUI(t *testing.T) {
	t.Setenv(config.EnvAutoInstall, "yes")
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	entered := false
	originalInteractive := overviewIsInteractive
	originalRun := runInteractiveOverview
	t.Cleanup(func() {
		overviewIsInteractive = originalInteractive
		runInteractiveOverview = originalRun
	})
	overviewIsInteractive = func(io.Writer, overviewParams) bool { return true }
	runInteractiveOverview = func(
		context.Context, *cobra.Command, overviewParams, engine.DateRange, *auditContext, time.Time,
	) error {
		entered = true
		return errors.New("text interface started")
	}

	cmd := NewOverviewCmd()
	cmd.SetContext(context.Background())
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := executeOverview(cmd, overviewParams{output: outputFormatTable, cfg: &config.Config{}})
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
	require.ErrorContains(t, err, config.EnvAutoInstall)
	assert.False(t, entered, "a bad auto-install value does not open the text interface")
}

func TestRunWebSessionRejectsBadAutoInstall(t *testing.T) {
	t.Setenv(config.EnvAutoInstall, "yes")
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Chdir(t.TempDir())

	cmd := NewRootCmd("test")
	cmd.SetContext(context.Background())
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := runWebSession(cmd, &webFlagValues{web: true, noBrowser: true})
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
	require.ErrorContains(t, err, config.EnvAutoInstall)
}

func TestPublicInstallOptIn(t *testing.T) {
	t.Parallel()

	plain := newPlainOverviewPipelineConfig(
		&cobra.Command{}, overviewParams{output: outputFormatTable}, engine.DateRange{}, nil,
	)
	assert.True(t, plain.installPublicPlugins)
	interactive := tuiOverviewPipelineConfig(
		&cobra.Command{}, overviewParams{}, engine.DateRange{}, nil, nil,
	)
	assert.True(t, interactive.installPublicPlugins)

	stack := newWebStack(
		context.Background(), &cobra.Command{}, overviewParams{cfg: &config.Config{}},
		engine.DateRange{}, nil, nil, false,
	)
	t.Cleanup(func() {
		stack.cancel()
		stack.session.Close()
	})
	assert.True(t, stack.pipe.cfg.installPublicPlugins)
}

func TestPlanProvider(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "aws", planProvider("", "aws:ec2/instance:Instance"))
	assert.Equal(t, "aws", planProvider("aws-native", "aws-native:ec2:Instance"))
	assert.Equal(t, "azure", planProvider("", "azurerm_linux_virtual_machine"))
	assert.Empty(t, planProvider("pulumi", "pulumi:providers:aws"))
	got := providersFromDescriptors([]engine.ResourceDescriptor{{
		Provider: "aws", Type: "aws:s3/bucket:Bucket",
	}})
	assert.Equal(t, []string{"aws"}, got)
}

func TestProjectedFilterInstallsReferencedProvider(t *testing.T) {
	t.Parallel()
	inventory := []engine.ResourceDescriptor{
		{
			Provider: "aws", Type: "aws:autoscaling/group:Group", ID: "asg",
			Refs: map[string][]string{"db": {"db"}},
		},
		{Provider: "azure-native", Type: "azure-native:db:Server", ID: "db"},
		{Provider: "gcp", Type: "gcp:storage/bucket:Bucket", ID: "spare"},
	}
	filtered := []engine.ResourceDescriptor{inventory[0]}

	t.Run("referenced target", func(t *testing.T) {
		t.Parallel()
		got := projectedInstallProvidersFromCommand(t, inventory, filtered)
		assert.ElementsMatch(t, []string{"aws", "azure"}, got)
	})

	t.Run("previous target", func(t *testing.T) {
		t.Parallel()
		kept := engine.ResourceDescriptor{
			Provider: "aws", Type: "aws:ecs/service:Service", ID: "svc",
			Refs:    map[string][]string{"task": {"task-new"}},
			OldRefs: map[string][]string{"task": {"task-old"}},
		}
		plan := []engine.ResourceDescriptor{
			kept,
			{Provider: "aws", Type: "aws:ecs/taskDefinition:TaskDefinition", ID: "task-new"},
			{Provider: "azure-native", Type: "azure-native:web:AppServicePlan", ID: "task-old"},
			{Provider: "gcp", Type: "gcp:storage/bucket:Bucket", ID: "spare"},
		}
		got := projectedInstallProvidersFromCommand(t, plan, []engine.ResourceDescriptor{kept})
		assert.Contains(t, got, "azure")
		assert.NotContains(t, got, "gcp")
	})

	t.Run("unreferenced drop", func(t *testing.T) {
		t.Parallel()
		plain := append([]engine.ResourceDescriptor{}, inventory...)
		plain[0].Refs = nil
		got := projectedInstallProvidersFromCommand(t, plain, []engine.ResourceDescriptor{plain[0]})
		assert.Equal(t, []string{"aws"}, got)
	})
}

func projectedInstallProvidersFromCommand(
	t *testing.T, inventory, filtered []engine.ResourceDescriptor,
) []string {
	t.Helper()
	var got []string
	params := costProjectedParams{
		publicInstall: func(_ context.Context, _ string, providers []string) (bool, error) {
			got = append([]string(nil), providers...)
			return false, nil
		},
	}
	_, _, err := reopenProjectedPlugins(
		context.Background(), &cobra.Command{}, params, nil,
		[]*pluginhost.Client{{}}, func() {}, inventory, filtered,
	)
	require.NoError(t, err)
	return got
}

func TestPublicInstallStderr(t *testing.T) {
	t.Parallel()
	aws := registry.RegistryEntry{
		Name: "aws-public", SupportedProviders: []string{"aws"},
		Capabilities: []string{"cost_projection"}, AutoInstall: true,
	}

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		stderr := publicInstallStderr(t, publicApply{
			providers: []string{"aws"},
			entries:   []registry.RegistryEntry{aws},
			install: func(context.Context, string, registry.InstallOptions) (registry.InstallResult, error) {
				return registry.InstallResult{Name: "aws-public", Version: "1.2.3"}, nil
			},
		})
		assert.Contains(t, stderr, "Installed aws-public v1.2.3 for provider aws")
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		stderr := publicInstallStderr(t, publicApply{
			providers: []string{"aws"},
			entries:   []registry.RegistryEntry{aws},
			install: func(context.Context, string, registry.InstallOptions) (registry.InstallResult, error) {
				return registry.InstallResult{}, errors.New("checksum mismatch")
			},
		})
		assert.Contains(t, stderr, "Could not install aws-public for provider aws: checksum mismatch")
	})

	t.Run("ambiguous", func(t *testing.T) {
		t.Parallel()
		other := aws
		other.Name = "other-public"
		stderr := publicInstallStderr(t, publicApply{
			providers: []string{"aws"},
			entries:   []registry.RegistryEntry{other, aws},
			install: func(context.Context, string, registry.InstallOptions) (registry.InstallResult, error) {
				t.Fatal("install must not run")
				return registry.InstallResult{}, nil
			},
		})
		assert.Contains(t, stderr,
			"More than one public pricing plugin can price provider aws (aws-public, other-public).")
		assert.Contains(t, stderr, `Run "finfocus plugin install" to choose one.`)
	})
}

func TestPublicInstallCatalogReadStderr(t *testing.T) {
	original := loadPublicCatalog
	t.Cleanup(func() { loadPublicCatalog = original })
	loadPublicCatalog = func() ([]registry.RegistryEntry, error) {
		return nil, errors.New("catalog broke")
	}
	t.Setenv(config.EnvAutoInstall, "true")
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	config.ResetGlobalConfigForTest()
	t.Cleanup(config.ResetGlobalConfigForTest)

	cmd := &cobra.Command{}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	installed, err := installPublicPricingPlugins(context.Background(), cmd, "", []string{"aws"})
	require.NoError(t, err)
	assert.False(t, installed)
	assert.Contains(t, stderr.String(),
		"Could not read the plugin catalog, so no public pricing plugin was installed: catalog broke")
	assert.NotContains(t, stderr.String(), "Installed ")
}

func publicInstallStderr(t *testing.T, apply publicApply) string {
	t.Helper()
	cmd := &cobra.Command{}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	_, err := applyPublicInstall(context.Background(), cmd, apply)
	require.NoError(t, err)
	return stderr.String()
}

func applyInstall(t *testing.T, apply publicApply) (bool, []string) {
	t.Helper()
	var lines []string
	apply.write = func(line string) { lines = append(lines, line) }
	installed, err := applyPublicInstall(context.Background(), nil, apply)
	require.NoError(t, err)
	return installed, lines
}
