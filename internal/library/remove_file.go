package library

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ulleo/ehv-organizer/internal/trash"
)

// Keep an independent, verified copy until the database commit. Neither
// application access to the system bin nor a successful undo is guaranteed.
type removalFile struct {
	*removalPlan
	dir                  *os.Root
	parent, name, backup string
	copy                 os.FileInfo
	protected            sourceSnapshot
}

func (plan *removalPlan) execute(tx *sql.Tx, p Paths, recycle func(string) (string, error)) error {
	parent := filepath.Dir(plan.Path)
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer dir.Close()
	file := removalFile{
		removalPlan: plan, dir: dir, parent: parent, name: filepath.Base(plan.Path),
		backup: ".ehv-" + rand.Text() + ".bak", protected: p.protectedSources(),
	}
	if err := file.prepare(); err != nil {
		return fmt.Errorf("无法安全暂存，文件和登记保留。%w", err)
	}
	if !file.safe() || !file.backupIntact() || !file.original() {
		return errors.Join(errRemovalChanged, file.cleanup())
	}
	var dest string
	if plan.Permanent {
		err = dir.Remove(file.name)
	} else {
		dest, err = recycle(plan.Path)
		if err == trash.ErrUnsupported && dest == "" && file.safe() && file.original() {
			if err := file.cleanup(); err != nil {
				return err
			}
			return trash.ErrUnsupported
		}
	}
	if err == nil {
		if _, statErr := dir.Lstat(file.name); !plan.Permanent && dest == "" || !os.IsNotExist(statErr) || !file.safe() {
			err = errors.New("回收结果不明或原路径已被占用")
		} else {
			err = tx.Commit()
		}
	}
	if err != nil {
		recovery := file.recover()
		if dest != "" {
			err = fmt.Errorf("%w，系统回收位置 %s", err, dest)
		}
		return fmt.Errorf("移除失败，原登记保留。%w。%s", err, recovery)
	}
	if err := file.cleanup(); err != nil {
		return fmt.Errorf("原登记已解除。%w", err)
	}
	return nil
}

func (f *removalFile) safe() bool {
	_, err := f.protected.check(f.Root)
	return err == nil && sameDirectory(f.dir, f.parent)
}

func (f *removalFile) original() bool {
	info, err := f.dir.Lstat(f.name)
	return err == nil && sameVersion(info, f.archive.info) && singleLink(f.Path, info)
}

func (f *removalFile) backupIntact() bool {
	info, err := f.dir.Lstat(f.backup)
	return err == nil && sameVersion(info, f.copy) && singleLink(filepath.Join(f.parent, f.backup), info)
}

func (f *removalFile) prepare() error {
	if !f.safe() || !f.original() {
		return errRemovalChanged
	}
	in, err := f.dir.Open(f.name)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := f.dir.OpenFile(f.backup, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), in)
	if err == nil && [sha256.Size]byte(hash.Sum(nil)) != f.digest {
		err = errRemovalChanged
	}
	if err == nil {
		err = out.Sync()
	}
	info, statErr := out.Stat()
	err = errors.Join(err, statErr, out.Close())
	// Windows can finalize modification time at close.
	closed, statErr := f.dir.Lstat(f.backup)
	if statErr != nil || info == nil || !os.SameFile(info, closed) || info.Size() != closed.Size() {
		return fmt.Errorf("请核对暂存文件 %s，%w", filepath.Join(f.parent, f.backup), errRemovalChanged)
	}
	f.copy = closed
	if err != nil {
		return errors.Join(err, f.cleanup())
	}
	return nil
}

func (f *removalFile) cleanup() error {
	if f.safe() && removeVerified(f.dir, f.backup, f.copy) == nil {
		return nil
	}
	return fmt.Errorf("暂存清理失败，请核对 %s", filepath.Join(f.parent, f.backup))
}

func (f *removalFile) recover() string {
	// Link is exclusive. Never move aside or overwrite a new arrival.
	if f.safe() {
		if f.original() {
			if err := f.cleanup(); err != nil {
				return err.Error()
			}
			return "原文件仍在，请核对 " + f.Path
		}
		if f.backupIntact() && f.dir.Link(f.backup, f.name) == nil {
			if err := f.cleanup(); err != nil {
				return err.Error()
			}
			return "已从暂存恢复，请核对 " + f.Path
		}
	}
	return fmt.Sprintf("无法自动恢复，请核对 %s 和暂存副本 %s，确认归属后手动恢复。", f.Path, filepath.Join(f.parent, f.backup))
}
