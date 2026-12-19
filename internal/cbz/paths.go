package cbz

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/ulleo/ehv-organizer/internal/safepath"
)

// Library resolves the reservations for one filesystem check.
type Library struct {
	root    string
	owners  map[string][]string
	folders map[string][]claims
}

var errUnsafe = errors.New("CBZ 路径不安全")
var errReserved = errors.New("CBZ 路径被其他记录占用")

// Root is the resolved directory used for this reservation snapshot.
func (l *Library) Root() string { return l.root }

// NewLibrary checks the absolute library root against every historical
// source_path and any configured download and export paths in sources.
func NewLibrary(db Reader, root string, sources ...string) (*Library, error) {
	c, err := ReadCatalog(db, "")
	if err != nil {
		return nil, err
	}
	return c.Check(root, sources...)
}

// A batch can reuse database values and download names while the database
// version is unchanged. Check still resolves links at every boundary.
type Catalog struct {
	downloads safepath.Downloads
	sources   []string
	folders   map[string]claims
}

func ReadCatalog(db Reader, download string) (*Catalog, error) {
	return ReadCatalogWithDownloads(db, safepath.NewDownloads(download))
}

func ReadCatalogWithDownloads(db Reader, downloads safepath.Downloads) (*Catalog, error) {
	c := &Catalog{downloads: downloads, folders: make(map[string]claims)}
	rows, err := db.Query("SELECT gid, coalesce(source_path,''),coalesce(packed_path,'') FROM manga")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var gid, source, rel string
		if err := rows.Scan(&gid, &source, &rel); err != nil {
			return nil, err
		}
		if source != "" && !downloads.Covers(source) {
			c.sources = append(c.sources, source)
		}
		if rel != "" {
			c.Reserve(gid, "", rel)
		}
	}
	return c, rows.Err()
}

func (c *Catalog) Check(root string, sources ...string) (*Library, error) {
	physical, err := safepath.Physical(root)
	if err != nil {
		return nil, err
	}
	l := &Library{root: physical, owners: make(map[string][]string), folders: make(map[string][]claims)}
	roots, links, err := c.downloads.Paths()
	if err != nil {
		return nil, err
	}
	sources = append(roots, sources...)
	sources = append(sources, links...)
	sources = append(sources, c.sources...)
	for _, source := range sources {
		if source == "" {
			continue
		}
		path, err := safepath.Physical(source)
		if err != nil {
			return nil, err
		}
		if safepath.Overlaps(l.root, path) {
			return nil, errors.New("书库必须与下载源及导出库分开，不能相同或互相包含。")
		}
	}
	l.indexFolders(c.folders)
	return l, nil
}

func slash(name string) string { return strings.ReplaceAll(name, "\\", "/") }

// Resolve checks reservations, not the contents or identity of any existing file.
func (l *Library) Resolve(gid, rel string) (string, error) {
	name, dest, err := l.destination(rel)
	if err != nil {
		return "", err
	}
	// A registered link reserves its physical target, but is never itself
	// an acceptable archive for verification, replacement or cleanup.
	info, err := os.Lstat(name)
	if (err != nil && !os.IsNotExist(err)) || (err == nil && !info.Mode().IsRegular()) {
		return "", errUnsafe
	}
	dir, nameKey := safepath.Key(filepath.Dir(dest)), safepath.Key(filepath.Base(dest))
	for _, folder := range l.folders[dir] {
		for owner := range folder[nameKey] {
			if gid != owner {
				return "", errReserved
			}
		}
	}
	for _, owner := range l.owners[safepath.Key(dest)] {
		if gid != owner {
			return "", errReserved
		}
	}
	return dest, nil
}

func (l *Library) destination(rel string) (string, string, error) {
	name := localName(rel)
	if name == "" {
		return "", "", errUnsafe
	}
	abs := filepath.Join(l.root, name)
	dest, err := safepath.Physical(abs)
	if err != nil {
		return "", "", errUnsafe
	}
	local, err := filepath.Rel(l.root, dest)
	if err != nil || local == "." || !filepath.IsLocal(local) {
		return "", "", errUnsafe
	}
	return abs, dest, nil
}

// Previous locates an existing registered copy. A missing path may be
// reserved by another record. Only Resolve may authorize a new destination.
func (l *Library) Previous(gid, rel string) (string, error) {
	name, _, err := l.destination(rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(name); os.IsNotExist(err) {
		return "", nil
	}
	return l.Resolve(gid, rel)
}
