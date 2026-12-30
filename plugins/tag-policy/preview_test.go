package tagpolicy

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

type previewFile struct {
	Steps []struct {
		NewState struct {
			Type   string         `json:"type"`
			Inputs map[string]any `json:"inputs"`
		} `json:"newState"`
	} `json:"steps"`
}

// previewResources reads a Pulumi preview and keeps the properties the host
// would send: nested inputs, with Pulumi's __ keys removed.
func previewResources(t *testing.T, path string) []*pbc.ResourceDescriptor {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var preview previewFile
	require.NoError(t, json.Unmarshal(data, &preview))
	resources := make([]*pbc.ResourceDescriptor, 0, len(preview.Steps))
	for _, step := range preview.Steps {
		if step.NewState.Type == "" {
			continue
		}
		cleaned := dropInternal(step.NewState.Inputs)
		attrs, structErr := structpb.NewStruct(cleaned)
		require.NoError(t, structErr)
		provider := step.NewState.Type
		if i := strings.IndexByte(provider, ':'); i >= 0 {
			provider = provider[:i]
		}
		resources = append(resources, &pbc.ResourceDescriptor{
			Provider: provider, ResourceType: step.NewState.Type, Attributes: attrs,
		})
	}
	return resources
}

func dropInternal(values map[string]any) map[string]any {
	if values == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		if strings.HasPrefix(key, "__") {
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			out[key] = dropInternal(nested)
			continue
		}
		out[key] = value
	}
	return out
}
