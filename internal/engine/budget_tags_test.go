// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestBudgetTags(t *testing.T) {
	t.Parallel()

	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "LEAK"}
	tests := []struct {
		name       string
		properties map[string]any
		want       map[string]string
	}{
		{
			name:       "tags",
			properties: map[string]any{"tags": map[string]any{"team": "platform"}},
			want:       map[string]string{"team": "platform"},
		},
		{
			name: "tagsAll wins over tags",
			properties: map[string]any{
				"tags":    map[string]any{"team": "platform"},
				"tagsAll": map[string]any{"team": "platform", "env": "prod"},
			},
			want: map[string]string{"team": "platform", "env": "prod"},
		},
		{
			name: "new tags win over a stale tagsAll",
			properties: map[string]any{
				"tags":    map[string]any{"team": "platform"},
				"tagsAll": map[string]any{"team": "data", "ManagedBy": "pulumi"},
			},
			want: map[string]string{"team": "platform", "ManagedBy": "pulumi"},
		},
		{
			name: "secret values and credential-named keys are left out",
			properties: map[string]any{"tags": map[string]any{
				"team": "platform", "owner": secret, "api_token": "abc", "DbPassword": "hunter2",
			}},
			want: map[string]string{"team": "platform"},
		},
		{
			name: "aws-native tags are a list of key and value objects",
			properties: map[string]any{"tags": []any{
				map[string]any{"key": "team", "value": "platform"},
				map[string]any{"key": "env", "value": "prod"},
			}},
			want: map[string]string{"team": "platform", "env": "prod"},
		},
		{
			name: "aws-native secret values and credential-named keys are left out",
			properties: map[string]any{"tags": []any{
				map[string]any{"key": "team", "value": "platform"},
				map[string]any{"key": "owner", "value": secret},
				map[string]any{"key": "api_token", "value": "abc"},
			}},
			want: map[string]string{"team": "platform"},
		},
		{
			name:       "no tags",
			properties: map[string]any{"instanceType": "t3.micro"},
			want:       map[string]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, engine.BudgetTags(tt.properties))
		})
	}
}

func TestBudgetTagIndex(t *testing.T) {
	t.Parallel()

	tagged := func(id, op, team string) engine.ResourceDescriptor {
		return engine.ResourceDescriptor{
			ID: id, Type: "aws:ec2/instance:Instance", Operation: op,
			Properties: map[string]any{"tags": map[string]any{"team": team}},
		}
	}

	index := engine.BudgetTagIndex([]engine.ResourceDescriptor{
		tagged("urn:web", "create", "platform"),
		tagged("urn:old", "delete", "data"),
		tagged("urn:swap", "create-replacement", "after"),
		tagged("urn:swap", "delete-replaced", "before"),
		tagged("urn:swap2", "delete-replaced", "before"),
		tagged("urn:swap2", "create-replacement", "after"),
		{ID: "urn:bare", Type: "aws:s3/bucket:Bucket"},
	})

	assert.Equal(t, map[string]map[string]string{
		"urn:web":   {"team": "platform"},
		"urn:old":   {"team": "data"},
		"urn:swap":  {"team": "after"},
		"urn:swap2": {"team": "after"},
	}, index)
}
