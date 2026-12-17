package library

import (
	"database/sql"
	"errors"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func (s *Service) TaskProgress(id string) (tasks.Progress, error) {
	return s.tasks.Progress(id)
}

func (s *Service) TaskSeen(id string) bool {
	return s.tasks.Seen(id)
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
	s.stopping = true
	s.mu.Unlock()
	s.tasks.Wait()
	return nil
}
