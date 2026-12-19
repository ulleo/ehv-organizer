package library_test

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
)

func TestSourcePathsOutliveReadOnlyAndWorkingLibrarySwitches(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "gone", "1")
	if err := os.MkdirAll(source, 0700); err != nil {
		t.Fatal(err)
	}
	legacy := makeLegacy(t, root, "")
	other := makeLegacy(t, t.TempDir(), "")
	profile := filepath.Join(root, "desktop.yaml")
	s := library.NewDesktop(func() (string, error) { return other, nil }, profile)
	if _, err := s.Configure(library.Setup{Mode: "import", LegacyDatabase: legacy, Paths: library.Paths{Database: filepath.Join(root, "first.db")}}); err != nil {
		t.Fatal(err)
	}
	check := func(stage string) {
		t.Helper()
		for _, request := range []library.Setup{
			{Mode: "create", Paths: library.Paths{Database: filepath.Join(source, "new.db")}},
			{Mode: "create", Paths: library.Paths{Database: filepath.Join(root, "new.db"), Kavita: source}},
			{Mode: "import", LegacyDatabase: other, Paths: library.Paths{Database: filepath.Join(source, "work.db")}},
		} {
			if _, err := s.Configure(request); err == nil {
				t.Fatalf("%s 允许写入历史下载目录", stage)
			}
		}
		if entries, err := os.ReadDir(source); err != nil || len(entries) != 0 {
			t.Fatalf("%s 修改了下载目录", stage)
		}
	}
	if _, err := s.Open(); err != nil {
		t.Fatal(err)
	}
	check("切换只读库后")
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(root, "second.db")}}); err != nil {
		t.Fatal(err)
	}
	check("切换工作库后")
	s = library.NewDesktop(nil, profile)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	check("重启后")
}

func TestRefuseHardLinkedLibraryWithUpdatesUnderAnotherName(t *testing.T) {
	root := t.TempDir()
	legacy := makeLegacy(t, root, "")
	alias := filepath.Join(root, "alias.db")
	if err := os.Link(legacy, alias); err != nil {
		t.Skipf("无法建立硬链接: %v", err)
	}
	db, err := sql.Open("sqlite", legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA journal_mode=WAL;UPDATE manga SET packed_path='新件.cbz'"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(legacy + "-wal"); err != nil || info.Size() == 0 {
		t.Fatal("缺少已提交但尚未合并的 WAL")
	}
	s := library.NewDesktop(func() (string, error) { return alias, nil }, filepath.Join(root, "desktop.yaml"))
	if _, err := s.Open(); err == nil {
		t.Error("只读模式可能读取过期的旧包路径")
	}
	work := filepath.Join(root, "work.db")
	if _, err := s.Configure(library.Setup{Mode: "import", LegacyDatabase: alias, Paths: library.Paths{Database: work}}); err == nil {
		t.Error("通过硬链接导入了不完整的快照")
	}
	for _, path := range []string{work, work + ".backup"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("不应创建 %s", path)
		}
	}
}

func TestResolveParentAfterSymlinkInLegacyPaths(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Chdir(root)
	legacy := makeLegacy(t, root, "")
	source := filepath.Join(root, "branch", "src")
	other := filepath.Join(root, "branch", "other")
	for _, dir := range []string{source, other} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(root, "alias")); err != nil {
		t.Skipf("无法创建目录符号链接：%v", err)
	}
	s := desktop(t, root)
	for _, prefix := range []string{root + "/", "~/", ""} {
		cfg := filepath.Join(root, "old.yaml")
		if err := os.WriteFile(cfg, []byte("paths:\n  database: "+legacy+"\n  ehviewer_download: "+prefix+"alias/../src\n"), 0600); err != nil {
			t.Fatal(err)
		}
		setup, err := s.Preview(cfg)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := filepath.EvalSymlinks(source)
		if err != nil || setup.Paths.Download != expected {
			t.Errorf("目录解析=%q，期望 %q", setup.Paths.Download, expected)
		}
		setup.Paths.Database = filepath.Join(source, "new.db")
		if _, err := s.Configure(setup); err == nil {
			t.Error("导入写入了下载源")
		}
		if entries, err := os.ReadDir(source); err != nil || len(entries) != 0 {
			t.Fatal("保护源目录前已写入备份或工作库")
		}
	}
}

func TestBackupCannotBeOpenedForWriting(t *testing.T) {
	root := t.TempDir()
	s := desktop(t, root)
	first := filepath.Join(root, "first.db")
	second := filepath.Join(root, "second.db")
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: first}}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Configure(library.Setup{Mode: "import", LegacyDatabase: first, Paths: library.Paths{Database: second}})
	if err != nil {
		t.Fatal(err)
	}
	backup := second + ".backup"
	if page, err := s.Configure(library.Setup{Mode: "open", Paths: library.Paths{Database: backup}}); err == nil || page != nil {
		t.Fatal("直接把备份当成工作库")
	}
	reader := library.New(func() (string, error) { return backup, nil })
	if page, err := reader.Open(); err != nil || page.Writable {
		t.Fatalf("备份只读打开：%+v %v", page, err)
	}
}

func TestSavingPathsDoesNotRebindReplacedDatabase(t *testing.T) {
	root := t.TempDir()
	s := desktop(t, root)
	a, b := filepath.Join(root, "a.db"), filepath.Join(root, "b.db")
	for _, path := range []string{b, a} {
		if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: path}}); err != nil {
			t.Fatal(err)
		}
	}
	settings := s.Settings()
	if err := os.Rename(a, filepath.Join(root, "saved.db")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(b, a); err != nil {
		t.Fatal(err)
	}
	settings.Kavita = filepath.Join(root, "new-library")
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: settings}); err == nil {
		t.Error("替换工作库后保存设置未被拒绝")
	}
	if s.Settings().Kavita != "" {
		t.Error("保存失败后设置发生变化")
	}
	err := library.Write(s, func(tx *sql.Tx, _ library.Paths) error {
		_, err := tx.Exec("INSERT INTO config VALUES ('changed','','2026-01-01')")
		return err
	})
	if err == nil {
		t.Fatal("保存设置绕过了工作库身份检查")
	}
}

func TestNewDatabaseChooserOnlySelectsExistingDirectory(t *testing.T) {
	root := t.TempDir()
	files := library.Dialogs{Pick: func(kind string) (string, error) {
		if kind != "directory" {
			return "", os.ErrInvalid
		}
		return root, nil
	}}
	name, err := files.Select("new")
	if err != nil || name != filepath.Join(root, "workspace.db") {
		t.Fatalf("未选用已有目录并建议工作库文件名: %s %v", name, err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal("未提交前产生了文件")
	}
}

func TestProtectOriginalDirectoryEvenIfAliasMoves(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "downloads")
	alias := filepath.Join(root, "alias")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, alias); err != nil {
		t.Skipf("无法创建符号链接：%v", err)
	}
	s := desktop(t, root)
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(root, "work.db"), Download: alias}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(alias, filepath.Join(root, "old-alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(alias, 0700); err != nil {
		t.Fatal(err)
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(source, "new.db")}}); err == nil {
		t.Fatal("符号链接变动后允许写入原下载目录")
	}
}

func galleryLink(t *testing.T, gallery, alias string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/D", "/C", "mklink", "/J", alias, gallery).CombinedOutput(); err != nil {
			t.Fatalf("创建目录联接：%s %v", out, err)
		}
	} else if err := os.Symlink(gallery, alias); err != nil {
		t.Skipf("无法创建目录符号链接：%v", err)
	}
}

func TestNewDownloadLinkStopsLogWrites(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "logs")
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: t.TempDir()}
	s := library.NewDesktop(nil, filepath.Join(root, "desktop.yaml"))
	library.EnableDiagnostics(s)
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: p}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logs, "activity.jsonl")
	before := readBytes(t, path)
	galleryLink(t, logs, filepath.Join(p.Download, "1-book"))
	d := library.Dialogs{Library: s}
	d.RecordAction("Tree", "ok", 1)
	if _, err := s.StartScan(); err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if got := readBytes(t, path); string(got) != string(before) {
		t.Fatal("日志目录成为下载源后仍有写入")
	}
}

func TestLogRechecksOriginalDownloadRootAfterSwitch(t *testing.T) {
	root, original := t.TempDir(), t.TempDir()
	alias := filepath.Join(root, "downloads")
	galleryLink(t, original, alias)
	profile := filepath.Join(root, "desktop.yaml")
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: alias}
	s := library.NewDesktop(nil, profile)
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: p}); err != nil {
		t.Fatal(err)
	}
	p.Download = t.TempDir()
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(alias, filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
	s = library.NewDesktop(nil, profile)
	library.EnableDiagnostics(s)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(root, "logs")
	path := filepath.Join(logs, "activity.jsonl")
	before := readBytes(t, path)
	galleryLink(t, logs, filepath.Join(original, "1-unscanned"))
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if got := readBytes(t, path); string(got) != string(before) {
		t.Fatal("历史下载源原址新增日志链接后仍有写入")
	}
}

func TestProtectUnscannedDownloadAliases(t *testing.T) {
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "download")}
	gallery := filepath.Join(root, "physical", "1-book")
	for _, dir := range []string{p.Download, gallery} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	galleryLink(t, gallery, filepath.Join(p.Download, "1-book"))
	p.Kavita = gallery
	if _, err := desktop(t, root).Configure(library.Setup{Mode: "create", Paths: p}); err == nil {
		t.Fatal("首次配置允许把未扫描的下载目录设为书库")
	}
	p.Kavita = ""
	s := scanLibrary(t, p)
	for _, dest := range []string{gallery, filepath.Join(gallery, "cbz"), filepath.Dir(gallery)} {
		p.Kavita = dest
		if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err == nil {
			t.Errorf("未扫描时允许将源目录或上下级设为书库：%s", dest)
		}
	}
}

func TestRetainOverriddenLegacySourcesAfterRestart(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	legacy := makeLegacy(t, root, "")
	config := filepath.Join(root, "legacy.yaml")
	if err := os.WriteFile(config, []byte("paths:\n  database: legacy.db\n  new_download: original\n  ehviewer_database: original.db\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gallery := filepath.Join(root, "original", "2-unindexed")
	if err := os.MkdirAll(gallery, 0700); err != nil {
		t.Fatal(err)
	}
	s := desktop(t, root)
	req, err := s.Preview(config)
	if err != nil || req.LegacyDatabase != legacy {
		t.Fatalf("预览：%+v %v", req, err)
	}
	req.Paths.Database = filepath.Join(root, "work.db")
	req.Paths.Download = filepath.Join(root, "new")
	req.Paths.Export = filepath.Join(root, "new.db")
	if _, err := s.Configure(req); err != nil {
		t.Fatal(err)
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	p := s.Settings()
	for _, path := range []string{gallery, filepath.Join(root, "original.db")} {
		p.Kavita = path
		if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err == nil {
			t.Errorf("导入时改选的旧源在重启后未保护：%s", path)
		}
	}
}

func TestProtectNewGalleryBeforeChangingDownloads(t *testing.T) {
	root := t.TempDir()
	download := filepath.Join(root, "downloads")
	gallery := filepath.Join(root, "physical")
	for _, dir := range []string{download, gallery} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	s := desktop(t, root)
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: download}
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: p}); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(download, "1-book")
	galleryLink(t, gallery, alias)
	next := library.Paths{Database: filepath.Join(gallery, "new.db"), Download: filepath.Join(root, "next")}
	if _, err := desktop(t, root).Configure(library.Setup{Mode: "create", Paths: next}); err == nil {
		t.Fatal("换库前未检查上一个下载根新增的漫画链接")
	}
	if entries, err := os.ReadDir(gallery); err != nil || len(entries) != 0 {
		t.Fatal("换库校验前已写入源目录")
	}
	next.Database = filepath.Join(root, "next.db")
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: next}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(alias, filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
	next.Kavita = gallery
	if _, err := desktop(t, root).Configure(library.Setup{Mode: "open", Paths: next}); err == nil {
		t.Fatal("未保留漫画链接原来的物理位置")
	}
}

func TestOldProfileProtectsNewLinksUnderHistoricalDownloads(t *testing.T) {
	root := t.TempDir()
	old, active, gallery := filepath.Join(root, "old"), filepath.Join(root, "active"), filepath.Join(root, "physical")
	for _, dir := range []string{old, active, gallery} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	galleryLink(t, gallery, filepath.Join(old, "1-book"))
	work := filepath.Join(root, "work.db")
	scanLibrary(t, library.Paths{Database: work, Download: active})
	yaml := "desktop: true\npaths:\n  database: " + work + "\n  ehviewer_download: " + active + "\nprotected_sources:\n  - " + old + "\n  - " + active + "\n"
	if err := os.WriteFile(filepath.Join(root, "profile", "desktop.yaml"), []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	s := desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	p := s.Settings()
	p.Kavita = gallery
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err == nil {
		t.Fatal("允许写入旧配置所含历史下载源的新增漫画目录")
	}
}

func TestResumeDoesNotTreatIndividualGalleriesAsDownloadRoots(t *testing.T) {
	for _, mode := range []string{"import", "link", "old-profile-import", "old-profile-link", "old-profile-parent-link", "old-profile-parent-import"} {
		t.Run(mode, func(t *testing.T) {
			root, download := t.TempDir(), t.TempDir()
			gallery := filepath.Join(root, "gone", "1")
			if err := os.MkdirAll(gallery, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "missing"), filepath.Join(gallery, "1.jpg")); err != nil {
				t.Skip(err)
			}
			p := library.Paths{Database: filepath.Join(root, "work.db"), Download: download}
			history := gallery
			if strings.HasPrefix(mode, "old-profile-parent-") {
				// A saved path can itself have an aliased ancestor (e.g. /var on macOS).
				alias := filepath.Join(root, "alias")
				galleryLink(t, filepath.Dir(gallery), alias)
				history = filepath.Join(alias, filepath.Base(gallery))
			}
			if strings.HasSuffix(mode, "import") {
				s := desktop(t, root)
				if _, err := s.Configure(library.Setup{Mode: "import", LegacyDatabase: makeLegacy(t, root, ""), Paths: p}); err != nil {
					t.Fatal(err)
				}
			} else {
				link := filepath.Join(download, "1-book")
				galleryLink(t, gallery, link)
				scanLibrary(t, p)
				history += "\n  - " + link
			}
			if strings.HasPrefix(mode, "old-profile-") {
				yaml := "desktop: true\npaths:\n  database: " + p.Database + "\n  ehviewer_download: " + download +
					"\nprotected_downloads:\n  - " + download + "\n  - " + filepath.Join(root, "moved") +
					"\nprotected_sources:\n  - " + download + "\n  - " + history + "\n"
				if err := os.WriteFile(filepath.Join(root, "profile", "desktop.yaml"), []byte(yaml), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s := desktop(t, root)
			if _, err := s.Resume(); err != nil {
				t.Fatalf("漫画内失效的图片链接不应阻止重开：%v", err)
			}
			p.Kavita = gallery
			if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err == nil {
				t.Fatal("漫画目录仍然必须只读")
			}
		})
	}
}

func TestScanPersistsPhysicalRootFromEarlierProfile(t *testing.T) {
	root, original, active := t.TempDir(), t.TempDir(), t.TempDir()
	alias := filepath.Join(root, "alias")
	galleryLink(t, original, alias)
	work := filepath.Join(root, "work.db")
	scanLibrary(t, library.Paths{Database: work, Download: active})
	// Earlier releases kept the physical directory only in protected_sources.
	yaml := "desktop: true\npaths:\n  database: " + work + "\n  ehviewer_download: " + active +
		"\nprotected_downloads:\n  - " + active + "\n  - " + alias +
		"\nprotected_sources:\n  - " + active + "\n  - " + alias + "\n  - " + original + "\n"
	profile := filepath.Join(root, "profile", "desktop.yaml")
	if err := os.WriteFile(profile, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	s := desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	if result := scan(t, s); result.Status != "completed" {
		t.Fatal(result)
	}
	if string(readBytes(t, profile)) == yaml {
		t.Fatal("没有新漫画时仍需补全旧配置的下载根")
	}
	if err := os.Rename(alias, filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
	p := s.Settings()
	p.Kavita = t.TempDir()
	galleryLink(t, p.Kavita, filepath.Join(original, "1-new"))
	for _, stage := range []string{"扫描后", "升级前别名已移走"} {
		if stage == "升级前别名已移走" {
			if err := os.WriteFile(profile, []byte(yaml), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s = desktop(t, root)
		if _, err := s.Resume(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err == nil {
			t.Fatalf("%s未保护旧配置中的物理下载根", stage)
		}
	}
}

func TestOfflineHistoricalRootSurvivesProfileSave(t *testing.T) {
	root, download := t.TempDir(), t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: download}
	scanLibrary(t, p)
	missing := filepath.Join(root, "unmounted")
	other := filepath.Join(root, "export.db")
	yaml := "desktop: true\npaths:\n  database: " + p.Database + "\n  ehviewer_download: " + download +
		"\nprotected_downloads:\n  - " + download + "\n  - " + filepath.Join(root, "moved") +
		"\nprotected_sources:\n  - " + download + "\n  - " + missing + "\n  - " + other + "\n"
	profile := filepath.Join(root, "profile", "desktop.yaml")
	if err := os.WriteFile(profile, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	s := library.NewDesktop(nil, profile)
	library.EnableDiagnostics(s)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(missing, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, nil, 0600); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(root, "profile", "logs")
	path := filepath.Join(logs, "activity.jsonl")
	before := readBytes(t, path)
	galleryLink(t, logs, filepath.Join(missing, "1-book"))
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if string(readBytes(t, path)) != string(before) {
		t.Error("外置盘重新挂载后仍写入已变成下载源的日志目录")
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	p.Kavita = logs
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err == nil {
		t.Fatal("保存设置后遗失了当时离线的历史下载根")
	}
}

func retainedPackFile(t *testing.T, dir, ext string, issue error) string {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if filepath.Ext(file.Name()) == ext && strings.Contains(issue.Error(), file.Name()) {
			return file.Name()
		}
	}
	t.Fatalf("未保留并提示受保护的 %s 文件：%v", ext, issue)
	return ""
}

func TestPackDoesNotCleanDirectoryMovedIntoDownload(t *testing.T) {
	for _, stage := range []string{"sync", "rollback"} {
		t.Run(stage, func(t *testing.T) {
			s, p := packSetup(t)
			old := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
			editPack(t, s, "UPDATE manga SET packed_path=?", ordinary)
			from, to := filepath.Join(p.Kavita, "Artist"), filepath.Join(p.Download, "1-new")
			var moveErr error
			move := func() error {
				moveErr = os.Rename(from, to)
				if moveErr != nil {
					return moveErr
				}
				return os.Mkdir(from, 0700)
			}
			disk := library.PackStorage{}
			if stage == "sync" {
				disk.Sync = func(f *os.File) error {
					if err := move(); err != nil {
						return err
					}
					return f.Sync()
				}
			} else {
				disk.Commit = func(tx *sql.Tx) error {
					if err := move(); err != nil {
						return err
					}
					return errors.New("模拟提交失败")
				}
			}
			_, err := packWith(t, s, disk)
			if err == nil {
				t.Fatal("目录已被移进下载源仍报告成功")
			}
			// Windows may refuse to move an open directory. Let the write
			// unwind before checking that it left only the original archive.
			if moveErr != nil {
				if runtime.GOOS != "windows" || !errors.Is(err, moveErr) {
					t.Fatal(err)
				}
				files, readErr := os.ReadDir(from)
				if readErr != nil || len(files) != 1 || string(readBytes(t, filepath.Join(p.Kavita, ordinary))) != string(old) {
					t.Fatalf("系统拒绝移动目录后未恢复原包：%v %v", files, readErr)
				}
				return
			}
			tmp := retainedPackFile(t, to, ".tmp", err)
			if stage == "rollback" {
				backup := retainedPackFile(t, to, ".bak", err)
				if string(readBytes(t, filepath.Join(to, backup))) != string(old) {
					t.Fatalf("移动后修改了备份：%v", err)
				}
				if string(readBytes(t, filepath.Join(to, filepath.Base(ordinary)))) != string(readBytes(t, filepath.Join(to, tmp))) {
					t.Fatal("移动后修改了已发布文件")
				}
			}
		})
	}
}

func TestPackRechecksHistoricalDownloadLinks(t *testing.T) {
	for _, stage := range []string{"发布前", "提交后", "回滚前"} {
		t.Run(stage, func(t *testing.T) {
			s, p := packSetup(t)
			history := t.TempDir()
			for _, root := range []string{history, p.Download} {
				p.Download = root
				if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
					t.Fatal(err)
				}
			}
			s = desktop(t, filepath.Dir(p.Database))
			if _, err := s.Resume(); err != nil {
				t.Fatal(err)
			}
			prior := "Old/old.cbz"
			if stage == "回滚前" {
				prior = ordinary
			}
			old := priorCBZ(t, p.Kavita, prior, "ehv:42")
			editPack(t, s, "UPDATE manga SET packed_path=?", prior)
			link := filepath.Join(history, "1-unscanned")
			disk := library.PackStorage{}
			if stage == "发布前" {
				disk.Sync = func(file *os.File) error {
					galleryLink(t, filepath.Join(p.Kavita, "Artist"), link)
					return file.Sync()
				}
			} else if stage == "回滚前" {
				disk.Commit = func(tx *sql.Tx) error {
					galleryLink(t, filepath.Join(p.Kavita, "Artist"), link)
					return errors.New("模拟提交失败")
				}
			} else {
				disk.Commit = func(tx *sql.Tx) error {
					if err := tx.Commit(); err != nil {
						return err
					}
					galleryLink(t, filepath.Join(p.Kavita, "Old"), link)
					return nil
				}
			}
			_, err := packWith(t, s, disk)
			if err == nil {
				t.Fatalf("%s历史下载目录新增链接，仍报告打包成功", stage)
			}
			if stage == "发布前" {
				if _, err := os.Stat(filepath.Join(p.Kavita, ordinary)); !os.IsNotExist(err) {
					t.Fatal("已将新包发布到历史下载源")
				}
			}
			if stage != "提交后" {
				retainedPackFile(t, link, ".tmp", err)
				if stage == "回滚前" {
					backup := retainedPackFile(t, link, ".bak", err)
					prior = filepath.Join("Artist", backup)
				}
			}
			if got := readBytes(t, filepath.Join(p.Kavita, prior)); string(got) != string(old) {
				t.Fatal("历史下载源中的旧包已被修改")
			}
		})
	}
}
