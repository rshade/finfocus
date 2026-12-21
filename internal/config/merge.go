package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/rshade/ax-go"
	"gopkg.in/yaml.v3"
)

// Top-level config key names used for shallow merge.
const (
	keyOutput          = "output"
	keyPlugins         = "plugins"
	keyLogging         = "logging"
	keyAnalyzer        = "analyzer"
	keyPluginHost      = "plugin_host"
	keyCost            = "cost"
	keyRouting         = "routing"
	keyOverview        = "overview"
	keyESC             = "esc"
	keyWeb             = "web"
	keyUpdates         = "updates"
	keyPluginDir       = "plugin_dir"
	keyInstalledPlugin = "installed_plugins"
)

// knownTopLevelKeys lists the YAML keys that correspond to exported Config fields.
// Keys not in this list are silently ignored during merge.
//
//nolint:gochecknoglobals // Compile-time constant lookup table.
var knownTopLevelKeys = map[string]bool{
	keyOutput:     true,
	keyPlugins:    true,
	keyLogging:    true,
	keyAnalyzer:   true,
	keyPluginHost: true,
	keyCost:       true,
	keyRouting:    true,
	keyScoring:    true,
	keyOverview:   true,
	keyESC:        true,
	keyWeb:        true,
	keyUpdates:    true,
}

// ShallowMergeYAML loads a Hujson/JSON file (or legacy YAML for backward compatibility)
// and merges its top-level keys onto the target Config. Keys present in the overlay
// replace entire sections in the target. Keys absent in the overlay are left unchanged.
// The overlay is a project config, so every notification destination in an
// overlay cost section is marked as project-sourced and never expands variables.
func ShallowMergeYAML(target *Config, overlayPath string) error {
	if target == nil {
		return errors.New("nil target *Config in ShallowMergeYAML")
	}

	// Read the overlay file
	data, err := os.ReadFile(overlayPath)
	if err != nil {
		return fmt.Errorf("reading overlay file %s: %w", overlayPath, err)
	}

	overlay, err := parseProjectOverlay(data, overlayPath)
	if err != nil {
		return err
	}
	for key := range overlay {
		if pluginRegistryKey(key) != "" {
			return fmt.Errorf("%w: %s", ErrPluginRegistriesGlobalOnly, key)
		}
	}

	// Empty or comment-only file: nothing to merge.
	if len(overlay) == 0 {
		return nil
	}

	for key, rawValue := range overlay {
		if !knownTopLevelKeys[key] {
			continue
		}

		if err = unmarshalSection(target, key, rawValue); err != nil {
			return fmt.Errorf("applying overlay section %q: %w", key, err)
		}
	}

	return nil
}

func parseProjectOverlay(data []byte, path string) (map[string]json.RawMessage, error) {
	// HuJSON preserves support for line comments and trailing commas.
	var overlay map[string]json.RawMessage
	if err := ax.ParseConfig(context.Background(), bytes.NewReader(data), &overlay); err == nil {
		return overlay, nil
	}

	var legacy map[string]any
	if err := yaml.Unmarshal(data, &legacy); err != nil {
		return nil, fmt.Errorf("parsing overlay file from %s (tried Hujson and YAML): %w", path, err)
	}
	overlay = make(map[string]json.RawMessage)
	for key, value := range legacy {
		if !knownTopLevelKeys[key] && pluginRegistryKey(key) == "" {
			continue
		}
		jsonBytes, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("converting overlay section %q to JSON: %w", key, err)
		}
		overlay[key] = jsonBytes
	}
	return overlay, nil
}

func applyCostSection(target *Config, data []byte) error {
	var section CostConfig
	if err := json.Unmarshal(data, &section); err != nil {
		return err
	}
	markProjectDestinations(section.Budgets)
	target.Cost = section
	return nil
}

// unmarshalSection unmarshals raw JSON bytes into the correct field of target
// based on the given key name. Each section is unmarshalled into a fresh
// zero-value to ensure complete replacement (json.Unmarshal merges into
// existing maps, which would violate shallow-merge semantics).
func unmarshalSection(target *Config, key string, data []byte) error {
	switch key {
	case keyOutput:
		return unmarshalValue(data, &target.Output)
	case keyPlugins:
		return unmarshalValue(data, &target.Plugins)
	case keyLogging:
		return unmarshalValue(data, &target.Logging)
	case keyAnalyzer:
		return unmarshalValue(data, &target.Analyzer)
	case keyPluginHost:
		return unmarshalValue(data, &target.PluginHostConfig)
	case keyCost:
		return applyCostSection(target, data)
	case keyRouting:
		return unmarshalPtr(data, &target.Routing)
	case keyScoring:
		return unmarshalPtr(data, &target.Scoring)
	case keyOverview:
		return unmarshalPtr(data, &target.Overview)
	case keyESC:
		return unmarshalPtr(data, &target.ESC)
	case keyWeb:
		return unmarshalPtr(data, &target.Web)
	case keyUpdates:
		return unmarshalValue(data, &target.Updates)
	default:
		// Callers filter keys against knownTopLevelKeys first. This catches a key
		// added to that list without a case here.
		return fmt.Errorf("unknown config key: %s", key)
	}
}

// unmarshalValue unmarshals data into a fresh value and stores it at dst.
func unmarshalValue[T any](data []byte, dst *T) error {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*dst = v
	return nil
}

// unmarshalPtr unmarshals data into a fresh value and points dst at it.
func unmarshalPtr[T any](data []byte, dst **T) error {
	v := new(T)
	if err := json.Unmarshal(data, v); err != nil {
		return err
	}
	*dst = v
	return nil
}
