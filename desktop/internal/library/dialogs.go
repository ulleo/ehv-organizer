package library

import (
	"errors"
	"os"
)

type Dialogs struct {
	Pick       func(kind string) (string, error)
	OpenFolder func(path string) error
}

func (d *Dialogs) Select(kind string) (string, error) {
	return d.Pick(kind)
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
