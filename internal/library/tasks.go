package library

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/ulleo/ehv-organizer/internal/tasks"
)

func (s *Service) TaskProgress(id string) (tasks.Progress, error) {
	return s.tasks.Progress(id)
}

func (s *Service) TaskSeen(id string) bool {
	if err := s.lockWrite(); err != nil {
		return false
	}
	defer s.unlockWrite()
	if !s.tasks.Seen(id) {
		return false
	}
	if s.restoredTask != "" {
		// If the database is unavailable, shutdown retries the deletion.
		_ = s.saveTask()
	}
	return true
}

var errRunning = errors.New("已有后台任务正在运行，请等待完成后重试。")

// The worker owns writer from admission through cleanup. Reject writes
// instead of queuing them against a possibly different library or record.
func (s *Service) startTask(phase string, work func(*sql.DB, Paths, tasks.Report) (tasks.Result, error)) (string, error) {
	if err := s.reserveWriter(); err != nil {
		return "", err
	}
	if s.identity == nil {
		s.writer.Unlock()
		return "", errors.New("请先打开可写工作库。")
	}
	if phase == targetScanPhase && s.current.Kavita == "" {
		s.writer.Unlock()
		return "", errors.New("请先在设置中选择目标书库。")
	}
	id, err := s.tasks.Start(phase, func(report tasks.Report) (tasks.Result, error) {
		defer s.writer.Unlock()
		return s.observeTask(phase, report, func(report tasks.Report) (tasks.Result, error) {
			db, p, err := s.openLiveWriter()
			if err != nil {
				return tasks.Result{}, err
			}
			defer s.closeLiveWriter(db)
			return work(db, p, report)
		})
	})
	if err != nil {
		s.writer.Unlock()
	}
	return id, err
}

// The writer must open the journal first and be the last connection to
// close, including for imported databases in WAL mode. Drain immutable
// readers before opening it, and live readers before the final checkpoint.
func (s *Service) openLiveWriter() (*sql.DB, Paths, error) {
	db, p, err := s.openWorking()
	if err != nil {
		return nil, p, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Keep dirty pages in memory until commit. A cache spill during a large
	// scan would otherwise keep an exclusive lock for the rest of the scan.
	if _, err := db.Exec("PRAGMA cache_spill=OFF; SELECT count(*) FROM sqlite_schema"); err != nil {
		db.Close()
		return nil, p, err
	}
	s.live = true
	return db, p, nil
}

func (s *Service) closeLiveWriter(db *sql.DB) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live = false
	db.Close()
}

// Wails waits for ServiceShutdown before terminating the process. The same
// lock also protects foreground writes and cleanup following a commit.
func (s *Service) ServiceShutdown() error {
	s.writer.Lock()
	defer s.writer.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return nil
	}
	s.tasks.Wait()
	err := s.saveTask()
	s.stopping = true
	s.activity.record("app_stop", map[string]bool{"saved": err == nil})
	s.activity.disable()
	return err
}

// Keep only the last unread terminal result in its working copy. Network
// settings and the profile are never serialized with the progress.
const unreadTask = "desktop.unread_task"

func (s *Service) saveTask() error {
	p, _ := s.tasks.Progress("")
	if p.ID == "" || (p.Seen && s.restoredTask == "") || (!p.Seen && p.ID == s.restoredTask) {
		return nil
	}
	return s.withWritable(func(db *sql.DB, _ Paths) error {
		if p.Seen {
			_, err := db.Exec("DELETE FROM config WHERE key=?", unreadTask)
			if err == nil {
				s.restoredTask = ""
			}
			return err
		}
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		_, err = db.Exec(`INSERT INTO config(key,value,updated_at) VALUES(?,?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, unreadTask, string(data), timestamp())
		return err
	})
}

func (s *Service) restoreTask(path string) {
	var p tasks.Progress
	db, err := openReadOnly(path)
	if err == nil {
		defer db.Close()
		var data string
		if db.QueryRow("SELECT value FROM config WHERE key=?", unreadTask).Scan(&data) == nil {
			if json.Unmarshal([]byte(data), &p) != nil || (p.Status != "completed" && p.Status != "failed") || p.Seen {
				p = tasks.Progress{}
			}
		}
	}
	s.tasks.Restore(p)
	s.restoredTask = p.ID
}
