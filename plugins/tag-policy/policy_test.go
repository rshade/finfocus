package tagpolicy

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	plugintesting "github.com/rshade/finfocus-spec/sdk/go/testing"
)

func TestConformance(t *testing.T) {
	t.Parallel()
	plugintesting.RunPolicySourceConformance(t, New(Policy{}))
}

func TestLoadAndMatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.hujson")
	body := []byte(`{
		// starter shape
		"rules": [
			{ "id": "require-costcenter", "key": "CostCenter", "severity": "mandatory",
			  "types": ["aws:*", "azure-native:*"] },
			{ "id": "require-environment", "key": "Environment", "severity": "advisory",
			  "allowed": ["dev", "staging", "prod"], "types": ["aws:*"] }
		]
	}`)
	require.NoError(t, os.WriteFile(path, body, 0o600))
	policy, err := Load(path)
	require.NoError(t, err)
	require.Len(t, policy.rules, 2)
	assert.True(t, policy.rules[0].matches("aws:ec2/instance:Instance"))
	assert.True(t, policy.rules[0].matches("azure-native:storage:StorageAccount"))
	assert.False(t, policy.rules[0].matches("kubernetes:apps/v1:Deployment"))
	assert.False(t, policy.rules[1].matches("azure-native:storage:StorageAccount"))
}

func TestLoadRejectsBrokenFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "unknown field", body: `{"rules": [], "extra": true}`, want: "extra"},
		{
			name: "empty id",
			body: `{"rules": [{"id": "", "key": "Owner", "severity": "mandatory", "types": ["aws:*"]}]}`,
			want: "rules[0].id",
		},
		{
			name: "empty key",
			body: `{"rules": [{"id": "owner", "key": "", "severity": "mandatory", "types": ["aws:*"]}]}`,
			want: "rules[0].key",
		},
		{
			name: "severity",
			body: `{"rules": [{"id": "owner", "key": "Owner", "severity": "warn", "types": ["aws:*"]}]}`,
			want: "rules[0].severity",
		},
		{
			name: "empty allowed",
			body: `{"rules": [{"id": "owner", "key": "Owner", "severity": "mandatory", "allowed": [], "types": ["aws:*"]}]}`,
			want: "rules[0].allowed",
		},
		{
			name: "empty types",
			body: `{"rules": [{"id": "owner", "key": "Owner", "severity": "mandatory", "types": []}]}`,
			want: "rules[0].types",
		},
		{
			name: "empty pattern",
			body: `{"rules": [{"id": "owner", "key": "Owner", "severity": "mandatory", "types": [""]}]}`,
			want: "rules[0].types",
		},
		{name: "duplicate id", body: `{"rules": [
			{"id": "owner", "key": "Owner", "severity": "mandatory", "types": ["aws:*"]},
			{"id": "owner", "key": "Application", "severity": "advisory", "types": ["aws:*"]}
		]}`, want: "rules[1].id"},
		{name: "not hujson", body: `{`, want: "policy file"},
		{
			name: "second value",
			body: "{\"rules\": []}\n{\"rules\": []}",
			want: "after top-level value",
		},
		{
			name: "duplicate key",
			body: `{"rules": [{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:*"]}], "rules": []}`,
			want: "duplicate key",
		},
		{name: "null file", body: `null`, want: "policy must be an object"},
		{name: "null rules", body: `{"rules": null}`, want: "must be an array"},
		{
			name: "null allowed",
			body: `{"rules": [{"id": "env", "key": "Environment", "severity": "mandatory",
				"allowed": null, "types": ["aws:*"]}]}`,
			want: "rules[0].allowed",
		},
		{
			name: "unknown rule field",
			body: `{"rules": [{"id": "env", "key": "Environment", "severity": "mandatory",
				"notAField": ["prod"], "types": ["aws:*"]}]}`,
			want: "notAField",
		},
		{name: "trailing brace", body: `{"rules":[]} }`, want: "after top-level value"},
		{name: "trailing bracket", body: `{"rules":[]}]`, want: "after top-level value"},
		{
			name: "case variant rules",
			body: `{"rules": [{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:*"]}], "Rules": []}`,
			want: "duplicate key",
		},
		{
			name: "duplicate severity",
			body: `{"rules": [{"id": "env", "key": "Environment", "severity": "mandatory",
				"severity": "advisory", "types": ["aws:*"]}]}`,
			want: "duplicate key",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(dir, tc.name+".hujson")
			require.NoError(t, os.WriteFile(path, []byte(tc.body), 0o600))
			_, err := Load(path)
			require.ErrorContains(t, err, path)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestUnknownTagValueIsAnError(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:*"]}
		]
	}`)
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{
		Resources: []*pbc.ResourceDescriptor{
			resource("aws:s3/bucket:Bucket", map[string]any{
				"tags": map[string]any{"CostCenter": unknownSentinel},
			}),
		},
	})
	require.NoError(t, err)
	require.NotNil(t, resp.GetResults()[0].GetError())
	assert.Contains(t, resp.GetResults()[0].GetError().GetMessage(), "CostCenter is unknown")
}

func TestKubernetesMetadataMustBeAnObject(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "app", "key": "Application", "severity": "mandatory", "types": ["kubernetes:*"]}
		]
	}`)
	attrs, err := structpb.NewStruct(map[string]any{"metadata": "pod"})
	require.NoError(t, err)
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{
		Resources: []*pbc.ResourceDescriptor{{
			Provider: "kubernetes", ResourceType: "kubernetes:core/v1:Pod", Attributes: attrs,
		}},
	})
	require.NoError(t, err)
	require.NotNil(t, resp.GetResults()[0].GetError())
	assert.Contains(t, resp.GetResults()[0].GetError().GetMessage(), "metadata is not an object")
}

func TestNullTagFieldIsAMissingKey(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:*"]}
		]
	}`)
	attrs, err := structpb.NewStruct(map[string]any{})
	require.NoError(t, err)
	attrs.Fields["tags"] = structpb.NewNullValue()
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{
		Resources: []*pbc.ResourceDescriptor{{
			Provider: "aws", ResourceType: "aws:s3/bucket:Bucket", Attributes: attrs,
		}},
	})
	require.NoError(t, err)
	got := outcomesByID(t, resp.GetResults()[0])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, got["cost"].GetOutcome())
	assert.Contains(t, got["cost"].GetMessage(), "missing CostCenter")
}

func TestCloudPackageAliases(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory",
				"types": ["azure:*", "azurerm:*", "google:*", "google-native:*"]}
		]
	}`)
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{
		Resources: []*pbc.ResourceDescriptor{
			resource("azure:storage:Account", map[string]any{
				"tags": map[string]any{"CostCenter": "cc-1"},
			}),
			resource("azurerm:storage:Account", map[string]any{
				"tags": map[string]any{"CostCenter": "cc-1"},
			}),
			resource("google:storage:Bucket", map[string]any{
				"labels": map[string]any{"CostCenter": "cc-1"},
			}),
			resource("google-native:storage:Bucket", map[string]any{
				"labels": map[string]any{"CostCenter": "cc-1"},
			}),
		},
	})
	require.NoError(t, err)
	for _, result := range resp.GetResults() {
		got := outcomesByID(t, result)
		assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, got["cost"].GetOutcome())
	}
}

func TestQuestionMarkGlob(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:s?"]}
		]
	}`)
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{
		Resources: []*pbc.ResourceDescriptor{
			resource("aws:s3", map[string]any{"tags": map[string]any{"CostCenter": "cc-1"}}),
			resource("aws:sqs", map[string]any{"tags": map[string]any{"CostCenter": "cc-1"}}),
		},
	})
	require.NoError(t, err)
	match := outcomesByID(t, resp.GetResults()[0])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, match["cost"].GetOutcome())
	miss := outcomesByID(t, resp.GetResults()[1])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, miss["cost"].GetOutcome())
}

func TestLoadRejectsAnOversizeFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "big.hujson")
	require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte(" "), maxPolicyBytes+1), 0o600))
	_, err := Load(path)
	require.ErrorContains(t, err, path)
	require.ErrorContains(t, err, "exceeds")
}

func TestLoadEmptyRuleArray(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, "{\"rules\": []}\n")
	assert.Empty(t, policy.rules)
}

func TestLoadMissingFileNamesThePath(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing.hujson")
	_, err := Load(path)
	require.Error(t, err)
	assert.ErrorContains(t, err, path)
}

func TestEvaluateRules(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:*", "azure-native:*"]},
			{"id": "env", "key": "Environment", "severity": "advisory",
				"allowed": ["dev", "staging", "prod"], "types": ["aws:*"]},
			{"id": "app", "key": "Application", "severity": "advisory", "types": ["gcp:*", "kubernetes:*"]}
		]
	}`)
	plugin := New(policy)
	resources := []*pbc.ResourceDescriptor{
		resource("aws:ec2/instance:Instance", map[string]any{
			"tags":    map[string]any{"Name": "web", "Environment": "dev"},
			"tagsAll": map[string]any{"Name": "web", "Environment": "dev", "CostCenter": "cc-1"},
		}),
		resource("aws:s3/bucket:Bucket", map[string]any{
			"tags": map[string]any{"costcenter": "cc-1", "Environment": "production"},
		}),
		resource("aws:s3/bucket:Bucket", map[string]any{
			"tags": map[string]any{"CostCenter": "cc-1", "Environment": ""},
		}),
		resource("azure-native:storage:StorageAccount", map[string]any{
			"tags": map[string]any{"CostCenter": "cc-9"},
		}),
		resource("gcp:storage/bucket:Bucket", map[string]any{
			"labels": map[string]any{"Application": "billing"},
		}),
		resource("kubernetes:apps/v1:Deployment", map[string]any{
			"metadata": map[string]any{"labels": map[string]any{"Application": "billing"}},
		}),
		{Provider: "aws", ResourceType: "aws:ec2/instance:Instance"},
		resource("aws:ec2/instance:Instance", map[string]any{"tags": "Name=web"}),
	}
	resp, err := plugin.EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{Resources: resources})
	require.NoError(t, err)
	require.Len(t, resp.GetResults(), len(resources))

	pass := resp.GetResults()[0].GetEvaluation().GetOutcomes()
	require.Len(t, pass, 3)
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, pass[0].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, pass[1].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, pass[2].GetOutcome())

	miss := resp.GetResults()[1].GetEvaluation().GetOutcomes()
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, miss[0].GetOutcome())
	assert.Equal(t, pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY, miss[0].GetSeverity())
	assert.Equal(t, "missing CostCenter; found costcenter", miss[0].GetMessage())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, miss[1].GetOutcome())
	assert.Equal(t, pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY, miss[1].GetSeverity())
	assert.Contains(t, miss[1].GetMessage(), `"production"`)
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, miss[2].GetOutcome())

	empty := resp.GetResults()[2].GetEvaluation().GetOutcomes()
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, empty[0].GetOutcome())
	assert.Equal(t, "Environment is empty", empty[1].GetMessage())

	azure := resp.GetResults()[3].GetEvaluation().GetOutcomes()
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, azure[0].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, azure[1].GetOutcome())

	assert.Equal(
		t,
		pbc.PolicyOutcome_POLICY_OUTCOME_PASS,
		resp.GetResults()[4].GetEvaluation().GetOutcomes()[2].GetOutcome(),
	)
	assert.Equal(
		t,
		pbc.PolicyOutcome_POLICY_OUTCOME_PASS,
		resp.GetResults()[5].GetEvaluation().GetOutcomes()[2].GetOutcome(),
	)

	require.NotNil(t, resp.GetResults()[6].GetError())
	assert.Contains(t, resp.GetResults()[6].GetError().GetMessage(), "attributes were not sent")
	require.NotNil(t, resp.GetResults()[7].GetError())
	assert.Contains(t, resp.GetResults()[7].GetError().GetMessage(), "tags is not an object")
}

func TestUnknownTypeThatMatchesIsAnError(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [{"id": "owner", "key": "Owner", "severity": "mandatory", "types": ["random:*"]}]
	}`)
	resp, err := New(
		policy,
	).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{Resources: []*pbc.ResourceDescriptor{
		resource("random:index/randomId:RandomId", map[string]any{"tags": map[string]any{"Owner": "platform"}}),
	}})
	require.NoError(t, err)
	require.NotNil(t, resp.GetResults()[0].GetError())
	assert.Contains(t, resp.GetResults()[0].GetError().GetMessage(), "random:index/randomId:RandomId")
	assert.Nil(t, resp.GetResults()[0].GetEvaluation())
}

func TestNoRulesLeaveResourcesAlone(t *testing.T) {
	t.Parallel()
	resp, err := New(
		Policy{},
	).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{Resources: []*pbc.ResourceDescriptor{
		{Provider: "aws", ResourceType: "aws:ec2/instance:Instance"},
	}})
	require.NoError(t, err)
	require.NotNil(t, resp.GetResults()[0].GetEvaluation())
	assert.Empty(t, resp.GetResults()[0].GetEvaluation().GetOutcomes())
}

func TestAWSOwnTagsWinOverTagsAll(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [{"id": "env", "key": "Environment", "severity": "mandatory",
			"allowed": ["prod"], "types": ["aws:*"]}]
	}`)
	resource := resource("aws:s3/bucket:Bucket", map[string]any{
		"tagsAll": map[string]any{"Environment": "prod"},
		"tags":    map[string]any{"Environment": "dev"},
	})
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{
		Resources: []*pbc.ResourceDescriptor{resource},
	})
	require.NoError(t, err)
	outcome := resp.GetResults()[0].GetEvaluation().GetOutcomes()[0]
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, outcome.GetOutcome())
	assert.Contains(t, outcome.GetMessage(), `"dev"`)
}

func TestPreviewFixture(t *testing.T) {
	t.Parallel()
	// The volume and table come from a real preview,
	// internal/ingest/testdata/hcl-bridged/native-ebs-dynamodb.json.
	// Neither resource carries CostCenter. The stack resource is not an aws type.
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:*"]},
			{"id": "name", "key": "Name", "severity": "advisory", "allowed": ["x25-hcl-native"], "types": ["aws:*"]},
			{"id": "other", "key": "Name", "severity": "advisory", "allowed": ["elsewhere"], "types": ["aws:dynamodb/*"]},
			{"id": "azure", "key": "CostCenter", "severity": "mandatory", "types": ["azure-native:*"]}
		]
	}`)
	resources := previewResources(t, "testdata/native-ebs-dynamodb.json")
	require.Len(t, resources, 3)
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{Resources: resources})
	require.NoError(t, err)

	volume := outcomesByID(t, resp.GetResults()[1])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, volume["cost"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, volume["name"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, volume["other"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, volume["azure"].GetOutcome())

	table := outcomesByID(t, resp.GetResults()[2])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, table["cost"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, table["name"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, table["other"].GetOutcome())
	assert.Contains(t, table["other"].GetMessage(), `"x25-hcl-native"`)

	stack := outcomesByID(t, resp.GetResults()[0])
	for _, outcome := range stack {
		assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, outcome.GetOutcome())
	}
}

func TestTagLists(t *testing.T) {
	t.Parallel()
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory",
				"types": ["aws:*", "aws-native:*"]},
			{"id": "exact", "key": "CostCenter", "severity": "advisory",
				"allowed": ["own"], "types": ["aws:autoscaling/*"]}
		]
	}`)
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{
		Resources: []*pbc.ResourceDescriptor{
			resource("aws-native:s3:Bucket", map[string]any{
				"tags": []any{map[string]any{"key": "CostCenter", "value": "cc-1"}},
			}),
			resource("aws:autoscaling/group:Group", map[string]any{
				"tags": []any{},
			}),
			resource("aws:autoscaling/group:Group", map[string]any{
				"tags":    []any{},
				"tagsAll": map[string]any{"CostCenter": "from-default"},
			}),
			resource("aws:autoscaling/group:Group", map[string]any{
				"tags": []any{map[string]any{
					"key": "CostCenter", "value": "own", "propagateAtLaunch": true,
				}},
				"tagsAll": map[string]any{"CostCenter": "from-default"},
			}),
			resource("aws:s3/bucket:Bucket", map[string]any{"tags": "Name"}),
		},
	})
	require.NoError(t, err)
	require.Len(t, resp.GetResults(), 5)

	native := outcomesByID(t, resp.GetResults()[0])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, native["cost"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, native["exact"].GetOutcome())

	missing := outcomesByID(t, resp.GetResults()[1])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, missing["cost"].GetOutcome())

	fromDefault := outcomesByID(t, resp.GetResults()[2])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, fromDefault["cost"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, fromDefault["exact"].GetOutcome())

	own := outcomesByID(t, resp.GetResults()[3])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, own["exact"].GetOutcome())

	require.NotNil(t, resp.GetResults()[4].GetError())
	assert.Contains(t, resp.GetResults()[4].GetError().GetMessage(), "tags is not an object")
}

func TestDefaultTagsFromPreview(t *testing.T) {
	t.Parallel()
	// testdata/default-tags-preview.json is a Pulumi preview of an S3 bucket.
	// The provider sets defaultTags CostCenter and Owner. The bucket's own tags
	// set only Name. The preview puts the default keys in tagsAll.
	policy := mustPolicy(t, `{
		"rules": [
			{"id": "cost", "key": "CostCenter", "severity": "mandatory", "types": ["aws:*"]},
			{"id": "owner", "key": "Owner", "severity": "advisory", "types": ["aws:*"]},
			{"id": "name", "key": "Name", "severity": "advisory", "allowed": ["explicit"], "types": ["aws:s3/*"]}
		]
	}`)
	resources := previewResources(t, "testdata/default-tags-preview.json")
	require.Len(t, resources, 3)
	resp, err := New(policy).EvaluatePolicies(t.Context(), &pbc.EvaluatePoliciesRequest{Resources: resources})
	require.NoError(t, err)

	bucket := outcomesByID(t, resp.GetResults()[2])
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, bucket["cost"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, bucket["owner"].GetOutcome())
	assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, bucket["name"].GetOutcome())

	provider := outcomesByID(t, resp.GetResults()[1])
	for _, outcome := range provider {
		assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, outcome.GetOutcome())
	}
}

func TestInfoAdvertisesOnlyThePolicySource(t *testing.T) {
	t.Parallel()
	info := Info("v0.1.0")
	assert.Equal(t, []pbc.PluginCapability{pbc.PluginCapability_PLUGIN_CAPABILITY_POLICY_SOURCE}, info.Capabilities)
	require.Len(t, info.Settings, 1)
	assert.Equal(t, "policy_file", info.Settings[0].GetKey())
	assert.Equal(t, EnvPolicyFile, info.Settings[0].GetEnv())
}

func mustPolicy(t *testing.T, body string) Policy {
	t.Helper()
	path := filepath.Join(t.TempDir(), "policy.hujson")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	policy, err := Load(path)
	require.NoError(t, err)
	return policy
}

func resource(resourceType string, attrs map[string]any) *pbc.ResourceDescriptor {
	parsed, err := structpb.NewStruct(attrs)
	if err != nil {
		panic(err)
	}
	return &pbc.ResourceDescriptor{Provider: "aws", ResourceType: resourceType, Attributes: parsed}
}

func outcomesByID(t *testing.T, result *pbc.PolicyResult) map[string]*pbc.PolicyRuleOutcome {
	t.Helper()
	require.Nil(t, result.GetError())
	out := map[string]*pbc.PolicyRuleOutcome{}
	for _, outcome := range result.GetEvaluation().GetOutcomes() {
		out[outcome.GetRuleId()] = outcome
	}
	return out
}
