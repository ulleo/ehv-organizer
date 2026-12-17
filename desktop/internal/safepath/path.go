// Package safepath resolves real filesystem locations before comparing paths.
package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Physical resolves existing parents even when the file or the library does not yet
// exist. A dangling link must never be treated as an ordinary missing leaf.
func Physical(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("无法确认路径，请指定完整路径。")
	}
	// filepath.Dir cleans away ".." before resolving links. Reject unknown
	// components here instead of accidentally checking a different directory.
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return filepath.EvalSymlinks(path)
		}
	}
	parent := path
	for {
		_, err := os.Lstat(parent)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) || filepath.Dir(parent) == parent {
			return "", err
		}
		parent = filepath.Dir(parent)
	}
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	tail, err := filepath.Rel(parent, path)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, tail), nil
}

// Key also covers paths imported from a different platform when their
// files are missing and os.SameFile cannot identify equivalent names.
func Key(name string) string { return cases.Fold().String(norm.NFC.String(name)) }

func containsPath(dir, file string) bool {
	rel, err := filepath.Rel(Key(dir), Key(file))
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func Overlaps(a, b string) bool {
	if containsPath(a, b) || containsPath(b, a) {
		return true
	}
	// Catch alternate names on the same volume (e.g. Unicode equivalents).
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		info, err := os.Stat(pair[0])
		if err != nil {
			continue
		}
		for path := pair[1]; ; path = filepath.Dir(path) {
			if other, err := os.Stat(path); err == nil && os.SameFile(info, other) {
				return true
			}
			if filepath.Dir(path) == path {
				break
			}
		}
	}
	return false
}
