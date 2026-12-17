package engine

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleAnomalyReport() AnomalyReport {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	period := DateRange{Start: start, End: start.AddDate(0, 0, 10)}
	return AnomalyReport{
		Considered: 7,
		Anomalies: []Anomaly{
			{
				Resource: "urn:pulumi:dev::app::aws:ec2/instance:Instance::web", Type: "aws:ec2/instance:Instance",
				Period: period, Baseline: 720, Observed: 1080, Deviation: 360, PercentDrift: 50,
				Severity: AnomalySeverityWarning, Method: AnomalyMethodDrift, Currency: "USD",
			},
			{
				Resource: "urn:pulumi:dev::app::aws:rds/instance:Instance::db", Type: "aws:rds/instance:Instance",
				Period: period, Baseline: 500, Observed: 300, Deviation: -200, PercentDrift: -40,
				Severity: AnomalySeverityWarning, Method: AnomalyMethodDrift, Currency: "EUR",
			},
		},
	}
}

func TestRenderAnomaliesAsJSON(t *testing.T) {
	t.Parallel()

	t.Run("carries considered and every anomaly key", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsJSON(&buf, sampleAnomalyReport()))

		var decoded struct {
			Considered int              `json:"considered"`
			Anomalies  []map[string]any `json:"anomalies"`
		}
		require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded))
		assert.Equal(t, 7, decoded.Considered)
		require.Len(t, decoded.Anomalies, 2)
		for _, key := range []string{
			"resource", "type", "period", "baseline", "observed", "deviation",
			"percentDrift", "severity", "method", "currency",
		} {
			assert.Contains(t, decoded.Anomalies[0], key)
		}
		assert.Equal(t, "warning", decoded.Anomalies[0]["severity"])
		assert.Equal(t, "drift", decoded.Anomalies[0]["method"])
	})

	t.Run("empty list is an array not null", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsJSON(&buf, SelectAnomalies(nil, nil, nil)))

		assert.JSONEq(t, `{"considered":0,"anomalies":[]}`, buf.String())
	})

	t.Run("output ends with a newline", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsJSON(&buf, sampleAnomalyReport()))

		assert.True(t, strings.HasSuffix(buf.String(), "\n"))
	})
}

func TestRenderAnomaliesAsNDJSON(t *testing.T) {
	t.Parallel()

	t.Run("one object per line", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsNDJSON(&buf, sampleAnomalyReport()))

		lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
		require.Len(t, lines, 2)
		for _, line := range lines {
			var anomaly Anomaly
			require.NoError(t, json.Unmarshal([]byte(line), &anomaly))
			assert.Equal(t, AnomalyMethodDrift, anomaly.Method)
		}
	})

	t.Run("empty list writes nothing", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsNDJSON(&buf, SelectAnomalies(nil, nil, nil)))

		assert.Empty(t, buf.String())
	})
}

// zeroBaselineAnomaly is a robust-median row whose median is 0: the JSON
// leaves percentDrift out because the percent would be division by zero, so
// the human-facing renderers must not print a baked zero either.
func zeroBaselineAnomaly(urn string) Anomaly {
	return Anomaly{
		Resource: urn, Type: "aws:ec2/instance:Instance",
		Baseline: 0, Observed: 90, Deviation: 90,
		Severity: AnomalySeverityWarning, Method: AnomalyMethodRobustMedian, Currency: "USD",
	}
}

func TestRenderAnomaliesAsTable(t *testing.T) {
	t.Parallel()

	t.Run("lists columns, rows, and the considered count", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsTable(&buf, sampleAnomalyReport()))
		out := buf.String()

		for _, col := range []string{"RESOURCE", "TYPE", "BASELINE", "OBSERVED", "DEVIATION", "DRIFT %", "CURRENCY"} {
			assert.Contains(t, out, col)
		}
		assert.Contains(t, out, "aws:ec2/instance:Instance")
		assert.Contains(t, out, "1080.00")
		assert.Contains(t, out, "+360.00")
		assert.Contains(t, out, "-200.00")
		assert.Contains(t, out, "+50.0%")
		assert.Contains(t, out, "-40.0%")
		assert.Contains(t, out, "2 of 7 resources")
	})

	t.Run("never prints a total across currencies", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsTable(&buf, sampleAnomalyReport()))

		assert.NotContains(t, strings.ToLower(buf.String()), "total")
	})

	t.Run("empty list says so and keeps the considered count", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsTable(&buf, AnomalyReport{Considered: 4, Anomalies: []Anomaly{}}))

		assert.Contains(t, buf.String(), "No anomalies")
		assert.Contains(t, buf.String(), "4 resources")
		assert.NotContains(t, buf.String(), "RESOURCE")
	})

	t.Run("a zero baseline leaves the drift unavailable", func(t *testing.T) {
		t.Parallel()
		defined := sampleAnomalyReport().Anomalies[0]
		report := AnomalyReport{
			Considered: 2,
			Anomalies: []Anomaly{
				zeroBaselineAnomaly("urn:pulumi:dev::app::aws:ec2/instance:Instance::zeromed"),
				defined,
			},
		}
		var buf bytes.Buffer
		require.NoError(t, RenderAnomaliesAsTable(&buf, report))
		out := buf.String()

		assert.NotContains(t, out, "+0.0%", "an undefined drift never prints as a baked zero")
		assert.Contains(
			t,
			out,
			unavailableAnomalyDrift,
			"a zero-baseline robust-median row marks the drift unavailable",
		)
		assert.Contains(t, out, "+50.0%", "a defined drift keeps its sign and precision")
	})
}

// vendorRenderReport has a vendor row, a robust-median row that won over a
// vendor anomaly, a drift row, one outside-the-stack anomaly per kind, and
// every vendor note.
func vendorRenderReport() AnomalyReport {
	rows := vendorStackRows()
	rows = append(
		rows,
		OverviewRow{URN: "urn:pulumi:dev::app::aws:s3/bucket:Bucket::logs", Type: "aws:s3/bucket:Bucket"},
	)
	dims := vendorRec("anom-dims", "", 900, 1500)
	dims.ActionDetail.Anomaly.Dimensions = map[string]string{"service": "Amazon EC2", "account": "123456789012"}
	dims.ActionDetail.Anomaly.WindowEnd = nil
	unmatched := vendorRec("anom-elsewhere", "i-not-in-stack", 10, 12)
	zero := vendorRec("anom-zero", vendorWebURN, 0, 7)
	vendor := vendorInput(vendorRec("anom-db", vendorDBURN, 40, 120), zero, dims, unmatched)
	vendor.Unavailable = true
	report := SelectAnomalies(rows, nil, vendor)
	report.Vendor.SkippedNoDetail = 1
	report.Vendor.SkippedMissingCost = 2
	return report
}

func TestRenderAnomaliesAsTable_Vendor(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsTable(&buf, vendorRenderReport()))
	out := buf.String()

	header := strings.SplitN(out, "\n", 2)[0]
	assert.Regexp(t, `^RESOURCE\s+TYPE\s+METHOD\s+PERIOD\s+BASELINE`, header,
		"a vendor row adds the method and period columns after TYPE")
	assert.Contains(t, out, "vendor (flexera)")
	assert.Regexp(
		t,
		`ec2/instance:Instance::web\s+aws:ec2/instance:Instance\s+vendor \(flexera\)\s+2026-12-01\.\.2026-12-03\s+0\.00\s+7\.00\s+\+7\.00\s+n/a`,
		out,
		"a zero expected cost has no percent",
	)
	assert.Contains(t, out, "2 of 3 resources")
	assert.Contains(t, out, "Vendor anomalies outside this stack:")
	assert.Regexp(
		t,
		`account=123456789012 service=Amazon EC2\s+flexera\s+2026-12-01\.\.ongoing\s+900\.00\s+1500\.00\s+\+600\.00\s+\+66\.7%\s+USD`,
		out,
	)
	assert.Regexp(t, `i-not-in-stack\s+flexera\s+2026-12-01\.\.2026-12-03`, out)
	assert.Less(t, strings.Index(out, "account=123456789012"), strings.Index(out, "i-not-in-stack"),
		"outside rows are ordered by absolute deviation")
	assert.Contains(t, out, "Vendor anomalies unavailable: a plugin's recommendations call failed.\n")
	assert.Contains(t, out, "Skipped 1 vendor anomaly without anomaly detail.\n")
	assert.Contains(t, out, "Skipped 2 vendor anomalies without both expected and observed cost.\n")
}

func TestRenderAnomaliesAsTable_AlsoFlaggedMarker(t *testing.T) {
	t.Parallel()

	report := AnomalyReport{Considered: 1, Anomalies: []Anomaly{{
		Resource: "urn:a", Type: "t", Method: AnomalyMethodRobustMedian, Baseline: 2, Observed: 9, Deviation: 7,
		PercentDrift: 350, Currency: "USD",
		AlsoFlagged: []Anomaly{{Method: AnomalyMethodVendor, Source: "flexera"}},
	}}}
	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsTable(&buf, report))

	assert.Regexp(t, `urn:a\s+t\s+robust-median \+vendor\s+0001-01-01\.\.0001-01-01\s+2\.00`, buf.String())
}

// TestRenderAnomaliesAsTable_OngoingVendorRow pins US1.4: a stack vendor row
// whose window the vendor has not closed says so in the table.
func TestRenderAnomaliesAsTable_OngoingVendorRow(t *testing.T) {
	t.Parallel()

	rec := vendorRec("anom-1", vendorDBURN, 40, 120)
	rec.ActionDetail.Anomaly.WindowEnd = nil
	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsTable(&buf, SelectAnomalies(vendorStackRows(), nil, vendorInput(rec))))

	assert.Regexp(t, `vendor \(flexera\)\s+2026-12-01\.\.ongoing\s+40\.00\s+120\.00`, buf.String())
}

func TestRenderAnomaliesAsTable_OnlyOutsideStack(t *testing.T) {
	t.Parallel()

	report := SelectAnomalies(vendorStackRows(), nil, vendorInput(vendorRec("anom-x", "i-elsewhere", 1, 5)))
	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsTable(&buf, report))
	out := buf.String()

	assert.True(t, strings.HasPrefix(out, "No anomalies found (2 resources considered)\n"), out)
	assert.Contains(t, out, "Vendor anomalies outside this stack:")
	assert.Contains(t, out, "i-elsewhere")
}

func TestRenderAnomaliesAsNDJSON_OutsideStackFollows(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsNDJSON(&buf, vendorRenderReport()))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 4)

	scopes := make([]string, 0, len(lines))
	for _, line := range lines {
		var item map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &item))
		scope, _ := item["scope"].(string)
		scopes = append(scopes, scope)
	}
	assert.Equal(t, []string{"", "", AnomalyScopeOutsideStack, AnomalyScopeOutsideStack}, scopes)
}

func TestRenderAnomaliesAsJSON_VendorReport(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsJSON(&buf, vendorRenderReport()))
	var decoded struct {
		Considered   int              `json:"considered"`
		Anomalies    []map[string]any `json:"anomalies"`
		OutsideStack []map[string]any `json:"outsideStack"`
		Vendor       map[string]any   `json:"vendor"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded))

	assert.Equal(t, 3, decoded.Considered)
	assert.Len(t, decoded.Anomalies, 2)
	assert.Len(t, decoded.OutsideStack, 2)
	assert.Equal(
		t,
		map[string]any{"unavailable": true, "skippedNoDetail": 1.0, "skippedMissingCost": 2.0},
		decoded.Vendor,
	)
	assert.Equal(t, "vendor", decoded.Anomalies[0]["method"])
	assert.Equal(t, "flexera", decoded.Anomalies[0]["source"])
}
