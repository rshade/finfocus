package engine

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goldenCoreAnomalyReport holds only the methods FinFocus computes itself:
// drift, robust-median, and a robust-median row whose median is zero. Its
// rendered bytes were recorded before vendor anomalies existed, so these
// goldens prove a report without vendor input renders exactly as it did.
func goldenCoreAnomalyReport() AnomalyReport {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	return AnomalyReport{
		Considered: 9,
		Anomalies: []Anomaly{
			{
				Resource: "urn:pulumi:dev::app::aws:ec2/instance:Instance::web", Type: "aws:ec2/instance:Instance",
				Period: DateRange{Start: start, End: start.AddDate(0, 0, 10)}, Baseline: 720, Observed: 1080,
				Deviation: 360, PercentDrift: 50, Severity: AnomalySeverityWarning, Method: AnomalyMethodDrift,
				Currency: "USD",
			},
			{
				Resource: "urn:pulumi:dev::app::aws:s3/bucket:Bucket::logs", Type: "aws:s3/bucket:Bucket",
				Period: DateRange{Start: day, End: day}, Baseline: 12, Observed: 96, Deviation: 84,
				PercentDrift: 700, Severity: AnomalySeverityWarning, Method: AnomalyMethodRobustMedian,
				Currency:       "USD",
				BaselineWindow: &DateRange{Start: day.AddDate(0, 0, -14), End: day.AddDate(0, 0, -1)},
			},
			{
				Resource: "urn:pulumi:dev::app::aws:lambda/function:Function::fn", Type: "aws:lambda/function:Function",
				Period: DateRange{Start: day, End: day}, Baseline: 0, Observed: 3.5, Deviation: 3.5,
				Severity: AnomalySeverityWarning, Method: AnomalyMethodRobustMedian, Currency: "EUR",
				BaselineWindow: &DateRange{Start: day.AddDate(0, 0, -20), End: day.AddDate(0, 0, -1)},
			},
		},
	}
}

func TestRenderAnomaliesGolden(t *testing.T) {
	t.Parallel()

	renderers := map[string]func(io.Writer, AnomalyReport) error{
		"table":  RenderAnomaliesAsTable,
		"json":   RenderAnomaliesAsJSON,
		"ndjson": RenderAnomaliesAsNDJSON,
	}
	reports := map[string]AnomalyReport{
		"core":  goldenCoreAnomalyReport(),
		"empty": {Considered: 4, Anomalies: []Anomaly{}},
	}
	for reportName, report := range reports {
		for format, render := range renderers {
			name := reportName + "." + format
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				var buf bytes.Buffer
				require.NoError(t, render(&buf, report))
				assertAnomalyGolden(t, name, buf.Bytes())
			})
		}
	}
}

// assertAnomalyGolden compares got with testdata/anomalies/<name>.golden,
// rewriting the file instead when UPDATE_GOLDEN is set.
func assertAnomalyGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "anomalies", name+".golden")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, got, 0o600))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden %s: run with UPDATE_GOLDEN=1", path)
	assert.Equal(t, string(want), string(got))
}
