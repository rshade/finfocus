// Package sourceid names the cost-history timeline of an infrastructure source
// that has no stack name of its own, from where the source lives.
package sourceid

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Unscoped is the stack name of an identity with no workspace.
const Unscoped = "unscoped"

// Identity is the history key of one source.
type Identity struct {
	Project string
	Stack   string
	Label   string
}

// Resolve hashes namespace, the normalized origin remote of the git repository
// that holds dir, and the path of source relative to its root. With no
// repository or no origin it hashes the absolute path. source is dir or a file
// in it. Two namespaces never share a key, so different kinds of source can
// live in one directory. A workspace, when given, scopes the key.
func Resolve(ctx context.Context, namespace, dir, source, workspace string) (Identity, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return Identity{}, fmt.Errorf("resolving source directory: %w", err)
	}
	abs, err := filepath.Abs(source)
	if err != nil {
		return Identity{}, fmt.Errorf("resolving source path: %w", err)
	}
	if rel, hostPath, ok := repositoryPath(ctx, absDir, abs); ok {
		return newIdentity([]string{namespace + "-v1", hostPath, rel}, rel, workspace), nil
	}
	cleaned := filepath.ToSlash(abs)
	return newIdentity([]string{namespace + "-abspath-v1", cleaned}, "path:"+cleaned, workspace), nil
}

func newIdentity(lines []string, label, workspace string) Identity {
	stack := Unscoped
	if workspace != "" {
		lines = append(lines, workspace)
		label += " " + workspace
		stack = workspace
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return Identity{Project: hex.EncodeToString(sum[:]), Stack: stack, Label: label}
}

// repositoryPath returns the path of source inside its git repository and the
// repository's normalized origin. ok is false when there is no usable origin or
// source is outside the repository.
func repositoryPath(ctx context.Context, dir, source string) (string, string, bool) {
	root, remote, ok := originRemote(ctx, dir)
	if !ok {
		return "", "", false
	}
	rel, err := filepath.Rel(resolveSymlinks(root), resolveSymlinks(source))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", false
	}
	hostPath, ok := normalizeRemote(remote)
	return filepath.ToSlash(rel), hostPath, ok
}

// resolveSymlinks returns path with symbolic links resolved. git reports the
// repository root with links resolved, so a directory reached through a link
// (a symlinked checkout, or /var on macOS) must be resolved the same way
// before it is compared with the root. An unresolvable path is returned as is.
func resolveSymlinks(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

// Output runs cmd, which was built with ctx, and returns its standard output. A
// wrapper script's child can hold the output open after the wrapper is killed, so
// a context with a deadline also ends that wait. Its output may then be cut
// short, so Output returns only once ctx has ended: a caller that checks ctx.Err
// never takes that failure for a missing repository. Without a deadline nothing
// changes.
func Output(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	if _, bounded := ctx.Deadline(); bounded {
		cmd.WaitDelay = time.Second
	}
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrWaitDelay) {
		<-ctx.Done()
	}
	return out, err
}

func originRemote(ctx context.Context, dir string) (string, string, bool) {
	rootBytes, err := Output(ctx, exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel"))
	if err != nil {
		return "", "", false
	}
	root := strings.TrimSpace(string(rootBytes))
	remoteBytes, err := Output(ctx, exec.CommandContext(ctx, "git", "-C", root, "remote", "get-url", "origin"))
	if err != nil {
		return root, "", false
	}
	remote := strings.TrimSpace(string(remoteBytes))
	if remote == "" {
		return root, "", false
	}
	return root, remote, true
}

func normalizeRemote(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, "://") {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			return "", false
		}
		host := strings.ToLower(parsed.Hostname())
		path := strings.Trim(parsed.Path, "/")
		path = strings.TrimSuffix(path, ".git")
		if host == "" || path == "" {
			return "", false
		}
		return host + "/" + path, true
	}
	userHost, path, found := strings.Cut(raw, ":")
	if !found {
		return "", false
	}
	_, host, found := strings.Cut(userHost, "@")
	if !found || host == "" {
		return "", false
	}
	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	if path == "" {
		return "", false
	}
	return strings.ToLower(host) + "/" + path, true
}
