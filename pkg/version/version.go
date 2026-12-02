// Package version provides build version and metadata information for finfocus.
// Version information is embedded at build time via ldflags from the CI/CD pipeline.
package version

import (
	"errors"
	"fmt"

	"github.com/rshade/ax-go"
)

const (
	maxVersionLen = 128
	minPrintASCII = 0x21 // '!' — excludes space (0x20) and control chars
	maxPrintASCII = 0x7e // '~'
)

// ErrInvalidVersion indicates a malformed or empty FinFocus version string.
var ErrInvalidVersion = errors.New("invalid finfocus version")

// Version is a validated FinFocus CLI version string for outbound cost metadata.
type Version string

// Current returns the resolved FinFocus version as a typed Version.
func Current() Version {
	return Version(GetVersion())
}

// String returns the raw version string.
func (v Version) String() string {
	return string(v)
}

// Validate checks that v is non-empty, at most 128 characters, and consists solely
// of printable ASCII characters without whitespace.
func (v Version) Validate() error {
	if v == "" {
		return fmt.Errorf("%w: must not be empty", ErrInvalidVersion)
	}
	if len(v) > maxVersionLen {
		return fmt.Errorf("%w: length %d exceeds %d", ErrInvalidVersion, len(v), maxVersionLen)
	}
	for i := range len(v) {
		if v[i] < minPrintASCII || v[i] > maxPrintASCII {
			return fmt.Errorf("%w: contains invalid character at index %d", ErrInvalidVersion, i)
		}
	}
	return nil
}

// Build information set during compilation.
var (
	version   = "0.1.0"
	gitCommit = "unknown" //nolint:gochecknoglobals // Build system sets this via ldflags
	buildDate = "unknown" //nolint:gochecknoglobals // Build system sets this via ldflags
)

// GetVersion returns the version string. It is resolved through ax.ResolveVersion
// so that if version is ever left empty (no ldflags injection), it falls back
// through Go build metadata instead of surfacing a blank version to agents.
func GetVersion() string {
	return ax.ResolveVersion(version)
}

// GetGitCommit returns the git commit hash.
func GetGitCommit() string {
	return gitCommit
}

// GetBuildDate returns the build date.
func GetBuildDate() string {
	return buildDate
}
