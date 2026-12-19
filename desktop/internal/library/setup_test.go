package library_test

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

func desktop(t *testing.T, root string) *library.Service {
	t.Helper()
	return library.NewDesktop(nil, filepath.Join(root, "profile", "desktop.yaml"))
}

func TestCreateWorkingDatabase(t *testing.T) {
	root := t.TempDir()
	s := desktop(t, root)
	setup := library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(root, "新 #1%.db")}}
	page, err := s.Configure(setup)
	if err != nil || !page.Writable || page.Total != 0 {
		t.Fatalf("空库首页 = %+v %v", page, err)
	}
	before, err := os.ReadFile(setup.Paths.Database)
	if err != nil || len(before) == 0 {
		t.Fatal("未创建数据库")
	}
	if _, err := s.Configure(setup); err == nil {
		t.Fatal("覆盖了已有数据库")
	}
}

func TestSaveAndReopenWorkingDatabase(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Chdir(root)
	s := desktop(t, root)
	setup := library.Setup{Mode: "create", Paths: library.Paths{Database: "relative.db", Download: "~/download", Export: "~/export.db"}}
	if _, err := s.Configure(setup); err != nil {
		t.Fatal(err)
	}
	p := s.Settings()
	if p.Database != filepath.Join(root, "relative.db") || p.Download != filepath.Join(root, "download") || p.Export != filepath.Join(root, "export.db") || p.Kavita != "" {
		t.Fatalf("保存后路径错误: %+v", p)
	}
	p.Kavita = filepath.Join(root, "书库")
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	s = desktop(t, root)
	page, err := s.Resume()
	if err != nil || page == nil || !page.Writable || s.Settings() != p {
		t.Fatalf("重启: %+v %+v %v", page, s.Settings(), err)
	}
	s = desktop(t, t.TempDir())
	page, err = s.Configure(library.Setup{Mode: "open", Paths: p})
	if err != nil || !page.Writable {
		t.Fatalf("重新打开: %+v %v", page, err)
	}
	legacy := database(t, schema)
	if _, err := s.Configure(library.Setup{Mode: "open", Paths: library.Paths{Database: legacy}}); err == nil {
		t.Fatal("允许直接写入旧库")
	}
	if _, err := os.Stat(p.Kavita); !os.IsNotExist(err) {
		t.Fatal("配置时不应在书库落盘")
	}
}

func TestProtectDownloadsAndExportBeforeAnyWrite(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "download")
	export := filepath.Join(root, "export.db")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(src, alias); err != nil {
		alias = src
	}
	other := filepath.Join(root, "work.db")
	for _, tc := range []struct{ db, lib, profile string }{
		{other, src, root}, {other, root, root}, {other, filepath.Join(alias, "new"), root},
		{other, filepath.Join(root, "DOWNLOAD", "new"), root},
		{filepath.Join(alias, "work.db"), "", root}, {other, "", alias},
		{export, "", root}, {other, export, root},
	} {
		p := library.Paths{Database: tc.db, Download: src, Kavita: tc.lib, Export: export}
		if _, err := desktop(t, tc.profile).Configure(library.Setup{Mode: "create", Paths: p}); err == nil {
			t.Errorf("未保护源目录: %+v", tc)
		}
		if _, err := os.Stat(tc.db); !os.IsNotExist(err) {
			t.Fatalf("拒绝前已落盘: %s", tc.db)
		}
	}
	files, err := os.ReadDir(src)
	if err != nil || len(files) != 0 {
		t.Fatal("下载目录发生变化")
	}
}

func makeLegacy(t *testing.T, root, sqlScript string) string {
	t.Helper()
	legacy := filepath.Join(root, "legacy.db")
	s := desktop(t, t.TempDir())
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: legacy}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		PRAGMA application_id=0;
		INSERT INTO manga (gid,title,source_path,packed_path,notes,status,created_at,updated_at)
		VALUES ('ehv:1','原题','/gone/1','作者/原件.cbz','手工','packed','2026-01-01','2026-01-01');
		INSERT INTO series VALUES (42,'四季','说明','作者','2026-01-01');
		INSERT INTO manga_series VALUES ('ehv:1',42,'2-3',7);
		INSERT INTO tag_definitions VALUES (7,'group','circle','社团','user','2026-01-01','2026-01-01');
		INSERT INTO tags VALUES (9,'ehv:1',7,'manual','2026-01-01');` + sqlScript); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE manga SET source_path=?", filepath.Join(root, "gone", "1")); err != nil {
		t.Fatal(err)
	}
	return legacy
}

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPreviewLegacyRequestDelay(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	s := desktop(t, root)
	cfg := filepath.Join(root, "legacy.yaml")
	for _, tc := range []struct {
		value string
		want  float64
	}{
		{"2.25", 2.25}, {"0", 0}, {"'0'", 0}, {"''", 1.5}, {"", 1.5},
		{"'oops'", -1}, {"'NaN'", -1}, {"'Inf'", -1}, {"'-1'", -1},
	} {
		if err := os.WriteFile(cfg, []byte("exhentai:\n  delay: "+tc.value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		setup, err := s.Preview(cfg)
		if tc.want < 0 {
			if err == nil {
				t.Errorf("接受了无效请求延迟 %q", tc.value)
			}
		} else if err != nil || setup.Paths.Network.Delay != tc.want {
			t.Errorf("旧版请求延迟 %q = %v, %v，期望 %v", tc.value, setup.Paths.Network.Delay, err, tc.want)
		}
	}
}

func TestImportLegacyYAMLFromVerifiedBackup(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Chdir(root)
	legacy := makeLegacy(t, root, "")
	before := readBytes(t, legacy)
	cfg := filepath.Join(root, "profile-legacy.yaml")
	yml := `paths:
  database: legacy.db
  new_download: "~/downloads"
  ehviewer_download: ""
  ehviewer_database: "~/export.db"
  kavita_library: "library"
  translations: "translations.json"
  cookie: "~/cookie.txt"
exhentai:
  cookie: "fixture-cookie"
  proxy: "http://localhost:9000"
  delay: '2.25'
`
	if err := os.WriteFile(cfg, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	s := desktop(t, root)
	setup, err := s.Preview(cfg)
	if err != nil || setup.LegacyDatabase != legacy || setup.Paths.Database != "" {
		t.Fatalf("预览=%+v %v", setup, err)
	}
	work := filepath.Join(root, "work.db")
	setup.Paths.Database = work
	page, err := s.Configure(setup)
	if err != nil || !page.Writable || page.Total != 1 {
		t.Fatalf("导入: %+v %v", page, err)
	}
	if !bytes.Equal(before, readBytes(t, legacy)) || !bytes.Equal(before, readBytes(t, work+".backup")) || string(readBytes(t, cfg)) != yml {
		t.Fatal("导入改动旧库、配置或备份")
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	p := s.Settings()
	if p.Download != filepath.Join(root, "downloads") || p.Database != work || p.Kavita != filepath.Join(root, "library") || p.Export != filepath.Join(root, "export.db") || p.CookieFile != filepath.Join(root, "cookie.txt") || p.Translations != filepath.Join(root, "translations.json") || p.Network.Cookie != "fixture-cookie" || p.Network.Proxy != "http://localhost:9000" || p.Network.Delay != 2.25 {
		t.Fatalf("配置不匹配: %+v", p)
	}
	db, err := sql.Open("sqlite", work)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var record string
	err = db.QueryRow(`SELECT gid||'|'||source_path||'|'||packed_path||'|'||notes||'|'||series_id||'|'||chapter||'|'||sort_order||'|'||origin FROM manga JOIN manga_series ON gid=manga_series.manga_gid JOIN tags ON tags.manga_gid=gid`).Scan(&record)
	want := strings.Join([]string{"ehv:1", filepath.Join(root, "gone", "1"), "作者/原件.cbz", "手工", "42", "2-3", "7", "manual"}, "|")
	if err != nil || record != want {
		t.Fatalf("关联记录=%s %v", record, err)
	}
}

func TestUpgradeOnlyWorkingCopy(t *testing.T) {
	for _, tc := range []struct {
		name, changes string
		special       int
		orphan        string
	}{
		{"历史特典字段及内联唯一约束", `
			ALTER TABLE manga DROP COLUMN is_special;
			ALTER TABLE series RENAME TO old;
			CREATE TABLE series(id INTEGER PRIMARY KEY,name VARCHAR(256) NOT NULL UNIQUE,description TEXT,target_folder TEXT,created_at DATETIME);
			INSERT INTO series SELECT * FROM old;
			DROP TABLE old;
			`, 0, "packed"},
		{"孤立特典和具名唯一索引", `
			CREATE UNIQUE INDEX global_name ON series(name);
			UPDATE manga SET is_special=1;
			`, 1, "organized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			legacy := makeLegacy(t, root, `
				INSERT INTO manga (gid,title,source_path,packed_path,notes,status,is_special,created_at,updated_at)
				VALUES ('ehv:2','无系列','','唯一.cbz','手工','packed',0,'2026-01-01','2026-01-01');
				PRAGMA legacy_alter_table=ON;`+tc.changes+`
				CREATE INDEX keep_folder ON series(target_folder);
				CREATE TRIGGER keep_trigger AFTER INSERT ON series BEGIN SELECT 1; END;`)
			before := readBytes(t, legacy)
			app := library.NewDesktop(func() (string, error) { return legacy, nil }, filepath.Join(root, "desktop.yaml"))
			if page, err := app.Open(); err != nil || page.Writable || !bytes.Equal(before, readBytes(t, legacy)) {
				t.Fatalf("只读打开: %+v %v", page, err)
			}
			work := filepath.Join(root, "copy.db")
			if _, err := app.Configure(library.Setup{Mode: "import", LegacyDatabase: legacy, Paths: library.Paths{Database: work}}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := app.Resume(); err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(before, readBytes(t, legacy)) || !bytes.Equal(before, readBytes(t, work+".backup")) {
				t.Fatal("升级损坏旧库或备份")
			}
			db, err := sql.Open("sqlite", work)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var sp, orphan, kept int
			var status, cbz string
			if err := db.QueryRow("SELECT is_special FROM manga WHERE gid='ehv:1'").Scan(&sp); err != nil || sp != tc.special {
				t.Fatalf("特典=%d %v", sp, err)
			}
			if err := db.QueryRow("SELECT is_special,status,packed_path FROM manga WHERE gid='ehv:2'").Scan(&orphan, &status, &cbz); err != nil || orphan != 0 || status != tc.orphan || cbz != "唯一.cbz" {
				t.Fatalf("孤立特典=%d %s %s %v", orphan, status, cbz, err)
			}
			if _, err := db.Exec("INSERT INTO series(name,target_folder,created_at) VALUES ('四季','其他','2026-01-02')"); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_schema WHERE name IN ('keep_folder','keep_trigger')").Scan(&kept); err != nil || kept != 2 {
				t.Fatal("升级丢失索引或触发器")
			}
		})
	}
}

func TestRejectBrokenOrUnrecoverableUpgrade(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		backup    bool
	}{
		{"缺少必需列", "ALTER TABLE manga DROP COLUMN notes", false},
		{"更改路径的触发器", `
		DELETE FROM manga_series;
		UPDATE manga SET is_special=1;
		CREATE TRIGGER rewrite AFTER UPDATE OF is_special ON manga BEGIN UPDATE manga SET packed_path=NULL; END;`, true},
		{"升级失败", `ALTER TABLE manga DROP COLUMN is_special;
		CREATE UNIQUE INDEX global_name ON series(name);
		CREATE TABLE series_scoped(id INTEGER);`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			legacy := makeLegacy(t, root, tc.sql)
			work := filepath.Join(root, "work.db")
			before := readBytes(t, legacy)
			s := desktop(t, root)
			if _, err := s.Configure(library.Setup{Mode: "import", LegacyDatabase: legacy, Paths: library.Paths{Database: work}}); err == nil {
				t.Fatal("错误升级未被阻止")
			}
			if !bytes.Equal(before, readBytes(t, legacy)) {
				t.Fatal("旧库被修改")
			}
			if tc.backup && !bytes.Equal(before, readBytes(t, work+".backup")) {
				t.Fatal("备份被修改")
			}
			if page, err := s.Resume(); err != nil || page != nil {
				t.Fatal("切换到损坏的工作库")
			}
		})
	}
}

func TestWorkingWritesCannotFollowSwitchedFilesOrSources(t *testing.T) {
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "a.db"), Download: filepath.Join(root, "download"), Kavita: filepath.Join(root, "out")}
	other := filepath.Join(root, "b.db")
	s := library.NewDesktop(func() (string, error) { return other, nil }, filepath.Join(root, "desktop.yaml"))
	for _, paths := range []library.Paths{{Database: other}, p} {
		if _, err := s.Configure(library.Setup{Mode: "create", Paths: paths}); err != nil {
			t.Fatal(err)
		}
	}
	save := func() error {
		return library.Write(s, func(tx *sql.Tx, paths library.Paths) error {
			_, err := tx.Exec("INSERT INTO config VALUES ('chosen',?,'2026-01-01')", paths.Database)
			return err
		})
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(); err != nil {
		t.Fatal(err)
	}
	before := readBytes(t, other)
	if err := save(); err == nil || !bytes.Equal(before, readBytes(t, other)) {
		t.Fatal("只读模式发生写入")
	}
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(root, "saved.db")
	if err := os.Rename(p.Database, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, p.Database); err != nil {
		t.Fatal(err)
	}
	if err := save(); err == nil || !bytes.Equal(before, readBytes(t, p.Database)) {
		t.Fatal("工作库被换成另一个文件时发生了写入")
	}
}

func TestCheckSourceAliasesAgainBeforeEachWrite(t *testing.T) {
	root := t.TempDir()
	s := desktop(t, root)
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "download"), Kavita: filepath.Join(root, "out")}
	if err := os.Mkdir(p.Download, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: p}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(p.Download, p.Kavita); err != nil {
		t.Skip("无法创建目录符号链接")
	}
	before := readBytes(t, p.Database)
	err := library.WithWritable(s, func(db *sql.DB, _ library.Paths) error {
		_, err := db.Exec("INSERT INTO config VALUES ('chosen','','2026-01-01')")
		return err
	})
	if err == nil || !bytes.Equal(before, readBytes(t, p.Database)) {
		t.Fatal("书库被换成源别名后仍允许写入")
	}
}

func TestRevealOnlyExistingDirectories(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Chdir(root)
	var opened string
	files := library.Dialogs{OpenFolder: func(path string) error { opened = path; return nil }}
	if err := files.Reveal("~"); err != nil || opened != root {
		t.Fatalf("打开目录: %s %v", opened, err)
	}
	for _, path := range []string{"", "missing", database(t, schema)} {
		if err := files.Reveal(path); err == nil {
			t.Errorf("错误打开了 %q", path)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "missing")); !os.IsNotExist(err) {
		t.Fatal("缺失的目录被创建")
	}
}

func TestProtectHistoricalSourcesWhenSwitchingLibraries(t *testing.T) {
	root := t.TempDir()
	legacy := makeLegacy(t, root, "")
	other := filepath.Join(root, "gone", "1")
	if err := os.MkdirAll(other, 0700); err != nil {
		t.Fatal(err)
	}
	s := desktop(t, root)
	if _, err := s.Configure(library.Setup{Mode: "import", LegacyDatabase: legacy, Paths: library.Paths{Database: filepath.Join(root, "work.db")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(other, "new.db")}}); err == nil {
		t.Fatal("切换工作库时写入了原漫画目录")
	}
	files, err := os.ReadDir(other)
	if err != nil || len(files) > 0 {
		t.Fatal("历史下载目录被修改")
	}
}

func TestSettingsLinkCannotReplaceDownloadEntry(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "downloads")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "outside")
	if err := os.WriteFile(destination, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(source, "desktop.yaml")
	if err := os.Symlink(destination, profile); err != nil {
		t.Skip("当前系统不允许建立符号链接")
	}
	s := library.NewDesktop(nil, profile)
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(root, "work.db"), Download: source}}); err == nil {
		t.Fatal("设置链接绕过了源目录保护")
	}
	if value, err := os.Readlink(profile); err != nil || value != destination {
		t.Fatal("修改了下载源内链接")
	}
}

func TestKeepProfileWhenReturningFromReadOnly(t *testing.T) {
	root := t.TempDir()
	legacy := makeLegacy(t, root, "")
	s := library.NewDesktop(func() (string, error) { return legacy, nil }, filepath.Join(root, "desktop.yaml"))
	work := filepath.Join(root, "work.db")
	p := library.Paths{Database: work, Download: filepath.Join(root, "download"), Kavita: filepath.Join(root, "kavita"), Network: library.Network{Delay: 2.5, Proxy: "http://localhost:1234"}}
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: p}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(library.Setup{Mode: "open", Paths: library.Paths{Database: work}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resume(); err != nil || s.Settings() != p {
		t.Fatalf("重新打开后丢失配置: %+v %v", s.Settings(), err)
	}
	page, err := s.Search(1, "", "")
	if err != nil || !page.Writable {
		t.Fatal("工作库筛选结果不能退回只读")
	}
}

func TestReadOnlySwitchKeepsSavedDownloadRootProtected(t *testing.T) {
	root := t.TempDir()
	legacy := makeLegacy(t, root, "")
	s := library.NewDesktop(func() (string, error) { return legacy, nil }, filepath.Join(root, "desktop.yaml"))
	source := filepath.Join(root, "download")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(root, "new.db"), Download: source}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(source, "unsafe.db")}}); err == nil {
		t.Fatal("允许写入已配置的下载根")
	}
}

func TestRecoverFromPendingJournalWithoutTouchingPreviousLibrary(t *testing.T) {
	root := t.TempDir()
	s := desktop(t, root)
	work, src := filepath.Join(root, "work.db"), filepath.Join(root, "downloads")
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: work, Download: src}}); err != nil {
		t.Fatal(err)
	}
	before := readBytes(t, work)
	if err := os.WriteFile(work+"-journal", []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	next := desktop(t, root)
	if _, err := next.Resume(); err == nil {
		t.Fatal("允许打开日志未合并的工作库")
	}
	fresh := library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(t.TempDir(), "new.db"), Kavita: src}}
	if _, err := next.Configure(fresh); err == nil {
		t.Fatal("另选工作库时未保护原下载源")
	}
	fresh.Paths.Kavita = ""
	if _, err := next.Configure(fresh); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, readBytes(t, work)) || string(readBytes(t, work+"-journal")) != "pending" {
		t.Fatal("改写了旧库或日志")
	}
}
