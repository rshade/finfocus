//go:build e2e_web

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const licenseServerCount = 9

// licensesFixture returns the state and matching no-change plan of a stack with
// one licensed database, enough licensed servers to collapse, and a plain one.
func licensesFixture(t *testing.T) (string, string) {
	t.Helper()
	names := []string{"licensed-db", "plain"}
	for i := range licenseServerCount {
		names = append(names, fmt.Sprintf("licensed-server-%d", i))
	}
	resources := make([]map[string]any, 0, len(names))
	for _, name := range names {
		resources = append(resources, map[string]any{
			"urn":  "urn:pulumi:dev::shared-stack-inventory::platform:database:Cluster$aws:ec2/instance:Instance::" + name,
			"type": "aws:ec2/instance:Instance", "custom": true, "id": "i-" + name,
			"inputs": map[string]any{"instanceType": "t3.micro", "region": "us-east-1"},
		})
	}
	state, err := json.Marshal(map[string]any{"version": 3, "deployment": map[string]any{"resources": resources}})
	require.NoError(t, err)
	dir := t.TempDir()
	statePath, planPath := filepath.Join(dir, "state.json"), filepath.Join(dir, "plan.json")
	require.NoError(t, os.WriteFile(statePath, state, 0o600))
	require.NoError(t, os.WriteFile(planPath, []byte(`{"steps":[]}`), 0o600))
	return statePath, planPath
}

func licenseTexts(t *testing.T, page playwright.Page, selector string) []string {
	t.Helper()
	texts, err := page.Locator(selector).AllTextContents()
	require.NoError(t, err)
	return texts
}

// The license panel covers the whole stack whatever the table shows, reports
// zero but not missing availability, and works by keyboard at phone width.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUIOverviewLicenses(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	state, plan := licensesFixture(t)
	s := f.start(t, plan, false, "WEB_AUTO_DETECT=true", "WEB_LICENSES=true", "WEB_STATE="+state)

	for _, scheme := range []*playwright.ColorScheme{playwright.ColorSchemeLight, playwright.ColorSchemeDark} {
		t.Run(string(*scheme), func(t *testing.T) {
			page := webPage(t, browser, s, scheme)
			webWait(t, page, `() => document.querySelector('.phase-checklist')?.hidden && `+
				`document.querySelectorAll('.license-available li').length === 4`)

			assert.ElementsMatch(t, []string{"Vendor / Database / Pro", "Vendor / Server"},
				licenseTexts(t, page, ".license-name"))
			assert.ElementsMatch(t, []string{
				"webfixture reports 0 available (core)", "webfixture reports 4 available (user)",
				"webalternate reports 0 available (core)", "webalternate reports 4 available (user)",
			}, licenseTexts(t, page, ".license-available li"))
			assert.Contains(t, licenseTexts(t, page, ".license-table td"),
				"license USD 35.00/month  could save up to USD 30.00/month")
			assert.Equal(t, fmt.Sprintf("%d resources", licenseServerCount), mustText(t, page, ".license-resources summary"))

			webType(t, page, "#overview-filter", "plain")
			webWait(t, page, `() => document.querySelectorAll('.resource-link').length === 1`)
			assert.Len(t, licenseTexts(t, page, ".license-resource"), licenseServerCount+1, "the filter leaves the panel alone")

			for _, width := range []int{1440, 768, 390, 320} {
				require.NoError(t, page.SetViewportSize(width, 900))
				assertViewLayout(t, page)
				clipped, err := page.Evaluate(`() => {
					const panel = document.querySelector('.license-panel');
					return panel.scrollWidth > panel.clientWidth;
				}`)
				require.NoError(t, err)
				assert.Equalf(t, false, clipped, "the panel fits at %dpx", width)
				webScreenshot(t, page, fmt.Sprintf("licenses-%s-%d", *scheme, width), true)
			}

			webTab(t, page, ".license-resources summary")
			require.NoError(t, page.Keyboard().Press("Enter"))
			webWait(t, page, `() => document.querySelector('.license-resources').open`)
			assertViewLayout(t, page)

			require.NoError(t, page.Keyboard().Press("Tab"))
			require.NoError(t, page.Keyboard().Press("Enter"))
			webWait(t, page, `() => document.querySelector('.detail-panel .detail-header') !== null`)
			require.NoError(t, page.Keyboard().Press("Escape"))
			webWait(t, page, `() => document.activeElement.matches('.license-resources .license-resource')`)

			// Collapsing the list hides the button that opened the detail.
			require.NoError(t, page.Keyboard().Press("Enter"))
			webWait(t, page, `() => document.querySelector('.detail-panel .detail-header') !== null`)
			require.NoError(t, page.Locator(".license-resources summary").Click())
			webWait(t, page, `() => !document.querySelector('.license-resources').open`)
			require.NoError(t, page.Keyboard().Press("Escape"))
			webWait(t, page, `() => document.activeElement.matches('.license-resources[open] .license-resource')`)
		})
	}
}
