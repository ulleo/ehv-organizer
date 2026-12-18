package library

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func (s *Service) StartPackAll() (string, error) {
	return s.startTask("packing", func(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
		return (packStorage{Progress: s.tasks.UpdatePack}).runBatch(db, p, report, nil, true, s.logPackMetrics)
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
		return (packStorage{Progress: s.tasks.UpdatePack}).runBatch(db, p, report, gids, false, s.logPackMetrics)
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
	var writers packWriters
	var ahead []*packJob
	var plannedWith *cbz.Catalog
	tracker := packTracker{
		update: disk.Progress, start: started, sample: started, total: r.Total,
		state: tasks.PackProgress{All: all, Stage: "checking"},
	}
	for i, gid := range gids {
		report(i+1, r.Total, "正在打包 · "+gid)
		if disk.Progress != nil {
			tracker.processed(r)
		}
		var job *packJob
		if len(ahead) > 0 {
			job, ahead = ahead[0], ahead[1:]
		}
		// A trigger or external commit may change any book's reservations,
		// even if this title and its metadata are unchanged.
		if job != nil && !job.reusable(db, p, plannedWith) {
			stats.addWork(i+1, job)
			if issue := errors.Join(job.tempErr, job.close()); issue != nil {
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
		if job == nil && err == nil {
			job, err = disk.startPack(db, p, book)
			if err == nil {
				group := []*packJob{job}
				// A replanned item must not disturb the rest of the staged group.
				if len(ahead) == 0 && job.independent() {
					plannedWith = db.catalog
					group = disk.planGroup(db, p, job, gids[i+1:])
					ahead = group[1:]
					stats.Prefetched += len(ahead)
				}
				if disk.Progress != nil {
					tracker.begin(i, group)
				}
				start := time.Now()
				writers.prepare(group)
				stats.wait += time.Since(start)
			}
		}
		var result *PackResult
		if err == nil {
			if disk.Progress != nil && tracker.state.Stage != "publishing" {
				tracker.publish(i, len(ahead)+1)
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
func (j *packJob) reusable(db *packSession, p Paths, plannedWith *cbz.Catalog) bool {
	_, err := os.Lstat(j.target.dest)
	if !os.IsNotExist(err) {
		return false
	}
	if db.refresh(db, p.Download) != nil {
		return false
	}
	if db.catalog == plannedWith {
		return true
	}
	// A failure or trigger invalidates the snapshot, not necessarily the CBZ.
	// Check both the contents and the choice of name against the new catalog.
	book, err := db.loadBook(db, p, j.book.GID)
	if err != nil || !reflect.DeepEqual(book, j.book) {
		return false
	}
	next, err := j.packStorage.plan(db, p, book)
	return err == nil && next.independent() && next.originalRoot == j.originalRoot &&
		next.target.rel == j.target.rel && next.target.dest == j.target.dest
}

const syncGroupSize = 16

// Stop at the first dependency. Its normal turn will see every preceding
// commit or rollback, including any names that were freed or claimed.
func (disk packStorage) planGroup(db *packSession, p Paths, first *packJob, remaining []string) []*packJob {
	group := []*packJob{first}
	catalog := db.catalog
	for _, gid := range remaining[:min(len(remaining), syncGroupSize-1)] {
		book, err := db.loadBook(db, p, gid)
		if err != nil {
			break
		}
		next, err := disk.plan(db, p, book)
		if err != nil || db.catalog != catalog || !next.independent() {
			break
		}
		for _, prev := range group {
			if prev.book.GID == gid || safepath.Overlaps(prev.target.dest, next.target.dest) {
				return group
			}
		}
		if err := next.openTemp(); err != nil {
			break
		}
		group = append(group, next)
	}
	return group
}

// Two reusable buffers per batch, regardless of archive size or group length.
type packWriters [2]*bufio.Writer

func (writers *packWriters) prepare(group []*packJob) {
	for i := range min(len(group), len(writers)) {
		if writers[i] == nil {
			writers[i] = bufio.NewWriterSize(nil, 4<<20)
		}
	}
	if len(group) == 1 {
		group[0].writeTemp(writers[0])
		group[0].syncTemp()
		return
	}
	jobs := make(chan *packJob, len(group))
	for _, job := range group {
		jobs <- job
	}
	close(jobs)
	var workers sync.WaitGroup
	for _, buffer := range writers {
		workers.Go(func() {
			for job := range jobs {
				job.writeTemp(buffer)
				job.stageTemp()
			}
		})
	}
	workers.Wait()
	// Keep the original descriptors. Finish every full sync and close before
	// the owner can publish the first CBZ or change any SQLite reservation.
	for _, job := range group {
		workers.Go(job.syncTemp)
	}
	workers.Wait()
}
