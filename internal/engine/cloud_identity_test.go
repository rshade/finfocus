package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestCloudIdentity(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:ec2:us-east-1:123456789012:instance/i-1"
	tests := []struct {
		name  string
		props map[string]any
		want  string
	}{
		{name: "no properties"},
		{
			name:  "the cloud id wins",
			props: map[string]any{PropertyPulumiCloudID: "i-1", PropertyPulumiARN: arn},
			want:  "i-1",
		},
		{name: "the ARN without a cloud id", props: map[string]any{PropertyPulumiARN: arn}, want: arn},
		{
			name:  "terraform",
			props: map[string]any{propertyTerraformCloudID: "i-1", propertyTerraformARN: arn}, want: "i-1",
		},
		{name: "terraform without a cloud id", props: map[string]any{propertyTerraformARN: arn}, want: arn},
		{name: "a plain arn input can name another resource", props: map[string]any{"arn": arn}},
		{
			name:  "an unknown id falls back to the ARN",
			props: map[string]any{PropertyPulumiCloudID: proto.UnknownPulumiValue, PropertyPulumiARN: arn}, want: arn,
		},
		{
			name:  "a secret id falls back to the ARN",
			props: map[string]any{PropertyPulumiCloudID: blindedPulumiSecret, PropertyPulumiARN: arn}, want: arn,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, cloudIdentity(tc.props))
		})
	}
}

// An instance and its replacement share a URN, so only the identity says which
// one a result was priced for.
func TestActualCost_CarriesTheCloudIdentity(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	const arn = "arn:aws:ec2:us-east-1:123456789012:instance/i-new"
	resources := make([]ResourceDescriptor, 0, 3)
	for _, id := range []string{"i-old", "i-new", ""} {
		resource := settledLiveResource("urn:web", from.Add(-time.Hour))
		if id != "" {
			resource.Properties[PropertyPulumiCloudID] = id
		}
		if id == "i-new" {
			resource.Properties[PropertyPulumiARN] = arn
		}
		resources = append(resources, resource)
	}
	request := ActualCostRequest{
		Resources: resources, From: from, To: from.AddDate(0, 0, 3),
		RetainDailyObservations: true, SkipStateEstimate: true, ExactWindow: true,
	}
	type owner struct{ identity, arn string }
	owners := func(results []CostResult) []owner {
		out := make([]owner, len(results))
		for i := range results {
			out[i] = owner{results[i].CloudIdentity, results[i].CloudARN}
			assert.Equal(t, "urn:web", results[i].ResourceID)
			assert.Len(t, results[i].DailyObservations, 3)
		}
		return out
	}
	want := []owner{{identity: "i-old"}, {"i-new", arn}, {}}

	for name, batch := range map[string]bool{"unary": false, "batch": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			eng := engineAt(&settledBillPlugin{rate: 0.5}, batch, issueNow()).WithCache(newMockCache(true))
			fresh, err := eng.GetActualCostWithOptionsAndErrors(t.Context(), request)
			require.NoError(t, err)
			assert.Equal(t, want, owners(fresh.Results))

			cached := eng.tryActualCostCache(t.Context(), eng.prepareActualRequest(request))
			assert.Equal(t, want, owners(cached), "a cache hit keeps each row's owner")

			plain, err := eng.WithCache(newMockCache(false)).GetActualCostWithOptions(t.Context(), request)
			require.NoError(t, err)
			assert.Equal(t, want, owners(plain))
		})
	}
}

func TestActualCost_OmitsTheCloudIdentityUnlessDaysAreRetained(t *testing.T) {
	t.Parallel()

	plugin, _, resource, from, to := windowBillFixture(5)
	resource.Properties[PropertyPulumiCloudID] = "i-window"
	resource.Properties[PropertyPulumiARN] = "arn:window"
	eng := New([]*pluginhost.Client{makeNonBatchClient("window-bill", plugin)}, nil)
	got, err := eng.GetActualCostWithOptionsAndErrors(t.Context(), ActualCostRequest{
		Resources: []ResourceDescriptor{resource}, From: from, To: to,
	})
	require.NoError(t, err)
	require.Len(t, got.Results, 1)
	body, err := json.Marshal(got.Results)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "cloudIdentity", "cost actual JSON gains no field")
	assert.NotContains(t, string(body), "cloudArn")
}

// A v0.5.19 entry holds days with no owner, so its key must not be read again.
func TestActualCostCacheFilters_DayBucketsVersion(t *testing.T) {
	t.Parallel()

	retained := actualCostCacheFilters(ActualCostRequest{RetainDailyObservations: true})
	assert.Equal(t, "v3", retained["daily_observations"])
	assert.NotContains(t, actualCostCacheFilters(ActualCostRequest{}), "daily_observations",
		"a total-only request keeps its key")
}
