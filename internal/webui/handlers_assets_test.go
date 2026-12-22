package webui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func newAssetServer(t *testing.T, export func(context.Context, bool) (engine.AssetRegister, error)) *Server {
	t.Helper()
	session := NewSession(context.Background(), SessionOptions{AssetRegister: export})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	session.Ready(nil)
	return newRunningServer(t, Options{Session: session})
}

func TestAssetExport_SendsTheCommandsBytes(t *testing.T) {
	t.Parallel()

	cost := 12.5
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	build := func(retired bool) engine.AssetRegister {
		assets := []engine.RetiredAsset{}
		if retired {
			assets = append(assets, engine.RetiredAsset{URN: "urn:old", MonthlyCost: &cost, Currency: "USD"})
		}
		return engine.BuildAssetRegister("dev", []engine.ResourceDescriptor{{ID: "urn:db", Type: "t", Provider: "aws"}},
			nil, nil, assets, at)
	}
	s := newAssetServer(t, func(_ context.Context, retired bool) (engine.AssetRegister, error) {
		return build(retired), nil
	})

	for _, tc := range []struct{ format, contentType, name string }{
		{"csv", "text/csv; charset=utf-8", "assets.csv"},
		{"json", "application/json", "assets.json"},
		{"cyclonedx", "application/vnd.cyclonedx+json; version=1.5", "bom.json"},
	} {
		resp := overviewRequest(t, s, http.MethodGet, "/api/assets/export?includeRetired=true&format="+tc.format, "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, tc.contentType, resp.Header.Get("Content-Type"))
		assert.Equal(t, `attachment; filename="`+tc.name+`"`, resp.Header.Get("Content-Disposition"))
		got, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		var want bytes.Buffer
		require.NoError(t, engine.WriteAssetRegister(&want, tc.format, build(true)))
		assert.Equal(t, want.String(), string(got))
	}
}

func TestAssetExport_Errors(t *testing.T) {
	t.Parallel()

	s := newAssetServer(t, func(_ context.Context, retired bool) (engine.AssetRegister, error) {
		if retired {
			return engine.AssetRegister{}, engine.ErrRetiredNeedsState
		}
		return engine.AssetRegister{}, errors.New("reading ~/secret/path")
	})
	for path, status := range map[string]int{
		"/api/assets/export?format=xml":         http.StatusBadRequest,
		"/api/assets/export?includeRetired=yep": http.StatusBadRequest,
		"/api/assets/export?includeRetired=1":   http.StatusBadRequest,
		"/api/assets/export":                    http.StatusBadGateway,
	} {
		resp := overviewRequest(t, s, http.MethodGet, path, "")
		assert.Equal(t, status, resp.StatusCode, path)
		assert.NotContains(t, decodeAPIError(t, resp).Error, "secret", path)
	}
	assert.Equal(t, http.StatusServiceUnavailable,
		overviewRequest(t, newAssetServer(t, nil), http.MethodGet, "/api/assets/export", "").StatusCode)
}
