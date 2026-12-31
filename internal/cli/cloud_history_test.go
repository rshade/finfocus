package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cloudhistory"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/history"
)

func cloudUpdateServer(t *testing.T, listCode int, requests *atomic.Int64) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch {
		case r.URL.Path == "/api/user":
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/api/stacks/org/test/production/updates" && listCode != http.StatusOK:
			w.WriteHeader(listCode)
		case r.URL.Path == "/api/stacks/org/test/production/updates" && r.URL.Query().Get("page") == "1":
			_, _ = fmt.Fprint(
				w,
				`{"updates":[{"version":3,"kind":"update","result":"succeeded","startTime":10,"endTime":20}]}`,
			)
		case strings.HasSuffix(r.URL.Path, "/updates"):
			_, _ = w.Write([]byte(`{"updates":[]}`))
		default:
			assert.Fail(t, "unexpected Cloud request", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("PULUMI_BACKEND_URL", server.URL)
}

func cloudModeConfig(mode config.PulumiCloudMode) *config.Config {
	cfg := config.New()
	cfg.Cost.History.PulumiCloud.Enabled = mode
	return cfg
}

// Each case changes the process environment and working directory.
func TestListCloudUpdatesNeedsNoStore(t *testing.T) {
	disabled, err := history.NewBoltStore(context.Background(), t.TempDir(), false, 90)
	require.NoError(t, err)
	for _, mode := range []config.PulumiCloudMode{config.Auto, config.Required} {
		for name, store := range map[string]history.Store{"missing": nil, "disabled": disabled} {
			t.Run(fmt.Sprintf("%v/%s", mode, name), func(t *testing.T) {
				setupCloudModeProject(t, "off")
				var requests atomic.Int64
				cloudUpdateServer(t, http.StatusOK, &requests)
				dir, wdErr := os.Getwd()
				require.NoError(t, wdErr)
				// The project directory is passed, so the working directory is not read.
				t.Chdir(t.TempDir())
				listing, req, listErr := listCloudUpdates(context.Background(), cloudUpdateQuery{
					Config: cloudModeConfig(mode), Store: store, ProjectDir: dir, Stack: "production", Now: time.Now(),
				})
				require.NoError(t, listErr)
				assert.Empty(t, listing.Reason)
				require.Len(t, listing.Updates, 1)
				assert.Equal(t, 3, listing.Updates[0].Version)
				assert.Equal(t, "production", req.Stack.Stack)
				assert.NotNil(t, listing.Client)
			})
		}
	}
}

// Changes the process environment and working directory.
//
//nolint:paralleltest // setupCloudModeProject changes the environment and working directory.
func TestListCloudUpdatesModesOnFailure(t *testing.T) {
	setupCloudModeProject(t, "auto")
	var requests atomic.Int64
	cloudUpdateServer(t, http.StatusForbidden, &requests)
	list := func(mode config.PulumiCloudMode) (cloudhistory.UpdateListing, error) {
		listing, _, err := listCloudUpdates(context.Background(), cloudUpdateQuery{
			Config: cloudModeConfig(mode), ProjectDir: ".", Stack: "production", Now: time.Now(),
		})
		return listing, err
	}
	off, err := list(config.Off)
	require.NoError(t, err)
	assert.Equal(t, cloudhistory.UpdateListing{}, off)
	assert.Zero(t, requests.Load(), "off makes no request")

	auto, err := list(config.Auto)
	require.NoError(t, err)
	assert.Equal(t, "no_permission", auto.Reason)
	assert.Nil(t, auto.Client)

	_, err = list(config.Required)
	var required *cloudhistory.RequiredError
	require.ErrorAs(t, err, &required)
	assert.Equal(t, "no_permission", required.Reason)
}
