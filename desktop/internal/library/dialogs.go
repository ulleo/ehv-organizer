package library

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

type Dialogs struct {
	Library    *Service
	Pick       func(kind string) (string, error)
	OpenFolder func(path string) error
}

func (d *Dialogs) Select(kind string) (string, error) {
	if kind != "new" {
		return d.Pick(kind)
	}
	// A native save panel may test-create the file before we can check it.
	// Only ask for an existing directory and suggest an editable filename.
	dir, err := d.Pick("directory")
	if err != nil || dir == "" {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", errors.New("请选择已存在的目录。")
	}
	return filepath.Join(dir, "workspace.db"), nil
}

func (d *Dialogs) Reveal(value string) error {
	path, err := absolute(value)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return errors.New("请选择已存在的目录。")
	}
	return d.OpenFolder(path)
}

// The recorded path can refer to a previous library while a book awaits
// repacking. Resolve the reservation with the same rules as the packer.
func (d *Dialogs) RevealPacked(gid string) error {
	s := d.Library
	s.mu.Lock()
	defer s.mu.Unlock()
	db, err := openReadOnly(s.path)
	if err != nil {
		return err
	}
	defer db.Close()
	var rel, root string
	err = db.QueryRow("SELECT coalesce(packed_path,''),"+rootQuery+" FROM manga WHERE gid=?2", initialArchiveRoot, gid).Scan(&rel, &root)
	root = cmp.Or(root, s.current.Kavita)
	if err != nil || rel == "" || root == "" {
		return errors.New("未找到对应的书库，请先打开工作库并检查设置。")
	}
	lib, err := cbz.NewLibrary(db, root, s.current.Download, s.current.Export)
	if err != nil {
		return err
	}
	path, err := lib.Resolve(gid, rel)
	if err != nil {
		return err
	}
	return d.Reveal(filepath.Dir(path))
}
