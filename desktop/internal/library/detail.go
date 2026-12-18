package library

import (
	"database/sql"
	"errors"
	"os"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

type Detail struct {
	Manga
	TitleJapanese string       `json:"title_japanese"`
	SubTitle      string       `json:"sub_title"`
	TargetFolder  string       `json:"target_folder"`
	Notes         string       `json:"notes"`
	SourcePath    string       `json:"source_path"`
	SourceExists  bool         `json:"source_exists"`
	PackedPath    string       `json:"packed_path"`
	IsSpecial     bool         `json:"is_special"`
	Tags          []Tag        `json:"tags"`
	Series        []Membership `json:"series"`
}

type Tag struct {
	ID          int    `json:"id"`
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Origin      string `json:"origin"`
}

type Membership struct {
	Label   string `json:"label"`
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Chapter string `json:"chapter"`
}

func (s *Service) Detail(gid string) (*Detail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.openView()
	if err != nil {
		return nil, err
	}
	d, err := readDetail(db, gid)
	db.Close()
	if err == nil {
		d.checkSource()
	}
	return d, err
}

// Don't hold a SQLite snapshot while waiting for an external drive.
func (d *Detail) checkSource() {
	info, err := os.Stat(d.SourcePath)
	d.SourceExists = err == nil && info.IsDir()
}

// Read-only browsing does not run the legacy is_special migration.
func specialColumn(db sqliteReader) string {
	var exists bool
	err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('manga') WHERE lower(name)='is_special')").Scan(&exists)
	if err == nil && !exists {
		return "0"
	}
	return "is_special"
}

func readDetail(db sqliteReader, gid string) (*Detail, error) {
	d := Detail{Tags: []Tag{}, Series: []Membership{}}
	err := db.QueryRow(`SELECT gid, coalesce(token,'') <> '', title, coalesce(final_title,''),
        coalesce(category,''), coalesce(language,''), status, replace(updated_at,' ','T'),
        coalesce(title_japanese,''), coalesce(sub_title,''), coalesce(target_folder,''),
        coalesce(notes,''), coalesce(source_path,''), coalesce(packed_path,''), `+specialColumn(db)+`
        FROM manga WHERE gid=?`, gid).Scan(&d.GID, &d.HasToken, &d.Title, &d.FinalTitle,
		&d.Category, &d.Language, &d.Status, &d.UpdatedAt, &d.TitleJapanese, &d.SubTitle,
		&d.TargetFolder, &d.Notes, &d.SourcePath, &d.PackedPath, &d.IsSpecial)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("漫画不存在，请刷新整理库。")
	}
	if err != nil {
		return nil, unsupported
	}
	tags, err := db.Query(`SELECT t.id, d.namespace, d.name, coalesce(d.display_name,''), coalesce(t.origin,'')
        FROM tags t JOIN tag_definitions d ON d.id=t.tag_def_id
        WHERE t.manga_gid=? ORDER BY t.id`, gid)
	if err != nil {
		return nil, unsupported
	}
	defer tags.Close()
	for tags.Next() {
		var tag Tag
		if err := tags.Scan(&tag.ID, &tag.Namespace, &tag.Name, &tag.DisplayName, &tag.Origin); err != nil {
			return nil, unsupported
		}
		d.Tags = append(d.Tags, tag)
	}
	if tags.Err() != nil {
		return nil, unreadable
	}

	series, err := db.Query(`SELECT s.id, s.name, coalesce(ms.chapter,'')
        FROM manga_series ms JOIN series s ON s.id=ms.series_id
        WHERE ms.manga_gid=? ORDER BY s.id`, gid)
	if err != nil {
		return nil, unsupported
	}
	defer series.Close()
	for series.Next() {
		var member Membership
		if err := series.Scan(&member.ID, &member.Name, &member.Chapter); err != nil {
			return nil, unsupported
		}
		member.Label = cbz.ChapterLabel(member.Chapter, d.IsSpecial)
		d.Series = append(d.Series, member)
	}
	if series.Err() != nil {
		return nil, unreadable
	}
	return &d, nil
}
