//go:build acceptance

// Run via test_switch.py so the desktop service only gets synthetic data.
package acceptance_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func desktop(t *testing.T) *library.Service {
	t.Helper()
	dir, err := os.UserConfigDir()
	check(t, err)
	root, err := os.Getwd()
	check(t, err)
	rel, err := filepath.Rel(filepath.Dir(root), dir)
	if err != nil || !filepath.IsLocal(rel) || filepath.Base(root) != "desktop" {
		t.Fatal("需要隔离的临时用户配置目录")
	}
	service := library.NewDesktop(func() (string, error) { return filepath.Abs("organizer.db") }, filepath.Join(dir, "EHV Organizer", "desktop.yaml"))
	t.Cleanup(func() {
		if err := service.ServiceShutdown(); err != nil {
			t.Error(err)
		}
	})
	return service
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestImport(t *testing.T) {
	s := desktop(t)
	page, err := s.Open()
	check(t, err)
	if page.Writable || page.Total != 8 {
		t.Fatal("未能只读浏览 8 本旧作")
	}
	path, err := filepath.Abs("config.yaml")
	check(t, err)
	req, err := s.Preview(path)
	check(t, err)
	req.Paths.Database = "work.db"
	req.Paths.Kavita = "work-library"
	imported, err := s.Configure(req)
	check(t, err)
	if !imported.Writable || imported.Stats != page.Stats || imported.Stats.Packed != 6 {
		t.Fatalf("导入后状态 %+v", imported.Stats)
	}
}

func complete(t *testing.T, s *library.Service, start func() (string, error)) *tasks.Result {
	t.Helper()
	id, err := start()
	check(t, err)
	deadline := time.Now().Add(45 * time.Second)
	for {
		p, err := s.TaskProgress(id)
		check(t, err)
		if p.Status == "completed" && p.Result != nil {
			return p.Result
		}
		if p.Status != "running" || time.Now().After(deadline) {
			t.Fatalf("任务没有完成 %+v", p)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOrganize(t *testing.T) {
	s := desktop(t)
	page, err := s.Resume()
	check(t, err)
	if page == nil || !page.Writable || page.Name != "work.db" {
		t.Fatal("重启未打开工作库")
	}
	filtered, err := s.Search(1, "%_", "packed")
	check(t, err)
	d, err := s.Detail("ehv:101")
	check(t, err)
	if filtered.Total != 6 || len(d.Tags) != 8 {
		t.Fatal("旧库列表或详情不符")
	}
	scan := complete(t, s, s.StartScan)
	if scan.Total != 7 || scan.Removed != 0 || scan.StalePacked != 0 || scan.RestoredPacked != 0 || len(scan.Errors) > 0 {
		t.Fatalf("复扫 %+v", scan)
	}
	pack := func(success, skipped int) {
		t.Helper()
		r := complete(t, s, s.StartPackAll)
		if r.Success != success || r.Skipped != skipped || r.Failed != 0 {
			t.Fatalf("全库打包 %+v", r)
		}
	}
	pack(1, 6)
	_, err = s.SaveManga("ehv:108", library.MangaEdit{
		FinalTitle: new("新整理"), Notes: new("手记 & <补遗>"),
		Tags: []library.TagKey{{Namespace: "artist", Name: "alpha"}},
	})
	check(t, err)
	check(t, s.MoveManga("ehv:108", library.MangaMove{TargetFolder: new("作者")}))
	check(t, s.AddSeriesMembers(42, []library.SeriesEdit{{GID: "ehv:108", Chapter: new("5-6")}}))
	pack(1, 7)
	missing, err := s.SaveManga("ehv:105", library.MangaEdit{FinalTitle: new("缺源重建")})
	check(t, err)
	if missing.Status != "organized" || missing.SourceExists || missing.PackedPath != "作者/整理105.cbz" {
		t.Fatal("旧件引用丢失")
	}
	rebuilt, err := s.Pack("ehv:105")
	check(t, err)
	if !rebuilt.Rebuild {
		t.Fatal("缺源未重建")
	}
	pack(0, 8)
}
