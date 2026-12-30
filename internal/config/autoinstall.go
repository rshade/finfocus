package config

import (
	"fmt"
	"strings"
)

// EnvAutoInstall is the environment variable that installs the public pricing
// plugins a plan needs. It wins over plugin_host.auto_install. An explicit
// --auto-install flag wins over this variable.
const EnvAutoInstall = "FINFOCUS_AUTO_INSTALL"

// ResolveAutoInstall reports whether public pricing plugins may be installed.
// An explicit flag wins, including false. Otherwise the environment variable
// wins when set: 1 or true enables, 0 or false disables, and any other
// non-empty value is an error. An empty variable uses configured, which is
// false when unset.
func ResolveAutoInstall(getenv func(string) string, configured, flagChanged, flagValue bool) (bool, error) {
	if flagChanged {
		return flagValue, nil
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	value := strings.TrimSpace(getenv(EnvAutoInstall))
	switch strings.ToLower(value) {
	case "1", envBoolTrue:
		return true, nil
	case "0", cloudModeFalse:
		return false, nil
	case "":
		return configured, nil
	default:
		return false, fmt.Errorf("%s must be one of 1, true, 0, false (got %q)", EnvAutoInstall, value)
	}
}
