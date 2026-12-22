package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/registry"
)

// TestFormatProviders tests the provider list formatting function.
// This validates T071 - SupportedProviders display formatting.
func TestFormatProviders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		providers []string
		expected  string
	}{
		{
			name:      "empty providers is global",
			providers: []string{},
			expected:  "*",
		},
		{
			name:      "nil providers is global",
			providers: nil,
			expected:  "*",
		},
		{
			name:      "wildcard is global",
			providers: []string{"*"},
			expected:  "*",
		},
		{
			name:      "single provider",
			providers: []string{"aws"},
			expected:  "aws",
		},
		{
			name:      "multiple providers",
			providers: []string{"aws", "gcp"},
			expected:  "aws, gcp",
		},
		{
			name:      "three providers",
			providers: []string{"aws", "gcp", "azure"},
			expected:  "aws, gcp, azure",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := formatProviders(tt.providers)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestFormatCapabilities tests the capabilities list formatting function.
// This validates T072 - capabilities display formatting.
func TestFormatCapabilities(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		capabilities []string
		expected     string
	}{
		{
			name:         "empty capabilities shows dash",
			capabilities: []string{},
			expected:     "-",
		},
		{
			name:         "nil capabilities shows dash",
			capabilities: nil,
			expected:     "-",
		},
		{
			name:         "single capability",
			capabilities: []string{"ProjectedCosts"},
			expected:     "ProjectedCosts",
		},
		{
			name:         "default capabilities",
			capabilities: []string{"ProjectedCosts", "ActualCosts"},
			expected:     "ProjectedCosts, ActualCosts",
		},
		{
			name:         "all capabilities",
			capabilities: []string{"ProjectedCosts", "ActualCosts", "Recommendations", "Carbon"},
			expected:     "ProjectedCosts, ActualCosts, Recommendations, Carbon",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := formatCapabilities(tt.capabilities)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestPluginListRowsUseInstallVersion keeps the version column on the
// install directory name when only the active binary was started.
func TestPluginListRowsUseInstallVersion(t *testing.T) {
	t.Parallel()

	rows := []enrichedPluginInfo{
		{
			PluginInfo: registry.PluginInfo{
				Name:    "aws-public",
				Version: "v0.2.0",
				Path:    "/plugins/aws-public/v0.2.0/finfocus-plugin-aws-public",
			},
			SpecVersion:        "v0.7.6",
			RuntimeVersion:     "0.2.0",
			SupportedProviders: []string{"aws"},
			SupportedResources: map[string]*pbc.ProviderResources{"aws": {
				ResourceTypes: []string{
					"aws:ec2/*",
				},
				Regions:      []string{"us-east-1"},
				BillingModes: []string{"per_hour"},
			}},
			Capabilities: []string{"projected_costs"},
			Active:       true,
			probed:       true,
		},
		{
			PluginInfo: registry.PluginInfo{
				Name:    "aws-public",
				Version: "v0.1.9",
				Path:    "/plugins/aws-public/v0.1.9/finfocus-plugin-aws-public",
			},
			SpecVersion:    notAvailable,
			RuntimeVersion: notAvailable,
		},
	}

	var jsonBuf bytes.Buffer
	require.NoError(t, renderPluginsJSON(&jsonBuf, rows))
	var entries []PluginJSONEntry
	require.NoError(t, json.Unmarshal(jsonBuf.Bytes(), &entries))
	require.Len(t, entries, 2)
	assert.Equal(t, "v0.2.0", entries[0].Version)
	assert.Equal(t, "0.2.0", entries[0].RuntimeVersion)
	assert.Equal(t, []string{"aws"}, entries[0].SupportedProviders)
	require.Contains(t, entries[0].SupportedResources, "aws")
	assert.Equal(t, []string{"aws:ec2/*"}, entries[0].SupportedResources["aws"].GetResourceTypes())
	assert.Equal(t, []string{"us-east-1"}, entries[0].SupportedResources["aws"].GetRegions())
	assert.Equal(t, []string{"per_hour"}, entries[0].SupportedResources["aws"].GetBillingModes())
	assert.Empty(t, entries[1].SupportedResources)
	assert.Equal(t, "v0.1.9", entries[1].Version)
	assert.Equal(t, notAvailable, entries[1].RuntimeVersion)
	assert.Nil(t, entries[1].SupportedProviders)
	assert.Nil(t, entries[1].Capabilities)
	assert.False(t, entries[1].Active)

	var tableBuf bytes.Buffer
	writer := tabwriter.NewWriter(&tableBuf, 0, 0, 2, ' ', 0)
	require.NoError(t, writePluginTable(writer, rows, false, true))
	var versions []string
	for _, line := range strings.Split(tableBuf.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "aws-public" {
			versions = append(versions, fields[1])
		}
	}
	assert.Equal(t, []string{"v0.2.0", "v0.1.9"}, versions)
}

type deadlineLauncher struct {
	remaining time.Duration
	hasLimit  bool
}

func (l *deadlineLauncher) Start(
	ctx context.Context, _ string, _ ...string,
) (*grpc.ClientConn, func() error, error) {
	deadline, ok := ctx.Deadline()
	l.hasLimit = ok
	l.remaining = time.Until(deadline)
	return nil, nil, errors.New("not started")
}

// TestFetchSinglePluginMetadataUsesProbeTimeout gives `plugin list` the same
// launch budget as the dashboard's plugin probe, so a large plugin's first
// start is not reported as failed while it is still loading.
func TestFetchSinglePluginMetadataUsesProbeTimeout(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	launcher := &deadlineLauncher{}
	result := fetchSinglePluginMetadata(context.Background(), launcher, registry.PluginInfo{
		Name:    "slow",
		Version: "v1.0.0",
		Path:    "/plugins/slow/v1.0.0/finfocus-plugin-slow",
	})

	require.True(t, launcher.hasLimit, "the launch must have a deadline")
	assert.Greater(t, launcher.remaining, pluginProbeTimeout-time.Second)
	assert.LessOrEqual(t, launcher.remaining, pluginProbeTimeout)
	assert.Contains(t, result.Notes, "Failed: ")
}
