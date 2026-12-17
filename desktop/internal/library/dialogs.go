package library

import (
	"errors"
	"os"
	"path/filepath"
)

type Dialogs struct {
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
