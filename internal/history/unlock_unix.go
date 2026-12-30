//go:build unix

package history

import (
	"os"
	"syscall"
)

// unlockDailyFile releases the advisory lock bbolt takes on the whole file.
func unlockDailyFile(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
}
