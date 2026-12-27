//go:build e2e_web

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	longResourceURN = "urn:pulumi:dev::shared-stack-inventory::platform:network:RegionalGateway" +
		"$aws:ec2/instance:Instance::customer-facing-application-server"
	longPropertyName = "enforceSecurityGroupInboundRulesOnPrivateLinkTraffic"
	longResourceARN  = "arn:aws:ec2:us-east-1:123456789012:instance/i-0123456789abcdef0"
)

// longNamesFixture returns the state and matching no-change plan of a stack
// whose resource has the nested URN and long property names of a real one.
func longNamesFixture(t *testing.T) (string, string) {
	t.Helper()
	state, err := json.Marshal(map[string]any{"version": 3, "deployment": map[string]any{
		"resources": []map[string]any{{
			"urn": longResourceURN, "type": "aws:ec2/instance:Instance", "custom": true, "id": "i-0123456789abcdef0",
			"inputs":  map[string]any{"instanceType": "t3.micro", longPropertyName: "off"},
			"outputs": map[string]any{"instanceType": "t3.micro", longPropertyName: "off", "arn": longResourceARN},
		}},
	}})
	require.NoError(t, err)
	dir := t.TempDir()
	statePath, planPath := filepath.Join(dir, "state.json"), filepath.Join(dir, "plan.json")
	require.NoError(t, os.WriteFile(statePath, state, 0o600))
	require.NoError(t, os.WriteFile(planPath, []byte(`{"steps":[]}`), 0o600))
	return statePath, planPath
}

func assertViewLayout(t *testing.T, page playwright.Page) {
	t.Helper()
	overflow, err := page.Evaluate(`() => document.documentElement.scrollWidth - document.documentElement.clientWidth`)
	require.NoError(t, err)
	assert.EqualValues(t, 0, overflow, "only a table scrolls sideways, never the page")
	issues, err := page.Evaluate(webContrastScript)
	require.NoError(t, err)
	assert.Empty(t, issues)
}

// scrollerFits reports whether the view's table fits its scroller.
func scrollerFits(t *testing.T, page playwright.Page) bool {
	t.Helper()
	fits, err := page.Evaluate(`() => {
		const wrap = document.querySelector('#view .table-wrap');
		return wrap.scrollWidth <= wrap.clientWidth;
	}`)
	require.NoError(t, err)
	return fits.(bool)
}

const (
	costSettled = `() => document.querySelector('.cost-table')?.getAttribute('aria-busy') === 'false' && ` +
		`document.querySelector('.cost-table tbody tr') !== null`
	estimateSettled = `() => document.querySelector('.estimate-table')?.getAttribute('aria-busy') === 'false' && ` +
		`document.querySelector('.estimate-input') !== null`
)

// Long resource and property names stay readable: Cost keeps its trailing
// columns in view, only tables scroll sideways, and the scroller takes focus.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUILongNamesLayout(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	state, plan := longNamesFixture(t)
	s := f.start(t, plan, false, "WEB_AUTO_DETECT=true", "WEB_STATE="+state)

	for _, scheme := range []*playwright.ColorScheme{playwright.ColorSchemeLight, playwright.ColorSchemeDark} {
		page := webPage(t, browser, s, scheme)
		t.Run("cost_"+string(*scheme), func(t *testing.T) { assertCostLayout(t, page) })
		t.Run("estimate_"+string(*scheme), func(t *testing.T) { assertEstimateLayout(t, page) })
	}
}

func assertCostLayout(t *testing.T, page playwright.Page) {
	t.Helper()
	require.NoError(t, page.SetViewportSize(1440, 900))
	webRoute(t, page, "cost")
	webWait(t, page, costSettled)
	assert.Equal(t, longResourceURN, mustText(t, page, ".cost-table .detail-button"), "the label is the full identity")
	for _, width := range []int{1440, 1024, 768} {
		require.NoError(t, page.SetViewportSize(width, 900))
		assert.Truef(t, scrollerFits(t, page), "every Cost column is in view at %dpx", width)
		assertViewLayout(t, page)
	}

	require.NoError(t, page.SetViewportSize(390, 900))
	assertViewLayout(t, page)
	assert.False(t, scrollerFits(t, page), "a phone scrolls the table")
	webTab(t, page, "#view .table-wrap")
	require.NoError(t, page.Keyboard().Press("ArrowRight"))
	webWait(t, page, `() => document.querySelector('#view .table-wrap').scrollLeft > 0`)
	require.NoError(t, page.Keyboard().Press("Tab"))
	webTab(t, page, ".cost-table .detail-button")

	assertPeriodStaysOnOneLine(t, page)

	require.NoError(t, page.SetViewportSize(1440, 900))
	webType(t, page, "#cost-filter", "matches-nothing")
	require.NoError(t, page.Keyboard().Press("Enter"))
	webWait(t, page, `() => document.querySelector('.cost-table tbody')?.textContent === 'No actual costs match these filters.'`)
	assert.True(t, scrollerFits(t, page))
	assertViewLayout(t, page)
}

// assertPeriodStaysOnOneLine groups by day and gives the row the provider list
// of a multi-cloud stack, which competes with the period for width.
func assertPeriodStaysOnOneLine(t *testing.T, page playwright.Page) {
	t.Helper()
	_, err := page.Locator("#cost-group").SelectOption(playwright.SelectOptionValues{Values: &[]string{"daily"}})
	require.NoError(t, err)
	webWait(t, page, `() => /^\d{4}-\d{2}-\d{2}/.test(document.querySelector('.cost-table tbody td span')?.textContent ?? '')`)
	lines, err := page.Evaluate(`() => {
		const [period, providers] = document.querySelectorAll('.cost-table tbody td');
		providers.textContent = 'aws: $1234.56, azure-native: $1234.56, gcp: $1234.56, kubernetes: $1234.56, '.repeat(3);
		return period.querySelector('span').getClientRects().length;
	}`)
	require.NoError(t, err)
	assert.EqualValues(t, 1, lines, "a period does not wrap")
	_, err = page.Locator("#cost-group").SelectOption(playwright.SelectOptionValues{Values: &[]string{""}})
	require.NoError(t, err)
	webWait(t, page, `() => document.querySelector('.cost-table .detail-button') !== null`)
}

func assertEstimateLayout(t *testing.T, page playwright.Page) {
	t.Helper()
	webRoute(t, page, "estimate")
	webWait(t, page, estimateSettled)
	require.NoError(t, page.Locator("#estimate-show-advanced").Check())
	assert.Equal(t, longResourceARN, mustText(t, page, ".estimate-details dd:first-of-type"))
	_, err := page.Locator(".estimate-pricing pre").First().Evaluate(
		`pre => { pre.textContent = 'Assumptions:\n  - ' + 'unbroken'.repeat(40); }`, nil)
	require.NoError(t, err)
	for _, width := range []int{1440, 1024, 800, 390} {
		require.NoError(t, page.SetViewportSize(width, 900))
		assertViewLayout(t, page)
		split, err := page.Evaluate(`name => {
			const cell = [...document.querySelectorAll('.estimate-table tbody th')].find(th => th.textContent === name);
			return [...cell.childNodes].filter(n => n.nodeType === Node.TEXT_NODE).filter(n => {
				const range = document.createRange();
				range.selectNodeContents(n);
				return range.getClientRects().length > 1;
			}).map(n => n.data);
		}`, longPropertyName)
		require.NoError(t, err)
		assert.Emptyf(t, split, "no word of %s is split across lines at %dpx", longPropertyName, width)
	}
	stacked, err := page.Evaluate(`() => {
		const key = document.querySelector('.estimate-details dt').getBoundingClientRect();
		const value = document.querySelector('.estimate-details dd').getBoundingClientRect();
		return value.top >= key.bottom && value.left === key.left;
	}`)
	require.NoError(t, err)
	assert.Equal(t, true, stacked, "a phone puts each metadata value under its key")
}
