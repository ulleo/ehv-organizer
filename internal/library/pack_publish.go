package library

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ulleo/ehv-organizer/internal/cbz"
)

type publication struct {
	packStorage
	originalRoot, targetRoot string
	originalPayload          string
	dir                      *os.Root
	old, target              archivePath
	tmp, backup              string
	prepared, displaced      os.FileInfo
	published                bool
}

// A failed publication may leave us holding a directory that has since
// become a source. File identity alone no longer permits unlink or restore.
func (pub *publication) checkCleanup(p Paths) error {
	if _, err := p.protectedSources().check(pub.targetRoot); err != nil {
		return err
	}
	parent := filepath.Dir(pub.target.dest)
	if sameDirectory(pub.dir, parent) {
		return nil
	}
	// A renamed folder may still be a physical sibling in this library.
	// Never follow an alias or search outside the original parent directory.
	if parent != pub.targetRoot {
		base := filepath.Dir(parent)
		entries, err := os.ReadDir(base)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() && sameDirectory(pub.dir, filepath.Join(base, entry.Name())) {
				return nil
			}
		}
	}
	return errors.New("无法确认原目录仍在书库中")
}

func (pub *publication) matches(name string, expected os.FileInfo) bool {
	info, err := pub.dir.Lstat(name)
	return err == nil && sameVersion(info, expected)
}

func (pub *publication) intact() bool {
	return sameDirectory(pub.dir, filepath.Dir(pub.target.dest)) && pub.matches(filepath.Base(pub.target.dest), pub.prepared)
}

// Link is exclusive. Probe it before moving the existing file, then
// check what was actually moved, even if the name changed during rename.
func (pub *publication) publish() error {
	dir := pub.dir
	name := filepath.Base(pub.target.dest)
	if !pub.matches(pub.tmp, pub.prepared) {
		return errors.New("打包临时文件已变化")
	}
	if pub.target.info != nil {
		if !pub.matches(name, pub.target.info) {
			return errors.New("打包目标已变化，保留现有文件")
		}
		backup := ".ehv-" + rand.Text() + ".bak"
		if err := pub.Link(dir, pub.tmp, backup); err != nil {
			return fmt.Errorf("书库不支持安全硬链接：%w", err)
		}
		if !pub.matches(backup, pub.prepared) {
			return errors.New("备份路径已变化")
		}
		if err := dir.Rename(name, backup); err != nil {
			return errors.Join(err, removeVerified(dir, backup, pub.prepared))
		}
		pub.backup = backup
		pub.displaced, _ = dir.Lstat(backup)
		if !sameVersion(pub.displaced, pub.target.info) {
			return errors.New("打包目标已变化")
		}
	}
	if err := pub.Link(dir, pub.tmp, name); err != nil {
		return fmt.Errorf("无法通过硬链接发布，目标可能被占用：%w", err)
	}
	pub.published = true
	if !pub.intact() {
		return errors.New("打包目标已被替换")
	}
	return nil
}

// Never unlink a newcomer. If it took the old name, point the retry to
// the verified backup, including when SQLite committed but the file was lost.
func (pub *publication) recover(db *packSession, p Paths, book cbz.Book, cause error, committed bool) error {
	expected, recovery := book.PackedPath, pub.old
	if committed {
		expected = pub.target.rel
	}
	name := filepath.Base(pub.target.dest)
	cleanupErr := pub.checkCleanup(p)
	if pub.published && !committed {
		err := cleanupErr
		if err == nil {
			err = removeVerified(pub.dir, name, pub.prepared)
		}
		if err != nil {
			cause = fmt.Errorf("%w；未撤回 %s：%v", cause, pub.target.rel, err)
		}
	}
	if pub.backup != "" {
		backup := archivePath{
			rel:  filepath.ToSlash(filepath.Join(filepath.Dir(pub.target.rel), pub.backup)),
			dest: filepath.Join(filepath.Dir(pub.target.dest), pub.backup),
			info: pub.displaced,
		}
		if !pub.matches(pub.backup, backup.info) {
			return fmt.Errorf("%w；备份已变化，请核对 %s", cause, backup.rel)
		}
		err := cleanupErr
		if err == nil {
			err = pub.Link(pub.dir, pub.backup, name)
		}
		if err == nil && pub.matches(name, backup.info) {
			if err := removeVerified(pub.dir, pub.backup, backup.info); err != nil {
				cause = fmt.Errorf("%w；请核对备份 %s：%v", cause, backup.rel, err)
			}
			recovery = pub.target
		} else {
			cause = fmt.Errorf("%w；原位置无法恢复，请核对 %s", cause, backup.rel)
			recovery = backup
		}
		// A newcomer moved aside in the rename must be returned, but it
		// must never be registered as this book's recovery copy.
		if !sameVersion(backup.info, pub.target.info) {
			return cause
		}
	}
	if !committed && pub.backup == "" {
		return cause
	}
	if recovery.info == nil {
		// No local backup. The previous path may still be valid in the
		// original library even when it was absent from this one.
		recovery.rel = book.PackedPath
	}
	if err := pub.recordRecovery(db, p, book.GID, expected, &recovery, committed); err != nil {
		return fmt.Errorf("%w；登记恢复路径失败，请核对 %s：%v", cause, recovery.dest, err)
	}
	if recovery.rel == "" {
		return cause
	}
	return fmt.Errorf("%w；保留原包供重试：%s", cause, recovery.rel)
}

func (pub *publication) recordRecovery(db *packSession, p Paths, gid, expected string, copy *archivePath, committed bool) error {
	root := pub.originalRoot
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if copy.info != nil {
		lib, err := cbz.NewLibrary(tx, p.Kavita, p.Download, p.Export)
		if err != nil {
			return err
		}
		root = lib.Root()
		if dest, err := lib.Resolve(gid, copy.rel); err != nil || dest != copy.dest {
			// The logical path may now be an alias for another book. Locate
			// the original physical directory within this library instead.
			rel, err := filepath.Rel(root, copy.dest)
			if err != nil {
				return err
			}
			copy.rel = filepath.ToSlash(rel)
			if dest, err := lib.Resolve(gid, copy.rel); err != nil || dest != copy.dest {
				return errors.New("恢复路径不安全或已被占用")
			}
		}
		info, err := os.Lstat(copy.dest)
		if err != nil || !sameVersion(info, copy.info) {
			return errors.New("恢复文件已变化")
		}
	}
	if !committed && expected == copy.rel {
		return nil
	}
	result, err := tx.Exec(`UPDATE manga SET packed_path=nullif(?,''),status=CASE WHEN status='packed' THEN 'organized' ELSE status END,
   updated_at=strftime('%Y-%m-%d %H:%M:%f000','now') WHERE gid=? AND coalesce(packed_path,'')=?`, copy.rel, gid, expected)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("入库记录已变化")
	}
	if err := registerArchive(tx, gid, root); err != nil {
		return err
	}
	if committed {
		if err := savePayload(tx, gid, pub.originalPayload); err != nil {
			return err
		}
	}
	return tx.Commit()
}
