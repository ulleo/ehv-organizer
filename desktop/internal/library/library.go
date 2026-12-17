// Package library provides read-only access to an existing organizer database.
package library

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	_ "modernc.org/sqlite"
)

type Page struct {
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
	mu         sync.Mutex
	path       string
	chooseFile func() (string, error)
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
		s.path = path
	}
	return page, err
}

func (s *Service) List(number int) (*Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readPage(s.path, number)
}

func readPage(path string, number int) (*Page, error) {
	if path == "" {
		return nil, errors.New("请先选择整理库。")
	}
	if number < 1 {
		return nil, errors.New("页码必须大于零。")
	}
	unreadable := errors.New("无法读取整理库，请确认文件存在并有读取权限。")
	unsupported := errors.New("不支持此数据库结构，请选择 EHV Organizer 的整理库。")
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, unreadable
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return nil, unreadable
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
	defer db.Close()
	var organizer, ehviewer bool
	err = db.QueryRow(`SELECT
        EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND lower(name)='manga'),
        EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND lower(name)='downloads')`).Scan(&organizer, &ehviewer)
	if err != nil {
		return nil, errors.New("无法读取该文件，请检查文件权限及 SQLite 数据库格式。")
	}
	if ehviewer {
		return nil, errors.New("选中的是 EhViewer 导出库，请选择 EHV Organizer 的整理库。")
	}
	if !organizer {
		return nil, unsupported
	}

	page := Page{Name: filepath.Base(path), Page: number, PageSize: 20, Items: []Manga{}}
	if err := db.QueryRow("SELECT COUNT(*) FROM manga").Scan(&page.Total); err != nil {
		return nil, unsupported
	}
	// Match the old list's insertion order when timestamps tie across page boundaries.
	rows, err := db.Query(`SELECT gid, coalesce(token, '') <> '', title, coalesce(final_title, ''),
        coalesce(category, ''), coalesce(language, ''), status, replace(updated_at, ' ', 'T')
        FROM manga ORDER BY updated_at DESC, rowid LIMIT ? OFFSET ?`, page.PageSize, (number-1)*page.PageSize)
	if err != nil {
		return nil, unsupported
	}
	defer rows.Close()
	for rows.Next() {
		var m Manga
		err := rows.Scan(&m.GID, &m.HasToken, &m.Title, &m.FinalTitle, &m.Category, &m.Language, &m.Status, &m.UpdatedAt)
		if err != nil {
			return nil, unsupported
		}
		page.Items = append(page.Items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, unreadable
	}
	return &page, nil
}
