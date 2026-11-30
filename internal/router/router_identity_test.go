package router

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// renamedAWSPublic is aws-public v0.2.5: installed as aws-public, reporting
// finfocus-plugin-aws-public.
func renamedAWSPublic() *pluginhost.Client {
	return &pluginhost.Client{
		Name:        "finfocus-plugin-aws-public",
		InstallName: "aws-public",
		Metadata:    &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
}

// postRenameAWSPublic is aws-public after it reports its install name, with
// the catalog alias for its former name.
func postRenameAWSPublic() *pluginhost.Client {
	return &pluginhost.Client{
		Name:        "aws-public",
		InstallName: "aws-public",
		Aliases:     []string{"finfocus-plugin-aws-public"},
		Metadata:    &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
}

func matchedNames(matches []PluginMatch) []string {
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, m.Client.Name)
	}
	return names
}

func TestRouter_EntryMatchesEveryPluginName(t *testing.T) {
	t.Parallel()

	ec2 := engine.ResourceDescriptor{Type: "aws:ec2/instance:Instance"}
	eks := engine.ResourceDescriptor{Type: "aws:eks:Cluster"}
	noFallback := false

	cases := []struct {
		name     string
		client   func() *pluginhost.Client
		spelling string
	}{
		{"install name", renamedAWSPublic, "aws-public"},
		{"reported name", renamedAWSPublic, "finfocus-plugin-aws-public"},
		{"alias after rename", postRenameAWSPublic, "finfocus-plugin-aws-public"},
		{"install name after rename", postRenameAWSPublic, "aws-public"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			t.Run("feature rule restricts the plugin", func(t *testing.T) {
				t.Parallel()
				awsPublic := tc.client()
				r, err := NewRouter(
					WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
						{Name: tc.spelling, Features: []string{"ProjectedCosts"}},
					}}),
					WithClients([]*pluginhost.Client{awsPublic, mockClient("aws-ce", []string{"aws"})}),
				)
				require.NoError(t, err)

				assert.Equal(t, []string{awsPublic.Name, "aws-ce"},
					matchedNames(r.SelectPlugins(context.Background(), ec2, "ProjectedCosts")))
				assert.Equal(t, []string{"aws-ce"},
					matchedNames(r.SelectPlugins(context.Background(), ec2, "ActualCosts")))
				assert.Empty(t, r.UnmatchedEntries())
			})

			t.Run("pattern rule selects the plugin once", func(t *testing.T) {
				t.Parallel()
				awsPublic := tc.client()
				r, err := NewRouter(
					WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
						{
							Name:     tc.spelling,
							Priority: 30,
							Patterns: []config.ResourcePattern{{Type: "regex", Pattern: "aws:eks:.*"}},
						},
					}}),
					WithClients([]*pluginhost.Client{awsPublic, mockClient("aws-ce", []string{"aws"})}),
				)
				require.NoError(t, err)

				matches := r.SelectPlugins(context.Background(), eks, "ProjectedCosts")
				require.Len(t, matches, 2)
				assert.Same(t, awsPublic, matches[0].Client)
				assert.Equal(t, MatchReasonPattern, matches[0].MatchReason)
				assert.Equal(t, "aws-ce", matches[1].Client.Name)
			})

			t.Run("fallback follows the entry", func(t *testing.T) {
				t.Parallel()
				awsPublic := tc.client()
				r, err := NewRouter(
					WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
						{Name: tc.spelling, Fallback: &noFallback},
					}}),
					WithClients([]*pluginhost.Client{awsPublic}),
				)
				require.NoError(t, err)

				assert.False(t, r.ShouldFallback(awsPublic.Name), "the engine asks with the reported name")
				assert.False(t, r.ShouldFallback(tc.spelling))
			})
		})
	}
}

func TestRouter_UnmatchedEntries(t *testing.T) {
	t.Parallel()

	r, err := NewRouter(
		WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
			{Name: "aws-public", Features: []string{"ProjectedCosts"}},
			{Name: "aws-publik", Features: []string{"ActualCosts"}},
			{Name: "aws-ce"},
		}}),
		WithClients([]*pluginhost.Client{renamedAWSPublic(), mockClient("aws-ce", []string{"aws"})}),
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"aws-publik"}, r.UnmatchedEntries())
}

func TestRouter_InstallNameWinsOverReportedName(t *testing.T) {
	t.Parallel()

	impostor := &pluginhost.Client{
		Name:        "aws-public",
		InstallName: "custom",
		Metadata:    &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
	awsPublic := renamedAWSPublic()
	r, err := NewRouter(
		WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
			{Name: "aws-public", Features: []string{"ActualCosts"}},
		}}),
		WithClients([]*pluginhost.Client{impostor, awsPublic}),
	)
	require.NoError(t, err)

	matches := r.SelectPlugins(context.Background(),
		engine.ResourceDescriptor{Type: "aws:ec2/instance:Instance"}, "ProjectedCosts")
	assert.Equal(t, []string{"aws-public"}, matchedNames(matches),
		"the rule applies to the plugin installed as aws-public, so only the impostor answers ProjectedCosts")
}

func TestRouter_ReportedNameEntryRestrictsEveryPluginReportingIt(t *testing.T) {
	t.Parallel()

	first := &pluginhost.Client{
		Name: "shared", InstallName: "shared-us-east-1",
		Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
	second := &pluginhost.Client{
		Name: "shared", InstallName: "shared-us-west-2",
		Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
	other := mockClient("aws-ce", []string{"aws"})
	r, err := NewRouter(
		WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
			{Name: "shared", Features: []string{"ProjectedCosts"}},
		}}),
		WithClients([]*pluginhost.Client{first, second, other}),
	)
	require.NoError(t, err)

	ec2 := engine.ResourceDescriptor{Type: "aws:ec2/instance:Instance"}
	assert.Equal(t, []string{"aws-ce"}, matchedNames(r.SelectPlugins(context.Background(), ec2, "ActualCosts")),
		"the rule written with the shared reported name restricts both plugins, as it did before install names")
	matches := r.SelectPlugins(context.Background(), ec2, "ProjectedCosts")
	require.Len(t, matches, 3, "plugins sharing a reported name are separate plugins")
	assert.Same(t, first, matches[0].Client)
	assert.Same(t, second, matches[1].Client)
	assert.Equal(t, "aws-ce", matches[2].Client.Name)
}

func TestRouter_TwinInstallsKeepTheirOwnRoutes(t *testing.T) {
	t.Parallel()

	twinA := &pluginhost.Client{
		Name: "twin", InstallName: "twin-a",
		Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
	twinB := &pluginhost.Client{
		Name: "twin", InstallName: "twin-b",
		Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
	ec2 := engine.ResourceDescriptor{Type: "aws:ec2/instance:Instance"}
	eks := engine.ResourceDescriptor{Type: "aws:eks:Cluster"}
	glob := []config.ResourcePattern{{Type: "glob", Pattern: "aws:eks:*"}}

	t.Run("automatic pass honors each install's priority", func(t *testing.T) {
		t.Parallel()
		r, err := NewRouter(
			WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
				{Name: "twin-b", Priority: 10},
			}}),
			WithClients([]*pluginhost.Client{twinA, twinB}),
		)
		require.NoError(t, err)

		matches := r.SelectPlugins(context.Background(), ec2, "ProjectedCosts")
		require.Len(t, matches, 2)
		assert.Same(t, twinB, matches[0].Client, "the install the entry ranks higher is asked first")
		assert.Same(t, twinA, matches[1].Client, "the other install stays available as a fallback")
	})

	t.Run("pattern pass does not let one install's rule hide the other's", func(t *testing.T) {
		t.Parallel()
		r, err := NewRouter(
			WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
				{Name: "twin-a", Priority: 1, Patterns: glob},
				{Name: "twin-b", Priority: 20, Patterns: glob},
			}}),
			WithClients([]*pluginhost.Client{twinA, twinB}),
		)
		require.NoError(t, err)

		matches := r.SelectPlugins(context.Background(), eks, "ProjectedCosts")
		require.Len(t, matches, 2)
		assert.Same(t, twinB, matches[0].Client)
		assert.Equal(t, 20, matches[0].Priority)
		assert.Same(t, twinA, matches[1].Client)
	})
}

func TestRouter_ReportedNamePatternStillAppliesToPluginsNotOverridden(t *testing.T) {
	t.Parallel()

	first := &pluginhost.Client{
		Name: "shared", InstallName: "shared-us-east-1",
		Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
	second := &pluginhost.Client{
		Name: "shared", InstallName: "shared-us-west-2",
		Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
	}
	r, err := NewRouter(
		WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
			{Name: "shared", Patterns: []config.ResourcePattern{{Type: "glob", Pattern: "aws:eks:*"}}},
			{Name: "shared-us-east-1", Features: []string{"ActualCosts"}},
		}}),
		WithClients([]*pluginhost.Client{first, second}),
	)
	require.NoError(t, err)

	eks := engine.ResourceDescriptor{Type: "aws:eks:Cluster"}
	matches := r.SelectPlugins(context.Background(), eks, "ProjectedCosts")
	require.Len(t, matches, 1, "the later entry overrides only the plugin installed as shared-us-east-1")
	assert.Same(t, second, matches[0].Client)
	assert.Equal(t, MatchReasonPattern, matches[0].MatchReason)
}

func TestRouter_TwoEntriesForOnePluginUseTheLastOne(t *testing.T) {
	t.Parallel()

	awsPublic := renamedAWSPublic()
	awsPublic.Aliases = []string{"aws-public-legacy"}
	glob := []config.ResourcePattern{{Type: "glob", Pattern: "aws:eks:*"}}
	r, err := NewRouter(
		WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
			{Name: "aws-public", Patterns: glob, Features: []string{"ProjectedCosts"}},
			{Name: "aws-public-legacy", Patterns: glob, Features: []string{"ActualCosts"}},
		}}),
		WithClients([]*pluginhost.Client{awsPublic}),
	)
	require.NoError(t, err)

	eks := engine.ResourceDescriptor{Type: "aws:eks:Cluster"}
	assert.Empty(t, r.SelectPlugins(context.Background(), eks, "ProjectedCosts"),
		"the earlier entry is superseded, so its feature list grants nothing")
	matches := r.SelectPlugins(context.Background(), eks, "ActualCosts")
	require.Len(t, matches, 1, "the plugin is matched once")
	assert.Equal(t, MatchReasonPattern, matches[0].MatchReason)
}

// A plugin whose routing entry lists patterns is matched only by them; the
// automatic provider pass must not offer it other resources of its provider
// (docs: guides/routing.md, "Specialized Plugin Override").
func TestRouter_PatternEntryKeepsPluginOutOfAutomaticPass(t *testing.T) {
	t.Parallel()

	ec2 := engine.ResourceDescriptor{Type: "aws:ec2/instance:Instance"}
	eks := engine.ResourceDescriptor{Type: "aws:eks:Cluster"}
	eksOnly := []config.ResourcePattern{{Type: "glob", Pattern: "aws:eks:*"}}

	t.Run("specialized plugin override", func(t *testing.T) {
		t.Parallel()
		eksCosts := mockClient("eks-costs", []string{"aws"})
		awsPublic := mockClient("aws-public", []string{"aws"})
		r, err := NewRouter(
			WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
				{Name: "eks-costs", Priority: 30, Patterns: eksOnly},
				{Name: "aws-public", Priority: 10},
			}}),
			WithClients([]*pluginhost.Client{eksCosts, awsPublic}),
		)
		require.NoError(t, err)

		ec2Matches := r.SelectPlugins(context.Background(), ec2, "ProjectedCosts")
		require.Len(t, ec2Matches, 1, "eks-costs is routed only by its pattern")
		assert.Same(t, awsPublic, ec2Matches[0].Client)
		assert.Equal(t, MatchReasonAutomatic, ec2Matches[0].MatchReason)

		eksMatches := r.SelectPlugins(context.Background(), eks, "ProjectedCosts")
		require.Len(t, eksMatches, 2)
		assert.Same(t, eksCosts, eksMatches[0].Client)
		assert.Equal(t, MatchReasonPattern, eksMatches[0].MatchReason)
		assert.Same(t, awsPublic, eksMatches[1].Client)
	})

	t.Run("twin installs keep their own entries", func(t *testing.T) {
		t.Parallel()
		twinA := &pluginhost.Client{
			Name: "twin", InstallName: "twin-a",
			Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
		}
		twinB := &pluginhost.Client{
			Name: "twin", InstallName: "twin-b",
			Metadata: &proto.PluginMetadata{SupportedProviders: []string{"aws"}},
		}
		r, err := NewRouter(
			WithConfig(&config.RoutingConfig{Plugins: []config.PluginRouting{
				{Name: "twin-a", Priority: 30, Patterns: eksOnly},
			}}),
			WithClients([]*pluginhost.Client{twinA, twinB}),
		)
		require.NoError(t, err)

		ec2Matches := r.SelectPlugins(context.Background(), ec2, "ProjectedCosts")
		require.Len(t, ec2Matches, 1)
		assert.Same(t, twinB, ec2Matches[0].Client, "the install without patterns serves resources the pattern misses")

		eksMatches := r.SelectPlugins(context.Background(), eks, "ProjectedCosts")
		require.Len(t, eksMatches, 2)
		assert.Same(t, twinA, eksMatches[0].Client)
		assert.Same(t, twinB, eksMatches[1].Client)
	})
}
