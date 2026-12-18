package cbz

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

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
	// Check independent directories in parallel on large libraries. Workers
	// only read the catalog. Combine aliases on this goroutine before returning.
	type folder struct {
		dir, key string
		files    claims
	}
	checks := make([]folder, 0, len(folders))
	for dir, files := range folders {
		checks = append(checks, folder{dir: dir, files: files})
	}
	check := func(part []folder) {
		for i := range part {
			f := &part[i]
			f.key = l.folderKey(f.dir, f.files, direct)
		}
	}
	if len(checks) < 32 {
		check(checks)
	} else {
		var wg sync.WaitGroup
		for part := range slices.Chunk(checks, (len(checks)+3)/4) {
			wg.Go(func() { check(part) })
		}
		wg.Wait()
	}
	for _, f := range checks {
		if f.key != "" {
			l.folders[f.key] = append(l.folders[f.key], f.files)
		} else {
			l.indexLeaves(f.files)
		}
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
func (l *Library) folderKey(dir string, files claims, direct map[string]bool) string {
	physical, err := l.physicalFolder(dir, direct)
	if err == nil {
		rel, err := filepath.Rel(l.root, physical)
		if err == nil && filepath.IsLocal(rel) && plainFolder(physical, files) {
			return safepath.Key(physical)
		}
	}
	return ""
}

func (l *Library) indexLeaves(files claims) {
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
