// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package history

import (
	"fmt"

	"github.com/rshade/finfocus/internal/config"
)

// TagMap converts a resource's tags property into a flat map. It accepts the
// map form most providers use ({"team": "platform"}) and the list form that
// aws-native uses ([{"key": "team", "value": "platform"}]). List entries
// without a non-empty string key are skipped. Credential-named keys
// (config.IsCredentialName) and Pulumi secret values are left out, and a tags
// value that is itself a secret yields no tags. Any other value returns an
// empty map.
func TagMap(value any) map[string]string {
	result := make(map[string]string)
	if IsPulumiSecret(value) {
		return result
	}
	switch tags := value.(type) {
	case map[string]string:
		for key, val := range tags {
			addTag(result, key, val)
		}
	case map[string]any:
		for key, val := range tags {
			addTag(result, key, val)
		}
	case []any:
		for _, item := range tags {
			if entry, ok := item.(map[string]any); ok {
				key, _ := entry["key"].(string)
				addTag(result, key, entry["value"])
			}
		}
	}
	return result
}

// addTag stores one tag unless its key is empty or credential-named, or its
// value is a Pulumi secret.
func addTag(result map[string]string, key string, value any) {
	if key == "" || config.IsCredentialName(key) || IsPulumiSecret(value) {
		return
	}
	result[key] = tagValueString(value)
}

func tagValueString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		return fmt.Sprintf("%v", v)
	}
}
