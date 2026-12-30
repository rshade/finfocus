// Command finfocus-plugin-tag-policy serves required-tag policy checks.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/rs/zerolog"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"

	tagpolicy "github.com/rshade/finfocus/plugins/tag-policy"
)

// version is set by the build and monorepo release workflows.
var version = "v0.0.0-dev"

func main() { os.Exit(run()) }

func run() int {
	logger := zerolog.New(os.Stderr).With().Timestamp().Str("plugin", tagpolicy.PluginName).Logger()
	path := tagpolicy.ConfigFromEnv(os.Getenv)
	var policy tagpolicy.Policy
	if path != "" {
		loaded, err := tagpolicy.Load(path)
		if err != nil {
			logger.Error().Err(err).Msg("invalid tag policy configuration")
			return 1
		}
		policy = loaded
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := pluginsdk.Serve(ctx, pluginsdk.ServeConfig{
		Plugin: tagpolicy.New(policy), PluginInfo: tagpolicy.Info(version), Logger: &logger,
	}); err != nil {
		logger.Error().Err(err).Msg("plugin server error")
		return 1
	}
	return 0
}
