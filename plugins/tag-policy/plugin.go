package tagpolicy

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// PluginName is the registry name and the binary name suffix.
const PluginName = "tag-policy"

// Plugin evaluates required-tag rules. It prices nothing.
type Plugin struct {
	*pluginsdk.BasePlugin

	policy Policy
}

// New builds a tag policy plugin. A zero Policy has no rules.
func New(policy Policy) *Plugin {
	return &Plugin{BasePlugin: pluginsdk.NewBasePlugin(PluginName), policy: policy}
}

// Info advertises the policy source and the policy_file setting, and nothing else.
func Info(version string) *pluginsdk.PluginInfo {
	return pluginsdk.NewPluginInfo(PluginName, version,
		pluginsdk.WithCapabilities(pbc.PluginCapability_PLUGIN_CAPABILITY_POLICY_SOURCE),
		pluginsdk.WithSettings(&pbc.PluginSetting{
			Key:         "policy_file",
			Type:        pbc.PluginSettingType_PLUGIN_SETTING_TYPE_STRING,
			Env:         EnvPolicyFile,
			Description: "Path to the HuJSON file of required-tag rules. Unset means no rules.",
		}),
	)
}

// EvaluatePolicies answers each resource in order. An invalid batch is
// InvalidArgument. A resource that cannot be read is an error result.
func (p *Plugin) EvaluatePolicies(
	ctx context.Context, req *pbc.EvaluatePoliciesRequest,
) (*pbc.EvaluatePoliciesResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	if err := pluginsdk.ValidateEvaluatePoliciesRequest(req); err != nil {
		return nil, err
	}
	results := make([]*pbc.PolicyResult, len(req.GetResources()))
	for i, resource := range req.GetResources() {
		results[i] = p.policy.evaluate(resource)
	}
	resp := &pbc.EvaluatePoliciesResponse{Results: results}
	if err := pluginsdk.ValidateEvaluatePoliciesResponse(req, resp); err != nil {
		return nil, status.Errorf(codes.Internal, "policy response: %v", err)
	}
	return resp, nil
}

func errorResult(message string) *pbc.PolicyResult {
	return &pbc.PolicyResult{Result: &pbc.PolicyResult_Error{Error: &pbc.ResourceError{
		Code:    int32(codes.FailedPrecondition),
		Message: message,
	}}}
}
