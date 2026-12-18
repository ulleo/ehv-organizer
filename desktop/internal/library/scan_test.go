package library_test

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func scanLibrary(t *testing.T, p library.Paths) *library.Service {
	t.Helper()
	s := desktop(t, filepath.Dir(p.Database))
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: p}); err != nil {
		t.Fatal(err)
	}
	return s
}

func scan(t *testing.T, s *library.Service) tasks.Progress {
	t.Helper()
	return runScan(t, s, "scanning", s.StartScan)
}

func runScan(t *testing.T, s *library.Service, phase string, start func() (string, error)) tasks.Progress {
	t.Helper()
	id, err := start()
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		p, err := s.TaskProgress(id)
		if err != nil || p.ID != id || p.Phase != phase {
			t.Fatal(p, err)
		}
		if p.Status != "running" {
			return p
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("扫描超时")
	return tasks.Progress{}
}

func TestOfflineScanOnlyTopLevelFoldersAndFinishBeforeShutdown(t *testing.T) {
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "下载"), Export: filepath.Join(root, "missing.db")}
	for _, name := range []string{"123-样本/456-内层", "789", "非数字-不可解析"} {
		if err := os.MkdirAll(filepath.Join(p.Download, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(p.Download, "555-文件"), []byte("样本"), 0600); err != nil {
		t.Fatal(err)
	}
	s := scanLibrary(t, p)
	id, err := s.StartScan()
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	done, err := s.TaskProgress(id)
	if err != nil || done.Status != "completed" || done.Result == nil || done.Result.Total != 1 || done.Result.New != 1 || !strings.Contains(strings.Join(done.Result.Warnings, " "), "EhViewer") {
		t.Fatal(done, err)
	}
	if _, err := s.StartScan(); err == nil {
		t.Fatal("退出后仍可启动后台任务")
	}
	next := desktop(t, root)
	page, err := next.Resume()
	if err != nil || page.Total != 1 || page.Items[0].GID != "ehv:123" || page.Items[0].Title != "样本" || page.Items[0].Status != "pending" || page.Items[0].HasToken {
		t.Fatal(page, err)
	}
	if _, err := os.Stat(p.Export); !os.IsNotExist(err) {
		t.Fatal("创建了导出库")
	}
	if id, err := desktop(t, t.TempDir()).StartScan(); err == nil || id != "" {
		t.Fatal("未打开工作库也能扫描")
	}
	if id, err := desktop(t, t.TempDir()).StartDeepScan(); err == nil || id != "" {
		t.Fatal("未打开工作库也能深度校验")
	}
}

func TestScanModeIsPerTaskAndChecksNewRootBeforeClaiming(t *testing.T) {
	s, p := rebuildSetup(t, ordinary)
	path := filepath.Join(p.Kavita, ordinary)
	writeLegacy(t, path, oldEntry{"ComicInfo.xml", currentXML, zip.Deflate}, oldEntry{"1.jpg", "page", zip.Store})
	original := readBytes(t, path)
	editPack(t, s, "UPDATE manga SET status='packed'")
	// No downloads remain. The archive still counts as a verified book.
	deep := runScan(t, s, "deep_scanning", s.StartDeepScan)
	if deep.Status != "completed" || deep.Result.Total != 0 || deep.Result.Verified != 1 {
		t.Fatalf("未校验缺源旧包：%+v", deep)
	}
	if got := scan(t, s); got.Status != "completed" || got.Result.Verified != 0 || got.Result.StalePacked != 0 {
		t.Fatalf("深度校验后应恢复默认快扫：%+v", got)
	}

	// The new library was offline at switch time. Its same-named CBZ has
	// matching metadata but a damaged image. A quick scan cannot claim it.
	root := filepath.Join(t.TempDir(), "offline")
	s = switchArchiveRoot(t, s, root)
	other := filepath.Join(root, ordinary)
	if err := os.MkdirAll(filepath.Dir(other), 0700); err != nil {
		t.Fatal(err)
	}
	corrupt := bytes.Replace(original, []byte("page"), []byte("bad!"), 1)
	if err := os.WriteFile(other, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if got := scan(t, s); got.Status != "completed" || got.Result.StalePacked != 1 || got.Result.Verified != 0 {
		t.Fatalf("不同书库中的坏包被接受：%+v", got)
	}
	if err := os.WriteFile(other, original, 0600); err != nil {
		t.Fatal(err)
	}
	if got := scan(t, s); got.Status != "completed" || got.Result.RestoredPacked != 1 || got.Result.Verified != 1 {
		t.Fatalf("完整校验后未能恢复：%+v", got)
	}
	if !bytes.Equal(original, readBytes(t, path)) {
		t.Fatal("原书库文件被修改")
	}
}

func TestScanEnrichesMissingMetadataWithoutErasingEdits(t *testing.T) {
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "downloads")}
	for _, name := range []string{"101-首本", "102-缺记录", "103-待补充"} {
		if err := os.MkdirAll(filepath.Join(p.Download, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	export := database(t, `CREATE TABLE DOWNLOADS(GID,TOKEN,TITLE,TITLE_JPN,CATEGORY,UPLOADER,RATING,SIMPLE_LANGUAGE);
 CREATE TABLE Gallery_Tags(GID,ARTIST,COSPLAYER,CHARACTER,"GROUP",LANGUAGE,PARODY,FEMALE,MALE,MISC,MIXED,OTHER);
 INSERT INTO DOWNLOADS VALUES(101,'token','新题',NULL,2,NULL,NULL,'JA'),(103,'token','',NULL,1,NULL,NULL,NULL);
 INSERT INTO Gallery_Tags VALUES(101,' artist ',NULL,NULL,'circle',NULL,NULL,' one,two,one ',NULL,'two',NULL,'artist');`)
	before := readBytes(t, export)
	s := scanLibrary(t, p)
	if got := scan(t, s); got.Status != "completed" || got.Result.New != 3 {
		t.Fatal(got)
	}
	if _, err := s.SaveManga("ehv:101", library.MangaEdit{FinalTitle: new("手工"), TitleJapanese: new("已有"), Notes: new("备注"), Status: new("error"), Tags: []library.TagKey{{Namespace: "group", Name: "circle"}}}); err != nil {
		t.Fatal(err)
	}
	p.Export = export
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got := scan(t, s)
		if got.Status != "completed" || got.Result.Updated != 3 || !slices.Contains(got.Result.Warnings,
			"EhViewer 导出库缺少 1 本漫画的下载记录，其中 1 本待整理。\n· ehv:102 · 待整理 · 保留原资料 · 缺记录") {
			t.Fatal(got)
		}
		d, err := s.Detail("ehv:101")
		if err != nil || !d.HasToken || d.Title != "新题" || d.TitleJapanese != "已有" || d.FinalTitle != "手工" || d.Notes != "备注" || d.Status != "error" || d.Category != "Manga" || d.Language != "JA" || len(d.Tags) != 5 {
			t.Fatal(d, err)
		}
		for i, want := range []string{"group:circle:manual", "artist:artist:ehviewer", "tag:one:ehviewer", "tag:two:ehviewer", "tag:artist:ehviewer"} {
			tag := d.Tags[i]
			if tag.Namespace+":"+tag.Name+":"+tag.Origin != want {
				t.Fatal(d.Tags)
			}
		}
		if d, err := s.Detail("ehv:103"); err != nil || d.Title != "待补充" || !d.HasToken {
			t.Fatal(d, err)
		}
	}
	if !bytes.Equal(before, readBytes(t, export)) {
		t.Fatal("导出库被修改")
	}
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if _, err := os.Stat(export + suffix); !os.IsNotExist(err) {
			t.Fatal("导出库产生了 SQLite 日志")
		}
	}
}

func seedScanRows(t *testing.T, s *library.Service, statement string, args ...any) {
	t.Helper()
	if err := library.Write(s, func(tx *sql.Tx, _ library.Paths) error { _, err := tx.Exec(statement, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func TestScanMissingExportListsOnlyUnmatchedDownloadsAndTheirFinalStatus(t *testing.T) {
	root := t.TempDir()
	export := database(t, `CREATE TABLE DOWNLOADS(GID,TOKEN,TITLE,TITLE_JPN,CATEGORY,SIMPLE_LANGUAGE);
 CREATE TABLE Gallery_Tags(GID,ARTIST,COSPLAYER,CHARACTER,"GROUP",LANGUAGE,PARODY,FEMALE,MALE,MISC,MIXED,OTHER);
 INSERT INTO DOWNLOADS VALUES(3,NULL,'',NULL,2,NULL);`)
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "downloads"), Export: export, Kavita: filepath.Join(root, "library")}
	for _, name := range []string{"1-下载名", "2-新作品", "3-有记录", "4-冲突A", "4-冲突B"} {
		if err := os.MkdirAll(filepath.Join(p.Download, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	s := scanLibrary(t, p)
	seedScanRows(t, s, `INSERT INTO manga(gid,title,final_title,status,source_path,target_folder,packed_path,created_at,updated_at)
 VALUES ('ehv:1','原名','整理后书名','packed',?,'作者','作者/整理后书名.cbz','2026-01-01','2026-01-01')`, filepath.Join(p.Download, "1-下载名"))
	got := scan(t, s)
	if got.Status != "completed" || got.Result.New != 2 || got.Result.SourceConflicts != 1 {
		t.Fatal(got, got.Result)
	}
	want := "EhViewer 导出库缺少 2 本漫画的下载记录，其中 1 本待整理。\n" +
		"· ehv:1 · 已入库 · 保留原资料 · 整理后书名\n" +
		"· ehv:2 · 待整理 · 按文件夹名新建 · 新作品"
	if !slices.Contains(got.Result.Warnings, want) {
		t.Fatalf("缺少下载记录的名单不正确：%q", got.Result.Warnings)
	}
	if page, err := s.List(1); err != nil || page.Stats.Pending != 2 {
		t.Fatal(page, err)
	}
	// An empty, available target changes the packed record to organized.
	// The warning must reflect the result of reconciliation, not its input.
	if err := os.Mkdir(p.Kavita, 0700); err != nil {
		t.Fatal(err)
	}
	again := runScan(t, s, "deep_scanning", s.StartDeepScan)
	if again.Status != "completed" || again.Result.StalePacked != 1 || !strings.Contains(strings.Join(again.Result.Warnings, "\n"), "ehv:1 · 已整理 · 保留原资料 · 整理后书名") {
		t.Fatal(again, again.Result)
	}
}

func TestScanOnlyRemovesConfirmedMissingWorksAndRechecksOldArchives(t *testing.T) {
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "download"), Kavita: filepath.Join(root, "library")}
	for _, dir := range []string{filepath.Join(p.Download, "2-仍在"), filepath.Join(p.Kavita, "作者"), filepath.Join(root, "历史源")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(p.Kavita, "作者", "可恢复.cbz")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for name, value := range map[string]string{"1.jpg": "样本", "ComicInfo.xml": `<?xml version='1.0' encoding='utf-8'?>
<ComicInfo>
  <Title>可恢复</Title>
  <Series>可恢复</Series>
  <Volume>1</Volume>
  <Gid>ehv:1</Gid>
</ComicInfo>`} {
		entry, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	before := readBytes(t, archive)
	s := scanLibrary(t, p)
	seedScanRows(t, s, `INSERT INTO manga(gid,title,status,source_path,target_folder,packed_path,created_at,updated_at) VALUES
 ('ehv:1','可恢复','organized',?,'作者','作者\可恢复.cbz','2026-01-01','2026-01-01'),
 ('ehv:2','仍在','packed',?,'作者','作者/仍在.cbz','2026-01-01','2026-01-01'),
 ('ehv:3','均缺失','packed',?,'作者','作者/均缺失.cbz','2026-01-01','2026-01-01'),
 ('ehv:4','历史源','pending',?,NULL,NULL,'2026-01-01','2026-01-01')`,
		filepath.Join(p.Download, "1-已移除"), filepath.Join(p.Download, "2-仍在"), filepath.Join(p.Download, "3-已移除"), filepath.Join(root, "历史源"))
	seedScanRows(t, s, `INSERT INTO series VALUES (42,'四季','说明','作者','2026-01-01');
 INSERT INTO manga_series VALUES ('ehv:3',42,'2-3',7);
 INSERT INTO tag_definitions VALUES (7,'group','circle','社团','user','2026-01-01','2026-01-01');
 INSERT INTO tags VALUES (9,'ehv:3',7,'manual','2026-01-01')`)
	got := scan(t, s)
	if got.Status != "completed" || got.Result.Removed != 1 || got.Result.StalePacked != 1 || got.Result.RestoredPacked != 1 {
		t.Fatal(got, got.Result)
	}
	if page, err := s.List(1); err != nil || page.Total != 3 || page.Stats.Packed != 1 || page.Stats.Organized != 1 || page.Stats.Pending != 1 {
		t.Fatal(page, err)
	}
	if d, err := s.Detail("ehv:1"); err != nil || d.Status != "packed" || d.SourceExists || d.PackedPath != `作者\可恢复.cbz` {
		t.Fatal(d, err)
	}
	if d, err := s.Detail("ehv:2"); err != nil || d.Status != "organized" || !d.SourceExists || d.PackedPath != "作者/仍在.cbz" {
		t.Fatal(d, err)
	}
	seedScanRows(t, s, `UPDATE manga SET notes='历史编辑' WHERE gid='ehv:1'`)
	got = scan(t, s)
	if got.Status != "completed" || got.Result.Removed != 0 || got.Result.StalePacked != 1 || !bytes.Equal(before, readBytes(t, archive)) {
		t.Fatal(got)
	}
}

func TestScanSkipsConflictingSourcesWithoutImportingOrReconcilingThem(t *testing.T) {
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "downloads"), Kavita: filepath.Join(root, "library")}
	if err := os.Mkdir(p.Kavita, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"1-A", "1-B", "1-C", "2-甲", "2-乙", "3-甲", "3-乙", "10-其他", "无编号"} {
		if err := os.MkdirAll(filepath.Join(p.Download, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	saved := filepath.Join(p.Download, "1-B")
	missing := filepath.Join(p.Download, "2-旧路径")
	s := scanLibrary(t, p)
	seedScanRows(t, s, `INSERT INTO manga(gid,title,status,source_path,target_folder,packed_path,notes,created_at,updated_at)
 VALUES ('ehv:1','原题','packed',?,'作者','作者/原题.cbz','手工备注','2026-01-01','2026-01-01'),
        ('ehv:2','历史记录','pending',?,NULL,NULL,NULL,'2026-01-01','2026-01-01')`, saved, missing)
	got := scan(t, s)
	r := got.Result
	if got.Status != "completed" || r == nil || r.SourceConflicts != 3 || r.Total != 1 || r.Updated != 0 || r.New != 1 || r.StalePacked != 0 || r.Removed != 0 {
		t.Fatal(got, r)
	}
	for i, want := range [][]string{{"ehv:1", "1-A", "1-B", "1-C"}, {"ehv:2", "2-甲", "2-乙"}, {"ehv:3", "3-甲", "3-乙"}} {
		for _, part := range want {
			if i >= len(r.Warnings) || !strings.Contains(r.Warnings[i], part) {
				t.Fatalf("冲突提示缺少 %q：%v", part, r.Warnings)
			}
		}
	}
	if d, err := s.Detail("ehv:1"); err != nil || d.SourcePath != saved || d.PackedPath != "作者/原题.cbz" || d.Status != "packed" || d.Notes != "手工备注" {
		t.Fatal(d, err)
	}
	if d, err := s.Detail("ehv:2"); err != nil || d.SourcePath != missing {
		t.Fatal(d, err)
	}
	if page, err := s.List(1); err != nil || page.Total != 3 {
		t.Fatal(page, err)
	}
	if d, err := s.Detail("ehv:10"); err != nil || d.Title != "其他" {
		t.Fatal(d, err)
	}
}

func TestFailedScanNeverPrunesOrReportsUncommittedSuccess(t *testing.T) {
	for _, cause := range []string{"无效下载目录", "损坏导出库", "目录别名指向书库", "提交失败"} {
		t.Run(cause, func(t *testing.T) {
			root := t.TempDir()
			p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "downloads"), Kavita: filepath.Join(root, "library")}
			if err := os.Mkdir(p.Kavita, 0700); err != nil {
				t.Fatal(err)
			}
			if cause != "无效下载目录" {
				if err := os.MkdirAll(filepath.Join(p.Download, "1-首本"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			switch cause {
			case "损坏导出库":
				p.Export = filepath.Join(root, "broken")
				if err := os.WriteFile(p.Export, []byte("broken database"), 0600); err != nil {
					t.Fatal(err)
				}
			case "目录别名指向书库":
				gallery := filepath.Join(root, "gallery")
				if err := os.Mkdir(gallery, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(gallery, filepath.Join(p.Download, "1-别名")); err != nil {
					t.Skip(err)
				}
			}
			s := scanLibrary(t, p)
			seedScanRows(t, s, `INSERT INTO manga(gid,title,status,source_path,created_at,updated_at)
    VALUES ('ehv:3','已保存','pending',?,'2026-01-01','2026-01-01')`, filepath.Join(root, "gone"))
			if cause == "目录别名指向书库" {
				if err := os.Rename(p.Kavita, p.Kavita+"-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(root, "gallery"), p.Kavita); err != nil {
					t.Fatal(err)
				}
			}
			if cause == "提交失败" {
				seedScanRows(t, s, `CREATE TABLE deferred_check(gid TEXT REFERENCES manga(gid) DEFERRABLE INITIALLY DEFERRED);
     CREATE TRIGGER reject_insert AFTER INSERT ON manga BEGIN INSERT INTO deferred_check VALUES ('missing'); END`)
			}
			got := scan(t, s)
			if got.Status != "failed" || got.Message == "" || got.Result != nil || cause == "提交失败" && !strings.Contains(got.Message, "提交失败") {
				t.Fatal(got)
			}
			page, err := s.List(1)
			if err != nil || page.Total != 1 || page.Items[0].GID != "ehv:3" {
				t.Fatal(page, err)
			}
		})
	}
}

func TestScanUnavailableArchiveRootKeepsUnverifiedReferencesAndOnlyMarksChangedMetadata(t *testing.T) {
	root := t.TempDir()
	export := database(t, `CREATE TABLE DOWNLOADS(GID,TOKEN,TITLE,TITLE_JPN,CATEGORY,SIMPLE_LANGUAGE);
 CREATE TABLE Gallery_Tags(GID,ARTIST,COSPLAYER,CHARACTER,"GROUP",LANGUAGE,PARODY,FEMALE,MALE,MISC,MIXED,OTHER);
 INSERT INTO DOWNLOADS VALUES(2,'token','改变的标题',NULL,2,'JA');`)
	for _, kavita := range []string{"", filepath.Join(root, "unmounted"), export + ".file"} {
		if strings.HasSuffix(kavita, ".file") {
			if err := os.WriteFile(kavita, []byte("不是目录"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		folder := t.TempDir()
		p := library.Paths{Database: filepath.Join(folder, "work.db"), Download: filepath.Join(folder, "downloads"), Kavita: kavita, Export: export}
		if err := os.MkdirAll(filepath.Join(p.Download, "2-标题"), 0700); err != nil {
			t.Fatal(err)
		}
		s := scanLibrary(t, p)
		seedScanRows(t, s, `INSERT INTO manga(gid,title,status,source_path,target_folder,packed_path,created_at,updated_at) VALUES
   ('ehv:1','缺源','packed',?,'作者','作者/缺源.cbz','2026-01-01','2026-01-01'),
   ('ehv:2','标题','packed',?,'作者','作者/标题.cbz','2026-01-01','2026-01-01')`,
			filepath.Join(p.Download, "1-缺源"), filepath.Join(p.Download, "2-标题"))
		got := scan(t, s)
		if got.Status != "completed" || got.Result.Removed != 0 || got.Result.StalePacked != 1 || !strings.Contains(strings.Join(got.Result.Warnings, " "), "书库") {
			t.Fatal(got, got.Result)
		}
		if d, err := s.Detail("ehv:1"); err != nil || d.Status != "packed" || d.PackedPath != "作者/缺源.cbz" {
			t.Fatal(d, err)
		}
		if d, err := s.Detail("ehv:2"); err != nil || d.Status != "organized" || d.PackedPath != "作者/标题.cbz" {
			t.Fatal(d, err)
		}
	}
}

func TestScanRetainsHistoricalSourceProtectionAfterPruneAndRestart(t *testing.T) {
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "downloads")}
	if err := os.Mkdir(p.Download, 0700); err != nil {
		t.Fatal(err)
	}
	s := scanLibrary(t, p)
	former := filepath.Join(root, "previous", "4-旧来源")
	seedScanRows(t, s, `INSERT INTO manga(gid,title,status,source_path,created_at,updated_at)
  VALUES('ehv:4','旧来源','pending',?,'2026-01-01','2026-01-01')`, former)
	if got := scan(t, s); got.Status != "completed" || got.Result.Removed != 1 {
		t.Fatal(got)
	}
	next := desktop(t, root)
	if _, err := next.Resume(); err != nil {
		t.Fatal(err)
	}
	p.Kavita = filepath.Dir(former)
	if _, err := next.Configure(library.Setup{Mode: "save", Paths: p}); err == nil {
		t.Fatal("清理记录后，原来源不再受保护")
	}
}
