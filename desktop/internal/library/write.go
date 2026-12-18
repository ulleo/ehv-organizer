package library

import (
	"database/sql"
	"errors"
	"os"

	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
)

// Write runs a single immediate transaction. A failed operation rolls back.
func Write(s *Service, fn func(*sql.Tx, Paths) error) error {
	return WithWritable(s, func(db *sql.DB, p Paths) error {
		return inTransaction(db, func(tx *sql.Tx) error { return fn(tx, p) })
	})
}

func inTransaction(db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

var errBusy = errors.New("工作库正忙，请等待当前操作完成。")

func (s *Service) reserveWriter() error {
	if !s.writer.TryLock() {
		if s.tasks.Running() {
			return errRunning
		}
		return errBusy
	}
	if s.tasks.Running() {
		s.writer.Unlock()
		return errRunning
	}
	if s.stopping {
		s.writer.Unlock()
		return errors.New("应用正在退出。")
	}
	return nil
}

func (s *Service) lockWrite() error {
	if err := s.reserveWriter(); err != nil {
		return err
	}
	s.mu.Lock()
	return nil
}

func (s *Service) unlockWrite() {
	s.mu.Unlock()
	s.writer.Unlock()
}

// WithWritable keeps the active library fixed through multi-step operations
// including post-commit cleanup. Callers use the provided paths and connection
// without re-entering Service. Do not retain them beyond the callback.
func WithWritable(s *Service, fn func(*sql.DB, Paths) error) error {
	if err := s.lockWrite(); err != nil {
		return err
	}
	defer s.unlockWrite()
	return s.withWritable(fn)
}

func (s *Service) withWritable(fn func(*sql.DB, Paths) error) error {
	db, p, err := s.openWorking()
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db, p)
}

func (s *Service) openWorking() (*sql.DB, Paths, error) {
	p := s.current
	if p.Database == "" || s.identity == nil {
		return nil, p, errors.New("当前为只读模式，请先打开工作库。")
	}
	file, err := s.checkWorking(p)
	if err != nil {
		return nil, p, err
	}
	if !os.SameFile(file, s.identity) {
		return nil, p, errors.New("工作库文件已替换，请重新打开。")
	}
	db, err := openWritable(p.Database)
	return db, p, err
}

func (s *Service) checkWorking(p Paths) (os.FileInfo, error) {
	if err := s.validatePaths(p); err != nil {
		return nil, err
	}
	entry, err := os.Lstat(p.Database)
	if err != nil || !entry.Mode().IsRegular() || !singleLink(p.Database, entry) {
		return nil, errors.New("请选择独立的工作库文件，不能使用符号链接或硬链接。")
	}
	// Windows Lstat can defer looking up the file ID until SameFile,
	// when this path may already refer to a replacement. Capture it now.
	handle, err := os.Open(p.Database)
	if err != nil {
		return nil, err
	}
	file, err := handle.Stat()
	handle.Close()
	if err != nil {
		return nil, err
	}
	db, err := openReadOnly(p.Database)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var id int
	if err := db.QueryRow("PRAGMA application_id").Scan(&id); err != nil || id != 0x45485631 {
		return nil, errors.New("这不是桌面工作库。请只读打开，或从旧库导入新副本。")
	}
	if err := checkSchema(db, false); err != nil {
		return nil, err
	}

	if err := s.protectSources(db, p.Database, p.Kavita, s.settingsFile); err != nil {
		return nil, err
	}
	s.prepareLog(p)
	return file, nil
}

// A source remains read-only when its catalog is no longer active.
func (s *Service) remember(paths ...string) {
	if s.sources == nil {
		s.sources = make(map[string]struct{})
	}
	for _, name := range paths {
		if name == "" {
			continue
		}
		s.sources[name] = struct{}{}
		// Keep the original directory protected even if a link later moves.
		if resolved, err := safepath.ResolveExisting(name); err == nil {
			s.sources[resolved] = struct{}{}
		}
	}
}

func (s *Service) rememberLibrary(path string) error {
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	db, err := openReadOnly(path)
	if err != nil {
		return err
	}
	defer db.Close()
	return s.protectSources(db)
}

func (s *Service) protectSources(db *sql.DB, outputs ...string) error {
	rows, err := db.Query("SELECT DISTINCT source_path FROM manga WHERE source_path<>''")
	if err != nil {
		return err
	}
	defer rows.Close()
	var sources []string
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return err
		}
		if _, known := s.sources[source]; !known {
			sources = append(sources, source)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.activity.protect(sources...)
	if len(outputs) > 0 {
		if err := isolate(outputs, sources...); err != nil {
			return err
		}
	}
	s.remember(sources...)
	return nil
}
