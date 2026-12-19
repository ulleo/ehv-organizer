package acceptance_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func desktopExecutable(_ *testing.T, build string) string {
	return filepath.Join(build, "EHV Organizer.exe")
}

func requestClose(t *testing.T, app *os.Process, done <-chan struct{}) {
	t.Helper()
	user := windows.NewLazySystemDLL("user32.dll")
	find := user.NewProc("FindWindowExW")
	post := user.NewProc("PostMessageW")
	title, err := windows.UTF16PtrFromString("EHV Organizer")
	check(t, err)
	// Allow up to 75s from launch for a cold WebView2 start, including the initial 10s.
	timeout := time.After(65 * time.Second)
	for {
		var window uintptr
		for {
			window, _, _ = find.Call(0, window, 0, uintptr(unsafe.Pointer(title)))
			if window == 0 {
				break
			}
			// Ignore Wails' hidden single-instance window and all other processes.
			var pid uint32
			hwnd := windows.HWND(window)
			_, err := windows.GetWindowThreadProcessId(hwnd, &pid)
			if err != nil || pid != uint32(app.Pid) || !windows.IsWindowVisible(hwnd) {
				continue
			}
			const wmClose = 0x0010
			if ok, _, err := post.Call(window, wmClose, 0, 0); ok == 0 {
				t.Fatal("关闭窗口失败", err)
			}
			return
		}
		select {
		case <-done:
			t.Fatal("等待可见主窗口时桌面进程已退出")
		case <-timeout:
			t.Fatal("未找到 EHV Organizer 可见主窗口")
		case <-time.After(500 * time.Millisecond):
		}
	}
}
