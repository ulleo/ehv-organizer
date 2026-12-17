// Package library manages read-only and working organizer databases.
package library

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
	_ "modernc.org/sqlite"
)

type Page struct {
	Stats    Stats   `json:"stats"`
	Writable bool    `json:"writable"`
	Name     string  `json:"name"`
	Total    int     `json:"total"`
	Page     int     `json:"page"`
	PageSize int     `json:"page_size"`
	Items    []Manga `json:"items"`
}

type Manga struct {
	GID        string `json:"gid"`
	HasToken   bool   `json:"has_token"`
	Title      string `json:"title"`
	FinalTitle string `json:"final_title"`
	Category   string `json:"category"`
	Language   string `json:"language"`
	Status     string `json:"status"`
	UpdatedAt  string `json:"updated_at"`
}

type Service struct {
	savedSources int
	restoredTask string
	downloads    []string
	tasks        tasks.Manager
	stopping     bool
	sources      map[string]struct{}
	identity     os.FileInfo
	settingsFile string
	current      Paths
	mu           sync.Mutex
	path         string
	chooseFile   func() (string, error)
}

func New(chooseFile func() (string, error)) *Service {
	return &Service{chooseFile: chooseFile}
}

func (s *Service) Open() (*Page, error) {
	path, err := s.chooseFile()
	if err != nil {
		return nil, errors.New("无法打开文件选择窗口，请重试。")
	}
	if path == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	page, err := readPage(path, 1)
	if err == nil {
		if err := s.rememberLibrary(s.path); err != nil {
			return nil, err
		}
		s.tasks.Restore(tasks.Progress{})
		s.restoredTask = ""
		s.path = path
		s.current = Paths{}
		s.identity = nil
	}
	return page, err
}

func (s *Service) List(number int) (*Page, error) {
	return s.Search(number, "", "")
}

func openReadOnly(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("请先选择整理库。")
	}

	db, err := openImmutable(path)
	if err != nil {
		return nil, err
	}
	var organizer, ehviewer bool
	err = db.QueryRow(`SELECT
        EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND lower(name)='manga'),
        EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND lower(name)='downloads')`).Scan(&organizer, &ehviewer)
	if err != nil {
		db.Close()
		return nil, errors.New("无法读取该文件，请检查文件权限及 SQLite 数据库格式。")
	}
	if ehviewer || !organizer {
		db.Close()
	}
	if ehviewer {
		return nil, errors.New("选中的是 EhViewer 导出库，请选择 EHV Organizer 的整理库。")
	}
	if !organizer {
		return nil, unsupported
	}

	return db, nil
}

func openImmutable(path string) (*sql.DB, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, unreadable
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return nil, unreadable
	}
	// A hard link may have committed WAL data under a different filename.
	if !singleLink(resolved, info) {
		return nil, errors.New("整理库存在硬链接，无法确认日志完整性。请关闭旧版并选择独立的数据库文件。")
	}
	// immutable=1 avoids creating SQLite sidecars, but ignores uncheckpointed changes.
	for _, suffix := range []string{"-wal", "-journal"} {
		sidecar, err := os.Stat(resolved + suffix)
		if err == nil && sidecar.Size() > 0 {
			return nil, errors.New("整理库有未合并的日志，请关闭其他使用此库的应用后再试。")
		}
		if err != nil && !os.IsNotExist(err) {
			return nil, unreadable
		}
	}
	filename := filepath.ToSlash(resolved)
	if filepath.VolumeName(resolved) != "" {
		filename = "/" + filename
	}
	uri := url.URL{Scheme: "file", Path: filename, RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, unreadable
	}

	return db, nil
}
