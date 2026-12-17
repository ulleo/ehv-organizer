package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Resolve existing parents even when the file or the library does not yet
// exist. A dangling link must never be treated as an ordinary missing leaf.
func physicalPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("无法确认路径，请指定完整路径。")
	}
	parent := path
	for {
		_, err := os.Lstat(parent)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) || filepath.Dir(parent) == parent {
			return "", err
		}
		parent = filepath.Dir(parent)
	}
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	tail, err := filepath.Rel(parent, path)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, tail), nil
}

func containsPath(dir, file string) bool {
	rel, err := filepath.Rel(strings.ToLower(dir), strings.ToLower(file))
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func overlaps(a, b string) bool {
	if containsPath(a, b) || containsPath(b, a) {
		return true
	}
	// Catch alternate names on the same volume (e.g. Unicode equivalents).
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		info, err := os.Stat(pair[0])
		if err != nil {
			continue
		}
		for path := pair[1]; ; path = filepath.Dir(path) {
			if other, err := os.Stat(path); err == nil && os.SameFile(info, other) {
				return true
			}
			if filepath.Dir(path) == path {
				break
			}
		}
	}
	return false
}

func isolate(outputs []string, sources ...string) error {
	var targets []string
	for _, target := range outputs {
		if target == "" {
			continue
		}
		path, err := physicalPath(target)
		if err != nil {
			return err
		}
		targets = append(targets, path)
	}
	for _, raw := range sources {
		if raw == "" {
			continue
		}
		source, err := physicalPath(raw)
		if err != nil {
			return err
		}
		for _, target := range targets {
			if overlaps(source, target) {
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
	if err := isolate([]string{p.Database, s.settingsFile, p.Kavita}, p.Download, p.Export, s.current.Download, s.current.Export); err != nil {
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
		if err := protectSources(db, p.Database, p.Database+".backup", p.Kavita, s.settingsFile); err != nil {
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
