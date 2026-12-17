package library

import (
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

// A nil selection fills gaps only. Explicit selections refresh existing tags.
func (s *Service) StartFetchTags(gids []string) (string, error) {
	gids = slices.Clone(gids)
	return s.startTask("fetching_tags", func(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
		var result tasks.Result
		report(0, 0, "正在读取 EhViewer 导出库")
		export, err := loadExport(p.Export)
		if err != nil {
			return result, err
		}
		if export == nil {
			result.Warnings = append(result.Warnings, "EhViewer 导出库未配置或不存在，无法拉取标签。")
			return result, nil
		}
		targets, err := fetchTargets(db, gids)
		if err != nil {
			return result, err
		}
		result.Total = len(targets)
		client, configErr := newGalleryClient(p)
		if client != nil && client.client.Transport != nil {
			defer client.client.CloseIdleConnections()
		}
		for i, gid := range targets {
			report(i+1, result.Total, "正在拉取标签 "+gid)
			g := export[gid]
			if g == nil || g.token.String == "" {
				result.Skipped++
				result.Warnings = append(result.Warnings, gid+" 缺少 EhViewer 导出记录或令牌。")
				continue
			}
			if configErr != nil {
				result.Skipped++
				result.Warnings = append(result.Warnings, gid+" "+configErr.Error())
				continue
			}
			page, err := client.fetch(gid, g.token.String)
			if err != nil {
				result.Skipped++
				result.Warnings = append(result.Warnings, gid+" "+err.Error())
				continue
			}
			if err := saveGallery(db, gid, page); err != nil {
				result.Skipped++
				result.Warnings = append(result.Warnings, gid+" 提交失败，已回滚。")
				continue
			}
			result.Fetched++
		}
		return result, nil
	})
}

// Release the only database connection before starting per-book transactions.
func fetchTargets(db *sql.DB, gids []string) ([]string, error) {
	query := "SELECT gid FROM manga WHERE gid NOT IN (SELECT manga_gid FROM tags WHERE manga_gid IS NOT NULL)"
	var args []any
	if gids != nil {
		data, err := json.Marshal(gids)
		if err != nil {
			return nil, err
		}
		query = "SELECT gid FROM manga WHERE gid IN (SELECT value FROM json_each(?))"
		args = append(args, string(data))
	}
	rows, err := db.Query(query+" ORDER BY rowid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var targets []string
	for rows.Next() {
		var gid string
		if err := rows.Scan(&gid); err != nil {
			return nil, err
		}
		targets = append(targets, gid)
	}
	return targets, rows.Err()
}

func saveGallery(db *sql.DB, gid string, page webGallery) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d, err := readDetail(tx, gid)
	if err != nil {
		return err
	}
	var before cbz.Book
	if d.Status == "packed" {
		before, err = cbz.Load(tx, gid)
		if err != nil {
			return err
		}
	}
	var edit MangaEdit
	if page.title != "" {
		edit.Title = &page.title
	}
	if page.japanese != "" {
		edit.TitleJapanese = &page.japanese
	}
	if err := edit.apply(tx, d); err != nil {
		return err
	}
	if err := mergeWebTags(tx, d, page.tags); err != nil {
		return err
	}
	if err := MarkChanged(tx, before); err != nil {
		return err
	}
	return tx.Commit()
}

func mergeWebTags(tx *sql.Tx, d *Detail, keys []TagKey) error {
	wanted := map[TagKey]bool{}
	for _, key := range keys {
		wanted[key] = true
	}
	for _, tag := range d.Tags {
		key := TagKey{tag.Namespace, tag.Name}
		if !wanted[key] && tag.Origin != "manual" {
			if _, err := tx.Exec("DELETE FROM tags WHERE id=?", tag.ID); err != nil {
				return err
			}
		} else if wanted[key] && tag.Origin != "manual" && tag.Origin != "exhentai" {
			if _, err := tx.Exec("UPDATE tags SET origin=? WHERE id=?", "exhentai", tag.ID); err != nil {
				return err
			}
		}
		delete(wanted, key)
	}
	// Keep retained links in place and append new ones in page order.
	for _, key := range keys {
		if !wanted[key] {
			continue
		}
		delete(wanted, key)
		now := timestamp()
		if _, err := tx.Exec(`INSERT INTO tag_definitions(namespace,name,source,created_at,updated_at)
      VALUES(?,?,'ehtagtranslation',?,?) ON CONFLICT(namespace,name) DO NOTHING`, key.Namespace, key.Name, now, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO tags(manga_gid,tag_def_id,origin,created_at)
      SELECT ?,id,'exhentai',? FROM tag_definitions WHERE namespace=? AND name=?`, d.GID, now, key.Namespace, key.Name); err != nil {
			return err
		}
	}
	return nil
}
