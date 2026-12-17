package library

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
)

// Restrict cleanup to the confirmed copy in the original library. A new
// reservation or a redirected directory must leave the old bytes alone.
func cleanupOld(db *sql.DB, p Paths, gid string, old archivePath) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	lib, err := cbz.NewLibrary(tx, p.Kavita, p.Download, p.Export)
	if err != nil {
		return err
	}
	dest, err := lib.Resolve(gid, old.rel)
	if err != nil {
		return err
	}
	if dest != old.dest {
		return errors.New("旧路径已变化")
	}
	root, err := safepath.Physical(p.Kavita)
	if err != nil {
		return err
	}
	dir, err := os.OpenRoot(filepath.Dir(dest))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := removeVerified(dir, filepath.Base(dest), old.info); err != nil {
		return err
	}
	dir.Close()
	pruneParents(root, filepath.Dir(dest))
	return nil
}

func removeVerified(dir *os.Root, name string, expected os.FileInfo) error {
	actual, err := dir.Lstat(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !sameVersion(actual, expected) {
		return errors.New("文件已变化，请核对后手动清理")
	}
	return dir.Remove(name)
}

func pruneParents(root, path string) {
	lib, err := os.OpenRoot(root)
	if err != nil {
		return
	}
	defer lib.Close()
	for path != root {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return
		}
		info, err := lib.Lstat(rel)
		if err != nil || !info.IsDir() || lib.Remove(rel) != nil {
			return
		}
		path = filepath.Dir(path)
	}
}
