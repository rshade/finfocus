package tagpolicy

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestConfigFromEnv(t *testing.T) {
	t.Parallel()
	assert.Empty(t, ConfigFromEnv(func(string) string { return "  " }))
	assert.Equal(t, "rules.hujson", ConfigFromEnv(func(string) string { return " rules.hujson " }))
}
