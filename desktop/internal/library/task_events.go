package library

import "github.com/ulleo/ehv-organizer/desktop/internal/tasks"

// Register from the desktop entry point, outside the Wails service bindings.
func OnTaskProgress(s *Service, emit func(tasks.Progress)) {
	s.tasks.OnProgress(emit)
}
