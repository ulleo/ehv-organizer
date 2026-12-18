// Package tasks tracks mutually exclusive work for the lifetime of a desktop service.
package tasks

import (
	"crypto/rand"
	"errors"
	"slices"
	"sync"
)

type Result struct {
	Fetched         int      `json:"fetched"`
	Skipped         int      `json:"skipped"`
	Total           int      `json:"total"`
	Success         int      `json:"success"`
	Failed          int      `json:"failed"`
	New             int      `json:"new"`
	Updated         int      `json:"updated"`
	Removed         int      `json:"removed"`
	StalePacked     int      `json:"stale_packed"`
	RestoredPacked  int      `json:"restored_packed"`
	SourceConflicts int      `json:"source_conflicts,omitempty"`
	Errors          []string `json:"errors"`
	Warnings        []string `json:"warnings"`
}

type Progress struct {
	ID      string  `json:"task_id"`
	Phase   string  `json:"phase"`
	Status  string  `json:"status"`
	Message string  `json:"message"`
	Current int     `json:"current"`
	Total   int     `json:"total"`
	Result  *Result `json:"result"`
	Seen    bool    `json:"seen"`
}

type Report func(current, total int, message string)

type Manager struct {
	mu      sync.Mutex
	workers sync.WaitGroup
	current Progress
	recent  []Progress
}

func (m *Manager) Start(phase string, work func(Report) (Result, error)) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current.Status == "running" {
		return "", errors.New("已有后台任务正在运行。")
	}
	if m.current.ID != "" {
		m.recent = append(m.recent, m.current)
		if len(m.recent) > 16 {
			m.recent = m.recent[1:]
		}
	}
	id := rand.Text()
	m.current = Progress{ID: id, Phase: phase, Status: "running"}
	m.workers.Go(func() {
		result, err := work(func(current, total int, message string) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.current.ID == id && m.current.Status == "running" {
				m.current.Current, m.current.Total, m.current.Message = current, total, message
			}
		})
		m.mu.Lock()
		defer m.mu.Unlock()
		if err != nil {
			m.current.Status, m.current.Message = "failed", err.Error()
			return
		}
		m.current.Status, m.current.Message, m.current.Result = "completed", "", &result
	})
	return id, nil
}

func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current.Status == "running"
}

func (m *Manager) Progress(id string) (Progress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.current
	if id != "" && p.ID != id {
		i := slices.IndexFunc(m.recent, func(v Progress) bool { return v.ID == id })
		if i < 0 {
			return Progress{}, errors.New("任务已过期，请查看最新进度。")
		}
		p = m.recent[i]
	}
	if p.Result != nil {
		result := *p.Result
		result.Errors = slices.Clone(result.Errors)
		result.Warnings = slices.Clone(result.Warnings)
		p.Result = &result
	}
	return p, nil
}

func (m *Manager) Seen(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" || m.current.ID != id || m.current.Status == "running" || m.current.Seen {
		return false
	}
	m.current.Seen = true
	return true
}

func (m *Manager) Wait() { m.workers.Wait() }

// Restore replaces the old library's progress after its writer released
// the service lock. Wait for the final in-memory notification as well.
func (m *Manager) Restore(p Progress) {
	m.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.current, m.recent = p, nil
}
