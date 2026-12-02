package version_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/pkg/version"
)

func TestGetVersion(t *testing.T) {
	t.Parallel()

	v := version.GetVersion()
	if v == "" {
		t.Error("GetVersion() returned empty string")
	}
	// Default version is "0.1.0"
	expected := "0.1.0"
	if v != expected {
		t.Errorf("GetVersion() = %q, want %q", v, expected)
	}
}

func TestGetGitCommit(t *testing.T) {
	t.Parallel()

	commit := version.GetGitCommit()
	if commit == "" {
		t.Error("GetGitCommit() returned empty string")
	}
	// Default is "unknown" when not set via ldflags
	expected := "unknown"
	if commit != expected {
		t.Errorf("GetGitCommit() = %q, want %q", commit, expected)
	}
}

func TestGetBuildDate(t *testing.T) {
	t.Parallel()

	date := version.GetBuildDate()
	if date == "" {
		t.Error("GetBuildDate() returned empty string")
	}
	// Default is "unknown" when not set via ldflags
	expected := "unknown"
	if date != expected {
		t.Errorf("GetBuildDate() = %q, want %q", date, expected)
	}
}

func TestVersionType(t *testing.T) {
	t.Parallel()

	cur := version.Current()
	assert.Equal(t, version.GetVersion(), cur.String())
	require.NoError(t, cur.Validate())

	tests := []struct {
		name    string
		ver     version.Version
		wantErr bool
	}{
		{name: "semver", ver: version.Version("0.5.11"), wantErr: false},
		{name: "v-prefixed", ver: version.Version("v1.2.3-rc1+build.4"), wantErr: false},
		{name: "max length 128", ver: version.Version(strings.Repeat("a", 128)), wantErr: false},
		{name: "empty", ver: version.Version(""), wantErr: true},
		{name: "space", ver: version.Version("1.0 0"), wantErr: true},
		{name: "tab", ver: version.Version("1.0\t0"), wantErr: true},
		{name: "newline", ver: version.Version("1.0\n"), wantErr: true},
		{name: "non-ascii", ver: version.Version("1.0.0-β"), wantErr: true},
		{name: "control char", ver: version.Version("1.0.0\x7f"), wantErr: true},
		{name: "too long 129", ver: version.Version(strings.Repeat("a", 129)), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.ver.Validate()
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
