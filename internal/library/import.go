package library

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
)

// Read only the offline original. First make a retained backup and restore
// that backup to the new file. No SQL writes occur until recovery is verified.
func (s *Service) importCopy(req Setup, p *Paths) error {
	source, err := absolute(req.LegacyDatabase)
	if err != nil {
		return err
	}
	backup := p.Database + ".backup"
	var originalRoot string
	if req.LegacyConfig != "" {
		legacy, err := s.Preview(req.LegacyConfig)
		if err != nil {
			return err
		}
		p.Network, p.CookieFile = legacy.Paths.Network, legacy.Paths.CookieFile
		if source == "" {
			source = legacy.LegacyDatabase
		}
		// Selecting another catalog must not grant ownership of the YAML
		// library's ID-less archives. A relocated identical copy is safe.
		if legacy.LegacyDatabase != "" {
			if source != legacy.LegacyDatabase && !sameContents(source, legacy.LegacyDatabase) {
				return errors.New("所选旧库与 YAML 中的整理库不一致，请核对文件或单独导入旧库。")
			}
			originalRoot = legacy.Paths.Kavita
		}
		legacySources := s.snapshot(legacy.Paths)
		legacySources.other = append(legacySources.other, req.LegacyConfig)
		if err := s.checkSources(*p, legacySources); err != nil {
			return err
		}
		s.rememberConfig(legacy.Paths)
	}
	if source == "" {
		return errors.New("请选择旧版整理库文件。")
	}
	if err := isolate([]string{backup}, p.Download, p.Export, s.current.Download, s.current.Export, s.settingsFile); err != nil {
		return err
	}
	if err := isolate([]string{p.Database, backup, s.settingsFile}, source); err != nil {
		return err
	}
	original, err := inspect(source)
	if err != nil {
		return err
	}
	sources := make([]string, 0, len(original))
	for _, entry := range original {
		sources = append(sources, entry.Source)
	}
	if err := s.protectPaths(s.outputs(*p), sources); err != nil {
		return err
	}
	if _, err := os.Lstat(p.Database); !os.IsNotExist(err) {
		return errors.New("请选择未占用的工作库文件名。")
	}
	if err := copyVerified(source, backup); err != nil {
		return fmt.Errorf("备份失败，请使用未占用的文件名：%w", err)
	}
	if err := copyVerified(backup, p.Database); err != nil {
		return fmt.Errorf("恢复备份失败：%w", err)
	}
	restored, err := inspect(p.Database)
	if err != nil || !maps.Equal(original, restored) {
		return errors.New("恢复校验失败，原库及备份已保留。")
	}
	db, err := openWritable(p.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := upgrade(db, original, originalRoot); err != nil {
		return fmt.Errorf("升级失败，已保留原库及备份：%w", err)
	}
	return nil
}

func sameContents(a, b string) bool {
	for _, path := range []string{a, b} {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	before, err := digest(a)
	if err != nil {
		return false
	}
	after, err := digest(b)
	return err == nil && before == after
}

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return string(sum.Sum(nil)), nil
}

func copyVerified(source, dest string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, input)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	a, err := digest(source)
	if err != nil {
		return err
	}
	b, err := digest(dest)
	if err != nil || a != b {
		return errors.New("文件校验失败。")
	}
	return nil
}

type location struct {
	Source string
	Packed sql.NullString
}

func inspect(path string) (map[string]location, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := checkSchema(db, true); err != nil {
		return nil, err
	}
	return checkLocations(db)
}

type sqliteReader interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func checkLocations(db sqliteReader) (map[string]location, error) {
	var ok bool
	if err := db.QueryRow("SELECT (SELECT integrity_check FROM pragma_integrity_check LIMIT 1)='ok' AND NOT EXISTS (SELECT * FROM pragma_foreign_key_check)").Scan(&ok); err != nil || !ok {
		return nil, errors.New("整理库完整性或外键校验失败。")
	}
	rows, err := db.Query("SELECT gid,source_path,packed_path FROM manga")
	if err != nil {
		return nil, errors.New("不支持此数据库结构。")
	}
	defer rows.Close()
	entries := make(map[string]location)
	for rows.Next() {
		var gid string
		var item location
		if err := rows.Scan(&gid, &item.Source, &item.Packed); err != nil {
			return nil, err
		}
		if _, exists := entries[gid]; exists {
			return nil, errors.New("整理库包含重复 GID。")
		}
		entries[gid] = item
	}
	return entries, rows.Err()
}
