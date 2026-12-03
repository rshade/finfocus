package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsCredentialName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		key  string
		want bool
	}{
		{key: "api-key", want: true},
		{key: "API-KEY", want: true},
		{key: "Access-Key", want: true},
		{key: "private-key-pem", want: true},
		{key: "connection-string", want: true},
		{key: "db-password", want: true},
		{key: "log-level", want: false},
		{key: "region", want: false},
		{key: "key-name", want: false},
		{key: "access-log", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, IsCredentialName(tt.key))
		})
	}
}

func TestIsSecretSettingHyphenatedPluginKey(t *testing.T) {
	t.Parallel()
	assert.True(t, IsSecretSetting("plugins.recorder.api-key"))
}
