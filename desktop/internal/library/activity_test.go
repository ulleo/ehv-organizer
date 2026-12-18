package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func withDiagnostics(t *testing.T, root string) *Service {
	t.Helper()
	s := NewDesktop(nil, filepath.Join(root, "desktop.yaml"))
	EnableDiagnostics(s)
	t.Cleanup(s.activity.disable)
	return s
}

func readActivity(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		if !json.Valid(line) {
			t.Fatalf("invalid JSON line %q", line)
		}
	}
	return data
}

func TestActivityLifecyclePrivacyAndPack(t *testing.T) {
	root := t.TempDir()
	s := withDiagnostics(t, root)
	if page, err := s.Resume(); err != nil || page != nil {
		t.Fatal(page, err)
	}
	var opened string
	d := Dialogs{Library: s, OpenFolder: func(path string) error { opened = path; return nil }}
	if err := d.RevealLogs(); err != nil || filepath.Base(opened) != "logs" {
		t.Fatal(opened, err)
	}
	p := Paths{Database: filepath.Join(root, "private.db"), Download: sampleBooks(t, 2), Kavita: filepath.Join(root, "target")}
	if _, err := s.Configure(Setup{Mode: "create", Paths: p, Cookie: new("private-cookie")}); err != nil {
		t.Fatal(err)
	}
	d.RecordAction("Search", "ok", 7)
	d.RecordAction("Search", "private-cookie", 8)
	d.RecordAction("private-title", "ok", 10)
	d.RecordAction("TaskProgress", "ok", 1)
	id, err := s.StartScan()
	if err != nil {
		t.Fatal(err)
	}
	s.tasks.Wait()
	progress, err := s.TaskProgress(id)
	if err != nil || progress.Result == nil || progress.Result.New != 2 {
		t.Fatal(progress, err)
	}
	if err := s.MoveManga("ehv:1", MangaMove{TargetFolder: new("private-title")}); err != nil {
		t.Fatal(err)
	}
	pack, err := s.StartBatchPack([]string{"ehv:1", "ehv:999"})
	if err != nil {
		t.Fatal(err)
	}
	s.tasks.Wait()
	d.RecordAction("StartDeepScan", "ok", 1)
	if _, err := s.StartDeepScan(); err != nil {
		t.Fatal(err)
	}
	s.tasks.Wait()
	s.observeTask("scanning", func(int, int, string) {}, func(report tasks.Report) (tasks.Result, error) {
		for i := 1; i <= 200; i++ {
			report(i, 200, "private-title")
		}
		return tasks.Result{Errors: []string{"private-title"}, Warnings: []string{"private-cookie"}}, errors.New("private-message")
	})
	s.observeTask("scanning", func(int, int, string) {}, func(tasks.Report) (tasks.Result, error) {
		return tasks.Result{}, errors.New("下载目录不存在 private-message")
	})
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(opened, activeLog)
	data := string(readActivity(t, path))
	for _, private := range []string{"private-", "ehv:", "Book1", root, p.Download, "TaskProgress"} {
		if strings.Contains(data, private) {
			t.Fatalf("日志含未授权内容 %q", private)
		}
	}
	for _, expected := range []string{`"event":"app_start"`, `"event":"app_stop"`, `"name":"Search"`, `"elapsed_ms":7`, `"new":2`, `"event":"pack_summary"`, `"failed":1`, `"outcome":"partial"`, `"outcome":"error"`, id, pack} {
		if !strings.Contains(data, expected) {
			t.Fatalf("missing %s in %s", expected, data)
		}
	}
	if !strings.Contains(data, `"outcome":"download"`) {
		t.Fatal("未记录下载源错误分类")
	}
	if !strings.Contains(data, `"name":"StartDeepScan"`) || !strings.Contains(data, `"phase":"deep_scanning"`) || !strings.Contains(data, `"verified":1`) {
		t.Fatal("未记录深度校验操作、模式或通过完整校验的数量")
	}
	if strings.Count(data, `"event":"task_progress"`) > 6 || strings.Count(data, `"name":"Search"`) != 1 {
		t.Fatal("重复记录进度或操作")
	}
	reopened := withDiagnostics(t, root)
	if _, err := reopened.Resume(); err != nil {
		t.Fatal(err)
	}
	if current := string(readActivity(t, path)); !strings.HasPrefix(current, data) || strings.Count(current, "app_start") != 2 {
		t.Fatal("重开覆盖了上个会话")
	}
}

func TestActivityRotationAndConcurrentWrites(t *testing.T) {
	root := t.TempDir()
	s := withDiagnostics(t, root)
	s.activity.limit = 1300
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	d := Dialogs{Library: s}
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Go(func() { d.RecordAction("Detail", "ok", int64(i)) })
	}
	wg.Wait()
	for _, name := range []string{activeLog, oldLog} {
		data := readActivity(t, filepath.Join(root, "logs", name))
		if int64(len(data)) > s.activity.limit || !bytes.Contains(data, []byte("Detail")) {
			t.Fatal(name, len(data))
		}
	}
}

func TestActivityNeverAppendsToForeignFiles(t *testing.T) {
	for _, mode := range []string{"symlink", "hardlink", "foreign", "rotated", "dir"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			logs := filepath.Join(root, "logs")
			source := t.TempDir()
			target := filepath.Join(source, activeLog)
			marker := []byte(`{"format":"ehv-1","private":"value"}`)
			if err := os.WriteFile(target, marker, 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "dir" {
				if err := os.Symlink(source, logs); err != nil {
					t.Skip(err)
				}
			} else if err := os.Mkdir(logs, 0700); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(logs, activeLog)
			switch mode {
			case "symlink":
				if err := os.Symlink(target, dest); err != nil {
					t.Skip(err)
				}
			case "hardlink":
				if err := os.Link(target, dest); err != nil {
					t.Skip(err)
				}
			case "foreign", "rotated":
				target, marker = dest, []byte("unrelated file")
				if mode == "rotated" {
					target = filepath.Join(logs, oldLog)
				}
				if err := os.WriteFile(target, marker, 0600); err != nil {
					t.Fatal(err)
				}
			}
			s := withDiagnostics(t, root)
			s.activity.limit = 250
			if _, err := s.Resume(); err != nil {
				t.Fatal(err)
			}
			d := Dialogs{Library: s, OpenFolder: func(string) error { t.Fatal("opened unsafe log dir"); return nil }}
			d.RecordAction("Search", "ok", 1)
			if d.RevealLogs() == nil {
				t.Fatal("日志写入失败后仍提示可用")
			}
			if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, marker) {
				t.Fatal("覆盖了其他文件", err)
			}
		})
	}
}

func TestActivityDisabledForKnownDownloadAndDamagedProfile(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "logs")
	s := withDiagnostics(t, root)
	if _, err := s.Configure(Setup{Mode: "create", Paths: Paths{Database: filepath.Join(root, "work.db"), Download: logs}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := withDiagnostics(t, root).Resume(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.settingsFile, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := withDiagnostics(t, root).Resume(); err == nil {
		t.Fatal("配置损坏")
	}
	if _, err := os.Stat(logs); !os.IsNotExist(err) {
		t.Fatal("日志进入下载源或配置损坏仍写日志", err)
	}
}
