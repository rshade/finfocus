//go:build windows

package cli

import "os"

// dirWritable reports whether the directory mode includes owner write.
// Windows ACLs are not visible on the mode bits; a refusal still shows up
// when the store open tries to create the directory.
func dirWritable(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o200 != 0
}
