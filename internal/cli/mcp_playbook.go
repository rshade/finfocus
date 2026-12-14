package cli

import (
	_ "embed"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"
)

// implementRecommendationsPlaybook is the workflow the MCP resource serves.
// agent-skills/implement-recommendations/references/playbook.md is a byte
// copy, held equal by a test.
//
//go:embed playbooks/implement-recommendations.md
var implementRecommendationsPlaybook string

const (
	implementRecommendationsPrompt      = "implement-recommendations"
	implementRecommendationsResourceURI = "finfocus://skills/implement-recommendations"

	// mcpInstructions is the initialize instructions string on every MCP entry
	// point (mcpOptions).
	mcpInstructions = "FinFocus prices Pulumi and Terraform infrastructure through plugins. " +
		"Read costs and recommendations from its JSON tools; never estimate a price by hand. " +
		"To apply cost recommendations to a Pulumi program, use the " + implementRecommendationsPrompt +
		" prompt, or read the playbook at " + implementRecommendationsResourceURI +
		" and follow it. It fetches recommendations with the finfocus-cost-recommendations tool, " +
		"edits only the declaration each recommendation's location names, asks before replacements, " +
		"deletes, and stateful resources, and verifies with a preview. " +
		"Never run pulumi up, never dismiss or snooze a recommendation, and never commit."

	implementRecommendationsTemplate = `Apply FinFocus cost recommendations to this Pulumi program.

Read the resource ` + implementRecommendationsResourceURI + ` and follow its steps in order.

Arguments (an empty value means not set):
- plan_path: {{plan_path}}
- min_monthly_savings: {{min_monthly_savings}}
- action: {{action}}
- limit: {{limit}}

Never run pulumi up, never dismiss or snooze a recommendation, and never commit.
Ask before any replacement, delete, or edit to a stateful resource.`
)

// declareImplementRecommendations declares the implement-recommendations
// prompt and its playbook resource on the cost recommendations command. A
// rejected declaration is discarded, as for ax.DeclareFlagEnum, so it cannot
// stop the CLI; mcp_playbook_test.go fails on one.
func declareImplementRecommendations(cmd *cobra.Command) {
	_ = ax.DeclarePrompt(cmd, implementRecommendationsPromptDecl())
	_ = ax.DeclareResource(cmd, implementRecommendationsResourceDecl())
}

func implementRecommendationsPromptDecl() ax.Prompt {
	return ax.Prompt{
		Name:  implementRecommendationsPrompt,
		Title: "Implement cost recommendations",
		Description: "Apply FinFocus cost recommendations to this Pulumi program: locate each resource, " +
			"classify the change with a preview, ask before risky edits, and verify the savings.",
		Arguments: []ax.PromptArgument{
			{Name: "plan_path", Description: "Saved `pulumi preview --json` file; empty reads the current project."},
			{
				Name:        "min_monthly_savings",
				Description: "Skip recommendations whose estimated_savings is below this monthly amount.",
			},
			{
				Name:        "action",
				Description: "Comma-separated action types for --filter action=, for example RIGHTSIZE,MODIFY.",
			},
			{Name: "limit", Description: "Most recommendations to work through, highest savings first."},
		},
		Template: implementRecommendationsTemplate,
	}
}

func implementRecommendationsResourceDecl() ax.Resource {
	return ax.Resource{
		URI:         implementRecommendationsResourceURI,
		Name:        "implement-recommendations-playbook",
		Title:       "Implement recommendations playbook",
		Description: "Steps and rules for applying FinFocus cost recommendations to Pulumi code.",
		MIMEType:    "text/markdown",
		Content:     implementRecommendationsPlaybook,
	}
}
