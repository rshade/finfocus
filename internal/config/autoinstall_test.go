package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveAutoInstall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		env        string
		configured bool
		changed    bool
		flag       bool
		want       bool
		wantErr    bool
	}{
		{name: "default off"},
		{name: "config on", configured: true, want: true},
		{name: "env on", env: "TRUE", want: true},
		{name: "env off beats config", env: "0", configured: true},
		{name: "flag on", changed: true, flag: true, want: true},
		{name: "flag off beats env", env: "true", changed: true},
		{name: "bad env", env: "yes", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveAutoInstall(func(string) string { return tt.env }, tt.configured, tt.changed, tt.flag)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), EnvAutoInstall)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestPluginHostAutoInstallSetGet(t *testing.T) {
	t.Parallel()
	cfg := &Config{}
	require.NoError(t, cfg.setPluginHostValue([]string{"auto_install"}, "true"))
	got, err := cfg.getPluginHostValue([]string{"auto_install"})
	require.NoError(t, err)
	assert.Equal(t, true, got)
	require.Error(t, cfg.setPluginHostValue([]string{"auto_install"}, "nope"))
	assert.Equal(t, false, defaultValue("plugin_host.auto_install"))
}
