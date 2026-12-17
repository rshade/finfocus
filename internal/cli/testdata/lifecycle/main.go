// Command lifecycle serves a deterministic projected-cost response for CLI contract tests.
package main

import (
	"context"
	_ "embed"
	"os"

	"github.com/rs/zerolog"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

//go:embed response.json
var response []byte

type source struct{ *pluginsdk.BasePlugin }

func (s *source) Supports(context.Context, *pbc.SupportsRequest) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (s *source) GetProjectedCost(
	context.Context,
	*pbc.GetProjectedCostRequest,
) (*pbc.GetProjectedCostResponse, error) {
	var result pbc.GetProjectedCostResponse
	if err := protojson.Unmarshal(response, &result); err != nil {
		return nil, err
	}
	return &result, nil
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
