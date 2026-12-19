package tasks

import "time"

// OnProgress installs the desktop listener for subsequently started tasks.
func (m *Manager) OnProgress(emit func(Progress)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.emit = emit
}

// All producers hold mu. Replacing the single queued snapshot leaves room
// for the terminal result even while the listener is busy with an earlier one.
func (m *Manager) changed() {
	m.current.Seq++
	if m.updates == nil {
		return
	}
	select {
	case <-m.updates:
	default:
	}
	m.updates <- m.current
}

// One dispatcher per task keeps callbacks ordered and outside the writer.
// A batch can change stages hundreds of times per second. Only terminal
// results bypass the timer, and a quiet task never wakes us up.
func dispatch(first Progress, updates <-chan Progress, emit func(Progress)) {
	const interval = 125 * time.Millisecond
	emit(first)
	timer := time.NewTimer(interval)
	defer timer.Stop()
	var due <-chan time.Time
	var latest Progress
	for {
		select {
		case latest = <-updates:
			if latest.Status != "running" {
				emit(latest.clone())
				return
			}
			due = timer.C
		case <-due:
			emit(latest.clone())
			timer.Reset(interval)
			due = nil
		}
	}
}
