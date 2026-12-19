package pluginhost

import pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

// CapabilityUseForTest returns core's name or skip classification for
// capability, and whether capabilityUses lists it at all.
func CapabilityUseForTest(capability pbc.PluginCapability) (string, string, bool) {
	use, ok := capabilityUses[capability]
	return use.name, use.skipped, ok
}
