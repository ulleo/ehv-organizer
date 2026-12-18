package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// ReadEntries keeps the standard library's directory-only open on Windows.
func ReadEntries(path string) ([]os.DirEntry, error) {
	return os.ReadDir(path)
}

// A junction can survive EvalSymlinks at the last component, or make it
// report ENOTDIR in the middle. Use the same physical location before and
// after creating a file below that junction.
func ResolveExisting(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		info, err := os.Lstat(resolved)
		if err != nil || info.Mode()&os.ModeIrregular == 0 {
			return resolved, err
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]uint16, 256)
	for {
		n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", err
		}
		if n >= uint32(len(buf)) {
			buf = make([]uint16, n+1)
			continue
		}
		name := windows.UTF16ToString(buf[:n])
		switch {
		case strings.HasPrefix(name, `\\?\UNC\`):
			return `\\` + name[8:], nil
		case strings.HasPrefix(name, `\\?\`) && len(name) > 6 && name[5] == ':':
			return name[4:], nil
		default:
			return "", errors.New("无法确认目录联接的实际位置")
		}
	}
}
