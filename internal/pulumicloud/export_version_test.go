package pulumicloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/esc"
)

func exportClient(t *testing.T, code int, body string) (*restClient, *string) {
	t.Helper()
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	client, ok := NewClient(esc.Session{Backend: server.URL, Token: "SECRET-TOKEN"}, server.Client()).(*restClient)
	require.True(t, ok)
	return client, &path
}

func TestClientExportVersion(t *testing.T) {
	t.Parallel()
	// An input this package does not model must survive.
	deployment := `{"manifest":{"time":"t"},"resources":[{"urn":"u","custom":true,"inputs":{"desiredCount":4}}]}`
	client, path := exportClient(t, http.StatusOK, `{"version":3,"deployment":`+deployment+`}`)
	export, err := client.ExportVersion(context.Background(), StackRef{"o", "p", "s"}, 7)
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":3,"deployment":`+deployment+`}`, string(export))
	assert.Equal(t, "/api/stacks/o/p/s/export/7", *path)
}

func TestClientExportVersionErrors(t *testing.T) {
	t.Parallel()
	for code, want := range map[int]error{
		400: ErrBadRequest, 401: ErrUnauthorized, 403: ErrForbidden, 404: ErrNotFound,
	} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()
			client, _ := exportClient(t, code, `{"code":`+strconv.Itoa(code)+`,"message":"SECRET-RESPONSE"}`)
			_, err := client.ExportVersion(context.Background(), StackRef{"o", "p", "s"}, 7)
			require.ErrorIs(t, err, want)
			assert.NotContains(t, err.Error(), "SECRET")
		})
	}
	t.Run("no deployment", func(t *testing.T) {
		t.Parallel()
		client, _ := exportClient(t, http.StatusOK, `{"version":3}`)
		_, err := client.ExportVersion(context.Background(), StackRef{"o", "p", "s"}, 7)
		require.ErrorContains(t, err, "missing a deployment")
	})
	t.Run("over the size limit", func(t *testing.T) {
		t.Parallel()
		client, _ := exportClient(t, http.StatusOK, `{"version":3,"deployment":{}}`+strings.Repeat(" ", 1024))
		client.maxExportBytes = 1024
		_, err := client.ExportVersion(context.Background(), StackRef{"o", "p", "s"}, 7)
		require.ErrorIs(t, err, errExportTooLarge)
	})
	t.Run("insecure backend", func(t *testing.T) {
		t.Parallel()
		client := NewClient(esc.Session{Backend: "http://remote.example", Token: "SECRET"}, nil)
		_, err := client.ExportVersion(context.Background(), StackRef{"o", "p", "s"}, 7)
		require.ErrorContains(t, err, "HTTPS")
	})
}
