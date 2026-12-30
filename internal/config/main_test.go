package config

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	// A developer shell that exports the switch must not change page fixtures
	// that assume the default. Tests of the switch set it themselves.
	_ = os.Unsetenv(EnvAutoInstall)
	os.Exit(m.Run())
}
