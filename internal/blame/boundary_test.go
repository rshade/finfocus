package blame_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBlameImportsNoPresentationOrTransport(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	output, err := exec.CommandContext(ctx, "go", "list", "-deps", "github.com/rshade/finfocus/internal/blame").
		CombinedOutput()
	require.NoError(t, err, string(output))
	dependencies := strings.Fields(string(output))
	require.Contains(t, dependencies, "github.com/rshade/finfocus/internal/blame")
	for _, forbidden := range []string{"viewmodel", "cli", "webui", "pulumicloud", "cloudhistory"} {
		assert.NotContains(t, dependencies, "github.com/rshade/finfocus/internal/"+forbidden)
	}
}
