package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func TestUnpricedAPI(t *testing.T) {
	t.Parallel()

	session := NewSession(context.Background(), SessionOptions{})
	s := newRunningServer(t, Options{Session: session})
	response := overviewRequest(t, s, http.MethodGet, "/api/overview/unpriced", "")
	assert.Equal(t, http.StatusServiceUnavailable, response.StatusCode)

	session.Ready([]engine.OverviewRow{{
		URN:      "urn:pulumi:dev::p::aws:a:A::web",
		Type:     "aws:a:A",
		Unpriced: []string{"Declined by aws-public: no a"},
	}})

	var page UnpricedPage
	require.NoError(t, json.NewDecoder(
		overviewRequest(t, s, http.MethodGet, "/api/overview/unpriced", "").Body).Decode(&page))
	assert.Equal(t, "1 resource has no projected price.", page.Summary)
	require.Len(t, page.Resources, 1)
	assert.Equal(t, "web", page.Resources[0].Name)
	assert.Equal(t, []string{"Declined by aws-public: no a"}, page.Resources[0].Reasons)
}
