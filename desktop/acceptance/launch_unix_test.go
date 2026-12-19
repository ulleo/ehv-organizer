//go:build !windows

package acceptance_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func desktopExecutable(t *testing.T, build string) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Fatal("桌面启动验收仅支持 macOS 和 Windows")
	}
	app := filepath.Join(build, "EHV Organizer.app")
	contents := filepath.Join(app, "Contents")
	info := func(key string) string {
		value, err := exec.Command("plutil", "-extract", key, "raw", "-o", "-", filepath.Join(contents, "Info.plist")).Output()
		check(t, err)
		return strings.TrimSpace(string(value))
	}
	binary := filepath.Join(contents, "MacOS", info("CFBundleExecutable"))
	minimum := info("LSMinimumSystemVersion")
	versions, err := exec.Command("xcrun", "vtool", "-show-build", binary).Output()
	check(t, err)
	if !regexp.MustCompile(`(?m)^\s*minos\s+` + regexp.QuoteMeta(minimum) + `\s*$`).Match(versions) {
		t.Fatalf("可执行文件与 Info.plist 的最低系统版本 %s 不符", minimum)
	}
	check(t, exec.Command("codesign", "--verify", "--strict", app).Run())
	return binary
}

func requestClose(t *testing.T, app *os.Process, _ <-chan struct{}) {
	t.Helper()
	check(t, app.Signal(syscall.SIGTERM)) // Wails handles SIGTERM via app.Quit.
}
