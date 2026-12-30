package integration_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/test/integration/helpers"
)

const (
	awsCEKeepTestEnv = "FINFOCUS_AWS_CE_KEEP_TEST"
	awsCEReleaseTag  = "v0.1.7"
	awsCEAssetName   = "finfocus-plugin-aws-ce_0.1.7_Linux_x86_64.tar.gz"
	awsCEPluginName  = "finfocus-plugin-aws-ce"
	awsCEInstanceID  = "i-0abc123def4567890"
	awsCEResourceURN = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	awsCEBilledCost  = 10.0
	awsCERecentCost  = "4.00"
)

// TestCollectDaily_KeepsAgedBillWithAWSCE runs the released aws-ce v0.1.7
// binary against a local Cost Explorer stand-in. The parent re-executes this
// test with a private environment so the endpoint URL stays out of every other
// test. The child collects a window that starts before the plugin's 14-day limit.
func TestCollectDaily_KeepsAgedBillWithAWSCE(t *testing.T) {
	if os.Getenv(awsCEKeepTestEnv) == "1" {
		assertAgedBillKeptByAWSCE(t)
		return
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("aws-ce v0.1.7 acceptance uses the Linux amd64 release binary")
	}
	t.Parallel()

	standIn := &costExplorerStandIn{}
	server := httptest.NewServer(standIn)
	t.Cleanup(server.Close)

	home := t.TempDir()
	historyDir := t.TempDir()
	installAWSCE(t, home, awsCEBinary(t))
	statePath := writeAWSCEState(t)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	boundary := today.AddDate(0, 0, -14)
	seeded := boundary.AddDate(0, 0, -5)
	seedBilledDay(t, historyDir, seeded)

	cmd := exec.Command(
		os.Args[0],
		"-test.run", "^TestCollectDaily_KeepsAgedBillWithAWSCE$",
		"-test.v",
		"-test.count=1",
	)
	cmd.Env = awsCEChildEnv(t, server.URL, home, historyDir, statePath, seeded, today)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("aged-bill collect failed: %v\n%s\ncost calls=%d unexpected=%v",
			err, output, standIn.costCalls(), standIn.unexpectedTargets())
	}
	require.GreaterOrEqual(t, standIn.costCalls(), 1, "the stand-in was not asked for resource costs\n%s", output)
	assert.Empty(t, standIn.unexpectedTargets())
	assertSeededBillKept(t, historyDir, seeded)
}

func assertAgedBillKeptByAWSCE(t *testing.T) {
	t.Helper()
	project := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(project, "Pulumi.yaml"),
		[]byte("name: demo\nruntime: yaml\n"),
		0o600,
	))
	t.Chdir(project)

	helper := helpers.NewCLIHelper(t)
	stdout, err := helper.Execute(
		"cost", "history", "collect-daily",
		"--stack", "org/demo/dev",
		"--pulumi-state", os.Getenv("FINFOCUS_AWS_CE_KEEP_STATE"),
		"--from", os.Getenv("FINFOCUS_AWS_CE_KEEP_FROM"),
		"--to", os.Getenv("FINFOCUS_AWS_CE_KEEP_TO"),
		"--output", "json",
	)
	require.NoError(t, err, "stderr: %s", helper.Stderr())

	var report struct {
		KeptDays int `json:"keptDays"`
		Errors   []struct {
			Resource string `json:"resource"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(stdout), &report), "stdout: %s", stdout)
	assert.Empty(t, report.Errors)
	assert.GreaterOrEqual(t, report.KeptDays, 1)
	seeded, err := time.Parse(time.DateOnly, os.Getenv("FINFOCUS_AWS_CE_KEEP_FROM"))
	require.NoError(t, err)
	assertSeededBillKept(t, os.Getenv("FINFOCUS_HISTORY_DIR"), seeded)
}

func assertSeededBillKept(t *testing.T, historyDir string, day time.Time) {
	t.Helper()
	name, err := history.DailyFileNameFor("demo", "dev")
	require.NoError(t, err)
	db, err := history.OpenDailyDBRead(filepath.Join(historyDir, name), "demo", "dev")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	points, err := db.Points()
	require.NoError(t, err)

	var matched []history.DailyPoint
	for _, point := range points {
		sameDay := point.Day.UTC().Format(time.DateOnly) == day.UTC().Format(time.DateOnly)
		if point.ResourceID == awsCEResourceURN && sameDay {
			matched = append(matched, point)
		}
	}
	require.Len(t, matched, 1, "points: %+v", points)
	assert.InDelta(t, awsCEBilledCost, matched[0].Amount, 0)
	assert.Equal(t, history.DailyProvenanceBilled, matched[0].Provenance)
	assert.Equal(t, "USD", matched[0].Currency)
}

func seedBilledDay(t *testing.T, historyDir string, day time.Time) {
	t.Helper()
	name, err := history.DailyFileNameFor("demo", "dev")
	require.NoError(t, err)
	db, err := history.OpenDailyDB(filepath.Join(historyDir, name), "demo", "dev")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Replace([]history.DailyPoint{{
		ResourceID:    awsCEResourceURN,
		CloudIdentity: awsCEInstanceID,
		Day:           day,
		Currency:      "USD",
		Amount:        awsCEBilledCost,
		WrittenAt:     day,
		Provenance:    history.DailyProvenanceBilled,
	}})
	require.NoError(t, err)
}

func writeAWSCEState(t *testing.T) string {
	t.Helper()
	body := `{
  "version": 3,
  "deployment": {
    "manifest": {"time": "2024-01-15T00:00:00Z", "magic": "", "version": ""},
    "resources": [{
      "urn": "` + awsCEResourceURN + `",
      "type": "aws:ec2/instance:Instance",
      "custom": true,
      "id": "` + awsCEInstanceID + `",
      "created": "2024-01-15T00:00:00Z",
      "inputs": {"instanceType": "t3.micro"},
      "outputs": {"id": "` + awsCEInstanceID + `", "instanceType": "t3.micro"}
    }]
  }
}`
	path := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func installAWSCE(t *testing.T, home, binPath string) {
	t.Helper()
	dir := filepath.Join(home, "plugins", "aws-ce", "0.1.7")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	source, err := os.Open(binPath)
	require.NoError(t, err)
	defer source.Close()
	target, err := os.OpenFile(filepath.Join(dir, awsCEPluginName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	require.NoError(t, err)
	_, err = io.Copy(target, source)
	require.NoError(t, target.Close())
	require.NoError(t, err)
	manifest := []byte(`{
  "name": "aws-ce",
  "version": "0.1.7",
  "description": "AWS Cost Explorer actual costs",
  "author": "FinFocus",
  "providers": ["aws"]
}
`)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.manifest.json"), manifest, 0o600))
}

func awsCEChildEnv(t *testing.T, endpoint, home, historyDir, statePath string, from, to time.Time) []string {
	t.Helper()
	work := t.TempDir()
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + work,
		"TMPDIR=" + work,
		"TZ=UTC",
		"FINFOCUS_HOME=" + home,
		"FINFOCUS_HISTORY_DIR=" + historyDir,
		"FINFOCUS_CACHE_ENABLED=false",
		"FINFOCUS_SKIP_MIGRATION_CHECK=1",
		"FINFOCUS_LOG_LEVEL=debug",
		awsCEKeepTestEnv + "=1",
		"FINFOCUS_AWS_CE_KEEP_STATE=" + statePath,
		"FINFOCUS_AWS_CE_KEEP_FROM=" + from.Format(time.DateOnly),
		"FINFOCUS_AWS_CE_KEEP_TO=" + to.Format(time.DateOnly),
		"AWS_ENDPOINT_URL_COST_EXPLORER=" + endpoint,
		"AWS_ENDPOINT_URL=" + endpoint,
		"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS=false",
		"AWS_ACCESS_KEY_ID=testing",
		"AWS_SECRET_ACCESS_KEY=testing",
		"AWS_SESSION_TOKEN=",
		"AWS_PROFILE=",
		"AWS_REGION=us-east-1",
		"AWS_DEFAULT_REGION=us-east-1",
		"AWS_EC2_METADATA_DISABLED=true",
		"AWS_SDK_LOAD_CONFIG=0",
	}
}

func awsCEBinary(t *testing.T) string {
	t.Helper()
	cache, err := os.UserCacheDir()
	require.NoError(t, err)
	dir := filepath.Join(cache, "finfocus-test", "aws-ce-0.1.7")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	archivePath := filepath.Join(dir, awsCEAssetName)
	sumsPath := filepath.Join(dir, "checksums.txt")
	if _, statErr := os.Stat(archivePath); statErr != nil {
		cmd := exec.Command(
			"gh", "release", "download", awsCEReleaseTag,
			"--repo", "rshade/finfocus-plugin-aws-ce",
			"--pattern", awsCEAssetName,
			"--pattern", "checksums.txt",
			"--dir", dir,
			"--clobber",
		)
		out, runErr := cmd.CombinedOutput()
		require.NoError(t, runErr, "downloading aws-ce %s: %s", awsCEReleaseTag, out)
	}
	payload, err := os.ReadFile(archivePath)
	require.NoError(t, err)
	sums, err := os.ReadFile(sumsPath)
	require.NoError(t, err)
	require.NoError(t, matchSHA256(sums, awsCEAssetName, payload))
	return extractAWSCE(t, payload)
}

func matchSHA256(checksums []byte, name string, payload []byte) error {
	sum := fmt.Sprintf("%x", sha256.Sum256(payload))
	for _, line := range strings.Split(string(checksums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == name && strings.EqualFold(fields[0], sum) {
			return nil
		}
	}
	return fmt.Errorf("checksum for %s does not match checksums.txt", name)
}

func extractAWSCE(t *testing.T, payload []byte) string {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(payload))
	require.NoError(t, err)
	defer reader.Close()
	archive := tar.NewReader(reader)
	dest := filepath.Join(t.TempDir(), awsCEPluginName)
	for {
		header, nextErr := archive.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		require.NoError(t, nextErr)
		if header.FileInfo().IsDir() || filepath.Base(header.Name) != awsCEPluginName {
			continue
		}
		out, openErr := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		require.NoError(t, openErr)
		_, copyErr := io.Copy(out, archive)
		require.NoError(t, out.Close())
		require.NoError(t, copyErr)
		return dest
	}
	t.Fatal("release archive has no " + awsCEPluginName + " binary")
	return ""
}

type costExplorerStandIn struct {
	mu      sync.Mutex
	costs   int
	unknown []string
}

func (s *costExplorerStandIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	target := r.Header.Get("X-Amz-Target")
	switch {
	case strings.HasSuffix(target, ".GetDimensionValues"):
		_, _ = w.Write([]byte(`{"DimensionValues":[]}`))
	case strings.HasSuffix(target, ".GetCostAndUsageWithResources"):
		s.noteCost()
		start, ok := costExplorerStart(body)
		if !ok {
			s.noteUnknown(target + " missing TimePeriod: " + clip(body))
			http.Error(w, "missing TimePeriod", http.StatusBadRequest)
			return
		}
		day, parseErr := time.Parse(time.DateOnly, start)
		if parseErr != nil {
			s.noteUnknown(target + " bad start " + start)
			http.Error(w, parseErr.Error(), http.StatusBadRequest)
			return
		}
		end := day.AddDate(0, 0, 1).Format(time.DateOnly)
		payload := map[string]any{
			"ResultsByTime": []any{map[string]any{
				"Estimated":  false,
				"TimePeriod": map[string]string{"Start": start, "End": end},
				"Groups": []any{map[string]any{
					"Keys": []string{awsCEInstanceID},
					"Metrics": map[string]any{
						"UnblendedCost": map[string]string{
							"Amount": awsCERecentCost,
							"Unit":   "USD",
						},
					},
				}},
			}},
		}
		encoded, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			http.Error(w, marshalErr.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(encoded)
	default:
		s.noteUnknown(target + " " + clip(body))
		http.Error(w, "unexpected target", http.StatusBadRequest)
	}
}

func (s *costExplorerStandIn) noteCost() {
	s.mu.Lock()
	s.costs++
	s.mu.Unlock()
}

func (s *costExplorerStandIn) noteUnknown(message string) {
	s.mu.Lock()
	s.unknown = append(s.unknown, message)
	s.mu.Unlock()
}

func (s *costExplorerStandIn) costCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.costs
}

func (s *costExplorerStandIn) unexpectedTargets() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.unknown))
	copy(out, s.unknown)
	return out
}

func costExplorerStart(body []byte) (string, bool) {
	var payload struct {
		TimePeriod struct {
			Start string `json:"Start"`
		} `json:"TimePeriod"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", false
	}
	if payload.TimePeriod.Start == "" {
		return "", false
	}
	return payload.TimePeriod.Start, true
}

func clip(body []byte) string {
	if len(body) > 500 {
		body = body[:500]
	}
	return string(body)
}
