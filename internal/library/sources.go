package library

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"

	"github.com/ulleo/ehv-organizer/internal/safepath"
)

// Only the writer updates the history. A source remains read-only after
// switching catalogs, removing its last record, or redirecting an alias.
type sourceHistory struct {
	downloads      []string
	pendingRoots   []string
	sources        map[string]struct{}
	savedSources   int
	savedDownloads int
}

func (h *sourceHistory) remember(paths ...string) {
	for _, name := range paths {
		h.rememberPath(name)
	}
}

func (h *sourceHistory) rememberPath(name string) string {
	if h.sources == nil {
		h.sources = make(map[string]struct{})
	}
	if name == "" {
		return ""
	}
	h.sources[name] = struct{}{}
	if resolved, err := safepath.ResolveExisting(name); err == nil {
		h.sources[resolved] = struct{}{}
		return resolved
	}
	return name
}

func includeDownloads(history []string, roots ...string) []string {
	add := func(root string) {
		if root != "" && !slices.Contains(history, root) {
			history = append(history, root)
		}
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		add(root)
		if resolved, err := safepath.ResolveExisting(root); err == nil {
			add(resolved)
		}
	}
	return history
}

func (h *sourceHistory) rememberConfig(p Paths) {
	h.remember(p.Export)
	h.downloads = includeDownloads(h.downloads, p.Download)
	for _, root := range h.downloads {
		h.sources[root] = struct{}{}
	}
}

func (h *sourceHistory) restore(saved profile) {
	h.pendingRoots = nil
	h.savedSources = len(saved.Sources)
	h.savedDownloads = len(saved.Downloads)
	h.downloads = includeDownloads(h.downloads, saved.Downloads...)
	if saved.ResolvedRoots {
		h.remember(saved.Sources...)
	} else {
		h.restoreMixedSources(saved)
	}
	h.rememberConfig(saved.Paths)
}

// Older profiles may name a root by an alias that has since moved. Its
// original location is mixed with individual galleries in Sources. Keep all
// paths protected, but do not enumerate the pages of known galleries.
func (h *sourceHistory) restoreMixedSources(saved profile) {
	// The spelling saved for a gallery and the target of its download
	// link can differ even in an ancestor directory. Match by location
	// while retaining every original name for future protection checks.
	locations := make(map[string]string, len(saved.Sources))
	for _, path := range saved.Sources {
		locations[path] = h.rememberPath(path)
	}
	candidates := make(map[string]bool)
	for _, path := range saved.Sources {
		if _, child := h.sources[filepath.Dir(path)]; child || slices.Contains(h.downloads, path) {
			continue
		}
		candidates[locations[path]] = true
	}
	for alias, physical := range locations {
		if _, child := h.sources[filepath.Dir(alias)]; child {
			delete(candidates, physical)
		}
	}
	// A database imported without its settings can contain galleries from
	// unrelated directories. If it is offline, err on the side of protection.
	if len(candidates) > 0 {
		if db, err := openReadOnly(saved.Paths.Database); err == nil {
			defer db.Close()
			_ = visitSources(db, func(path string) {
				if len(candidates) == 0 {
					return
				}
				loc, known := locations[path]
				if !known {
					loc, _ = safepath.ResolveExisting(path)
				}
				delete(candidates, path)
				delete(candidates, loc)
			})
		}
	}
	for _, path := range saved.Sources {
		if !candidates[locations[path]] {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			// It may be an offline download root or an export file. Recheck
			// on each write and keep the old profile eligible for migration.
			h.pendingRoots = append(h.pendingRoots, path)
		} else if info.IsDir() {
			h.downloads = includeDownloads(h.downloads, path)
		}
	}
}

// A writer and the logger each own a snapshot of names. Never cache the
// current link targets or share the history's mutable map between them.
type sourceSnapshot struct {
	downloads safepath.Downloads
	other     []string
}

func (h *sourceHistory) snapshot(p Paths) sourceSnapshot {
	roots := safepath.NewDownloads(includeDownloads(slices.Clone(h.downloads), p.Download)...).WithPendingRoots(h.pendingRoots)
	snapshot := sourceSnapshot{downloads: roots, other: []string{p.Export}}
	for path := range h.sources {
		if path != p.Export && !roots.Covers(path) {
			snapshot.other = append(snapshot.other, path)
		}
	}
	return snapshot
}

func (p Paths) protectedSources() sourceSnapshot {
	if p.protected != nil {
		return *p.protected
	}
	return (&sourceHistory{}).snapshot(p)
}

func (snapshot sourceSnapshot) check(outputs ...string) ([]string, error) {
	roots, aliases, err := snapshot.downloads.Paths()
	if err != nil {
		return nil, err
	}
	paths := append(roots, aliases...)
	return aliases, isolate(outputs, append(paths, snapshot.other...)...)
}

func (s *Service) outputs(p Paths) []string {
	return []string{p.Database, p.Database + ".backup", s.settingsFile, p.Kavita}
}

func (s *Service) checkKnownSources(p Paths) error {
	return s.checkSources(p, s.snapshot(p))
}

func (s *Service) checkSources(p Paths, snapshot sourceSnapshot) error {
	aliases, err := snapshot.check(s.outputs(p)...)
	s.activity.protect(aliases...)
	if err != nil {
		return err
	}
	s.remember(aliases...)
	return nil
}

func (s *Service) retainScanSources(p Paths, aliases []string) error {
	if err := s.protectPaths(s.outputs(p), aliases); err != nil {
		return err
	}
	// Persist before a scan can move or remove the last database reference.
	s.rememberConfig(p)
	if s.savedSources != len(s.sources) || s.savedDownloads != len(s.downloads) {
		return s.saveProfile(s.settingsFile, p)
	}
	return nil
}

func (s *Service) protectPaths(outputs, sources []string) error {
	if len(sources) == 0 {
		return nil
	}
	s.activity.protect(sources...)
	if len(outputs) > 0 {
		if err := isolate(outputs, sources...); err != nil {
			return err
		}
	}
	s.remember(sources...)
	return nil
}

func (s *Service) rememberLibrary(path string) error {
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	db, err := openReadOnly(path)
	if err != nil {
		return err
	}
	defer db.Close()
	return s.protectSources(db)
}

func (s *Service) protectSources(db *sql.DB, outputs ...string) error {
	var sources []string
	if err := visitSources(db, func(source string) {
		if _, known := s.sources[source]; !known {
			sources = append(sources, source)
		}
	}); err != nil {
		return err
	}
	return s.protectPaths(outputs, sources)
}

func visitSources(db *sql.DB, visit func(string)) error {
	rows, err := db.Query("SELECT DISTINCT source_path FROM manga WHERE source_path<>''")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return err
		}
		visit(source)
	}
	return rows.Err()
}
