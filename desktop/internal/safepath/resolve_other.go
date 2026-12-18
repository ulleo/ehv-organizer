//go:build !windows

package safepath

import (
	"os"
	"path/filepath"
	"syscall"
)

// ReadEntries skips sorting for path checks. Keep the same directory-only
// open as os.ReadDir so a replaced directory cannot block on a FIFO.
func ReadEntries(path string) ([]os.DirEntry, error) {
	dir, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.ReadDir(-1)
}

func ResolveExisting(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
