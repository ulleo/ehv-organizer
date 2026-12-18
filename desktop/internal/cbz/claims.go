package cbz

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
)

// Folded filename -> owner -> original relative path. Several records can
// claim the same portable name, including when no archive exists yet.
type claims map[string]map[string]string

func localName(rel string) string {
	name, err := filepath.Localize(slash(rel))
	if err != nil || name == "." || strings.Contains(name, ":") {
		return ""
	}
	return name
}

func (c *Catalog) Reserve(gid, old, rel string) {
	if prev := localName(old); prev != "" {
		dir, key := filepath.Dir(prev), safepath.Key(filepath.Base(prev))
		files := c.folders[dir]
		delete(files[key], gid)
		if len(files[key]) == 0 {
			delete(files, key)
		}
		if len(files) == 0 {
			delete(c.folders, dir)
		}
	}
	if name := localName(rel); name != "" {
		dir, key := filepath.Dir(name), safepath.Key(filepath.Base(name))
		if c.folders[dir] == nil {
			c.folders[dir] = make(claims)
		}
		if c.folders[dir][key] == nil {
			c.folders[dir][key] = make(map[string]string)
		}
		c.folders[dir][key][gid] = rel
	}
}

// In a library with many authors, one fresh listing replaces a separate
// lookup of each ordinary top-level directory. Never share it across checks.
func (l *Library) indexFolders(folders map[string]claims) {
	var direct map[string]bool
	if len(folders) > 16 {
		if entries, err := safepath.ReadEntries(l.root); err == nil {
			direct = make(map[string]bool, len(entries))
			for _, entry := range entries {
				if entry.Type() == os.ModeDir {
					direct[entry.Name()] = true
				}
			}
		}
	}
	for dir, files := range folders {
		l.indexFolder(dir, files, direct)
	}
}

// The root was just resolved. Check every component beneath it, including
// parents of missing directories. Links and possible Windows short names
// still need full physical resolution.
func (l *Library) physicalFolder(dir string, direct map[string]bool) (string, error) {
	path := filepath.Join(l.root, dir)
	for part := dir; part != "." && !direct[part]; part = filepath.Dir(part) {
		if runtime.GOOS == "windows" {
			return safepath.Physical(path)
		}
		info, err := os.Lstat(filepath.Join(l.root, part))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() {
			return safepath.Physical(path)
		}
	}
	return path, nil
}

// A redirected leaf can reserve a different filename or directory.
func (l *Library) indexFolder(dir string, files claims, direct map[string]bool) {
	physical, err := l.physicalFolder(dir, direct)
	if err == nil {
		rel, err := filepath.Rel(l.root, physical)
		if err == nil && filepath.IsLocal(rel) && plainFolder(physical, files) {
			key := safepath.Key(physical)
			l.folders[key] = append(l.folders[key], files)
			return
		}
	}
	for _, owners := range files {
		for gid, name := range owners {
			if _, dest, err := l.destination(name); err == nil {
				key := safepath.Key(dest)
				l.owners[key] = append(l.owners[key], gid)
			}
		}
	}
}

func plainFolder(path string, files claims) bool {
	// For sparse folders, checking the registered leaves individually is
	// cheaper than opening and enumerating a directory for each author.
	if runtime.GOOS != "windows" && len(files) <= 6 {
		for _, owners := range files {
			for _, name := range owners {
				info, err := os.Lstat(filepath.Join(path, filepath.Base(slash(name))))
				if os.IsNotExist(err) {
					continue
				}
				if err != nil || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
					return false
				}
			}
		}
		return true
	}
	entries, err := safepath.ReadEntries(path)
	if err != nil {
		return os.IsNotExist(err)
	}
	var listed map[string]bool
	if runtime.GOOS == "windows" {
		listed = make(map[string]bool, len(entries))
	}
	for _, entry := range entries {
		if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
		if listed != nil {
			listed[entry.Name()] = true
		}
	}
	// An unlisted spelling might be an 8.3 alias, even without a tilde.
	if listed != nil {
		for _, owners := range files {
			for _, name := range owners {
				if !listed[filepath.Base(name)] {
					return false
				}
			}
		}
	}
	return true
}
