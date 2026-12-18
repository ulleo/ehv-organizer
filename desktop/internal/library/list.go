package library

import (
	"errors"
	"path/filepath"
	"strings"
)

var (
	unreadable  = errors.New("无法读取整理库，请确认文件存在并有读取权限。")
	unsupported = errors.New("不支持此数据库结构，请选择 EHV Organizer 的整理库。")
)

type Stats struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Organized int `json:"organized"`
	Packed    int `json:"packed"`
	Error     int `json:"error"`
}

func (s *Service) Search(number int, title, status string) (*Page, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.openView()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	page, err := queryPage(db, s.path, number, title, status)
	if err == nil {
		page.Writable = s.identity != nil
	}
	return page, err
}

func readPage(path string, number int) (*Page, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return queryPage(db, path, number, "", "")
}

func queryPage(db sqliteReader, path string, number int, title, status string) (*Page, error) {
	if number < 1 {
		return nil, errors.New("页码必须大于零。")
	}
	page := Page{Name: filepath.Base(path), Page: number, PageSize: 20, Items: []Manga{}}
	stats := &page.Stats
	// Accept a copied GID or its number without changing the literal title query.
	gid := "ehv:" + strings.TrimPrefix(strings.ToLower(strings.TrimSpace(title)), "ehv:")
	// instr treats %, _, and backslashes literally, like the escaped LIKE in the web app.
	const where = `WHERE (?1 = '' OR gid = ?3 OR instr(lower(title),lower(?1)) OR instr(lower(final_title),lower(?1)))
        AND (?2 = '' OR status = ?2)`
	err := db.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER(WHERE status='pending'),
        COUNT(*) FILTER(WHERE status='organized'), COUNT(*) FILTER(WHERE status='packed'),
        COUNT(*) FILTER(WHERE status='error'), COUNT(*) FILTER(`+where+`) FROM manga`, title, status, gid).
		Scan(&stats.Total, &stats.Pending, &stats.Organized, &stats.Packed, &stats.Error, &page.Total)
	if err != nil {
		return nil, unsupported
	}
	page.Page = min(number, max(1, (page.Total+page.PageSize-1)/page.PageSize))
	// Put the exact GID first, then preserve the original order across page boundaries.
	rows, err := db.Query(`SELECT gid, coalesce(token, '') <> '', title, coalesce(final_title, ''),
        coalesce(category, ''), coalesce(language, ''), status, replace(updated_at, ' ', 'T')
        FROM manga `+where+` ORDER BY gid = ?3 DESC, updated_at DESC, rowid LIMIT ?4 OFFSET ?5`,
		title, status, gid, page.PageSize, (page.Page-1)*page.PageSize)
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
