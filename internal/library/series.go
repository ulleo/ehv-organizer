package library

import (
	"cmp"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/ulleo/ehv-organizer/internal/cbz"
)

type NewSeries struct {
	GIDs         []string `json:"gids"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	TargetFolder string   `json:"target_folder"`
}

type SeriesUpdate struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

type SeriesSummary struct {
	Count        int    `json:"count"`
	CrossFolder  bool   `json:"cross_folder"`
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	TargetFolder string `json:"target_folder"`
}

type Series struct {
	SeriesSummary
	Members []SeriesMember `json:"members"`
}

type SeriesMember struct {
	Title     string `json:"title"`
	IsSpecial bool   `json:"is_special"`
	SP        string `json:"sp"`
	Chapter   string `json:"chapter"`
	SortOrder int    `json:"sort_order"`
	GID       string `json:"gid"`
}

var missingSeries = errors.New("系列不存在，请刷新目录。")

func (s *Service) ListSeries() ([]SeriesSummary, error) {
	return readSnapshot(s, readSeriesList)
}

func readSeriesList(db sqliteReader) ([]SeriesSummary, error) {
	rows, err := db.Query(seriesSummaries + " ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SeriesSummary{}
	for rows.Next() {
		var item SeriesSummary
		if err := item.scan(rows); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (item *SeriesSummary) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&item.ID, &item.Name, &item.Description, &item.TargetFolder, &item.CrossFolder, &item.Count)
}

func (s *Service) Series(id int) (*Series, error) {
	return readSnapshot(s, func(db sqliteReader) (*Series, error) {
		return readSeries(db, id)
	})
}

func readSeries(db sqliteReader, id int) (*Series, error) {
	result := &Series{Members: []SeriesMember{}}
	err := result.scan(db.QueryRow(seriesSummaries+" HAVING id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, missingSeries
	}
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT m.gid,coalesce(ms.sort_order,0),coalesce(ms.chapter,''),
 coalesce(nullif(m.final_title,''),m.title),`+specialColumn(db)+`
 FROM manga_series ms JOIN manga m ON m.gid=ms.manga_gid
 WHERE series_id=? ORDER BY ms.sort_order,ms.rowid`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var member SeriesMember
		if err := rows.Scan(&member.GID, &member.SortOrder, &member.Chapter, &member.Title, &member.IsSpecial); err != nil {
			return nil, err
		}
		if member.IsSpecial {
			member.SP = cbz.ChapterLabel(member.Chapter, true)
		}
		result.Members = append(result.Members, member)
	}
	// Preserve the stored order within each group. SP labels are zero-padded
	// to two digits, so compare length first for SP100 and above.
	slices.SortStableFunc(result.Members, func(a, b SeriesMember) int {
		if a.IsSpecial != b.IsSpecial {
			if a.IsSpecial {
				return 1
			}
			return -1
		}
		if a.SP == b.SP {
			return 0
		}
		if a.SP == "" {
			return 1
		}
		if b.SP == "" {
			return -1
		}
		return cmp.Or(cmp.Compare(len(a.SP), len(b.SP)), cmp.Compare(a.SP, b.SP))
	})
	return result, rows.Err()
}

func (s *Service) CreateSeries(input NewSeries) (int, error) {
	var id int
	err := Write(s, func(tx *sql.Tx, _ Paths) error {
		var err error
		id, err = createSeries(tx, input)
		return err
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

func createSeries(tx *sql.Tx, input NewSeries) (int, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return 0, errors.New("请输入系列名称。")
	}
	var id int
	err := tx.QueryRow("INSERT INTO series(name,description,target_folder,created_at) VALUES(?,NULLIF(?,''),NULLIF(?,''),?) RETURNING id", name, input.Description, input.TargetFolder, timestamp()).Scan(&id)
	if err != nil {
		return 0, err
	}
	for i, gid := range input.GIDs {
		if err := linkSeriesMember(tx, id, gid, nil, i); err != nil {
			return 0, err
		}
	}
	return id, checkSeriesName(tx, id)
}

// Only an empty series uses its saved folder. A historical series can
// occupy more than one directory, including an ungrouped (NULL) one.
const seriesScopes = `
 SELECT s.id,s.name,s.created_at,s.description,count(m.gid) AS members,
   CASE WHEN m.gid IS NULL THEN s.target_folder ELSE m.target_folder END AS folder
 FROM series s LEFT JOIN manga_series ms ON ms.series_id=s.id
 LEFT JOIN manga m ON m.gid=ms.manga_gid
 GROUP BY s.id,folder`

const seriesSummaries = `WITH scope AS (` + seriesScopes + `)
 SELECT id,name,coalesce(description,''),
 CASE WHEN count(*)=1 THEN coalesce(folder,'') ELSE '' END,
 count(*)>1,sum(members) FROM scope GROUP BY id`

func checkSeriesName(tx *sql.Tx, id int) error {
	var conflict bool
	if err := tx.QueryRow(`WITH scope AS (`+seriesScopes+`)
 SELECT EXISTS(SELECT 1 FROM scope a JOIN scope b ON a.folder IS b.folder AND a.name=b.name
 WHERE a.id=? AND b.id<>a.id)`, id).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return errors.New("该目录下已有同名系列。")
	}
	return nil
}

func linkSeriesMember(tx *sql.Tx, id int, gid string, chapter *string, order int) error {
	if _, err := tx.Exec(`INSERT INTO manga_series(series_id,manga_gid,chapter,sort_order)
 VALUES(?,?,nullif(?,''),?)`, id, gid, chapter, order); err != nil {
		return err
	}
	return MarkStale(tx, gid)
}

func seriesName(tx *sql.Tx, id int) (string, error) {
	var name string
	err := tx.QueryRow("SELECT name FROM series WHERE id=?", id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", missingSeries
	}
	return name, err
}

func (s *Service) UpdateSeries(id int, edit SeriesUpdate) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		old, err := seriesName(tx, id)
		if err != nil {
			return err
		}
		if edit.Description != nil {
			if _, err := tx.Exec("UPDATE series SET description=? WHERE id=?", *edit.Description, id); err != nil {
				return err
			}
		}
		if edit.Name == nil || strings.TrimSpace(*edit.Name) == old {
			return nil
		}
		name := strings.TrimSpace(*edit.Name)
		if name == "" {
			return errors.New("请输入系列名称。")
		}
		if _, err := tx.Exec("UPDATE series SET name=? WHERE id=?", name, id); err != nil {
			return err
		}
		if err := checkSeriesName(tx, id); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE manga SET status='organized',updated_at=?
  WHERE status='packed' AND gid IN (SELECT manga_gid FROM manga_series WHERE series_id=?)`, timestamp(), id)
		return err
	})
}
