package acceptance_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ulleo/ehv-organizer/internal/library"
	"github.com/ulleo/ehv-organizer/internal/tasks"
)

func TestSwitchAndRestore(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	for _, key := range []string{"HOME", "APPDATA", "USERPROFILE", "LOCALAPPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, home)
	}
	config, err := os.UserConfigDir()
	check(t, err)
	if rel, err := filepath.Rel(home, config); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("需要隔离的临时用户配置目录")
	}
	root := filepath.Join(home, "sample")
	check(t, os.Mkdir(root, 0700))
	seed(t, root)
	legacy := filepath.Join(root, "organizer.db")
	work := filepath.Join(root, "work.db")
	shelf := filepath.Join(root, "work-library")
	profile := filepath.Join(config, "EHV Organizer", "desktop.yaml")
	open := func() *library.Service {
		return library.NewDesktop(func() (string, error) { return legacy, nil }, profile)
	}
	original := records(t, root, legacy)
	pristine := hashes(t, root)
	before := filepath.Join(home, "before")
	snapshot(t, before, filepath.Join(root, "config.yaml"), legacy, filepath.Join(root, "library"))
	checkLibrary(t, filepath.Join(before, "library"), original, true)
	check(t, os.CopyFS(shelf, os.DirFS(filepath.Join(root, "library"))))
	importLegacy(t, open(), root)
	if !reflect.DeepEqual(records(t, root, work), original) || !bytes.Equal(read(t, work+".backup"), read(t, legacy)) {
		t.Fatal("导入改变了旧库的记录、源与目标对应关系或备份")
	}
	launch := os.Getenv("EHV_TEST_LAUNCH") == "1"
	if launch {
		launchDesktop(t, home)
	}
	organize(t, open(), root)
	if launch {
		launchDesktop(t, home)
		checkLaunches(t, home)
	}
	reopened := open()
	resumeWork(t, reopened, root)
	shutdown(t, reopened)

	var expected tables
	check(t, json.Unmarshal(read(t, "testdata/expected.json"), &expected))
	actual := records(t, root, work)
	for name, rows := range expected {
		if !reflect.DeepEqual(rows, actual[name]) {
			t.Fatalf("%s 与旧版结果不一致: %v", name, actual[name])
		}
	}
	checkLibrary(t, shelf, actual, false)

	// Both writers have stopped. Preserve the new set, then restore only the
	// legacy files. Neither step replaces the downloads or the export database.
	after := filepath.Join(home, "after")
	snapshot(t, after, profile, work, shelf)
	checkLibrary(t, filepath.Join(after, "work-library"), expected, false)
	retire(t, filepath.Join(home, "retired"), profile, work, shelf)
	pristine["work.db.backup"] = pristine["organizer.db"]
	if !maps.Equal(hashes(t, root), pristine) {
		t.Fatal("导入或整理改变了原配置、源目录、导出库或旧书库")
	}
	retire(t, filepath.Join(home, "previous"), filepath.Join(root, "config.yaml"), legacy, filepath.Join(root, "library"))
	check(t, os.CopyFS(root, os.DirFS(before)))
	if !reflect.DeepEqual(records(t, root, legacy), original) || !maps.Equal(pristine, hashes(t, root)) {
		t.Fatal("原书库恢复不完整")
	}
	checkLibrary(t, filepath.Join(root, "library"), original, true)
	restored := open()
	defer shutdown(t, restored)
	page, err := restored.Open()
	check(t, err)
	if page.Writable || page.Stats.Packed != 6 {
		t.Fatal("恢复后的旧库不是 6 本已入库的只读库")
	}
}

// The synthetic fixture is always closed before it is copied.
func snapshot(t *testing.T, dest, config, database, libraryDir string) {
	check(t, os.Mkdir(dest, 0700))
	for _, path := range []string{config, database} {
		copy := filepath.Join(dest, filepath.Base(path))
		check(t, os.WriteFile(copy, read(t, path), 0600))
		if !bytes.Equal(read(t, path), read(t, copy)) {
			t.Fatal("配置或数据库副本与原件不一致")
		}
	}
	shelf := filepath.Join(dest, filepath.Base(libraryDir))
	check(t, os.CopyFS(shelf, os.DirFS(libraryDir)))
	if !maps.Equal(hashes(t, shelf), hashes(t, libraryDir)) {
		t.Fatal("书库副本与原件不一致")
	}
}

func retire(t *testing.T, dest string, paths ...string) {
	check(t, os.Mkdir(dest, 0700))
	for _, path := range paths {
		check(t, os.Rename(path, filepath.Join(dest, filepath.Base(path))))
	}
}

func shutdown(t *testing.T, s *library.Service) {
	check(t, s.ServiceShutdown())
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func importLegacy(t *testing.T, s *library.Service, root string) {
	defer shutdown(t, s)
	page, err := s.Open()
	check(t, err)
	if page.Writable || page.Total != 8 {
		t.Fatal("未能只读浏览 8 本旧作")
	}
	path := filepath.Join(root, "config.yaml")
	req, err := s.Preview(path)
	check(t, err)
	req.Paths.Database = filepath.Join(root, "work.db")
	req.Paths.Kavita = filepath.Join(root, "work-library")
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

func resumeWork(t *testing.T, s *library.Service, root string) {
	t.Helper()
	page, err := s.Resume()
	check(t, err)
	paths := s.Settings()
	if page == nil || !page.Writable || page.Name != "work.db" || paths.Kavita != filepath.Join(root, "work-library") || paths.Database != filepath.Join(root, "work.db") {
		t.Fatal("重启未打开工作库")
	}
}

func organize(t *testing.T, s *library.Service, root string) {
	defer shutdown(t, s)
	resumeWork(t, s, root)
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
