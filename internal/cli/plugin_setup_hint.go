package cli

import (
	"context"
	"sync"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/registry"
)

const noPluginsInstalledWarning = `No plugins are installed, so nothing can be priced. ` +
	`Run "finfocus setup" to install the default public plugins.`

type noPluginsHintKey struct{}

// contextWithNoPluginsHint arms the no-plugins hint for one command, so a command
// that opens plugins more than once prints it once. Structured output modes stay
// unarmed, like other auxiliary messages, so stderr stays one parseable envelope.
func contextWithNoPluginsHint(cmd *cobra.Command, suppressAux bool) context.Context {
	ctx := cmd.Context()
	if output, _ := cmd.Flags().GetString("output"); suppressAux || isStructuredOutputFormat(output) {
		return ctx
	}
	return context.WithValue(ctx, noPluginsHintKey{}, &sync.Once{})
}

// warnIfNoPluginsInstalled queues the setup hint on the command's deferred warning
// sink when no plugin is installed at all. Callers invoke it only when opening
// connected no plugin; the installed-plugin check keeps a plugin that is
// installed but fails to start from triggering it. The sink keeps the hint off
// the overview TUI until it exits.
func warnIfNoPluginsInstalled(ctx context.Context, reg *registry.Registry) {
	once, armed := ctx.Value(noPluginsHintKey{}).(*sync.Once)
	if !armed {
		return
	}
	installed, _, err := reg.ListLatestPlugins()
	if err != nil || len(installed) > 0 {
		return
	}
	once.Do(func() {
		escWarnFrom(ctx).Warn(noPluginsInstalledWarning)
	})
}
