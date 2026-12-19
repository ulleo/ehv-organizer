package library

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/ulleo/ehv-organizer/internal/cbz"
	"github.com/ulleo/ehv-organizer/internal/tasks"
)

type PackResult struct {
	Path    string   `json:"path"`
	Pages   int      `json:"pages"`
	Rebuild bool     `json:"rebuild"`
	Skipped []string `json:"skipped"`
}

func (s *Service) Pack(gid string) (*PackResult, error) {
	if err := s.reserveWriter(); err != nil {
		return nil, err
	}
	defer s.writer.Unlock()
	db, p, err := s.openLiveWriter()
	if err != nil {
		return nil, err
	}
	defer s.closeLiveWriter(db)
	return PackOne(db, p, gid)
}

// PackOne runs within WithWritable, including any post-commit cleanup.
func PackOne(db *sql.DB, p Paths, gid string) (*PackResult, error) {
	return packStorage{}.PackOne(db, p, gid)
}

type packStorage struct {
	Progress func(tasks.PackProgress)
	Sync     func(*os.File) error
	Link     func(*os.Root, string, string) error
	Commit   func(*sql.Tx) error
}

func (disk packStorage) PackOne(db *sql.DB, p Paths, gid string) (*PackResult, error) {
	conn, err := db.Conn(context.Background())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return disk.packOne(&packSession{Conn: conn}, p, gid)
}

func (disk packStorage) packOne(db *packSession, p Paths, gid string) (*PackResult, error) {
	if p.Kavita == "" {
		return nil, errors.New("请先在设置中选择目标书库。")
	}
	book, err := db.loadBook(db, p, gid)
	var job *packJob
	if err == nil {
		job, err = disk.startPack(db, p, book)
	}
	var result *PackResult
	if err == nil {
		job.writeTemp(nil)
		job.syncTemp()
		result, err = job.finish(db, p)
	}
	if err != nil {
		return nil, db.packFailed(p, gid, err)
	}
	return result, nil
}

func (disk packStorage) defaults() packStorage {
	if disk.Commit == nil {
		disk.Commit = (*sql.Tx).Commit
	}
	if disk.Sync == nil {
		disk.Sync = (*os.File).Sync
	}
	if disk.Link == nil {
		disk.Link = (*os.Root).Link
	}
	return disk
}

func (db *packSession) packFailed(p Paths, gid string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		err = errors.New("漫画不存在，请刷新整理库。")
	}
	db.catalog = nil
	if staleErr := recheckPack(db, p, gid); staleErr != nil {
		return fmt.Errorf("%w；更新待重打状态失败：%v", err, staleErr)
	}
	return err
}

func recheckPack(db *packSession, p Paths, gid string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	book, err := cbz.Load(tx, gid)
	if err != nil || book.Status != "packed" {
		return nil
	}
	lib, err := db.checkPaths(tx, p)
	if err != nil {
		return err
	}
	if lib.Verify(book) == nil {
		return nil
	}
	if _, err := tx.Exec("UPDATE manga SET status='organized',updated_at=strftime('%Y-%m-%d %H:%M:%f000','now') WHERE gid=?", gid); err != nil {
		return err
	}
	return tx.Commit()
}

// Workers only write, sync and close temporary files. Planning, publication,
// recovery and cleanup belong to the owner of the SQLite connection.
type packJob struct {
	publication
	book         cbz.Book
	requirePages bool
	result       PackResult
	file         *os.File
	meter        *archiveMeter
	tempErr      error
	writeTime    time.Duration
	syncTime     time.Duration
	publishTime  time.Duration
	stage        string
}

func (disk packStorage) startPack(db *packSession, p Paths, book cbz.Book) (*packJob, error) {
	job, err := disk.plan(db, p, book)
	if err != nil {
		return nil, err
	}
	return job, job.openTemp()
}

func (disk packStorage) plan(db *packSession, p Paths, book cbz.Book) (*packJob, error) {
	lib, err := db.checkPaths(db, p)
	if err != nil {
		return nil, err
	}
	if len(book.Candidates) == 0 {
		return nil, fmt.Errorf("未分组（_unknown），请先整理到位")
	}
	root, err := archiveRoot(db, book.GID)
	if err != nil {
		return nil, err
	}
	old, err := previousArchive(db, lib, book, root)
	if err != nil {
		return nil, fmt.Errorf("名称冲突，保留旧件 %s：%w", book.PackedPath, err)
	}
	target, err := chooseArchive(lib, book, old)
	if err != nil {
		return nil, err
	}
	if old.info != nil && target.info != nil && !sameVersion(old.info, target.info) {
		return nil, fmt.Errorf("同一作品存在两份 CBZ，保留两份文件，请核对路径冲突：%s、%s", old.rel, target.rel)
	}
	return &packJob{
		publication:  publication{packStorage: disk.defaults(), old: old, target: target, originalRoot: root, targetRoot: lib.Root()},
		book:         book,
		requirePages: book.PackedPath != "" && root != lib.Root() && old.info == nil && target.info == nil,
		result:       PackResult{Path: target.rel, Skipped: []string{}},
	}, nil
}

func (j *packJob) openTemp() error {
	dir, err := openOutputDir(filepath.Dir(j.target.dest))
	if err != nil {
		return err
	}
	tmp := ".ehv-" + rand.Text() + ".tmp"
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		dir.Close()
		return err
	}
	j.dir, j.tmp, j.file = dir, tmp, f
	return nil
}

func (j *packJob) writeTemp(buffer *bufio.Writer) {
	prior := j.old
	if prior.info == nil {
		prior = j.target
	}
	j.stage = "write"
	started := time.Now()
	var out io.Writer = j.file
	if j.meter != nil {
		out = j.meter
	}
	if buffer != nil {
		buffer.Reset(out)
		out = buffer
	}
	err := writeArchive(out, j.book, prior, &j.result, j.requirePages, j.meter)
	if err == nil && buffer != nil {
		err = buffer.Flush()
	}
	j.writeTime = time.Since(started)
	j.tempErr = err
	if j.meter != nil {
		j.meter.tracker.advance(0, 1-j.meter.share, true)
	}
}

func (j *packJob) stageTemp() {
	if j.tempErr == nil {
		start := time.Now()
		j.tempErr = stageFileData(j.file)
		j.syncTime = time.Since(start)
		if j.tempErr != nil {
			j.stage = "sync"
		}
	}
}

// Always close even a failed write, keeping the identity needed for safe cleanup.
func (j *packJob) syncTemp() {
	if j.meter != nil {
		defer j.meter.tracker.synced()
	}
	f := j.file
	if j.tempErr == nil {
		started := time.Now()
		j.tempErr = j.Sync(f)
		j.syncTime += time.Since(started)
		if j.tempErr != nil {
			j.stage = "sync"
		}
	}
	prepared, statErr := f.Stat()
	closeErr := f.Close()
	j.file = nil
	j.tempErr = errors.Join(j.tempErr, closeErr)
	if statErr != nil {
		j.tempErr = errors.Join(j.tempErr, fmt.Errorf("无法核对临时文件 %s：%w", j.tmp, statErr))
		return
	}
	// Windows may set the final modification time only when the write handle closes.
	if closed, err := j.dir.Lstat(j.tmp); err == nil && os.SameFile(prepared, closed) && closed.Size() == prepared.Size() {
		prepared = closed
	}
	j.prepared = prepared
}

func (j *packJob) close(p Paths) error {
	defer j.dir.Close()
	if j.prepared != nil {
		if err := j.checkCleanup(p); err != nil {
			return fmt.Errorf("保留临时文件 %s：%w", j.tmp, err)
		}
		if err := removeVerified(j.dir, j.tmp, j.prepared); err != nil {
			return fmt.Errorf("临时文件清理失败：%s（%v）", j.tmp, err)
		}
	}
	return nil
}

func (j *packJob) finish(db *packSession, p Paths) (result *PackResult, err error) {
	err = j.tempErr
	if err == nil {
		j.stage = "publish"
		started := time.Now()
		defer func() { j.publishTime = time.Since(started) }()
	}
	defer func() {
		if issue := j.close(p); issue != nil {
			if err != nil {
				err = fmt.Errorf("%w；%s", err, issue)
			} else {
				result.Skipped = append(result.Skipped, issue.Error())
			}
		}
	}()
	if err != nil {
		return nil, err
	}
	pub := &j.publication
	book, gid, root := j.book, j.book.GID, j.originalRoot
	dir, old, target := j.dir, j.old, j.target
	rel, dest := target.rel, target.dest
	result = &j.result
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	current, err := db.loadBook(tx, p, gid)
	if err != nil || !reflect.DeepEqual(book, current) {
		return nil, fmt.Errorf("打包期间整理信息已变化，请重新打包")
	}
	lib, err := db.checkPaths(tx, p)
	if err != nil {
		return nil, err
	}
	if path, err := lib.Resolve(gid, rel); err != nil || path != dest || !sameDirectory(dir, filepath.Dir(dest)) {
		return nil, fmt.Errorf("打包期间目标路径已变化或被占用：%s", rel)
	}
	if book.PackedPath != "" {
		if currentRoot, err := archiveRoot(tx, gid); err != nil || currentRoot != root {
			return nil, errors.New("打包期间旧 CBZ 的登记书库已变化")
		}
		prior, err := previousArchive(tx, lib, book, root)
		if err != nil || old.dest != prior.dest || old.info != nil && !sameVersion(old.info, prior.info) {
			return nil, fmt.Errorf("打包期间旧 CBZ 已变化，请核对后重试")
		}
	}
	err = pub.publish()
	if err == nil {
		var update sql.Result
		update, err = tx.Exec("UPDATE manga SET packed_path=?,status='packed',updated_at=strftime('%Y-%m-%d %H:%M:%f000','now') WHERE gid=?", rel, gid)
		if err == nil {
			if n, _ := update.RowsAffected(); n != 1 {
				err = fmt.Errorf("整理记录已变化")
			}
		}
	}
	if err == nil && root != lib.Root() {
		err = registerArchive(tx, gid, lib.Root())
	}
	if err == nil {
		err = j.Commit(tx)
		if err != nil {
			j.stage = "commit"
		}
	}
	if err != nil {
		tx.Rollback()
		return nil, pub.recover(db, p, book, err, false)
	}
	db.committed(book, rel, root != lib.Root())
	lib, checkErr := db.checkPaths(db, p)
	if checkErr != nil {
		return nil, pub.recover(db, p, book, checkErr, true)
	}
	if currentPath, checkErr := lib.Resolve(gid, rel); checkErr != nil || currentPath != dest || !pub.intact() {
		return nil, pub.recover(db, p, book, fmt.Errorf("提交期间目标文件已变化"), true)
	}
	if pub.backup != "" {
		if err := removeVerified(dir, pub.backup, target.info); err != nil {
			result.Skipped = append(result.Skipped, fmt.Sprintf("备份清理失败：%s（%v）", pub.backup, err))
		}
	}
	if old.info != nil && target.info == nil {
		if err := cleanupOld(db, p, gid, old); err != nil {
			result.Skipped = append(result.Skipped, fmt.Sprintf("旧件清理失败：%s（%v）", old.rel, err))
		}
	}
	return result, nil
}
