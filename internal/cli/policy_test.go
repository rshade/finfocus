package cli

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestPolicyCheckWebFilter(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	source := &pluginhost.Client{
		Name:     "policy",
		Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
	}
	legacy := &pluginhost.Client{Name: "legacy"}
	clients := []*pluginhost.Client{legacy, source}
	assert.Equal(t, []*pluginhost.Client{source}, policySources(clients))
	data := newWebData(&cobra.Command{}, overviewParams{filter: []string{"status=active"}}, engine.DateRange{}, nil)
	data.eng = engine.New(nil, nil)
	data.clients = clients
	data.hasInput = true
	data.inputPlanned = []engine.ResourceDescriptor{
		{ID: "kept", Type: "aws:ec2/instance:Instance", Provider: "aws", Operation: engine.DiffOperationSame},
		{ID: "new", Type: "aws:ec2/instance:Instance", Provider: "aws", Operation: engine.DiffOperationCreate},
	}
	report, err := data.policyCheck(t.Context())
	require.NoError(t, err)
	require.Len(t, report.Errors, 1)
	assert.Equal(t, 1, report.Errors[0].Unknown)
}

func TestPolicyCheckTable(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	report := engine.PolicyReport{
		Rules: []engine.PolicyRule{
			{RuleID: "owner", Fail: 1, Unpriced: 1, MandatoryFailure: true, FailedResources: []string{"db"}},
		},
	}
	require.NoError(t, writePolicyReport(&out, outputFormatTable, report))
	for _, cell := range []string{"MANDATORY FAILURE", "true", "owner", "n/a", "db"} {
		assert.Contains(t, out.String(), cell)
	}
}

func TestPolicyWebResolvesTerraform(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	data := newWebData(&cobra.Command{}, overviewParams{}, engine.DateRange{}, nil)
	data.eng = engine.New(nil, nil)
	stub := &stubResolverClient{}
	data.clients = []*pluginhost.Client{
		newResolverTestClient(true, stub),
		{Name: "policy", Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}}},
	}
	data.hasInput = true
	data.inputPlanned = tfDescriptors()
	_, err := data.policyCheck(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, stub.calls)
}
