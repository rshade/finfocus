//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
	"github.com/rshade/finfocus/internal/config"
)

func TestPluginUpdateCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell plugin stub")
	}
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("FINFOCUS_PLUGIN_DIR", filepath.Join(home, "plugins"))
	t.Setenv("FINFOCUS_UPDATE_CHECK", "true")
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Cleanup(config.ResetGlobalConfigForTest)
	dir := filepath.Join(home, "plugins", "aws-public", "1.0.0")
	require.NoError(t, os.MkdirAll(dir, 0700))
	require.NoError(
		t,
		os.WriteFile(filepath.Join(dir, "finfocus-plugin-aws-public"), []byte("#!/bin/sh\nexit 1\n"), 0700),
	)
	var requests atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		fmt.Fprintf(
			w,
			`[{"tag_name":"v2.0.0","assets":[{"name":"aws-public_2.0.0_%s_%s.tar.gz"}]}]`,
			runtime.GOOS,
			runtime.GOARCH,
		)
	}))
	defer host.Close()
	t.Setenv("FINFOCUS_GITHUB_API", host.URL)
	run := func(args ...string) axtest.Result {
		config.ResetGlobalConfigForTest()
		return axtest.Run(t.Context(), t, cli.NewRootCmd("test"), args)
	}
	t.Setenv("FINFOCUS_UPDATE_CHECK", "")
	require.NoError(t, os.WriteFile(filepath.Join(home, "config.hujson"), []byte(`{"updates":{"check":false}}`), 0600))
	assert.NotContains(t, string(run("plugin", "list").Stdout), "update available")
	assert.Zero(t, requests.Load())
	t.Setenv("FINFOCUS_UPDATE_CHECK", "true")
	plan := "../fixtures/plans/aws-simple-plan.json"
	for _, args := range [][]string{
		{"cost", "projected", "--pulumi-json", plan},
		{"cost", "actual", "--pulumi-json", plan, "--from", "2026-01-01", "--to", "2026-01-02"},
		{"cost", "estimate", "--provider", "aws", "--resource-type", "aws:ec2/instance:Instance"},
		{"cost", "recommendations", "--pulumi-json", plan},
		{"overview", "--pulumi-json", plan, "--yes"},
	} {
		result := run(args...)
		assert.Equal(
			t,
			1,
			strings.Count(string(result.Stderr), "finfocus plugin update aws-public"),
			"%v %s",
			args,
			result.Stderr,
		)
		assert.NotContains(t, string(result.Stdout), "out of date")
	}
	result := run("plugin", "list", "--output", "json")
	require.Zero(t, result.ExitCode, string(result.Stderr))
	var rows []cli.PluginJSONEntry
	require.NoError(t, json.Unmarshal(result.Stdout, &rows))
	require.Len(t, rows, 1)
	assert.True(t, rows[0].UpdateAvailable)
	assert.Equal(t, "v2.0.0", rows[0].LatestVersion)
	assert.Contains(t, string(run("plugin", "list").Stdout), "update available")
	assert.NotContains(
		t,
		string(run("cost", "projected", "--pulumi-json", plan, "--output", "json").Stderr),
		"out of date",
	)
	setup := []string{"setup", "--non-interactive", "--skip-analyzer"}
	assert.Contains(t, string(run(setup...).Stdout), "aws-public 1.0.0, latest v2.0.0 (update available)")
	assert.NotContains(t, string(run(append(setup, "--skip-plugins")...).Stdout), "update available")
	assert.EqualValues(t, 1, requests.Load())
	t.Setenv("FINFOCUS_UPDATE_CHECK", "false")
	assert.NotContains(t, string(run("cost", "projected", "--pulumi-json", plan).Stderr), "out of date")
}
