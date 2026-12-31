//go:build windows

package cli

import "golang.org/x/sys/windows"

// dirWritable reports whether this process can create a child directory of dir.
// Opening a handle with only that right makes Windows evaluate the ACL, which
// the mode bits do not show, and creates nothing. On a directory,
// FILE_APPEND_DATA is the right to add a subdirectory, and
// FILE_FLAG_BACKUP_SEMANTICS is what lets CreateFile open one.
func dirWritable(dir string) bool {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return false
	}
	handle, err := windows.CreateFile(
		name,
		windows.FILE_APPEND_DATA,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(handle)
	return true
}
