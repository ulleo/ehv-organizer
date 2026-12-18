package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func (s *Service) StartPackAll() (string, error) {
	return s.startTask("packing", func(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
		// As in the legacy packer, placement alone determines eligibility.
		rows, err := db.Query("SELECT gid FROM manga WHERE target_folder IS NOT NULL AND target_folder <> '_unknown' ORDER BY rowid")
		if err != nil {
			return tasks.Result{}, err
		}
		defer rows.Close()
		var gids []string
		for rows.Next() {
			var gid string
			if err := rows.Scan(&gid); err != nil {
				return tasks.Result{}, err
			}
			gids = append(gids, gid)
		}
		if err := rows.Err(); err != nil {
			return tasks.Result{}, err
		}
		return packBatch(db, p, report, gids)
	})
}

func (s *Service) StartBatchPack(gids []string) (string, error) {
	gids = slices.Clone(gids)
	return s.startTask("packing", func(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
		return packBatch(db, p, report, gids)
	})
}

// Avoid scanning all tags for short selections.
const preloadTagsAt = 64

func packBatch(pool *sql.DB, p Paths, report tasks.Report, gids []string) (tasks.Result, error) {
	r := tasks.Result{Total: len(gids)}
	if p.Kavita == "" {
		return r, errors.New("请先在设置中选择目标书库。")
	}
	conn, err := pool.Conn(context.Background())
	if err != nil {
		return r, err
	}
	defer conn.Close()
	db := &packSession{Conn: conn}
	if len(gids) >= preloadTagsAt {
		db.preloadTags(p.Download)
	}
	for i, gid := range gids {
		report(i+1, r.Total, "正在打包 · "+gid)
		book, err := db.loadBook(db, p, gid)
		if err == nil && book.Status == "packed" {
			if db.verified == nil {
				db.verified, err = db.checkPaths(db, p)
			}
			if err == nil && db.verified.Verify(book) == nil {
				r.Skipped++
				continue
			}
		}
		if book.SeriesCount > 1 {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s：属于 %d 个系列，打包仅采用第一个", gid, book.SeriesCount))
		}
		// Even a failed repair can change reservations. Only share a snapshot
		// across consecutive read-only checks, and let PackOne recheck each write.
		db.verified = nil
		result, err := (packStorage{}).packOne(db, p, gid)
		if err != nil {
			r.Failed++
			r.Errors = append(r.Errors, gid+"："+err.Error())
			continue
		}
		r.Success++
		if len(result.Skipped) > 0 {
			r.Warnings = append(r.Warnings, gid+"："+strings.Join(result.Skipped, "，"))
		}
	}
	return r, nil
}
