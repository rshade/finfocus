package specadoption_test

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1" // registers the finfocus.v1 descriptors

	"github.com/rshade/finfocus/internal/specadoption"
)

const (
	specModule = "github.com/rshade/finfocus-spec"
	// seedEnv regenerates the baseline. It is a one-time seed, kept apart
	// from UPDATE_GOLDEN so refreshing other goldens after a bump cannot
	// absorb the new names.
	seedEnv = "FINFOCUS_SEED_SPEC_BASELINE"
	// seededSpecVersion is the only spec version the baseline may hold, and
	// the only pinned version seedEnv runs at.
	seededSpecVersion = "v0.8.2"
)

// TestSpecAdoption is the guard: every finfocus.v1 descriptor name core is
// built with must be in the baseline or classified in the adoption file.
func TestSpecAdoption(t *testing.T) {
	t.Parallel()

	names := specadoption.Collect(protoregistry.GlobalFiles, "finfocus.v1")
	require.NotEmpty(t, names.All, "no finfocus.v1 descriptors are registered")

	baselinePath := filepath.Join("testdata", specadoption.BaselineFile)
	if os.Getenv(seedEnv) == "1" {
		seedBaseline(t, baselinePath, names.BaselineNames())
	}

	data, err := os.ReadFile(baselinePath)
	require.NoError(t, err)
	version, baseline, err := specadoption.ParseBaseline(data)
	require.NoError(t, err)
	require.Equal(t, seededSpecVersion, version, "the baseline is never regenerated after it is seeded")

	data, err = os.ReadFile(filepath.Join("testdata", specadoption.AdoptionFile))
	require.NoError(t, err)
	adoption, err := specadoption.ParseAdoption(data)
	require.NoError(t, err)

	require.NoError(t, specadoption.Check(names, baseline, adoption).Err())
}

func seedBaseline(t *testing.T, path string, names []string) {
	t.Helper()
	pinned := pinnedSpecVersion(t)
	require.Equal(t, seededSpecVersion, pinned,
		"%s is seeded at finfocus-spec %s only and is never regenerated after a bump: "+
			"classify the new names in %s and delete stale baseline lines by hand",
		specadoption.BaselineFile, seededSpecVersion, specadoption.AdoptionFile)
	require.NoError(t, os.WriteFile(path, specadoption.FormatBaseline(pinned, names), 0o600))
}

func pinnedSpecVersion(t *testing.T) string {
	t.Helper()
	info, ok := debug.ReadBuildInfo()
	require.True(t, ok, "test binary has no build info")
	for _, dep := range info.Deps {
		if dep.Path != specModule {
			continue
		}
		version := dep.Version
		if dep.Replace != nil {
			version = dep.Replace.Version
		}
		require.NotEmpty(t, version, "seed the baseline from a released finfocus-spec, not a local replace")
		return version
	}
	require.FailNow(t, specModule+" is not in the test binary's build info")
	return ""
}
