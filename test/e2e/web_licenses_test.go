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
// one licensed database, several licensed servers, and a plain instance.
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

// The Licenses page sits in the Reports menu and is linked from the Overview
// totals. It reports zero but not missing availability, fits a phone, and opens
// a resource in Overview by keyboard.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUILicenses(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	state, plan := licensesFixture(t)
	s := f.start(t, plan, false, "WEB_AUTO_DETECT=true", "WEB_LICENSES=true", "WEB_STATE="+state)

	for _, scheme := range []*playwright.ColorScheme{playwright.ColorSchemeLight, playwright.ColorSchemeDark} {
		t.Run(string(*scheme), func(t *testing.T) {
			page := webPage(t, browser, s, scheme)
			webWait(t, page, `() => document.querySelector('.phase-checklist')?.hidden && `+
				`document.querySelector('.licenses-link a')?.textContent === '2 included licenses'`)
			webScreenshot(t, page, "licenses-overview-"+string(*scheme), false)
			webTab(t, page, ".licenses-link a")
			require.NoError(t, page.Keyboard().Press("Enter"))
			webWait(t, page, `() => location.hash === '#/licenses' && document.querySelectorAll('.license-group').length === 2`)

			assert.ElementsMatch(t, []string{"Vendor / Database / Pro", "Vendor / Server"},
				licenseTexts(t, page, ".license-group h3"))
			assert.ElementsMatch(t, []string{"webfixturecore0", "webfixtureuser4", "webalternatecore0", "webalternateuser4"},
				licenseTexts(t, page, ".license-availability tbody tr"))
			assert.Contains(t, licenseTexts(t, page, ".license-price"),
				"license USD 35.00/month  could save up to USD 30.00/month")
			names := licenseTexts(t, page, ".license-group .resource-link")
			assert.Len(t, names, licenseServerCount+1)
			assert.Contains(t, names, "licensed-db", "resources show their short name")
			assert.NotContains(t, names, "plain")

			for _, width := range []int{1440, 768, 390, 320} {
				require.NoError(t, page.SetViewportSize(width, 900))
				assertViewLayout(t, page)
				layout, err := page.Evaluate(webHeaderLayout)
				require.NoError(t, err)
				assert.Equalf(t, true, layout.(map[string]any)["reportsBesideStrip"], "Reports stays beside the links at %dpx", width)
				clipped, err := page.Evaluate(`() => [...document.querySelectorAll('.license-group .table-wrap')]
					.filter(wrap => wrap.scrollWidth > wrap.clientWidth).length`)
				require.NoError(t, err)
				assert.EqualValuesf(t, 0, clipped, "every license table fits at %dpx", width)
				webScreenshot(t, page, fmt.Sprintf("licenses-%s-%d", *scheme, width), true)
			}

			webTab(t, page, `.resource-link[data-urn$="::licensed-db"]`)
			require.NoError(t, page.Keyboard().Press("Enter"))
			webWait(t, page, `() => location.hash === '#/overview' && `+
				`document.querySelector('.detail-panel .detail-header')?.textContent.includes('licensed-db') && `+
				`document.activeElement.matches('.detail-panel h3')`)
			require.NoError(t, page.Keyboard().Press("Escape"))
			webWait(t, page, `() => document.querySelector('.detail-panel').hidden && document.activeElement.matches('#view h2')`)
			_, err := page.GoBack()
			require.NoError(t, err)
			webWait(t, page, `() => location.hash === '#/licenses' && document.querySelectorAll('.license-group').length === 2`)
		})
	}
}

// A stack with no licenses has no Overview link, and the page says so.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUILicensesNone(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	state, plan := licensesFixture(t)
	s := f.start(t, plan, false, "WEB_AUTO_DETECT=true", "WEB_STATE="+state)
	page := webPage(t, browser, s, playwright.ColorSchemeLight)
	webWait(t, page, `() => document.querySelector('.phase-checklist')?.hidden && document.querySelector('.resource-link') !== null`)
	assert.Empty(t, licenseTexts(t, page, ".licenses-link:not([hidden])"))
	webRoute(t, page, "licenses")
	webWait(t, page, `() => document.querySelector('#view').textContent.includes('No resource price in this stack includes a license.')`)
}
