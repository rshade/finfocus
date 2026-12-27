//go:build e2e_web

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type compareInstance struct {
	name, instanceType string
}

func writeCompareState(t *testing.T, dir, stack string, instances ...compareInstance) {
	t.Helper()
	urn := func(typ, name string) string {
		return "urn:pulumi:" + stack + "::web-fixture::" + typ + "::" + name
	}
	resources := []map[string]any{{
		"urn": urn("pulumi:pulumi:Stack", "web-fixture-"+stack), "type": "pulumi:pulumi:Stack", "custom": false,
	}}
	const instance = "aws:ec2/instance:Instance"
	for _, item := range instances {
		resources = append(resources, map[string]any{
			"urn": urn(instance, item.name), "type": instance, "custom": true, "id": stack + "-" + item.name,
			"inputs": map[string]any{"instanceType": item.instanceType},
		})
	}
	data, err := json.Marshal(map[string]any{"version": 3, "deployment": map[string]any{
		"manifest":  map[string]any{"time": "2025-06-15T10:00:00Z"},
		"resources": resources,
	}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, stack+".json"), data, 0o600))
}

// TestWebUICompareStacks (#2647): the Compare view loads the second stack on
// request and then shows what `finfocus cost compare` prints, with the selected
// stack and its one overview stream unchanged.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUICompareStacks(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	states := t.TempDir()
	writeCompareState(t, states, "dev",
		compareInstance{"small-change", "t3.micro"}, compareInstance{"web", "t3.micro"}, compareInstance{"debug", "t3.micro"})
	writeCompareState(t, states, "prod",
		compareInstance{"small-change", "t3.micro"}, compareInstance{"web", "t3.large"}, compareInstance{"standby", "t3.large"})
	plan := filepath.Join(f.root, "testdata/overview/plan-no-changes.json")
	s := f.start(t, plan, false, "WEB_STATE_ONLY=true", "WEB_STACKS=dev,prod", "WEB_STATE_DIR="+states)

	cmd := exec.Command(f.binary, "cost", "compare", "dev", "prod", "--output", "json")
	cmd.Dir = s.project
	cmd.Env = s.env
	output, err := cmd.Output()
	require.NoError(t, err)
	var want struct {
		TotalA string `json:"totalADisplay"`
		TotalB string `json:"totalBDisplay"`
		Gap    string `json:"gapDisplay"`
		Ratio  string `json:"ratioDisplay"`
		Paired []struct {
			Key   string `json:"key"`
			CostA string `json:"costADisplay"`
			CostB string `json:"costBDisplay"`
			Delta string `json:"deltaDisplay"`
			Share string `json:"shareDisplay"`
			Cum   string `json:"cumulativeShareDisplay"`
		} `json:"paired"`
	}
	require.NoError(t, json.Unmarshal(output, &want))
	require.Len(t, want.Paired, 2)

	page := webPage(t, browser, s, playwright.ColorSchemeLight)
	webWait(t, page, webOnStack("dev")+` && `+webTableHas("debug"))
	require.NoError(t, page.SetViewportSize(1280, 900))

	webTab(t, page, `a[data-route="compare"]`)
	require.NoError(t, page.Keyboard().Press("Enter"))
	webWait(t, page, `() => document.querySelector('.compare-status button')?.textContent === 'Load prod'`)
	assert.Equal(t, "idle", webStackStates(t, page)["prod"], "opening Compare starts nothing")
	webTab(t, page, ".compare-status button")
	require.NoError(t, page.Keyboard().Press("Enter"))
	webWait(t, page, `() => document.querySelector('.compare-results')?.hidden === false`)

	values, err := page.Locator(".compare-results .totals-value").AllTextContents()
	require.NoError(t, err)
	assert.Equal(t, []string{want.TotalA, want.TotalB, want.Gap, want.Ratio}, values)
	rows, err := page.Evaluate(
		`() => [...document.querySelectorAll('.compare-paired tbody tr')].map(r => [...r.children].map(c => c.textContent))`)
	require.NoError(t, err)
	wantRows := []any{}
	for _, row := range want.Paired {
		wantRows = append(wantRows, []any{row.Key, row.CostA, row.CostB, row.Delta, row.Share, row.Cum})
	}
	assert.Equal(t, wantRows, rows, "the same rows in the same order as the CLI")
	captions, err := page.Locator(".compare-wrap:not([hidden]) caption").AllTextContents()
	require.NoError(t, err)
	assert.Equal(t,
		[]string{"In both stacks, largest difference first (2)", "Only in dev (1)", "Only in prod (1)"}, captions)

	selected, err := page.Evaluate(`() => location.hash + ' ' + document.querySelector('[role="tab"][aria-selected="true"]').dataset.stack`)
	require.NoError(t, err)
	assert.Equal(t, "#/s/dev/compare dev", selected)

	for _, scheme := range []*playwright.ColorScheme{playwright.ColorSchemeLight, playwright.ColorSchemeDark} {
		require.NoError(t, page.EmulateMedia(playwright.PageEmulateMediaOptions{ColorScheme: scheme}))
		issues, contrastErr := page.Evaluate(webContrastScript)
		require.NoError(t, contrastErr)
		assert.Empty(t, issues, "contrast in %s", *scheme)
		webScreenshot(t, page, "compare-"+string(*scheme), false)
	}
	require.NoError(t, page.SetViewportSize(390, 900))
	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= window.innerWidth`)
	require.NoError(t, err)
	assert.Equal(t, true, fits, "the page never scrolls sideways")
	webScreenshot(t, page, "compare-narrow", false)
}
