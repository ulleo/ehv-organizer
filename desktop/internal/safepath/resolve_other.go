//go:build !windows

package safepath

import "path/filepath"

func ResolveExisting(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
