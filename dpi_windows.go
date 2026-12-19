package main

import "github.com/wailsapp/wails/v3/pkg/w32"

// Wails 3.1 sets DPI awareness in App.Run, but SingleInstance already
// creates a message window in application.New. Set the same default before
// the first HWND is created. Windows may already have set it by manifest.
func init() {
	if w32.HasSetProcessDpiAwarenessContextFunc() {
		_ = w32.SetProcessDpiAwarenessContext(w32.DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)
	}
}
