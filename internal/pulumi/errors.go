// Package pulumi provides functions for detecting and executing the Pulumi CLI
// binary to support automatic cost analysis from Pulumi projects.
package pulumi

import (
	"errors"
	"fmt"
	"strings"
)

// pulumiInstallURL is the URL to install the Pulumi CLI.
const pulumiInstallURL = "https://www.pulumi.com/docs/install/"

// Sentinel errors for structured error handling across the Pulumi integration.
var (
	// ErrPulumiNotFound indicates the pulumi CLI binary is not in PATH.
	ErrPulumiNotFound = errors.New("pulumi CLI not found in PATH")

	// ErrNoProject indicates no Pulumi.yaml or Pulumi.yml was found.
	ErrNoProject = errors.New(
		"no Pulumi project found in current or parent directories; use --pulumi-json to provide input directly")

	// ErrNoCurrentStack indicates no stack is marked as current.
	ErrNoCurrentStack = errors.New("no active Pulumi stack")

	// ErrStackNotFound indicates a requested stack is not in the project's stack list.
	ErrStackNotFound = errors.New("unknown Pulumi stack")

	// ErrPreviewFailed indicates pulumi preview returned a non-zero exit code.
	ErrPreviewFailed = errors.New("pulumi preview failed")

	// ErrConfigFailed indicates pulumi config returned a non-zero exit code.
	ErrConfigFailed = errors.New("pulumi config failed")

	// ErrExportFailed indicates pulumi stack export returned a non-zero exit code.
	ErrExportFailed = errors.New("pulumi stack export failed")
)

// NotFoundError returns a user-facing error that wraps ErrPulumiNotFound
// NotFoundError returns an error indicating the Pulumi CLI was not found.
// The returned error wraps ErrPulumiNotFound and includes guidance to
// install the CLI (pulumiInstallURL) or to provide Pulumi input via
// --pulumi-json or --pulumi-state. Callers can still detect the sentinel
// using [errors.Is](err, ErrPulumiNotFound).
func NotFoundError() error {
	return fmt.Errorf("%w; install from %s or provide --pulumi-json / --pulumi-state",
		ErrPulumiNotFound, pulumiInstallURL)
}

// NoCurrentStackError constructs an error indicating that no current Pulumi stack is selected.
// If the provided `available` slice is empty the returned error message appends "no stacks found in this project".
// If `available` contains names, the returned error wraps ErrNoCurrentStack and includes a suggestion to use `--stack` with a comma-separated list of available stacks.
func NoCurrentStackError(available []string) error {
	if len(available) == 0 {
		return fmt.Errorf("%w; no stacks found in this project", ErrNoCurrentStack)
	}
	return fmt.Errorf("%w; use --stack to specify one (available: %s)",
		ErrNoCurrentStack, strings.Join(available, ", "))
}

// PreviewError returns an error wrapping ErrPreviewFailed that includes the Pulumi CLI stderr
// trimmed of leading and trailing whitespace.
func PreviewError(stderr string) error {
	trimmed := strings.TrimSpace(stderr)
	if trimmed == "" {
		return fmt.Errorf("%w", ErrPreviewFailed)
	}
	return fmt.Errorf("%w: %s", ErrPreviewFailed, trimmed)
}

// ExportError returns an error wrapping ErrExportFailed that includes the Pulumi CLI's stderr output.
func ExportError(stderr string) error {
	trimmed := strings.TrimSpace(stderr)
	if trimmed == "" {
		return fmt.Errorf("%w", ErrExportFailed)
	}
	return fmt.Errorf("%w: %s", ErrExportFailed, trimmed)
}

// ConfigError returns an error wrapping ErrConfigFailed that includes the Pulumi CLI's stderr output.
func ConfigError(stderr string) error {
	trimmed := strings.TrimSpace(stderr)
	if trimmed == "" {
		return fmt.Errorf("%w", ErrConfigFailed)
	}
	return fmt.Errorf("%w: %s", ErrConfigFailed, trimmed)
}
