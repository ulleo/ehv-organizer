package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
)

const (
	activeLog = "activity.jsonl"
	oldLog    = "activity.previous.jsonl"
)

var errUnsafeLog = errors.New("日志位置无法安全写入")

type activityLog struct {
	mu                   sync.Mutex
	path, session        string
	dir                  *os.Root
	limit                int64
	downloads, protected []string
}

// Only the writer accesses the service's protected paths. Give the logger a
// private snapshot, never a reference to the service's mutable source maps.
func (s *Service) prepareLog(p Paths) {
	l := s.activity
	if l == nil {
		return
	}
	path := filepath.Join(filepath.Dir(s.settingsFile), "logs")
	protected := []string{p.Database, p.Kavita, p.Export, p.CookieFile, p.Translations, s.path}
	roots := make(map[string]bool)
	for _, root := range append(slices.Clone(s.downloads), p.Download) {
		if root != "" {
			roots[root] = true
		}
	}
	for source := range s.sources {
		if !roots[safepath.GalleryParent(source)] && !roots[source] {
			protected = append(protected, source)
		}
	}
	l.enable(path, slices.Collect(maps.Keys(roots)), protected)
}

// Like archive writes, each append must account for download links that
// appeared after startup. No gallery contents are opened.
func (l *activityLog) safe(path string) bool {
	if isolate([]string{path}, l.protected...) != nil {
		return false
	}
	for _, root := range l.downloads {
		aliases, err := safepath.GalleryLinks(root)
		if err != nil || isolate([]string{path}, append(aliases, root)...) != nil {
			return false
		}
	}
	return true
}

func (l *activityLog) protect(paths ...string) {
	if l == nil || len(paths) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dir != nil && isolate([]string{l.path}, paths...) != nil {
		l.close()
	}
}

func (l *activityLog) enable(path string, downloads, protected []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.downloads, l.protected = downloads, protected
	// Refuse redirects of either app-owned directory. System aliases such as
	// /var -> /private/var above them are resolved to their physical location.
	for _, name := range []string{filepath.Dir(path), path} {
		info, err := os.Lstat(name)
		if err == nil && !info.IsDir() || err != nil && !os.IsNotExist(err) {
			l.close()
			return
		}
	}
	physical, err := safepath.Physical(path)
	if err != nil {
		l.close()
		return
	}
	if l.dir != nil {
		if l.path != physical || !sameDirectory(l.dir, physical) {
			l.close()
		}
		return
	}
	if !l.safe(physical) || os.MkdirAll(physical, 0700) != nil {
		return
	}
	dir, err := os.OpenRoot(physical)
	if err != nil {
		return
	}
	l.dir, l.path = dir, physical
	if !sameDirectory(dir, physical) {
		l.close()
		return
	}
	l.launch()
}

func (l *activityLog) close() {
	if l.dir != nil {
		l.dir.Close()
		l.dir = nil
	}
}

func (l *activityLog) disable() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.close()
}

func (l *activityLog) directory() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dir == nil || !sameDirectory(l.dir, l.path) {
		return ""
	}
	return l.path
}

func (l *activityLog) record(event string, data any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.write(event, data)
}

func (l *activityLog) write(event string, data any) {
	if l.dir == nil {
		return
	}
	entry := struct {
		Format  string    `json:"format"`
		Time    time.Time `json:"time"`
		Session string    `json:"session"`
		Event   string    `json:"event"`
		Data    any       `json:"data"`
	}{"ehv-1", time.Now(), l.session, event, data}
	line, err := json.Marshal(entry)
	if err != nil || !sameDirectory(l.dir, l.path) || !l.safe(l.path) || l.append(append(line, '\n')) != nil {
		l.close()
	}
}

// Existing files must be our own regular, single-link logs. Never truncate
// a file or follow a replacement symlink, including the rotation destination.
func (l *activityLog) open(name string) (*os.File, os.FileInfo, error) {
	info, err := l.dir.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errUnsafeLog
	}
	f, err := l.dir.OpenFile(name, os.O_RDWR|os.O_APPEND, 0)
	if err != nil {
		return nil, nil, err
	}
	actual, err := f.Stat()
	const prefix = `{"format":"ehv-1",`
	buf := make([]byte, len(prefix))
	n, _ := f.ReadAt(buf, 0)
	if err != nil || !os.SameFile(actual, info) || !singleLink(filepath.Join(l.path, name), actual) ||
		n != len(prefix) || !bytes.Equal(buf, []byte(prefix)) {
		f.Close()
		return nil, nil, errUnsafeLog
	}
	return f, actual, nil
}

func (l *activityLog) append(line []byte) error {
	f, info, err := l.open(activeLog)
	if err == nil && info.Size()+int64(len(line)) > l.limit {
		f.Close()
		old, prior, err := l.open(oldLog)
		if err == nil {
			old.Close()
			if err := removeVerified(l.dir, oldLog, prior); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		current, err := l.dir.Lstat(activeLog)
		if err != nil || !sameVersion(current, info) {
			return errUnsafeLog
		}
		if err := l.dir.Rename(activeLog, oldLog); err != nil {
			return err
		}
		f = nil
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if f == nil {
		f, err = l.dir.OpenFile(activeLog, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
	}
	_, err = f.Write(line)
	return errors.Join(err, f.Close())
}
