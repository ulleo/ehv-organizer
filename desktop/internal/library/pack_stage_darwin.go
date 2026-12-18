package library

import (
	"os"
	"syscall"
)

// Start draining this file while at most two writers are active. On macOS
// fsync does not replace the full device flush requested by File.Sync.
func stageFileData(f *os.File) error {
	for {
		err := syscall.Fsync(int(f.Fd()))
		if err != syscall.EINTR {
			return err
		}
	}
}
