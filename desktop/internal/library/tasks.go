package library

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func (s *Service) TaskProgress(id string) (tasks.Progress, error) {
	return s.tasks.Progress(id)
}

func (s *Service) TaskSeen(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping || !s.tasks.Seen(id) {
		return false
	}
	if s.restoredTask != "" {
		// If the database is unavailable, shutdown retries the deletion.
		_ = s.saveTask()
	}
	return true
}

// Pin the active working copy before accepting a job. A second start must
// return immediately, never queue behind a writer and run after it finishes.
func (s *Service) startTask(phase string, work func(*sql.DB, Paths, tasks.Report) (tasks.Result, error)) (string, error) {
	if !s.mu.TryLock() {
		return "", errors.New("工作库正忙，请等待当前操作完成。")
	}
	if s.stopping || s.identity == nil {
		s.mu.Unlock()
		return "", errors.New("请先打开可写工作库。")
	}
	id, err := s.tasks.Start(phase, func(report tasks.Report) (tasks.Result, error) {
		defer s.mu.Unlock()
		var result tasks.Result
		err := s.withWritable(func(db *sql.DB, p Paths) error {
			var err error
			result, err = work(db, p, report)
			return err
		})
		return result, err
	})
	if err != nil {
		s.mu.Unlock()
	}
	return id, err
}

// Wails waits for ServiceShutdown before terminating the process. The same
// lock also protects foreground writes and cleanup following a commit.
func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return nil
	}
	s.tasks.Wait()
	err := s.saveTask()
	s.stopping = true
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
