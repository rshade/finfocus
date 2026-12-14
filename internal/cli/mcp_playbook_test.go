package cli

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not parallel: it sets the process environment (t.Setenv) and builds a root command.
func TestImplementRecommendationsSchema(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	result := axtest.Run(context.Background(), t, NewRootCmd("test"), []string{"__schema", "--as=mcp"})
	require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)

	var schema ax.MCPSchema
	require.NoError(t, json.Unmarshal(result.Stdout, &schema))

	require.Len(t, schema.Prompts, 1)
	prompt := schema.Prompts[0]
	assert.Equal(t, implementRecommendationsPrompt, prompt.Name)
	assert.Equal(t, "Implement cost recommendations", prompt.Title)
	names := make([]string, 0, len(prompt.Arguments))
	for _, arg := range prompt.Arguments {
		assert.Falsef(t, arg.Required, "%s is optional", arg.Name)
		assert.NotEmpty(t, arg.Description, arg.Name)
		names = append(names, arg.Name)
	}
	assert.Equal(t, []string{"plan_path", "min_monthly_savings", "action", "limit"}, names)

	require.Len(t, schema.Resources, 1)
	resource := schema.Resources[0]
	assert.Equal(t, implementRecommendationsResourceURI, resource.URI)
	assert.Equal(t, "implement-recommendations-playbook", resource.Name)
	assert.Equal(t, "text/markdown", resource.MIMEType)
}

func TestImplementRecommendationsDeclarationsAreValid(t *testing.T) {
	t.Parallel()

	require.NoError(t, ax.DeclarePrompt(&cobra.Command{Use: "x"}, implementRecommendationsPromptDecl()),
		"the prompt passes ax-go validation, including its placeholders")
	resource := implementRecommendationsResourceDecl()
	require.NoError(t, ax.DeclareResource(&cobra.Command{Use: "x"}, resource))
	assert.Equal(t, implementRecommendationsPlaybook, resource.Content, "the resource serves the embedded playbook")
	assert.NotEmpty(t, implementRecommendationsPlaybook)
}

func TestImplementRecommendationsTemplate(t *testing.T) {
	t.Parallel()

	assert.Less(t, len(implementRecommendationsTemplate), 2048, "spec FR-008 keeps the template under 2 KiB")
	assert.Contains(t, implementRecommendationsTemplate, implementRecommendationsResourceURI)

	placeholders := regexp.MustCompile(`\{\{\s*([^}]*?)\s*\}\}`).
		FindAllStringSubmatch(implementRecommendationsTemplate, -1)
	got := make([]string, 0, len(placeholders))
	for _, match := range placeholders {
		got = append(got, match[1])
	}
	assert.Equal(t, []string{"plan_path", "min_monthly_savings", "action", "limit"}, got)
}

func TestMCPInstructions(t *testing.T) {
	t.Parallel()

	assert.Less(t, len(mcpInstructions), 8*1024, "ax-go caps instructions at 8 KiB")
	for _, want := range []string{
		implementRecommendationsPrompt, implementRecommendationsResourceURI, "finfocus-cost-recommendations",
	} {
		assert.Contains(t, mcpInstructions, want)
	}
	assert.Len(t, mcpOptions("v1.2.3"), 2, "version and instructions")
}
