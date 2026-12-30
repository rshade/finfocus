package terraform

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rshade/finfocus/internal/sourceid"
)

// identityNamespace is part of every stored Terraform history key.
const identityNamespace = "tf-id"

// Identity is the history key for one Terraform directory.
type Identity = sourceid.Identity

// ErrUnscopedWorkspace is returned when include-workspace is on and the
// workspace is named unscoped.
var ErrUnscopedWorkspace = errors.New("OpenTofu workspace name unscoped is reserved")

// ResolveIdentity returns the history key of a Terraform directory
// (sourceid.Resolve). includeWorkspace adds the OpenTofu workspace to it and is
// the only path that runs workspace show.
func ResolveIdentity(ctx context.Context, dir string, includeWorkspace bool) (Identity, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Identity{}, fmt.Errorf("resolving terraform directory: %w", err)
	}
	workspace := ""
	if includeWorkspace {
		workspace, err = currentWorkspace(ctx, abs)
		if err != nil {
			return Identity{}, err
		}
		if workspace == sourceid.Unscoped {
			return Identity{}, ErrUnscopedWorkspace
		}
	}
	return sourceid.Resolve(ctx, identityNamespace, abs, abs, workspace)
}

func currentWorkspace(ctx context.Context, dir string) (string, error) {
	binary, err := findBinary()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, binary, "workspace", "show")
	cmd.Dir = dir
	out, err := sourceid.Output(ctx, cmd)
	if err != nil {
		return "", fmt.Errorf("reading OpenTofu workspace: %w", err)
	}
	name := strings.TrimSpace(string(out))
	if name == "" {
		return "", errors.New("tofu workspace show returned an empty name")
	}
	return name, nil
}
