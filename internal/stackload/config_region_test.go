package stackload

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/pulumi"
)

func TestConfigRegionFromJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		json string
		pkg  string
		want string
	}{
		{"aws region", `{"aws:region":{"value":"us-east-1","secret":false}}`, "aws", "us-east-1"},
		{"no region", `{"other:key":{"value":"x","secret":false}}`, "aws", ""},
		{"secret region", `{"aws:region":{"value":"us-east-1","secret":true}}`, "aws", ""},
		{"blank region", `{"aws:region":{"value":" ","secret":false}}`, "aws", ""},
		{
			"aws-native own key",
			`{"aws:region":{"value":"us-east-1"},"aws-native:region":{"value":"eu-west-1"}}`,
			"aws-native", "eu-west-1",
		},
		{"aws-native falls back to aws", `{"aws:region":{"value":"us-east-1"}}`, "aws-native", "us-east-1"},
		{"another package is never read", `{"azure-native:location":{"value":"eastus"}}`, "azure-native", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _, err := configRegionFromJSON([]byte(tt.json), tt.pkg)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestConfigRegionFromJSON_Malformed(t *testing.T) {
	t.Parallel()

	_, _, err := configRegionFromJSON([]byte(`not json`), "aws")
	require.Error(t, err)
}

type configRunner struct {
	out   string
	calls int
}

func (r *configRunner) Run(_ context.Context, _, _ string, _ []string, _ ...string) ([]byte, []byte, error) {
	r.calls++
	return []byte(r.out), nil, nil
}

func TestConfigRegion(t *testing.T) { //nolint:paralleltest // swaps the package runner
	runner := &configRunner{out: `{"aws:region":{"value":"us-west-2","secret":false}}`}
	t.Cleanup(pulumi.SetRunnerForTest(runner))

	region, _, err := ConfigRegion(context.Background(), "/proj", "", "aws:ec2/instance:Instance")
	require.NoError(t, err)
	assert.Equal(t, "us-west-2", region)
	assert.Equal(t, 1, runner.calls)

	region, _, err = ConfigRegion(context.Background(), "/proj", "", "azure:compute/vm:VM")
	require.NoError(t, err)
	assert.Empty(t, region)
	assert.Equal(t, 1, runner.calls, "a non-AWS type never runs pulumi")
}

func TestConfigRegionFromJSON_ReportsSecret(t *testing.T) {
	t.Parallel()

	region, secret, err := configRegionFromJSON([]byte(`{"aws:region":{"value":"eu-west-1","secret":true}}`), "aws")
	require.NoError(t, err)
	assert.Empty(t, region)
	assert.True(t, secret)

	_, secret, err = configRegionFromJSON([]byte(`{"aws:region":{"value":"eu-west-1","secret":false}}`), "aws")
	require.NoError(t, err)
	assert.False(t, secret)

	_, secret, err = configRegionFromJSON(
		[]byte(
			`{"aws:region":{"value":"a","secret":true},"aws-native:region":{"value":"b","secret":false}}`,
		),
		"aws-native",
	)
	require.NoError(t, err)
	assert.False(t, secret, "aws-native reads its own key")
}
