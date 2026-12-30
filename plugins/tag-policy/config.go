package tagpolicy

import "strings"

// EnvPolicyFile is the variable for the policy_file setting.
// It is PluginEnvName("tag-policy", "policy_file").
const EnvPolicyFile = "FINFOCUS_PLUGIN_TAG_POLICY_POLICY_FILE"

// ConfigFromEnv returns the policy file path. A blank value means no file,
// so the plugin loads no rules and cost commands stay unchanged.
func ConfigFromEnv(getenv func(string) string) string {
	return strings.TrimSpace(getenv(EnvPolicyFile))
}
