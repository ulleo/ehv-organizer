package safepath

import (
	"os"
	"slices"
)

// Downloads covers ordinary immediate children without resolving every
// gallery. A root's spelling and its original location are both protected.
type Downloads struct {
	roots   []string
	known   map[string]bool
	pending []string
}

// Unclassified paths from an offline volume may also be export files.
// They never count as covering a gallery until classified as roots.
func (d Downloads) WithPendingRoots(paths []string) Downloads {
	d.pending = slices.Clone(paths)
	return d
}

func NewDownloads(roots ...string) Downloads {
	d := Downloads{known: make(map[string]bool)}
	for _, root := range roots {
		if root != "" && !d.known[root] {
			d.roots = append(d.roots, root)
			d.known[root] = true
		}
	}
	return d
}

func (d Downloads) Covers(path string) bool {
	return d.known[path] || d.known[GalleryParent(path)]
}

// Paths returns the roots and newly enumerated aliases. Check each physical
// directory once, even when several spellings currently point to it.
func (d Downloads) Paths() (roots, aliases []string, err error) {
	dirs := slices.Clip(d.roots)
	for _, path := range d.pending {
		info, err := os.Stat(path)
		if err == nil && info.IsDir() {
			dirs = append(dirs, path)
		} else if err != nil && !os.IsNotExist(err) {
			return nil, nil, err
		}
	}
	seen := make(map[string]bool)
	for _, root := range dirs {
		path, err := Physical(root)
		if err != nil {
			return nil, nil, err
		}
		if seen[path] {
			continue
		}
		links, err := GalleryLinks(root)
		if err != nil {
			return nil, nil, err
		}
		seen[path] = true
		roots = append(roots, root)
		aliases = append(aliases, links...)
	}
	return roots, aliases, nil
}
