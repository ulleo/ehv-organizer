package library

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

type PackResult struct {
	Path    string   `json:"path"`
	Pages   int      `json:"pages"`
	Rebuild bool     `json:"rebuild"`
	Skipped []string `json:"skipped"`
}

func (s *Service) Pack(gid string) (*PackResult, error) {
	if task, _ := s.TaskProgress(""); task.Status == "running" {
		return nil, errors.New("已有后台任务正在运行，请等待完成后重试。")
	}
	var result *PackResult
	err := WithWritable(s, func(db *sql.DB, p Paths) error {
		var err error
		result, err = PackOne(db, p, gid)
		return err
	})
	return result, err
}

// PackOne runs within WithWritable, including any post-commit cleanup.
func PackOne(db *sql.DB, p Paths, gid string) (*PackResult, error) {
	return packStorage{}.PackOne(db, p, gid)
}

type packStorage struct {
	Sync   func(*os.File) error
	Link   func(*os.Root, string, string) error
	Commit func(*sql.Tx) error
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
	if disk.Commit == nil {
		disk.Commit = (*sql.Tx).Commit
	}
	if disk.Sync == nil {
		disk.Sync = (*os.File).Sync
	}
	if disk.Link == nil {
		disk.Link = (*os.Root).Link
	}
	result, err := disk.packBook(db, p, gid)
	if err != nil {
		db.catalog = nil
		if staleErr := recheckPack(db, p, gid); staleErr != nil {
			return nil, fmt.Errorf("%w；更新待重打状态失败：%v", err, staleErr)
		}
	}
	return result, err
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

func (disk packStorage) packBook(db *packSession, p Paths, gid string) (result *PackResult, err error) {
	book, err := db.loadBook(db, p, gid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("漫画不存在，请刷新整理库。")
	}
	if err != nil {
		return nil, err
	}
	lib, err := db.checkPaths(db, p)
	if err != nil {
		return nil, err
	}
	if len(book.Candidates) == 0 {
		return nil, fmt.Errorf("未分组（_unknown），请先整理到位")
	}
	root, err := archiveRoot(db, gid)
	if err != nil {
		return nil, err
	}
	old, err := previousArchive(db, lib, book, root)
	if err != nil {
		return nil, fmt.Errorf("名称冲突，保留旧件 %s：%w", book.PackedPath, err)
	}
	target, err := chooseArchive(lib, book, old)
	rel, dest := target.rel, target.dest
	if err != nil {
		return nil, err
	}
	if old.info != nil && target.info != nil && !sameVersion(old.info, target.info) {
		return nil, fmt.Errorf("同一作品存在两份 CBZ，保留两份文件，请核对路径冲突：%s、%s", old.rel, rel)
	}
	dir, err := openOutputDir(filepath.Dir(dest))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	tmp := ".ehv-" + rand.Text() + ".tmp"
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	result = &PackResult{Path: rel, Skipped: []string{}}
	prior := old
	if prior.info == nil {
		prior = target
	}
	requirePages := book.PackedPath != "" && root != lib.Root() && prior.info == nil
	err = writeArchive(f, book, prior, result, requirePages)
	if err == nil {
		err = disk.Sync(f)
	}
	prepared, statErr := f.Stat()
	closeErr := f.Close()
	if statErr != nil {
		return nil, fmt.Errorf("无法核对临时文件 %s：%w", tmp, statErr)
	}
	// Windows may set the final modification time only when the write handle closes.
	if closed, err := dir.Lstat(tmp); err == nil && os.SameFile(prepared, closed) && closed.Size() == prepared.Size() {
		prepared = closed
	}
	defer func() {
		if issue := removeVerified(dir, tmp, prepared); issue != nil {
			warning := fmt.Sprintf("临时文件清理失败：%s（%v）", tmp, issue)
			if err != nil {
				err = fmt.Errorf("%w；%s", err, warning)
			} else {
				result.Skipped = append(result.Skipped, warning)
			}
		}
	}()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	current, err := db.loadBook(tx, p, gid)
	if err != nil || !reflect.DeepEqual(book, current) {
		return nil, fmt.Errorf("打包期间整理信息已变化，请重新打包")
	}
	lib, err = db.checkPaths(tx, p)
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
	pub := publication{packStorage: disk, dir: dir, old: old, target: target, tmp: tmp, prepared: prepared, originalRoot: root}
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
		err = disk.Commit(tx)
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
