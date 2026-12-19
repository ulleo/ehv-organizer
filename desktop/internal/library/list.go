package library

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"time"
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

type listFilter struct {
	keyword, status string
	tag             *TagKey
}

func (s *Service) Search(number int, keyword, status string) (*Page, error) {
	return s.search(number, listFilter{keyword: keyword, status: status})
}

func (s *Service) SearchByTag(number int, key TagKey, status string) (*Page, error) {
	return s.search(number, listFilter{tag: &key, status: status})
}

func (s *Service) search(number int, filter listFilter) (*Page, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.openView()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	page, err := queryPage(db, s.path, number, filter)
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
	return queryPage(db, path, number, listFilter{})
}

var tagImage = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)

// Match the text shown in the editor, excluding Markdown image URLs and alt text.
func tagSearchText(value string) string {
	if strings.Contains(value, "![") {
		value = tagImage.ReplaceAllString(value, "")
	}
	return strings.TrimSpace(value)
}

func matchingTagIDs(db sqliteReader, keyword string) ([]int, error) {
	// Only inspect definitions in use, once each, even for very common tags.
	rows, err := db.Query(`SELECT id,name,coalesce(display_name,'') FROM tag_definitions
        WHERE id IN (SELECT tag_def_id FROM tags)`)
	if err != nil {
		return nil, unsupported
	}
	defer rows.Close()
	query := strings.ToLower(keyword)
	var ids []int
	for rows.Next() {
		var id int
		var name, display string
		if err := rows.Scan(&id, &name, &display); err != nil {
			return nil, unsupported
		}
		if strings.Contains(strings.ToLower(tagSearchText(name)), query) ||
			strings.Contains(strings.ToLower(tagSearchText(display)), query) {
			ids = append(ids, id)
		}
	}
	if rows.Err() != nil {
		return nil, unreadable
	}
	return ids, nil
}

func (f listFilter) where(db sqliteReader, japanese, tags bool) (string, []any, error) {
	if f.tag != nil {
		if !tags {
			return "WHERE 0", nil, nil
		}
		const where = `WHERE (?1 = '' OR status = ?1) AND gid IN (
            SELECT manga_gid FROM tags WHERE tag_def_id IN (
                SELECT id FROM tag_definitions WHERE namespace = ?2 AND name = ?3))`
		return where, []any{f.status, f.tag.Namespace, f.tag.Name}, nil
	}
	// Accept a copied GID or its number without changing the literal substring query.
	gid := "ehv:" + strings.TrimPrefix(strings.ToLower(strings.TrimSpace(f.keyword)), "ehv:")
	args := []any{f.keyword, f.status, gid}
	// instr treats %, _, and backslashes literally.
	match := `?1 = '' OR gid = ?3 OR instr(lower(title),lower(?1)) OR instr(lower(final_title),lower(?1))`
	if japanese {
		match += ` OR instr(lower(title_japanese),lower(?1))`
	}
	if tags && f.keyword != "" {
		ids, err := matchingTagIDs(db, f.keyword)
		if err != nil {
			return "", nil, err
		}
		if len(ids) > 0 {
			data, err := json.Marshal(ids)
			if err != nil {
				return "", nil, err
			}
			// A set of GIDs keeps counts and pagination independent of tag multiplicity.
			match += ` OR gid IN (SELECT manga_gid FROM tags WHERE tag_def_id IN (SELECT value FROM json_each(?4)))`
			args = append(args, string(data))
		}
	}
	return `WHERE (` + match + `) AND (?2 = '' OR status = ?2)`, args, nil
}

// Both the desktop and Python libraries write UTC timestamps without an offset.
func listCreatedAt(value string) string {
	if value == "" {
		return ""
	}
	value = strings.Replace(value, " ", "T", 1)
	for _, layout := range []string{"2006-01-02T15:04:05", time.RFC3339Nano, time.DateOnly} {
		if added, err := time.Parse(layout, value); err == nil {
			return added.UTC().Format(time.RFC3339Nano)
		}
	}
	return ""
}

func queryPage(db sqliteReader, path string, number int, filter listFilter) (*Page, error) {
	if number < 1 {
		return nil, errors.New("页码必须大于零。")
	}
	page := Page{Name: filepath.Base(path), Page: number, PageSize: 20, Items: []Manga{}}
	stats := &page.Stats
	// Some read-only libraries have just the basic manga columns.
	var hasCreatedAt, japanese, tags bool
	err := db.QueryRow(`SELECT
        EXISTS(SELECT 1 FROM pragma_table_info('manga') WHERE lower(name)='created_at'),
        EXISTS(SELECT 1 FROM pragma_table_info('manga') WHERE lower(name)='title_japanese'),
        (SELECT count(*) FROM sqlite_schema WHERE type='table' AND lower(name) IN ('tags','tag_definitions'))=2`).
		Scan(&hasCreatedAt, &japanese, &tags)
	if err != nil {
		return nil, unsupported
	}
	where, args, err := filter.where(db, japanese, tags)
	if err != nil {
		return nil, err
	}
	err = db.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER(WHERE status='pending'),
        COUNT(*) FILTER(WHERE status='organized'), COUNT(*) FILTER(WHERE status='packed'),
        COUNT(*) FILTER(WHERE status='error'), COUNT(*) FILTER(`+where+`) FROM manga`, args...).
		Scan(&stats.Total, &stats.Pending, &stats.Organized, &stats.Packed, &stats.Error, &page.Total)
	if err != nil {
		return nil, unsupported
	}
	page.Page = min(number, max(1, (page.Total+page.PageSize-1)/page.PageSize))
	createdAt, order := "''", "updated_at DESC, rowid"
	if hasCreatedAt {
		createdAt, order = "coalesce(created_at,'')", "created_at DESC, rowid"
	}
	if filter.tag == nil {
		// Put the exact GID first only for a text query.
		order = "gid = ?3 DESC, " + order
	}
	rows, err := db.Query(`SELECT gid, coalesce(token, '') <> '', title, coalesce(final_title, ''),
        coalesce(category, ''), coalesce(language, ''), status, `+createdAt+`, replace(updated_at, ' ', 'T')
        FROM manga `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, page.PageSize, (page.Page-1)*page.PageSize)...)
	if err != nil {
		return nil, unsupported
	}
	defer rows.Close()
	for rows.Next() {
		var m Manga
		err := rows.Scan(&m.GID, &m.HasToken, &m.Title, &m.FinalTitle, &m.Category, &m.Language, &m.Status, &m.CreatedAt, &m.UpdatedAt)
		if err != nil {
			return nil, unsupported
		}
		m.CreatedAt = listCreatedAt(m.CreatedAt)
		page.Items = append(page.Items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, unreadable
	}
	return &page, nil
}
