package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func (s *Service) StartPackAll() (string, error) {
	return s.startTask("packing", func(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
		return (packStorage{}).runBatch(db, p, report, nil, true, s.logPackMetrics)
	})
}

// As in the legacy packer, placement alone determines eligibility.
func allPackGIDs(db *sql.DB) ([]string, error) {
	rows, err := db.Query("SELECT gid FROM manga WHERE target_folder IS NOT NULL AND target_folder <> '_unknown' ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var gids []string
	for rows.Next() {
		var gid string
		if err := rows.Scan(&gid); err != nil {
			return nil, err
		}
		gids = append(gids, gid)
	}
	return gids, rows.Err()
}

func (s *Service) StartBatchPack(gids []string) (string, error) {
	gids = slices.Clone(gids)
	return s.startTask("packing", func(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
		return (packStorage{}).runBatch(db, p, report, gids, false, s.logPackMetrics)
	})
}

// Avoid scanning all tags for short selections.
const preloadTagsAt = 64

func packBatch(pool *sql.DB, p Paths, report tasks.Report, gids []string) (tasks.Result, error) {
	return (packStorage{}).batch(pool, p, report, gids)
}

func (disk packStorage) batch(pool *sql.DB, p Paths, report tasks.Report, gids []string) (tasks.Result, error) {
	return disk.runBatch(pool, p, report, gids, false, nil)
}

func (disk packStorage) runBatch(pool *sql.DB, p Paths, report tasks.Report, gids []string, all bool, record func(packMetrics)) (r tasks.Result, err error) {
	started := time.Now()
	var stats packStats
	stats.Scope = "batch"
	if record != nil {
		defer func() { record(stats.summary(r, err, time.Since(started))) }()
	}
	if all {
		stats.Scope = "all"
		gids, err = allPackGIDs(pool)
		if err != nil {
			return r, err
		}
	}
	r.Total = len(gids)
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
	// Hold at most one additional temporary CBZ, including completed work
	// awaiting publication. No worker may publish, clean up or use SQLite.
	var ahead *packJob
	var plannedWith *cbz.Catalog
	for i, gid := range gids {
		report(i+1, r.Total, "正在打包 · "+gid)
		job := ahead
		ahead = nil
		// A trigger or external commit may change any book's reservations,
		// even if this title and its metadata are unchanged.
		if job != nil && (db.refresh(db, p.Download) != nil || db.catalog != plannedWith || !job.stillMissing()) {
			writeErr := job.waitTemp()
			stats.addWork(i+1, job)
			if issue := errors.Join(writeErr, job.close()); issue != nil {
				r.Warnings = append(r.Warnings, gid+"："+issue.Error())
			}
			job = nil
		}
		var book cbz.Book
		var err error
		if job != nil {
			book = job.book
		} else {
			book, err = db.loadBook(db, p, gid)
		}
		if job == nil && err == nil && book.Status == "packed" {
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
		// across consecutive read-only checks.
		db.verified = nil
		more := i+1 < len(gids)
		if job == nil && err == nil {
			job, err = disk.startPack(db, p, book, more)
		}
		var result *PackResult
		if err == nil {
			if more && job.independent() {
				ahead = disk.startNext(db, p, job, gids[i+1])
				if ahead != nil {
					stats.Prefetched++
				}
				plannedWith = db.catalog
			}
			result, err = job.finish(db, p)
			stats.addWork(i+1, job)
		}
		if err != nil {
			stage := "prepare"
			if job != nil && job.stage != "" {
				stage = job.stage
			}
			stats.failure(stage)
			err = db.packFailed(p, gid, err)
			r.Failed++
			r.Errors = append(r.Errors, gid+"："+err.Error())
			continue
		}
		r.Success++
		stats.Pages += result.Pages
		stats.Bytes += job.prepared.Size()
		if len(result.Skipped) > 0 {
			r.Warnings = append(r.Warnings, gid+"："+strings.Join(result.Skipped, "，"))
		}
	}
	return r, nil
}

// A rename can free a preferred name even when the old file is missing.
// Finish moves and replacements before choosing names for subsequent books.
func (j *packJob) independent() bool {
	return j.old.info == nil && j.target.info == nil &&
		(j.book.PackedPath == "" || j.book.PackedPath == j.target.rel)
}

// An external copy may have restored a missing CBZ since planning. In that
// case check it from scratch, including the ordinary packed/skip decision.
func (j *packJob) stillMissing() bool {
	_, err := os.Lstat(j.target.dest)
	return os.IsNotExist(err)
}

// If the next book already exists, collides or cannot be staged, retry
// normally when its turn arrives, after the current commit or rollback.
func (disk packStorage) startNext(db *packSession, p Paths, current *packJob, gid string) *packJob {
	if current.book.GID == gid {
		return nil
	}
	book, err := db.loadBook(db, p, gid)
	if err != nil {
		return nil
	}
	next, err := disk.plan(db, p, book)
	if err != nil || !next.independent() || safepath.Overlaps(current.target.dest, next.target.dest) {
		return nil
	}
	if err := next.start(true); err != nil {
		return nil
	}
	return next
}
