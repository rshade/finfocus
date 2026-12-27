// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package history_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/history"
)

func TestTagMap(t *testing.T) {
	t.Parallel()

	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "LEAK"}
	tests := []struct {
		name  string
		value any
		want  map[string]string
	}{
		{
			name:  "map of any",
			value: map[string]any{"team": "platform", "size": float64(3)},
			want:  map[string]string{"team": "platform", "size": "3"},
		},
		{
			name:  "map of string",
			value: map[string]string{"team": "platform"},
			want:  map[string]string{"team": "platform"},
		},
		{
			name: "aws-native list of key and value objects",
			value: []any{
				map[string]any{"key": "team", "value": "platform"},
				map[string]any{"key": "env", "value": "prod"},
			},
			want: map[string]string{"team": "platform", "env": "prod"},
		},
		{
			name: "list entries without a string key are skipped",
			value: []any{
				map[string]any{"value": "orphan"},
				map[string]any{"key": "", "value": "blank"},
				"not-an-object",
				map[string]any{"key": "team", "value": "platform"},
			},
			want: map[string]string{"team": "platform"},
		},
		{
			name:  "list entry without a value keeps the key with an empty value",
			value: []any{map[string]any{"key": "flag"}},
			want:  map[string]string{"flag": ""},
		},
		{
			name: "secret values are left out of both shapes",
			value: []any{
				map[string]any{"key": "team", "value": "platform"},
				map[string]any{"key": "owner", "value": secret},
			},
			want: map[string]string{"team": "platform"},
		},
		{
			name: "credential-named keys are left out of both shapes",
			value: []any{
				map[string]any{"key": "team", "value": "platform"},
				map[string]any{"key": "api_token", "value": "abc"},
			},
			want: map[string]string{"team": "platform"},
		},
		{
			name:  "credential-named key in a map",
			value: map[string]any{"team": "platform", "DbPassword": "hunter2"},
			want:  map[string]string{"team": "platform"},
		},
		{
			name:  "secret value in a map",
			value: map[string]any{"team": "platform", "owner": secret},
			want:  map[string]string{"team": "platform"},
		},
		{
			name:  "a tags value that is itself a secret is not read as tags",
			value: map[string]any{"4dabf18193072939515e22adb298388d": "1", "plaintext": `{"team":"platform"}`},
			want:  map[string]string{},
		},
		{
			name: "credentials nested in a value are left out",
			value: map[string]any{
				"owner": map[string]any{"name": "ops", "password": "LEAK", "extra": secret},
				"teams": []any{map[string]any{"id": "a", "api_token": "LEAK"}, secret, "b"},
			},
			want: map[string]string{"owner": "map[name:ops]", "teams": "[map[id:a] b]"},
		},
		{
			name:  "a value with only nested credentials is left out",
			value: map[string]any{"team": "platform", "owner": map[string]any{"password": "LEAK"}},
			want:  map[string]string{"team": "platform"},
		},
		{
			name:  "an empty nested value is kept",
			value: map[string]any{"owner": map[string]any{}},
			want:  map[string]string{"owner": "map[]"},
		},
		{name: "nil", value: nil, want: map[string]string{}},
		{name: "unsupported type", value: "team=platform", want: map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, history.TagMap(tt.value))
		})
	}
}

func TestExtractTagsFromProperties(t *testing.T) {
	t.Parallel()

	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "LEAK"}
	tests := []struct {
		name       string
		properties map[string]any
		want       map[string]string
	}{
		{
			name: "tagsAll wins over tags",
			properties: map[string]any{
				"tags":    map[string]any{"team": "platform"},
				"tagsAll": map[string]any{"team": "platform", "env": "prod"},
			},
			want: map[string]string{"team": "platform", "env": "prod"},
		},
		{
			name: "aws-native list tags",
			properties: map[string]any{"tags": []any{
				map[string]any{"key": "team", "value": "platform"},
			}},
			want: map[string]string{"team": "platform"},
		},
		{
			name: "empty tagsAll falls back to tags",
			properties: map[string]any{
				"tagsAll": map[string]any{},
				"tags":    map[string]any{"team": "platform"},
			},
			want: map[string]string{"team": "platform"},
		},
		{
			name:       "secret values are left out",
			properties: map[string]any{"tags": map[string]any{"team": "platform", "owner": secret}},
			want:       map[string]string{"team": "platform"},
		},
		{name: "nil properties", properties: nil, want: map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, history.ExtractTagsFromProperties(tt.properties))
		})
	}
}
