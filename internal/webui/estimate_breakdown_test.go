package webui

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
)

type breakdownEstimatePlugin struct {
	webEstimatePlugin
}

func (p *breakdownEstimatePlugin) EstimateCost(
	ctx context.Context,
	request *pbc.EstimateCostRequest,
	opts ...grpc.CallOption,
) (*pbc.EstimateCostResponse, error) {
	resp, err := p.webEstimatePlugin.EstimateCost(ctx, request, opts...)
	if err != nil {
		return nil, err
	}
	resp.CostBreakdown = map[string]float64{"storage": 5, "compute": resp.GetCostMonthly() - 5}
	return resp, nil
}

func TestEstimateHTTPReturnsCostBreakdown(t *testing.T) {
	t.Parallel()

	resource := engine.ResourceDescriptor{
		ID: "urn:real", Type: "aws:ec2:Instance", Provider: "aws", Properties: map[string]any{"size": float64(2)},
	}
	eng := engine.New([]*pluginhost.Client{
		{Name: "first", API: &breakdownEstimatePlugin{webEstimatePlugin{rate: 10}}},
	}, nil)
	session := NewSession(context.Background(), SessionOptions{
		EstimateResources: func(context.Context) ([]engine.ResourceDescriptor, error) {
			return []engine.ResourceDescriptor{resource}, nil
		},
	})
	session.SetData(eng, []engine.OverviewRow{{URN: resource.ID, Type: resource.Type}}, engine.DateRange{}, "")
	server := newRunningServer(t, Options{Session: session})

	const baseline = `"baselineBreakdown":[{"costDisplay":"$15.00","name":"compute"},{"costDisplay":"$5.00","name":"storage"}]`
	for _, tc := range []struct {
		name, method, path, body, modified string
	}{
		{
			name: "baseline", method: http.MethodGet, path: "/api/estimate/baseline?urn=urn:real",
			modified: `"modifiedBreakdown":[{"costDisplay":"$15.00","name":"compute"},{"costDisplay":"$5.00","name":"storage"}]`,
		},
		{
			name: "recalculate", method: http.MethodPost, path: "/api/estimate/recalculate",
			body:     `{"urn":"urn:real","overrides":{"size":"3"}}`,
			modified: `"modifiedBreakdown":[{"costDisplay":"$25.00","name":"compute"},{"costDisplay":"$5.00","name":"storage"}]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			resp := overviewRequest(t, server, tc.method, tc.path, tc.body)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			raw, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Contains(t, string(raw), baseline)
			assert.Contains(t, string(raw), tc.modified)
		})
	}
}
