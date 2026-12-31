//go:build e2e_web

package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const webPolicyRules = `{"rules":[
 {"id":"require-owner","key":"Owner","severity":"mandatory","types":["aws:ec2/instance:Instance"]},
 {"id":"require-name","key":"Name","severity":"advisory","types":["aws:rds/*"]}]}`

// tagPolicyPlugins builds the real tag-policy plugin into an installed-plugin tree.
func tagPolicyPlugins(t *testing.T, root string) string {
	t.Helper()
	source := filepath.Join(root, "plugins", "tag-policy")
	tree := t.TempDir()
	dir := filepath.Join(tree, "tag-policy", "v0.1.0")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build",
		"-ldflags", "-X main.version=v0.1.0", "-o", filepath.Join(dir, "finfocus-plugin-tag-policy"), "./cmd")
	cmd.Dir = source
	output, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "build tag-policy: %s", output)
	return tree
}

// Overview loads the policy results by itself, and a failed resource opens from
// the rule table with the keyboard.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUIPolicyResults(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	rules := filepath.Join(t.TempDir(), "rules.hujson")
	require.NoError(t, os.WriteFile(rules, []byte(webPolicyRules), 0o600))
	plan := filepath.Join(f.root, "test/e2e/fixtures/web/estimate-picker-plan.json")
	state := filepath.Join(f.root, "test/e2e/fixtures/web/estimate-picker-state.json")

	s := f.start(t, plan, false, "WEB_AUTO_DETECT=true", "WEB_STATE="+state,
		"WEB_EXTRA_PLUGINS="+tagPolicyPlugins(t, f.root), "FINFOCUS_PLUGIN_TAG_POLICY_POLICY_FILE="+rules)
	page := webPage(t, browser, s, playwright.ColorSchemeDark)
	webWait(t, page, `() => document.querySelector('.policy-table')
		&& document.querySelector('.overview-table').textContent.includes('mandatory fail')`)

	assert.Contains(t, mustText(t, page, ".totals-content"), "mandatory fail")
	assert.Contains(t, mustText(t, page, ".policy-status"), "mandatory fail")
	assert.Contains(t, mustText(t, page, ".policy-table"), "require-owner")
	assert.Contains(t, mustText(t, page, ".overview-table"), "mandatory fail")
	webScreenshot(t, page, "overview-policy", true)

	require.NoError(t, page.Locator(".policy-table summary").First().Focus())
	require.NoError(t, page.Keyboard().Press("Enter"))
	require.NoError(t, page.Locator(".policy-failed button").First().Focus())
	require.NoError(t, page.Keyboard().Press("Enter"))
	webWait(t, page, `() => document.querySelector('.policy-outcomes')`)
	assert.Contains(t, mustText(t, page, ".policy-outcomes"), "missing Owner")
}

// Without a policy source Overview shows no policy section or column.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUIPolicyAbsentWithoutSource(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	plan := filepath.Join(f.root, "test/e2e/fixtures/web/estimate-picker-plan.json")
	s := f.start(t, plan, false)
	page := webPage(t, browser, s, playwright.ColorSchemeLight)
	webWait(t, page, `() => document.querySelector('.totals-content')?.textContent.includes('Projected')`)

	assert.NotContains(t, mustText(t, page, "main"), "Policy")
}
