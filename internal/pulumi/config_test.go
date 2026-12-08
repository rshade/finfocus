package pulumi

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfig_RunsConfigJSONForTheStack(t *testing.T) { //nolint:paralleltest // swaps the package runner
	m := &mockRunner{stdout: []byte(`{"aws:region":{"value":"us-east-1","secret":false}}`)}
	withMockRunner(t, m)

	out, err := Config(context.Background(), ConfigOptions{ProjectDir: "/proj", Stack: "dev"})
	require.NoError(t, err)

	assert.JSONEq(t, `{"aws:region":{"value":"us-east-1","secret":false}}`, string(out))
	assert.Equal(t, "/proj", m.lastDir)
	assert.Equal(t, []string{"config", "--json", "--stack", "dev"}, m.lastArgs)
}

func TestConfig_WrapsFailure(t *testing.T) { //nolint:paralleltest // swaps the package runner
	withMockRunner(t, &mockRunner{stderr: []byte("error: no stack selected\n"), err: errors.New("exit status 255")})

	_, err := Config(context.Background(), ConfigOptions{ProjectDir: "/proj"})
	require.ErrorIs(t, err, ErrConfigFailed)
	assert.Contains(t, err.Error(), "no stack selected")
}
