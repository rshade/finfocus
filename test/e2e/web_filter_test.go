//go:build e2e_web

package e2e

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every page lists the resources Overview lists for a launch filter. A type
// that only starts with the filter's type is another type.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUILaunchFilter(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	source, err := os.ReadFile(filepath.Join(f.root, "test/e2e/fixtures/web/estimate-picker-state.json"))
	require.NoError(t, err)
	var state map[string]any
	require.NoError(t, json.Unmarshal(source, &state))
	deployment, ok := state["deployment"].(map[string]any)
	require.True(t, ok)
	resources, ok := deployment["resources"].([]any)
	require.True(t, ok)
	deployment["resources"] = append(resources, map[string]any{
		"urn":  "urn:pulumi:dev::picker::aws:ec2/instance:InstanceExtra::lookalike",
		"type": "aws:ec2/instance:InstanceExtra", "custom": true, "id": "i-lookalike",
		"inputs": map[string]any{"instanceType": "t3.micro", "region": "us-east-1"},
	})
	data, err := json.Marshal(state)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	plan := filepath.Join(f.root, "test/e2e/fixtures/web/estimate-picker-plan.json")

	s := f.start(t, plan, false, "WEB_AUTO_DETECT=true", "WEB_STATE="+path,
		"WEB_FILTER=type=aws:ec2/instance:Instance")
	page := webPage(t, browser, s, playwright.ColorSchemeLight)
	for _, route := range []string{"overview", "cost", "estimate"} {
		webRoute(t, page, route)
		webWait(t, page, `() => document.querySelector('main').textContent.includes('existing')`)
		text, textErr := page.Locator("main").TextContent()
		require.NoError(t, textErr)
		assert.NotContains(t, text, "lookalike", route)
	}
	response, err := s.client.Get(s.origin + "/api/assets/export")
	require.NoError(t, err)
	defer response.Body.Close()
	var export strings.Builder
	_, err = io.Copy(&export, response.Body)
	require.NoError(t, err)
	assert.Contains(t, export.String(), "existing")
	assert.NotContains(t, export.String(), "lookalike")
}
