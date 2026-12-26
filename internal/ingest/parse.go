package ingest

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
)

// PropertyUnknownProperties is the engine-only copy of ParseResponse unknown_properties
// for plugin-parsed resources.
const PropertyUnknownProperties = "finfocus:unknownProperties"

// AdaptParseResponse converts a CostParseService ParseResponse into engine
// ResourceDescriptor values. It is format-agnostic and works for any parser
// plugin format (CloudFormation, Bicep, Helm, Kustomize, etc.).
func AdaptParseResponse(response *pbc.ParseResponse) []engine.ResourceDescriptor {
	if response == nil {
		return nil
	}
	out := make([]engine.ResourceDescriptor, 0, len(response.GetResources()))
	for _, parsed := range response.GetResources() {
		if parsed == nil || parsed.GetResource() == nil {
			continue
		}
		res := parsed.GetResource()
		props := parsedResourceProperties(parsed)
		op, replacement := mapParseAction(parsed.GetAction())
		out = append(out, engine.ResourceDescriptor{
			Origin:              engine.OriginPlan,
			Type:                res.GetResourceType(),
			ID:                  parsed.GetSourceId(),
			Provider:            res.GetProvider(),
			Properties:          props,
			Operation:           op,
			Replacement:         replacement,
			BaselineUnavailable: op == engine.DiffOperationUpdate || replacement,
		})
	}
	return out
}

func parsedResourceProperties(parsed *pbc.ParsedResource) map[string]any {
	res := parsed.GetResource()
	props := structToMap(res.GetAttributes())
	if region := res.GetRegion(); region != "" {
		if _, exists := props["region"]; !exists {
			props["region"] = region
		}
	}
	if sku := res.GetSku(); sku != "" {
		if _, exists := props["sku"]; !exists {
			props["sku"] = sku
		}
	}
	if tags := res.GetTags(); len(tags) > 0 {
		if _, exists := props["tags"]; !exists {
			tagMap := make(map[string]any, len(tags))
			for k, v := range tags {
				tagMap[k] = v
			}
			props["tags"] = tagMap
		}
	}
	if paths := parsed.GetUnknownProperties(); len(paths) > 0 {
		copied := make([]any, len(paths))
		for i, p := range paths {
			copied[i] = p
		}
		props[PropertyUnknownProperties] = copied
	}
	return props
}

func mapParseAction(action pbc.ParseAction) (string, bool) {
	switch action {
	case pbc.ParseAction_PARSE_ACTION_CREATE:
		return engine.DiffOperationCreate, false
	case pbc.ParseAction_PARSE_ACTION_UPDATE:
		return engine.DiffOperationUpdate, false
	case pbc.ParseAction_PARSE_ACTION_DELETE:
		return engine.DiffOperationDelete, false
	case pbc.ParseAction_PARSE_ACTION_REPLACE:
		return "replace", true
	case pbc.ParseAction_PARSE_ACTION_NO_CHANGE:
		return engine.DiffOperationSame, false
	case pbc.ParseAction_PARSE_ACTION_UNSPECIFIED:
		return "", false
	default:
		return "", false
	}
}

// BuildParseFileRequest reads a single file into a content-mode ParseRequest,
// enforcing maxBytes when maxBytes > 0.
func BuildParseFileRequest(
	format, filePath string,
	maxBytes int64,
	options *structpb.Struct,
) (*pbc.ParseRequest, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("opening input file %q: %w", filePath, err)
	}
	defer file.Close()

	var raw []byte
	if maxBytes > 0 {
		raw, err = io.ReadAll(io.LimitReader(file, maxBytes+1))
		if err != nil {
			return nil, fmt.Errorf("reading input file %q: %w", filePath, err)
		}
		if int64(len(raw)) > maxBytes {
			return nil, fmt.Errorf(
				"input file %q exceeds parser limit of %d bytes (parse_max_input_bytes)",
				filePath,
				maxBytes,
			)
		}
	} else {
		raw, err = io.ReadAll(file)
		if err != nil {
			return nil, fmt.Errorf("reading input file %q: %w", filePath, err)
		}
	}

	name := filepath.Base(filePath)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return nil, fmt.Errorf("invalid input file name for %q", filePath)
	}

	return &pbc.ParseRequest{
		Format: format,
		Input: &pbc.ParseRequest_Files{
			Files: &pbc.ParseFileSet{
				Files: []*pbc.ParseFile{{
					Path:    filepath.ToSlash(name),
					Content: raw,
				}},
			},
		},
		Options: options,
	}, nil
}

// BuildParseRootPathRequest constructs a path-mode ParseRequest rooted at rootPath.
func BuildParseRootPathRequest(
	format, rootPath string,
	options *structpb.Struct,
) (*pbc.ParseRequest, error) {
	absPath, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, fmt.Errorf("resolving input path %q: %w", rootPath, err)
	}
	return &pbc.ParseRequest{
		Format: format,
		Input: &pbc.ParseRequest_RootPath{
			RootPath: absPath,
		},
		Options: options,
	}, nil
}

// BuildParseOptions parses repeatable "key=value" entries into a protobuf Struct.
// Dot-separated keys create nested objects (for example,
// "parameters.AWS::Region=us-east-1" produces {"parameters":{"AWS::Region":"us-east-1"}}).
// An option can hold a secret and its error is logged, so no error prints a
// value, or an entry whose value can't be told from its key.
func BuildParseOptions(entries []string) (*structpb.Struct, error) {
	if len(entries) == 0 {
		return nil, nil //nolint:nilnil // nil options omits the optional proto field.
	}
	root := make(map[string]any)
	for i, entry := range entries {
		key, value, ok := strings.Cut(entry, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid --parse-option entry %d: expected key=value", i+1)
		}
		if err := setNestedOption(root, key, value); err != nil {
			return nil, err
		}
	}
	st, err := structpb.NewStruct(root)
	if err != nil {
		// structpb rejects only text that is not UTF-8, and its error quotes it.
		return nil, errors.New("invalid --parse-option: a key or value is not valid UTF-8")
	}
	return st, nil
}

func setNestedOption(root map[string]any, key, value string) error {
	parts := strings.Split(key, ".")
	curr := root
	for i := range len(parts) - 1 {
		segment := strings.TrimSpace(parts[i])
		if segment == "" {
			return fmt.Errorf("invalid --parse-option key %q: empty path segment", key)
		}
		existing, exists := curr[segment]
		if !exists {
			next := make(map[string]any)
			curr[segment] = next
			curr = next
			continue
		}
		next, ok := existing.(map[string]any)
		if !ok {
			return fmt.Errorf("conflicting --parse-option key %q: %q is already a scalar value", key, segment)
		}
		curr = next
	}
	leaf := strings.TrimSpace(parts[len(parts)-1])
	if leaf == "" {
		return fmt.Errorf("invalid --parse-option key %q: empty leaf key", key)
	}
	if _, isMap := curr[leaf].(map[string]any); isMap {
		return fmt.Errorf("conflicting --parse-option key %q: %q is already a nested object", key, leaf)
	}
	curr[leaf] = value
	return nil
}
