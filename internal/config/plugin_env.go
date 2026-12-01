package config

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// PluginEnvPrefix starts every generic plugin setting variable,
// FINFOCUS_PLUGIN_<NAME>_<KEY>.
const PluginEnvPrefix = "FINFOCUS_PLUGIN_"

const legacyPluginEnvPrefix = "PULUMICOST_PLUGIN_"

// PluginEnvName is the process variable for the plugin setting stored under
// plugins.<plugin>.<key>: both names uppercased, with hyphens as underscores.
func PluginEnvName(plugin, key string) string {
	return PluginEnvPrefix + pluginEnvSegment(plugin) + "_" + pluginEnvSegment(key)
}

func pluginEnvSegment(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// pluginEnvNames reads PluginEnvName variables back into a plugin and key.
//
// The mapping alone does not round-trip: aws/ce_region and aws-ce/region share
// one variable. A variable therefore belongs to the known plugin with the
// longest name segment that prefixes it, so FINFOCUS_PLUGIN_AWS_CE_REGION is
// aws-ce/region whenever aws-ce is known. Known plugins are the catalog, the
// installed plugin directories, and the plugins the config files name, so the
// answer for an uninstalled custom plugin can differ between machines. Two
// known names with one segment (foo-bar and foo_bar) match neither. With no
// match, the first segment is the plugin, as before. The key is the plugin's
// stored key with the same segment (log-level for LOG_LEVEL), otherwise the
// lowercased remainder.
type pluginEnvNames struct {
	plugins []pluginEnvName
}

type pluginEnvName struct {
	name    string
	segment string
	keys    map[string]string
}

// newPluginEnvNames builds the resolver from the known plugin names and each
// plugin's stored keys. A plugin with stored keys is known too.
func newPluginEnvNames(known []string, storedKeys map[string][]string) pluginEnvNames {
	names := map[string]struct{}{}
	for _, name := range known {
		names[name] = struct{}{}
	}
	for name := range storedKeys {
		names[name] = struct{}{}
	}
	bySegment := map[string][]string{}
	for name := range names {
		if name == "" {
			continue
		}
		segment := pluginEnvSegment(name)
		bySegment[segment] = append(bySegment[segment], name)
	}
	plugins := make([]pluginEnvName, 0, len(bySegment))
	for segment, owners := range bySegment {
		if len(owners) != 1 {
			continue
		}
		plugins = append(plugins, pluginEnvName{
			name:    owners[0],
			segment: segment,
			keys:    keySegments(storedKeys[owners[0]]),
		})
	}
	slices.SortFunc(plugins, func(a, b pluginEnvName) int {
		return cmp.Or(cmp.Compare(len(b.segment), len(a.segment)), cmp.Compare(a.segment, b.segment))
	})
	return pluginEnvNames{plugins: plugins}
}

// keySegments maps each stored key's segment to the key. A segment two stored
// keys share maps to neither, and the variable keeps its lowercased form.
func keySegments(keys []string) map[string]string {
	out := map[string]string{}
	shared := map[string]bool{}
	for _, key := range keys {
		segment := pluginEnvSegment(key)
		if existing, ok := out[segment]; ok && existing != key {
			shared[segment] = true
		}
		out[segment] = key
	}
	for segment := range shared {
		delete(out, segment)
	}
	return out
}

// parse splits a variable that starts with prefix into its plugin and key.
// It reports false for any other variable and for one with no key, including
// a known plugin's name followed by an empty key (FINFOCUS_PLUGIN_AWS_CE_).
func (n pluginEnvNames) parse(prefix, variable string) (string, string, bool) {
	match, ok := n.match(prefix, variable)
	return match.plugin, match.key, ok
}

// pluginEnvMatch is where a plugin setting variable is filed. known is false
// when no known plugin's name prefixes the variable and the first segment was
// taken as the plugin, which is how a misspelled or ambiguous name ends up as
// a phantom plugin entry.
type pluginEnvMatch struct {
	plugin string
	key    string
	known  bool
}

// match is parse with the known flag (see pluginEnvMatch).
func (n pluginEnvNames) match(prefix, variable string) (pluginEnvMatch, bool) {
	rest, ok := strings.CutPrefix(variable, prefix)
	if !ok {
		return pluginEnvMatch{}, false
	}
	upper := strings.ToUpper(rest)
	for _, plugin := range n.plugins {
		if upper == plugin.segment {
			return pluginEnvMatch{}, false
		}
		keySegment, found := strings.CutPrefix(upper, plugin.segment+"_")
		if !found {
			continue
		}
		if keySegment == "" {
			return pluginEnvMatch{}, false
		}
		key, stored := plugin.keys[keySegment]
		if !stored {
			key = strings.ToLower(keySegment)
		}
		return pluginEnvMatch{plugin: plugin.name, key: key, known: true}, true
	}
	name, key, found := strings.Cut(rest, "_")
	if !found || name == "" || key == "" {
		return pluginEnvMatch{}, false
	}
	return pluginEnvMatch{plugin: strings.ToLower(name), key: strings.ToLower(key)}, true
}

// each calls fn for every environ entry that names a plugin setting under prefix.
func (n pluginEnvNames) each(environ []string, prefix string, fn func(plugin, key, value string)) {
	for _, entry := range environ {
		variable, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if plugin, key, parsed := n.parse(prefix, variable); parsed {
			fn(plugin, key, value)
		}
	}
}

// hasPluginEnv reports whether environ holds a variable under either plugin
// prefix, so a load without one skips reading the plugin directory.
func hasPluginEnv(environ []string) bool {
	return slices.ContainsFunc(environ, func(entry string) bool {
		return strings.HasPrefix(entry, PluginEnvPrefix) || strings.HasPrefix(entry, legacyPluginEnvPrefix)
	})
}

// pluginEnvNames is the resolver for this config: the catalog, the installed
// plugin directories, and the plugins and keys its files set. replaced holds
// the plugins of a file tier whose section the project file replaced, so a
// plugin either file names resolves as the dashboard Config page resolves it.
func (c *Config) pluginEnvNames(replaced map[string]PluginConfig) pluginEnvNames {
	stored := layeredPluginKeys(pluginConfigKeys(replaced), pluginConfigKeys(c.Plugins))
	return newPluginEnvNames(slices.Collect(maps.Keys(c.knownPluginNames())), stored)
}

func pluginConfigKeys(plugins map[string]PluginConfig) map[string][]string {
	keys := make(map[string][]string, len(plugins))
	for name, plugin := range plugins {
		keys[name] = slices.Collect(maps.Keys(plugin.Config))
	}
	return keys
}

// layeredPluginKeys combines each plugin's stored keys from file tiers given
// lowest precedence first. A key whose segment a higher tier also sets is
// dropped, so a variable is filed under the spelling of the file whose value
// it overrides (log-level from the project, not log_level from a global
// section the project replaced). Every plugin a tier names stays known.
func layeredPluginKeys(tiers ...map[string][]string) map[string][]string {
	out := map[string][]string{}
	taken := map[string]map[string]bool{}
	for _, tier := range slices.Backward(tiers) {
		for name, keys := range tier {
			kept := out[name]
			for _, key := range keys {
				if !taken[name][pluginEnvSegment(key)] {
					kept = append(kept, key)
				}
			}
			out[name] = kept
		}
		for name, keys := range out {
			if taken[name] == nil {
				taken[name] = map[string]bool{}
			}
			for _, key := range keys {
				taken[name][pluginEnvSegment(key)] = true
			}
		}
	}
	return out
}

// applyPluginEnv files every plugin setting variable under prefix into c.Plugins.
func (c *Config) applyPluginEnv(names pluginEnvNames, environ []string, prefix string) {
	names.each(environ, prefix, func(plugin, key, value string) {
		if c.Plugins == nil {
			c.Plugins = make(map[string]PluginConfig)
		}
		if c.Plugins[plugin].Config == nil {
			c.Plugins[plugin] = PluginConfig{Config: make(map[string]any)}
		}
		c.Plugins[plugin].Config[key] = value
	})
}
