// Command lifecycle serves a deterministic projected-cost response for CLI contract tests.
package main

import (
	"context"
	_ "embed"
	"os"
	"strings"

	"github.com/rs/zerolog"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

//go:embed response.json
var response []byte

//go:embed years.json
var yearsBody []byte

//go:embed unpriced.json
var unpricedBody []byte

type source struct{ *pluginsdk.BasePlugin }

func (s *source) Supports(context.Context, *pbc.SupportsRequest) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (s *source) GetProjectedCost(
	_ context.Context,
	req *pbc.GetProjectedCostRequest,
) (*pbc.GetProjectedCostResponse, error) {
	var result pbc.GetProjectedCostResponse
	if err := protojson.Unmarshal(responseFor(req.GetResource().GetId()), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// responseFor selects the calendar by the resource name at the end of the URN.
// Anything else keeps the period calendar, including the original ::new resource.
func responseFor(id string) []byte {
	switch {
	case strings.HasSuffix(id, "::years"):
		return yearsBody
	case strings.HasSuffix(id, "::unpriced"):
		return unpricedBody
	default:
		return response
	}
}
func main() {
	logger := zerolog.New(os.Stderr)
	if err := pluginsdk.Serve(
		context.Background(),
		pluginsdk.ServeConfig{
			Plugin: &source{pluginsdk.NewBasePlugin("lifecycle")},
			PluginInfo: pluginsdk.NewPluginInfo(
				"lifecycle",
				"v0.1.0",
				pluginsdk.WithCapabilities(pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS),
			),
			Logger: &logger,
		},
	); err != nil {
		logger.Fatal().Err(err).Msg("serve fixture")
	}
}
