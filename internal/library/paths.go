package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/ulleo/ehv-organizer/internal/safepath"
)

func isolate(outputs []string, sources ...string) error {
	var targets []string
	for _, target := range outputs {
		if target == "" {
			continue
		}
		path, err := safepath.Physical(target)
		if err != nil {
			return err
		}
		targets = append(targets, path)
	}
	for _, raw := range sources {
		if raw == "" {
			continue
		}
		source, err := safepath.Physical(raw)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if safepath.Overlaps(source, target) {
				return errors.New("工作库、设置和书库必须与下载源及导出库分开，不能相同或相互包含。")
			}
		}
	}
	return nil
}

func (s *Service) validatePaths(p Paths) error {
	if info, err := os.Lstat(s.settingsFile); err == nil && (!info.Mode().IsRegular() || !singleLink(s.settingsFile, info)) {
		return errors.New("桌面设置不可使用符号链接或硬链接。")
	}
	if strings.EqualFold(filepath.Ext(p.Database), ".backup") {
		return errors.New("备份只能只读打开，请导入到新的工作库文件。")
	}
	if err := s.checkKnownSources(p); err != nil {
		return err
	}
	if err := isolate([]string{p.Database}, s.settingsFile); err != nil {
		return errors.New("请将桌面设置和工作库分开存放。")
	}
	if s.path != "" && s.path != p.Database {
		db, err := openReadOnly(s.path)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := s.protectSources(db, s.outputs(p)...); err != nil {
			return err
		}
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(p.Database + suffix); !os.IsNotExist(err) {
			return errors.New("工作库存在日志或路径冲突，请关闭其他使用此库的应用后再试。")
		}
	}
	return nil
}
