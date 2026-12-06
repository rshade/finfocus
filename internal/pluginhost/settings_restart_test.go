package pluginhost_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/esc/esctest"
	"github.com/rshade/finfocus/internal/pluginhost"
)

func TestNewClient_RestartsOnceForAdvertisedDefault(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_PROJECT_DIR", t.TempDir())
	pluginhost.ResetPluginEnvDigestsForTest()
	t.Cleanup(pluginhost.ResetPluginEnvDigestsForTest)

	srv := &mockCostSourceServer{
		name: "recorder",
		pluginInfo: &pbc.GetPluginInfoResponse{
			Name:        "recorder",
			Version:     "1.0.0",
			SpecVersion: pluginsdk.SpecVersion,
			Settings: []*pbc.PluginSetting{{
				Key:          "mock_response",
				Env:          "FINFOCUS_RECORDER_MOCK_RESPONSE",
				DefaultValue: "from-default",
			}},
		},
	}
	inner, cleanup := setupMockServer(t, srv)
	t.Cleanup(cleanup)
	launcher := &recordingLauncher{inner: inner}

	client, err := pluginhost.NewClient(
		pluginhost.WithInstallName(context.Background(), "recorder"), launcher, "recorder")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	require.Len(t, launcher.envs, 2)
	assert.Empty(t, launcher.envs[0])
	assert.Equal(t, []string{"FINFOCUS_RECORDER_MOCK_RESPONSE=from-default"}, launcher.envs[1])
	assert.NotEmpty(t, client.DeliveredDigest)
	assert.Empty(t, pluginhost.PluginEnvDigest())
}

func TestNewClient_RestartRecordsReplacementSecret(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_PROJECT_DIR", t.TempDir())
	pluginhost.ResetPluginEnvDigestsForTest()
	t.Cleanup(pluginhost.ResetPluginEnvDigestsForTest)
	config.ResetPluginSecretsForTest()
	t.Cleanup(config.ResetPluginSecretsForTest)

	public := &pbc.GetPluginInfoResponse{
		Name: "recorder", Version: "1.0.0", SpecVersion: pluginsdk.SpecVersion,
		Settings: []*pbc.PluginSetting{
			{Key: "mock_response", Env: "FINFOCUS_RECORDER_MOCK_RESPONSE", DefaultValue: "from-default"},
			{Key: "dsn", Secret: false},
		},
	}
	secret := &pbc.GetPluginInfoResponse{
		Name: "recorder", Version: "1.0.0", SpecVersion: pluginsdk.SpecVersion,
		Settings: []*pbc.PluginSetting{
			{Key: "mock_response", Env: "FINFOCUS_RECORDER_MOCK_RESPONSE", DefaultValue: "from-default"},
			{Key: "dsn", Secret: true},
		},
	}
	srv := &mockCostSourceServer{name: "recorder", pluginInfoSeq: []*pbc.GetPluginInfoResponse{public, secret}}
	inner, cleanup := setupMockServer(t, srv)
	t.Cleanup(cleanup)
	launcher := &recordingLauncher{inner: inner}

	client, err := pluginhost.NewClient(
		pluginhost.WithInstallName(context.Background(), "recorder"), launcher, "recorder")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.GreaterOrEqual(t, len(launcher.envs), 2)

	cfg := &config.Config{Plugins: map[string]config.PluginConfig{
		"recorder": {Config: map[string]any{"dsn": "dsn-value"}},
	}}
	assert.Equal(t, config.RedactedValue, cfg.MaskedForDisplay().Plugins["recorder"].Config["dsn"])
}

// A process that advertises per-request credentials and then fails to announce
// its port is replaced by one that keeps the credentials in its environment.
// The catalog has to follow that replacement: the first answer can mark a key
// public, and the process that actually runs can mark it secret.
//
//nolint:paralleltest // isolatePoolConfig sets FINFOCUS_HOME and FINFOCUS_PROJECT_DIR
func TestPoolCredentials_UnprovenReplacementRecordsSecret(t *testing.T) {
	isolatePoolConfig(t)
	pluginhost.ResetPluginEnvDigestsForTest()
	t.Cleanup(pluginhost.ResetPluginEnvDigestsForTest)
	config.ResetPluginSecretsForTest()
	t.Cleanup(config.ResetPluginSecretsForTest)

	dsn := func(secret bool) *pbc.PluginSetting {
		return &pbc.PluginSetting{
			Key: "dsn", Env: "RECORDER_DSN", Secret: secret,
			Type: pbc.PluginSettingType_PLUGIN_SETTING_TYPE_STRING,
		}
	}
	launcher := &credentialLauncher{
		t:           t,
		unannounced: true,
		specs: []launchSpec{
			{settings: []*pbc.PluginSetting{dsn(false)}},
			{settings: []*pbc.PluginSetting{dsn(true)}},
		},
	}
	pool := newTestPool(t)
	client := acquire(declaredContext(t, credentialAPI(t), "a"), t, pool, launcher)
	t.Cleanup(func() { _ = client.Close() })
	require.GreaterOrEqual(t, launcher.refused, 1)

	cfg := &config.Config{Plugins: map[string]config.PluginConfig{
		poolPlugin: {Config: map[string]any{"dsn": "dsn-value"}},
	}}
	assert.Equal(t, config.RedactedValue, cfg.MaskedForDisplay().Plugins[poolPlugin].Config["dsn"])
}

func TestNewClient_ESCRestartsOnce(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_PROJECT_DIR", t.TempDir())
	pluginhost.ResetPluginEnvDigestsForTest()
	t.Cleanup(pluginhost.ResetPluginEnvDigestsForTest)

	api := esctest.New("tok", map[string]*esctest.Environment{
		"acme/billing/prod": {
			ETag: "etag-1",
			Variables: map[string]esctest.Variable{
				"FINFOCUS_RECORDER_MOCK_RESPONSE": {Value: "from-esc"},
			},
		},
	})
	t.Cleanup(api.Close)
	list := []string{"acme/billing/prod"}
	src := esc.NewSource(esc.Options{
		Global: &list,
		Getenv: func(key string) string {
			switch key {
			case "PULUMI_ACCESS_TOKEN":
				return "tok"
			case "PULUMI_BACKEND_URL":
				return api.URL
			default:
				return ""
			}
		},
		Budget: time.Second,
	})

	srv := &mockCostSourceServer{
		name: "recorder",
		pluginInfo: &pbc.GetPluginInfoResponse{
			Name:        "recorder",
			Version:     "1.0.0",
			SpecVersion: pluginsdk.SpecVersion,
			Settings: []*pbc.PluginSetting{{
				Key: "mock_response",
				Env: "FINFOCUS_RECORDER_MOCK_RESPONSE",
			}},
		},
	}
	inner, cleanup := setupMockServer(t, srv)
	t.Cleanup(cleanup)
	launcher := &recordingLauncher{inner: inner}
	ctx := esc.WithSource(pluginhost.WithInstallName(context.Background(), "recorder"), src)
	client, err := pluginhost.NewClient(ctx, launcher, "recorder")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	require.Len(t, launcher.envs, 2)
	assert.NotContains(t, launcher.envs[0], "FINFOCUS_RECORDER_MOCK_RESPONSE=from-esc")
	assert.Contains(t, launcher.envs[1], "FINFOCUS_RECORDER_MOCK_RESPONSE=from-esc")
	assert.Equal(t, 1, api.Opens("acme", "billing", "prod"))
}

type recordingLauncher struct {
	inner *grpcMockLauncher
	envs  [][]string
}

func (r *recordingLauncher) Start(
	ctx context.Context,
	path string,
	args ...string,
) (*grpc.ClientConn, func() error, error) {
	delivered, _ := pluginhost.DeliveredEnvFromContext(ctx)
	r.envs = append(r.envs, append([]string(nil), delivered.Pairs...))
	return r.inner.Start(ctx, path, args...)
}
