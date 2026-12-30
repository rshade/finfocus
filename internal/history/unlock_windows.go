//go:build windows

package history

import (
	"math"
	"os"

	"golang.org/x/sys/windows"
)

// unlockDailyFile releases the byte-range lock bbolt takes at the end of the
// largest possible file.
func unlockDailyFile(file *os.File) error {
	return windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &windows.Overlapped{
		Offset:     math.MaxUint32,
		OffsetHigh: math.MaxUint32,
	})
}
