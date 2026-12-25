package ingest_test

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/ingest"
)

func TestMapTerraformResource_KeepsTagKeys(t *testing.T) {
	t.Parallel()

	tags := map[string]any{"cost_center": "ops", "costCenter": "other"}
	desc, err := ingest.MapTerraformResource(
		ingest.TerraformStateResource{Type: "aws_instance", Name: "web"},
		ingest.TerraformStateInstance{Attributes: map[string]any{
			"tags_all":          tags,
			"root_block_device": []any{map[string]any{"volume_size": 8.0, "tags": tags}},
		}})
	require.NoError(t, err)
	assert.Equal(t, tags, desc.Properties["tagsAll"])
	assert.Equal(t, []any{map[string]any{"volumeSize": 8.0, "tags": tags}}, desc.Properties["rootBlockDevice"])
}

func TestTerraformPlan_KeepsTagKeys(t *testing.T) {
	t.Parallel()

	parser := &ingest.TerraformPlanParser{}
	response, err := parser.Parse(t.Context(), ingest.TerraformPlanRequest([]byte(
		`{"format_version":"1.2","resource_changes":[{"address":"aws_instance.web","mode":"managed",`+
			`"type":"aws_instance","change":{"actions":["create"],"after":{"tags":{"cost_center":"ops"}},`+
			`"after_unknown":{"private_ip":true,"tags":{"owner_id":true}}}}]}`)))
	require.NoError(t, err)
	require.Len(t, response.GetResources(), 1)
	resource := response.GetResources()[0]
	assert.Equal(t, map[string]any{"tags": map[string]any{"cost_center": "ops"}},
		withoutTerraformKeys(resource.GetResource().GetAttributes().AsMap()))
	assert.ElementsMatch(t, []string{"privateIp", "tags.owner_id"}, resource.GetUnknownProperties())
}

func withoutTerraformKeys(properties map[string]any) map[string]any {
	maps.DeleteFunc(properties, func(key string, _ any) bool { return strings.HasPrefix(key, "terraform:") })
	return properties
}

func TestMapTerraformResource_LeavesOutSensitiveValues(t *testing.T) {
	t.Parallel()

	const attributes = `{"id":"i-1","arn":"arn:1","instance_type":"t3.micro",` +
		`"tags":{"env":"dev","note":"hidden"},"disk":[{"size":1,"key":"k0"},{"size":2,"key":"k1"}]}`
	attr := func(name string) string { return `{"type":"get_attr","value":"` + name + `"}` }
	tests := []struct {
		name, sensitive string
		want            map[string]any
		hidden          []string
	}{
		{name: "no marks", sensitive: `[]`, want: map[string]any{
			"tags": map[string]any{"env": "dev", "note": "hidden"}, "instanceType": "t3.micro",
		}},
		{
			name:      "one tag",
			sensitive: `[[` + attr("tags") + `,{"type":"index","value":{"value":"note","type":"string"}}]]`,
			want:      map[string]any{"tags": map[string]any{"env": "dev"}, "instanceType": "t3.micro"},
		},
		{name: "whole map and id", sensitive: `[[` + attr("tags") + `],[` + attr("id") + `],[` + attr("arn") + `]]`,
			want:   map[string]any{"instanceType": "t3.micro"},
			hidden: []string{"tags", "id", "arn", ingest.PropertyTerraformCloudID, ingest.PropertyTerraformARN}},
		{
			name: "two list elements",
			sensitive: `[[` + attr("disk") + `,{"type":"index","value":{"value":0,"type":"number"}},` +
				attr(
					"key",
				) + `],[` + attr("disk") + `,{"type":"index","value":{"value":1,"type":"number"}},` + attr("key") + `]]`,
			want: map[string]any{"disk": []any{map[string]any{"size": 1.0}, map[string]any{"size": 2.0}}},
		},
		{
			name:      "index past the list",
			sensitive: `[[` + attr("disk") + `,{"type":"index","value":{"value":1e9,"type":"number"}}]]`,
			want:      map[string]any{"instanceType": "t3.micro"},
			hidden:    []string{"disk"},
		},
		{
			name:      "index too large for an int",
			sensitive: `[[` + attr("disk") + `,{"type":"index","value":{"value":1e20,"type":"number"}}]]`,
			want:      map[string]any{"instanceType": "t3.micro"},
			hidden:    []string{"disk"},
		},
		{
			name:      "fractional index",
			sensitive: `[[` + attr("disk") + `,{"type":"index","value":{"value":0.5,"type":"number"}}]]`,
			want:      map[string]any{"instanceType": "t3.micro"},
			hidden:    []string{"disk"},
		},
		{name: "absent attribute", sensitive: `[[` + attr("password") + `]]`,
			want: map[string]any{"instanceType": "t3.micro"}, hidden: []string{"password"}},
		{name: "unreadable path", sensitive: `["tags"]`, hidden: []string{"tags", "instanceType"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var instance ingest.TerraformStateInstance
			require.NoError(t, json.Unmarshal(
				[]byte(`{"attributes":`+attributes+`,"sensitive_attributes":`+tt.sensitive+`}`), &instance))
			desc, err := ingest.MapTerraformResource(
				ingest.TerraformStateResource{Type: "aws_instance", Name: "web"}, instance)
			require.NoError(t, err)
			for key, want := range tt.want {
				assert.Equal(t, want, desc.Properties[key], key)
			}
			for _, key := range tt.hidden {
				assert.NotContains(t, desc.Properties, key)
			}
		})
	}
}
