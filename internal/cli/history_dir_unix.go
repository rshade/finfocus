//go:build unix

package cli

import "golang.org/x/sys/unix"

// dirWritable reports whether this process can create a child of dir.
// Access covers a read-only mount, group and other write, and root.
func dirWritable(dir string) bool {
	return unix.Access(dir, unix.W_OK|unix.X_OK) == nil
}
