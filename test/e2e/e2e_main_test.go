//go:build e2e

package e2e

import (
	"os"
	"testing"
)

// TestMain gives this package a temporary FINFOCUS_HOME and the pinned
// aws-public. A home the test runner already prepared is reused, so the
// sibling aws package sees the same plugins. A failed install exits before
// any test runs. The developer's plugin directory is left alone.
func TestMain(m *testing.M) {
	os.Exit(RunPinnedHome(m.Run))
}
