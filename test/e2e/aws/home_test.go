//go:build e2e

package aws

import (
	"os"
	"testing"

	"github.com/rshade/finfocus/test/e2e"
)

// TestMain uses the same temporary home as package e2e. go test ./... runs
// this package in its own process, so it cannot see a home created only
// inside the other package.
func TestMain(m *testing.M) {
	os.Exit(e2e.RunPinnedHome(m.Run))
}
