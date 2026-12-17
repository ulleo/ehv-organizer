package library

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

type publication struct {
	packStorage
	dir         *os.Root
	target      archivePath
	tmp, backup string
	prepared    os.FileInfo
	published   bool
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
		if !pub.matches(backup, pub.target.info) {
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
func (pub *publication) recover(db *sql.DB, p Paths, book cbz.Book, cause error, committed bool) error {
	expected, recovery := book.PackedPath, book.PackedPath
	if committed {
		expected = pub.target.rel
	}
	name := filepath.Base(pub.target.dest)
	if pub.published && !committed {
		if err := removeVerified(pub.dir, name, pub.prepared); err != nil {
			cause = fmt.Errorf("%w；未撤回 %s：%v", cause, pub.target.rel, err)
		}
	}
	if pub.backup != "" {
		backup := filepath.ToSlash(filepath.Join(filepath.Dir(pub.target.rel), pub.backup))
		info, err := pub.dir.Lstat(pub.backup)
		if err != nil {
			return fmt.Errorf("%w；请核对备份 %s：%v", cause, backup, err)
		}
		if err := pub.Link(pub.dir, pub.backup, name); err == nil {
			if err := removeVerified(pub.dir, pub.backup, info); err != nil {
				cause = fmt.Errorf("%w；请核对备份 %s：%v", cause, backup, err)
			}
			if sameVersion(info, pub.target.info) {
				recovery = pub.target.rel
			}
		} else {
			cause = fmt.Errorf("%w；原位置无法恢复，请核对 %s：%v", cause, backup, err)
			if !sameVersion(info, pub.target.info) {
				return cause
			}
			recovery = backup
		}
	}
	if !committed && expected == recovery {
		return cause
	}
	if err := recordRecovery(db, p, book.GID, expected, recovery); err != nil {
		return fmt.Errorf("%w；登记恢复路径失败，请核对 %s：%v", cause, recovery, err)
	}
	return fmt.Errorf("%w；保留原包供重试：%s", cause, recovery)
}

func recordRecovery(db *sql.DB, p Paths, gid, expected, recovery string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if recovery != "" {
		lib, err := cbz.NewLibrary(tx, p.Kavita, p.Download, p.Export)
		if err != nil {
			return err
		}
		if _, err := lib.Resolve(gid, recovery); err != nil {
			return err
		}
	}
	result, err := tx.Exec(`UPDATE manga SET packed_path=nullif(?,''),status=CASE WHEN status='packed' THEN 'organized' ELSE status END,
   updated_at=strftime('%Y-%m-%d %H:%M:%f000','now') WHERE gid=? AND coalesce(packed_path,'')=?`, recovery, gid, expected)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("入库记录已变化")
	}
	return tx.Commit()
}
