package library

import (
	"database/sql"
	"errors"
)

// Nil fields are omitted. An explicitly empty chapter clears its value.
type SeriesEdit struct {
	GID       string  `json:"gid"`
	Chapter   *string `json:"chapter"`
	SortOrder *int    `json:"sort_order"`
}

func (s *Service) AddSeriesMembers(id int, edits []SeriesEdit) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		if _, err := seriesName(tx, id); err != nil {
			return err
		}
		var last int
		if err := tx.QueryRow("SELECT coalesce(max(sort_order),-1) FROM manga_series WHERE series_id=?", id).Scan(&last); err != nil {
			return err
		}
		for _, edit := range edits {
			var exists bool
			if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM manga_series WHERE series_id=? AND manga_gid=?)", id, edit.GID).Scan(&exists); err != nil {
				return err
			}
			if exists {
				continue
			}
			last++
			order := last
			if edit.SortOrder != nil && *edit.SortOrder != 0 {
				order = *edit.SortOrder
			}
			if err := linkSeriesMember(tx, id, edit.GID, edit.Chapter, order); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) ReorderSeries(id int, edits []SeriesEdit) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		if _, err := seriesName(tx, id); err != nil {
			return err
		}
		for _, edit := range edits {
			if err := edit.apply(tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// The packer picks the first link, including the ID tie-break for old
// multi-series memberships. A sort-only edit can change that selection.
func (e SeriesEdit) apply(tx *sql.Tx, id int) error {
	const chosen = "SELECT series_id FROM manga_series WHERE manga_gid=? ORDER BY sort_order,series_id LIMIT 1"
	var chapter string
	var before int
	err := tx.QueryRow("SELECT coalesce(chapter,''),("+chosen+") FROM manga_series WHERE series_id=? AND manga_gid=?", e.GID, id, e.GID).Scan(&chapter, &before)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if e.Chapter != nil {
		if _, err := tx.Exec("UPDATE manga_series SET chapter=nullif(?,'') WHERE series_id=? AND manga_gid=?", *e.Chapter, id, e.GID); err != nil {
			return err
		}
	}
	after := before
	if e.SortOrder != nil {
		if _, err := tx.Exec("UPDATE manga_series SET sort_order=? WHERE series_id=? AND manga_gid=?", *e.SortOrder, id, e.GID); err != nil {
			return err
		}
		if err := tx.QueryRow(chosen, e.GID).Scan(&after); err != nil {
			return err
		}
	}
	if before != after || e.Chapter != nil && *e.Chapter != chapter {
		return MarkStale(tx, e.GID)
	}
	return nil
}

func (s *Service) RemoveSeriesMember(id int, gid string) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		return unlinkMembers(tx, id, &gid)
	})
}

func (s *Service) DeleteSeries(id int) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		if _, err := seriesName(tx, id); err != nil {
			return err
		}
		if err := unlinkMembers(tx, id, nil); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM series WHERE id=?", id)
		return err
	})
}

func unlinkMembers(tx *sql.Tx, id int, only *string) error {
	rows, err := tx.Query(`DELETE FROM manga_series WHERE series_id=?1 AND (?2 IS NULL OR manga_gid=?2)
 RETURNING manga_gid`, id, only)
	if err != nil {
		return err
	}
	defer rows.Close()
	var gids []string
	for rows.Next() {
		var gid string
		if err := rows.Scan(&gid); err != nil {
			return err
		}
		gids = append(gids, gid)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if only != nil && len(gids) == 0 {
		return errors.New("漫画已不在此系列。")
	}
	for _, gid := range gids {
		if _, err := tx.Exec(`UPDATE manga SET is_special=0,updated_at=? WHERE gid=? AND is_special
  AND NOT EXISTS(SELECT 1 FROM manga_series WHERE manga_gid=manga.gid)`, timestamp(), gid); err != nil {
			return err
		}
		if err := MarkStale(tx, gid); err != nil {
			return err
		}
	}
	return nil
}
