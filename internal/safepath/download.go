package safepath

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// GalleryLinks must run at each write boundary. Ordinary immediate children
// stay inside the protected root. A link can leave it even before a scan.
func GalleryLinks(download string) ([]string, error) {
	if download == "" {
		return nil, nil
	}
	entries, err := ReadEntries(download)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Preserve the order of link errors without sorting ordinary galleries.
	aliases := entries[:0]
	for _, entry := range entries {
		if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			aliases = append(aliases, entry)
		}
	}
	slices.SortFunc(aliases, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	var links []string
	for _, entry := range aliases {
		switch {
		case entry.Type()&os.ModeSymlink != 0:
			links = append(links, filepath.Join(download, entry.Name()))
		case entry.Type()&os.ModeIrregular != 0:
			// Windows directory junctions may not resolve via EvalSymlinks.
			path := filepath.Join(download, entry.Name())
			if target, err := os.Readlink(path); err == nil {
				links = append(links, target)
			} else if info, statErr := os.Stat(path); statErr != nil || info.IsDir() {
				return nil, err
			}
		}
	}
	return links, nil
}

// GalleryParent returns a potential covering root. Only exact matches against
// roots checked with GalleryLinks are safe. Never clean away an alias/.. pair.
func GalleryParent(path string) string {
	if filepath.IsAbs(path) && filepath.Clean(path) == path {
		return filepath.Dir(path)
	}
	return ""
}
