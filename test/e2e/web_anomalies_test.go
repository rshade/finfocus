//go:build e2e_web

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type cliAnomalies struct {
	Considered int `json:"considered"`
	Anomalies  []struct {
		Resource string `json:"resource"`
		Type     string `json:"type"`
		Currency string `json:"currency"`
	} `json:"anomalies"`
}

// driftFixture returns a deployed state holding the fixture instance and a
// preview with no steps, so the instance stays an active resource with both
// actual and projected cost.
func driftFixture(t *testing.T, root string) (state, plan string) {
	t.Helper()
	state = deployedState(t, filepath.Join(root, "testdata/simple-plan.json"))
	plan = filepath.Join(t.TempDir(), "empty-plan.json")
	require.NoError(t, os.WriteFile(plan, []byte(`{"steps":[]}`), 0o600))
	return state, plan
}

func anomaliesLoaded(t *testing.T, page playwright.Page) {
	t.Helper()
	webWait(
		t,
		page,
		`() => document.querySelector('.anomalies-table')?.getAttribute('aria-busy') === 'false' && `+
			`!/^Waiting for stack data/.test(document.querySelector('#view [role=status]')?.textContent ?? '')`,
	)
}

func assertAnomaliesLayout(t *testing.T, page playwright.Page) {
	t.Helper()
	overflow, err := page.Evaluate(`() => document.documentElement.scrollWidth > window.innerWidth`)
	require.NoError(t, err)
	assert.Equal(t, false, overflow, "anomalies view fits the viewport")
	issues, err := page.Evaluate(webContrastScript)
	require.NoError(t, err)
	assert.Empty(t, issues)
}

// The Anomalies page lists the same resources as `finfocus cost anomalies`
// for the same state and window, reached from the header by keyboard. Drift
// compares actual spend with deployed resources, so both run state-only.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUIAnomalies(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	state, plan := driftFixture(t, f.root)
	s := f.start(t, plan, false, "WEB_STATE_ONLY=true", "WEB_STATE="+state)

	var want cliAnomalies
	out := f.cli(t, s, "cost", "anomalies", "--pulumi-state", state,
		"--from", "2026-10-01", "--to", "2026-10-07", "--output", "json")
	require.NoError(t, json.Unmarshal(out, &want))
	require.NotEmpty(t, want.Anomalies, "the fixture prices half a month of spend over six days, which drifts")

	for _, scheme := range []*playwright.ColorScheme{playwright.ColorSchemeLight, playwright.ColorSchemeDark} {
		page := webPage(t, browser, s, scheme)
		webWait(t, page, `() => document.querySelector('.overview-table tbody tr') !== null`)
		webRoute(t, page, "anomalies")
		for _, width := range []int{1280, 390} {
			require.NoError(t, page.SetViewportSize(width, 900))
			name := string(*scheme) + "-" + strconv.Itoa(width)
			anomaliesLoaded(t, page)

			heading, err := page.Locator("#view h2").TextContent()
			require.NoError(t, err)
			assert.Equal(t, "Anomalies", heading)

			headers, err := page.Locator(".anomalies-table thead th").AllTextContents()
			require.NoError(t, err)
			assert.Equal(t,
				[]string{"Resource", "Type", "Period", "Baseline", "Observed", "Deviation", "Drift %", "Currency"},
				headers)

			resources, err := page.Locator(".anomalies-table tbody tr td:first-child").AllTextContents()
			require.NoError(t, err)
			wantResources := make([]string, 0, len(want.Anomalies))
			for _, a := range want.Anomalies {
				wantResources = append(wantResources, a.Resource)
			}
			assert.Equal(t, wantResources, resources, "the page lists the CLI's anomalies in the CLI's order")

			status, err := page.Locator("#view [role=status]").First().TextContent()
			require.NoError(t, err)
			assert.Equal(t, strconv.Itoa(len(want.Anomalies))+" of "+strconv.Itoa(want.Considered)+" resources",
				strings.TrimSpace(status))

			amounts, err := page.Locator(".anomalies-table tbody tr:first-child td.col-num").AllTextContents()
			require.NoError(t, err)
			require.Len(t, amounts, 4)
			assert.Regexp(t, `^\$[\d,]+\.\d{2}$`, amounts[0])
			assert.Regexp(t, `^[+-]\$[\d,]+\.\d{2}$`, amounts[2])
			assert.Regexp(t, `^[+-]\d+\.\d%$`, amounts[3])

			assertAnomaliesLayout(t, page)
			webScreenshot(t, page, "anomalies-"+name, true)
		}
	}
}

// The scrollable table region takes keyboard focus, so a narrow viewport can
// still be scrolled without a pointer.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUIAnomaliesKeyboardScroll(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	state, plan := driftFixture(t, f.root)
	s := f.start(t, plan, false, "WEB_STATE_ONLY=true", "WEB_STATE="+state)
	page := webPage(t, browser, s, playwright.ColorSchemeLight)
	webWait(t, page, `() => document.querySelector('.overview-table tbody tr') !== null`)
	webRoute(t, page, "anomalies")
	anomaliesLoaded(t, page)

	webTab(t, page, "#view .table-wrap")
}

// With nothing drifting, the page says so and still reports how many
// resources were considered.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUIAnomaliesEmptyState(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	plan := filepath.Join(f.root, "testdata/simple-plan.json")
	s := f.start(t, plan, false)
	page := webPage(t, browser, s, playwright.ColorSchemeLight)
	webWait(t, page, `() => document.querySelector('.overview-table tbody tr') !== null`)
	webRoute(t, page, "anomalies")
	anomaliesLoaded(t, page)

	status, err := page.Locator("#view [role=status]").First().TextContent()
	require.NoError(t, err)
	assert.Equal(t, "No anomalies found (0 of 1 resources).", strings.TrimSpace(status))
	hidden, err := page.Evaluate(`() => document.querySelector('.anomalies-table').closest('.table-wrap').hidden`)
	require.NoError(t, err)
	assert.Equal(t, true, hidden)
	assertAnomaliesLayout(t, page)
	webScreenshot(t, page, "anomalies-empty", true)
}

// vendorAnomaliesPayload is a layout-only stub used by TestWebUIAnomaliesVendorLayout
// because no local E2E fixture plugin emits ANOMALY recommendations.
// TestWebUIAnomalies covers the unstubbed real backend path.
const vendorAnomaliesPayload = `{
  "considered": 12,
  "summary": "4 of 12 resources",
  "status": "4 of 12 resources. Vendor anomalies unavailable: a plugin's recommendations call failed. Skipped 1 vendor anomaly without anomaly detail.",
  "showMethod": true,
  "notes": [
    "Vendor anomalies unavailable: a plugin's recommendations call failed.",
    "Skipped 1 vendor anomaly without anomaly detail."
  ],
  "anomalies": [
    {
      "resource": "urn:pulumi:prod::app::aws:ec2/instance:Instance::api",
      "type": "aws:ec2/instance:Instance",
      "period": {"start": "2026-10-01T00:00:00Z", "end": "2026-10-15T00:00:00Z"},
      "baseline": 240,
      "observed": 480,
      "deviation": 240,
      "percentDrift": 100,
      "severity": "warning",
      "method": "drift",
      "currency": "USD",
      "display": {
        "baseline": "$240.00",
        "observed": "$480.00",
        "deviation": "+$240.00",
        "drift": "+100.0%",
        "period": "Oct 1 – Oct 15, 2026",
        "method": "drift"
      }
    },
    {
      "resource": "urn:pulumi:prod::app::aws:rds/instance:Instance::orders-db",
      "type": "aws:rds/instance:Instance",
      "period": {"start": "2026-10-14T00:00:00Z", "end": "2026-10-15T00:00:00Z"},
      "baseline": 50,
      "observed": 190,
      "deviation": 140,
      "percentDrift": 280,
      "severity": "warning",
      "method": "robust-median",
      "currency": "USD",
      "alsoFlagged": [
        {
          "resource": "urn:pulumi:prod::app::aws:rds/instance:Instance::orders-db",
          "type": "aws:rds/instance:Instance",
          "period": {"start": "2026-10-13T00:00:00Z", "end": "2026-10-15T00:00:00Z"},
          "baseline": 55,
          "observed": 180,
          "deviation": 125,
          "severity": "warning",
          "method": "vendor",
          "currency": "USD",
          "source": "flexera"
        }
      ],
      "display": {
        "baseline": "$50.00",
        "observed": "$190.00",
        "deviation": "+$140.00",
        "drift": "+280.0%",
        "period": "Oct 14 – Oct 15, 2026",
        "method": "robust-median +vendor"
      }
    },
    {
      "resource": "urn:pulumi:prod::app::aws:s3/bucket:Bucket::logs-archive",
      "type": "aws:s3/bucket:Bucket",
      "period": {"start": "2026-12-01T00:00:00Z", "end": "2026-12-16T00:00:00Z"},
      "baseline": 0,
      "observed": 120,
      "deviation": 120,
      "severity": "warning",
      "method": "vendor",
      "currency": "USD",
      "source": "flexera",
      "vendor": {"ongoing": true},
      "display": {
        "baseline": "$0.00",
        "observed": "$120.00",
        "deviation": "+$120.00",
        "drift": "n/a",
        "period": "Dec 1, 2026 – ongoing",
        "method": "vendor (flexera)"
      }
    },
    {
      "resource": "urn:pulumi:prod::app::aws:eks/cluster:Cluster::core",
      "type": "aws:eks/cluster:Cluster",
      "period": {"start": "2026-12-10T00:00:00Z", "end": "2026-12-14T00:00:00Z"},
      "baseline": 300,
      "observed": 395,
      "deviation": 95,
      "percentDrift": 31.7,
      "severity": "warning",
      "method": "vendor",
      "currency": "USD",
      "source": "aws-ce",
      "alsoFlagged": [
        {
          "resource": "urn:pulumi:prod::app::aws:eks/cluster:Cluster::core",
          "type": "aws:eks/cluster:Cluster",
          "period": {"start": "2026-12-11T00:00:00Z", "end": "2026-12-14T00:00:00Z"},
          "baseline": 300,
          "observed": 360,
          "deviation": 60,
          "severity": "warning",
          "method": "vendor",
          "currency": "USD",
          "source": "flexera"
        }
      ],
      "display": {
        "baseline": "$300.00",
        "observed": "$395.00",
        "deviation": "+$95.00",
        "drift": "+31.7%",
        "period": "Dec 10 – Dec 14, 2026",
        "method": "vendor (aws-ce) +vendor"
      }
    }
  ],
  "outsideStack": [
    {
      "resource": "",
      "type": "",
      "period": {"start": "2026-12-05T00:00:00Z", "end": "2026-12-07T00:00:00Z"},
      "baseline": 900,
      "observed": 1500,
      "deviation": 600,
      "percentDrift": 66.7,
      "severity": "warning",
      "method": "vendor",
      "currency": "USD",
      "source": "flexera",
      "scope": "outside-stack",
      "display": {
        "baseline": "$900.00",
        "observed": "$1,500.00",
        "deviation": "+$600.00",
        "drift": "+66.7%",
        "period": "Dec 5 – Dec 7, 2026",
        "method": "vendor (flexera)",
        "scope": "account=123456789012 availability_zone=us-east-1a billing_entity=aws cost_center=platform-core environment=production operation=RunInstances region=us-east-1 service=AmazonEC2 team=infrastructure usage_type=USW2-BoxUsage:m5.4xlarge"
      }
    },
    {
      "resource": "i-0abc1234def567890",
      "type": "aws:ec2/instance:Instance",
      "period": {"start": "2026-12-01T00:00:00Z", "end": "2026-12-16T00:00:00Z"},
      "baseline": 80,
      "observed": 210,
      "deviation": 130,
      "percentDrift": 162.5,
      "severity": "warning",
      "method": "vendor",
      "currency": "USD",
      "source": "aws-ce",
      "scope": "outside-stack",
      "vendor": {"ongoing": true},
      "display": {
        "baseline": "$80.00",
        "observed": "$210.00",
        "deviation": "+$130.00",
        "drift": "+162.5%",
        "period": "Dec 1, 2026 – ongoing",
        "method": "vendor (aws-ce)",
        "scope": "i-0abc1234def567890"
      }
    }
  ]
}`

func asFloat(t *testing.T, v any) float64 {
	t.Helper()
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		require.FailNowf(t, "unexpected numeric type", "got %T (%v)", v, v)
		return 0
	}
}

// Vendor anomalies render with a distinct method badge and row treatment, an
// accessible +vendor tooltip, a visually separate outside-this-stack section,
// bounded wrapping Scope cells, ongoing period badges, and polite notes.
//
//nolint:paralleltest // Builds and executes local fixture binaries; shares a browser driver.
func TestWebUIAnomaliesVendorLayout(t *testing.T) {
	f := newWebFixture(t)
	browser := webBrowser(t)
	state, plan := driftFixture(t, f.root)
	s := f.start(t, plan, false, "WEB_STATE_ONLY=true", "WEB_STATE="+state)

	for _, scheme := range []*playwright.ColorScheme{playwright.ColorSchemeLight, playwright.ColorSchemeDark} {
		page := webPage(t, browser, s, scheme)
		require.NoError(t, page.Route("**/api/overview/anomalies", func(route playwright.Route) {
			assert.NoError(t, route.Fulfill(playwright.RouteFulfillOptions{
				Status:      playwright.Int(200),
				ContentType: playwright.String("application/json"),
				Body:        vendorAnomaliesPayload,
			}))
		}))
		webWait(t, page, `() => document.querySelector('.overview-table tbody tr') !== null`)
		webRoute(t, page, "anomalies")

		for _, width := range []int{1280, 390} {
			require.NoError(t, page.SetViewportSize(width, 900))
			name := string(*scheme) + "-" + strconv.Itoa(width)
			anomaliesLoaded(t, page)
			webWait(t, page, `() => document.querySelectorAll('.anomalies-outside-table tbody tr').length === 2`)

			// 1. Two sections visibly separated with dedicated outside heading.
			outsideHeading, err := page.Locator(".anomalies-outside-heading").TextContent()
			require.NoError(t, err)
			assert.Equal(t, "Vendor anomalies outside this stack", outsideHeading)
			sep, err := page.Evaluate(`() => {
				const main = document.querySelector('.anomalies-wrap').getBoundingClientRect();
				const outside = document.querySelector('.anomalies-outside').getBoundingClientRect();
				return outside.top - main.bottom;
			}`)
			require.NoError(t, err)
			assert.Greater(t, asFloat(t, sep), 16.0, "outside section is visibly separated from main table")

			// 2. Vendor rows distinguishable without color alone.
			vendorRows, err := page.Locator("tbody tr.anomaly-row-vendor").Count()
			require.NoError(t, err)
			assert.Equal(t, 2, vendorRows)
			badgeText, err := page.Locator(".anomaly-method-badge").First().TextContent()
			require.NoError(t, err)
			assert.Equal(t, "vendor", badgeText)
			sourceText, err := page.Locator(".anomaly-method-source").First().TextContent()
			require.NoError(t, err)
			assert.Equal(t, " (flexera)", sourceText)

			// 3. Long Scope wraps cleanly without blowing up table layout, full text stays available.
			scopeMetrics, err := page.Evaluate(`() => {
				const span = document.querySelector('.anomalies-outside-table .anomaly-scope');
				const rect = span.getBoundingClientRect();
				const lineHeight = parseFloat(getComputedStyle(span).lineHeight) || 20;
				return {
					width: rect.width,
					height: rect.height,
					lineHeight,
					text: span.textContent,
					title: span.getAttribute('title'),
				};
			}`)
			require.NoError(t, err)
			scopeMap := scopeMetrics.(map[string]any)
			assert.Greater(t, asFloat(t, scopeMap["height"]), asFloat(t, scopeMap["lineHeight"])*1.5,
				"long Scope wraps onto multiple lines")
			assert.LessOrEqual(t, asFloat(t, scopeMap["width"]), 400.0, "Scope width stays bounded")
			assert.Equal(t, scopeMap["text"], scopeMap["title"], "full Scope text stays in title and DOM")

			// 4. Ongoing period reads clearly as ongoing.
			ongoingCount, err := page.Locator(".anomaly-ongoing-badge").Count()
			require.NoError(t, err)
			assert.Equal(t, 2, ongoingCount)
			ongoingText, err := page.Locator(".anomaly-period-ongoing").First().TextContent()
			require.NoError(t, err)
			assert.Equal(t, "Dec 1, 2026 – ongoing", ongoingText)

			// 5. Notes render politely inside role=status, never as alert.
			alertHidden, err := page.Evaluate(`() => document.querySelector('.error-banner')?.hidden === true`)
			require.NoError(t, err)
			assert.Equal(t, true, alertHidden)
			statusRole, err := page.Evaluate(`() => {
				const g = document.querySelector('.anomalies-status-group');
				return { role: g?.getAttribute('role'), live: g?.getAttribute('aria-live') };
			}`)
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"role": "status", "live": "polite"}, statusRole)
			noteTexts, err := page.Locator(".anomalies-notes li").AllTextContents()
			require.NoError(t, err)
			assert.Equal(t, []string{
				"Vendor anomalies unavailable: a plugin's recommendations call failed.",
				"Skipped 1 vendor anomaly without anomaly detail.",
			}, noteTexts)

			// 6. Both tables keep accessible structure; narrow screens scroll inside .table-wrap.
			a11yCheck, err := page.Evaluate(`() => {
				const tables = [...document.querySelectorAll('.anomalies-table')];
				const wraps = [...document.querySelectorAll('#view .table-wrap')];
				return {
					captions: tables.map(t => t.querySelector('caption')?.textContent),
					allColScope: tables.every(t => [...t.querySelectorAll('th')].every(h => h.getAttribute('scope') === 'col')),
					wrapsFocusable: wraps.every(w => w.getAttribute('tabindex') === '0' && !!w.getAttribute('aria-label')),
					wrapScrolls: wraps.map(w => w.scrollWidth > w.clientWidth),
				};
			}`)
			require.NoError(t, err)
			a11yMap := a11yCheck.(map[string]any)
			assert.Equal(t, []any{"Cost anomalies", "Vendor anomalies outside this stack"}, a11yMap["captions"])
			assert.Equal(t, true, a11yMap["allColScope"])
			assert.Equal(t, true, a11yMap["wrapsFocusable"])
			if width == 390 {
				assert.Equal(t, []any{true, true}, a11yMap["wrapScrolls"],
					"both tables scroll horizontally inside .table-wrap on narrow viewports")
			}

			// 7. +vendor tooltip opens on keyboard focus, stays in viewport, passes contrast, closes on Escape.
			require.NoError(t, page.Locator("#view h2").Focus())
			webTab(t, page, ".anomaly-also-vendor")
			tipMetrics, err := page.Evaluate(`() => {
				const btn = document.activeElement;
				const tipId = btn.getAttribute('aria-describedby');
				const tip = document.getElementById(tipId);
				const rect = tip.getBoundingClientRect();
				return {
					open: tip.dataset.open,
					role: tip.getAttribute('role'),
					text: tip.textContent,
					width: rect.width,
					height: rect.height,
					inViewport: rect.left >= 0 && rect.right <= window.innerWidth && rect.top >= 0 && rect.bottom <= window.innerHeight,
				};
			}`)
			require.NoError(t, err)
			tipMap := tipMetrics.(map[string]any)
			assert.Equal(t, "true", tipMap["open"])
			assert.Equal(t, "tooltip", tipMap["role"])
			assert.Equal(t, "A vendor anomaly also flagged this resource.", tipMap["text"])
			assert.Greater(t, asFloat(t, tipMap["width"]), 0.0)
			assert.Greater(t, asFloat(t, tipMap["height"]), 0.0)
			assert.Equal(t, true, tipMap["inViewport"], "open tooltip fits within viewport")

			assertAnomaliesLayout(t, page)
			if width == 1280 {
				webScreenshot(t, page, "anomalies-vendor-tooltip-"+name, true)
			}

			require.NoError(t, page.Keyboard().Press("Escape"))
			closed, err := page.Evaluate(
				`() => document.querySelectorAll('.anomaly-tooltip[data-open="true"]').length === 0`,
			)
			require.NoError(t, err)
			assert.Equal(t, true, closed, "Escape dismisses open tooltip")

			// Pointer hover -> pause -> click pins the tooltip open; second click closes it.
			btn := page.Locator(".anomaly-also-vendor").Last()
			require.NoError(t, btn.Hover())
			time.Sleep(50 * time.Millisecond)
			require.NoError(t, btn.Click())
			clickOpen, err := page.Evaluate(
				`() => document.querySelectorAll('.anomaly-tooltip[data-open="true"]').length === 1`,
			)
			require.NoError(t, err)
			assert.Equal(t, true, clickOpen, "clicking after hovering pins tooltip open")
			require.NoError(t, btn.Click())
			clickClosed, err := page.Evaluate(
				`() => document.querySelectorAll('.anomaly-tooltip[data-open="true"]').length === 0`,
			)
			require.NoError(t, err)
			assert.Equal(t, true, clickClosed, "second click closes pinned tooltip")

			assertAnomaliesLayout(t, page)
			webScreenshot(t, page, "anomalies-vendor-"+name, true)
		}
	}
}
