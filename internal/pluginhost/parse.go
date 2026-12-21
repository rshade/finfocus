package pluginhost

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

const (
	// CapabilityCostParse is the normalized plugin capability name for CostParseService.
	CapabilityCostParse = "cost_parse"

	// MetadataParseFormats is the GetPluginInfo metadata key listing comma-separated parse formats.
	MetadataParseFormats = "parse_formats"
	// MetadataParseInputModes is the GetPluginInfo metadata key listing comma-separated input modes ("content", "path").
	MetadataParseInputModes = "parse_input_modes"
	// MetadataParseMaxInputBytes is the GetPluginInfo metadata key advertising the raw input byte limit.
	MetadataParseMaxInputBytes = "parse_max_input_bytes"

	// ParseInputModeContent indicates in-memory ParseFileSet input submission.
	ParseInputModeContent = "content"
	// ParseInputModePath indicates root_path directory traversal input submission.
	ParseInputModePath = "path"
)

// ParseLimits holds the CostParseService discovery metadata advertised by a plugin.
type ParseLimits struct {
	Formats       []string
	InputModes    []string
	MaxInputBytes int64
}

// ParseLimits reads CostParseService discovery metadata from the client's PluginMetadata.
func (c *Client) ParseLimits() ParseLimits {
	if c == nil || c.Metadata == nil || len(c.Metadata.Metadata) == 0 {
		return ParseLimits{}
	}
	md := c.Metadata.Metadata
	var limits ParseLimits
	if raw := md[MetadataParseFormats]; raw != "" {
		limits.Formats = splitTrimmedCSV(raw)
	}
	if raw := md[MetadataParseInputModes]; raw != "" {
		limits.InputModes = splitTrimmedCSV(raw)
	}
	if raw := strings.TrimSpace(md[MetadataParseMaxInputBytes]); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			limits.MaxInputBytes = n
		}
	}
	return limits
}

// SupportsParseFormat reports whether the client advertises CapabilityCostParse
// and lists format in its parse_formats metadata.
func (c *Client) SupportsParseFormat(format string) bool {
	if c == nil || format == "" || !c.HasCapability(CapabilityCostParse) {
		return false
	}
	return slices.Contains(c.ParseLimits().Formats, format)
}

// SupportsParseInputMode reports whether the client advertises CapabilityCostParse
// and lists mode ("content" or "path") in its parse_input_modes metadata.
func (c *Client) SupportsParseInputMode(mode string) bool {
	if c == nil || mode == "" || !c.HasCapability(CapabilityCostParse) {
		return false
	}
	return slices.Contains(c.ParseLimits().InputModes, mode)
}

// Parse invokes CostParseService.Parse on the plugin connection without expanding
// the legacy CostSourceClient interface used by cost-only plugins and mocks.
func (c *Client) Parse(ctx context.Context, req *pbc.ParseRequest) (*pbc.ParseResponse, error) {
	if c == nil || !c.HasCapability(CapabilityCostParse) {
		return nil, status.Error(
			codes.FailedPrecondition,
			"plugin does not advertise cost_parse capability",
		)
	}
	if c.Conn == nil {
		return nil, errors.New("cost parse plugin connection unavailable")
	}
	if req == nil {
		return nil, errors.New("parse request is nil")
	}
	return pbc.NewCostParseServiceClient(c.Conn).Parse(ctx, req)
}

// SelectParserPlugin returns the first loaded plugin that advertises
// CapabilityCostParse along with the requested format and input mode.
// Returns nil when no matching parser plugin is loaded.
func SelectParserPlugin(clients []*Client, format, mode string) *Client {
	for _, client := range clients {
		if client == nil {
			continue
		}
		if client.SupportsParseFormat(format) && client.SupportsParseInputMode(mode) {
			return client
		}
	}
	return nil
}

func splitTrimmedCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
