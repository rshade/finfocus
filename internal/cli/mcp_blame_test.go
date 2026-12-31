package cli_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
)

// The call itself runs in test/integration/mcp_blame_test.go, which has the
// built binary and a plugin.
func TestCostBlameToolSchema(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	result := axtest.Run(context.Background(), t, cli.NewRootCmd("test"), []string{"__schema", "--as=mcp"})
	require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
	type tool struct {
		Name        string `json:"name"`
		InputSchema struct {
			Properties map[string]any `json:"properties"`
		} `json:"inputSchema"`
		Annotations struct {
			ReadOnlyHint bool `json:"readOnlyHint"`
		} `json:"annotations"`
	}
	var schema struct {
		Tools []tool `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(result.Stdout, &schema))
	index := slices.IndexFunc(schema.Tools, func(item tool) bool { return item.Name == "finfocus-cost-blame" })
	require.GreaterOrEqual(t, index, 0)
	blame := schema.Tools[index]
	assert.True(t, blame.Annotations.ReadOnlyHint)
	for _, name := range []string{
		"from", "to", "direction", "urn", "correlation-window", "min-delta", "pulumi-state", "filter", "adapter",
	} {
		assert.Contains(t, blame.InputSchema.Properties, name)
	}
}
