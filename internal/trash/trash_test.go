//go:build windows || (darwin && cgo)

package trash_test

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/trash"
)

func TestNativeRecycle(t *testing.T) {
	// Only the throwaway desktop runner may write to a real system bin.
	// In particular, EHV_TEST_LAUNCH alone is also used on developer machines.
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("EHV_TEST_LAUNCH") != "1" {
		t.Skip("仅在托管的隔离桌面测试机验证原生回收")
	}
	sample := rand.Text()
	path := filepath.Join(t.TempDir(), "四季 "+sample+".cbz")
	if err := os.WriteFile(path, []byte(sample), 0600); err != nil {
		t.Fatal(err)
	}
	dest, err := trash.Move(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("原位置仍有文件 %v", err)
	}
	dir := strings.ToLower(filepath.ToSlash(dest))
	bin := "/.trash/"
	if runtime.GOOS == "windows" {
		bin = "/$recycle.bin/"
	}
	if !strings.Contains(dir, bin) {
		t.Fatalf("系统未返回回收位置 %q", dest)
	}
	data, err := os.ReadFile(dest)
	if err != nil || string(data) != sample {
		t.Fatalf("原件未安全回收 %q %v", dest, err)
	}
}
