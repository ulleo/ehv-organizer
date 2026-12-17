package library_test

import (
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

func TestOrganizeUnplacedChoosesArtistAndCleansJapaneseTitle(t *testing.T) {
	s, _ := editSample(t, `
UPDATE manga SET title='English', title_japanese=' (C99) [社団 (作者)] 春の  風 [翻訳] [DL版] ',
    status='pending', target_folder=NULL, packed_path=NULL;
INSERT INTO tag_definitions VALUES (8,'artist','artist1','画师','user','2026-01-01','2026-01-01');
INSERT INTO tags VALUES (10,'ehv:1',8,'ehviewer','2026-01-01');`)
	if err := s.Organize("ehv:1"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail("ehv:1")
	if err != nil || d.Status != "organized" || d.TargetFolder != "画师 (artist1)" || d.FinalTitle != "春の 風" || d.Title != "English" {
		t.Fatalf("首次整理: %+v %v", d, err)
	}
}

const groupingSamples = `
UPDATE manga SET final_title='手工标题';
INSERT INTO manga (gid, title, title_japanese, source_path, status, target_folder, created_at, updated_at)
VALUES
('ehv:2','(C99) [Ruu (A)] A  [内] B [DL版]','  ','','pending','_unknown','2026-01-01','2026-01-01'),
('ehv:3','[Only]','','','pending',NULL,'2026-01-01','2026-01-01'),
('ehv:4','无候选','','','error','原目录','2026-01-01','2026-01-01'),
('ehv:5','社团优先','','','pending',NULL,'2026-01-01','2026-01-01'),
('ehv:6','单作者','','','organized','旧分组','2026-01-01','2026-01-01');
INSERT INTO tag_definitions VALUES
(8,'artist','artist1','画师','user','2026-01-01','2026-01-01'),
(9,'artist','artist2',NULL,'user','2026-01-01','2026-01-01'),
(10,'cosplayer','cos','cos','user','2026-01-01','2026-01-01'),
(11,'character','person',NULL,'user','2026-01-01','2026-01-01');
INSERT INTO tags(manga_gid, tag_def_id, origin, created_at) VALUES
('ehv:1',8,'ehviewer','2026-01-01'),
('ehv:2',7,'manual','2026-01-01'),('ehv:2',8,'manual','2026-01-01'),('ehv:2',9,'manual','2026-01-01'),
('ehv:3',10,'manual','2026-01-01'), ('ehv:4',11,'manual','2026-01-01'),
('ehv:5',10,'manual','2026-01-01'),('ehv:5',7,'manual','2026-01-01'),
('ehv:6',9,'manual','2026-01-01');`

var grouped = []struct{ gid, folder, title, status string }{
	{"ehv:1", "作者", "手工标题", "packed"},
	{"ehv:2", "多作者", "A [内] B", "organized"},
	{"ehv:3", "cos", "[Only]", "organized"},
	{"ehv:4", "_unknown", "无候选", "organized"},
	{"ehv:5", "社团 (circle)", "社团优先", "organized"},
	{"ehv:6", "artist2", "单作者", "organized"},
}

func TestOrganizePlacementAndPreserveEdits(t *testing.T) {
	s, _ := editSample(t, groupingSamples)
	for _, want := range grouped {
		if err := s.Organize(want.gid); err != nil {
			t.Fatal(err)
		}
		d, err := s.Detail(want.gid)
		if err != nil || d.TargetFolder != want.folder || d.FinalTitle != want.title || d.Status != want.status {
			t.Errorf("整理 %s: %+v %v", want.gid, d, err)
		}
	}
	if _, err := s.Pack("ehv:4"); err == nil {
		t.Fatal("未分组不能入库")
	}
}

func TestMoveToTagRequiresOwnAuthorTagAndPreservesOldArchive(t *testing.T) {
	s, _ := editSample(t, groupingSamples)
	for _, bad := range []library.TagKey{{Namespace: "artist", Name: "artist2"}, {Namespace: "character", Name: "person"}} {
		if err := s.MoveToTag("ehv:1", bad); err == nil {
			t.Fatalf("接受了无效标签 %+v", bad)
		}
	}
	if err := s.MoveToTag("ehv:4", library.TagKey{Namespace: "character", Name: "person"}); err == nil {
		t.Fatal("普通标签不能作为目标分组")
	}
	if d, err := s.Detail("ehv:1"); err != nil || d.TargetFolder != "作者" || d.Status != "packed" {
		t.Fatalf("选择失败后应保留原分组: %+v %v", d, err)
	}
	if err := s.MoveToTag("ehv:1", library.TagKey{Namespace: "group", Name: "circle"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Organize("ehv:1"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail("ehv:1")
	if err != nil || d.TargetFolder != "社团 (circle)" || d.FinalTitle != "手工标题" || d.Status != "organized" || d.PackedPath != "作者/原件.cbz" || d.Series[0].Chapter != "2-3" || len(d.Tags) != 2 {
		t.Fatalf("移动后重新整理: %+v %v", d, err)
	}
	roots, err := s.Tree()
	if err != nil || len(roots) != 4 || roots[3].Name != "社团 (circle)" || roots[3].Children[0].Children[0].GID != d.GID {
		t.Fatalf("目录树: %+v %v", roots, err)
	}
	page, err := s.Search(1, "手工标题", "organized")
	if err != nil || page.Total != 1 || page.Stats.Packed != 0 || page.Stats.Organized != 2 {
		t.Fatalf("列表与统计: %+v %v", page, err)
	}
}

func TestMoveToFolderOnlyChangesPlacement(t *testing.T) {
	s, _ := editSample(t, "")
	if err := s.MoveManga("ehv:1", library.MangaMove{TargetFolder: new(" ")}); err == nil {
		t.Fatal("接受了空目录")
	}
	if err := s.MoveManga("ehv:1", library.MangaMove{TargetFolder: new("作者")}); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Detail("ehv:1"); err != nil || d.Status != "packed" {
		t.Fatalf("原目录: %+v %v", d, err)
	}
	if err := s.MoveManga("ehv:1", library.MangaMove{TargetFolder: new("新目录")}); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail("ehv:1")
	if err != nil || d.TargetFolder != "新目录" || d.FinalTitle != "" || d.Status != "organized" || d.PackedPath != "作者/原件.cbz" || d.Tags[0].Origin != "manual" {
		t.Fatalf("按目录移动: %+v %v", d, err)
	}
}

func TestOrganizeBatchCommitsIndependentlyAndReopens(t *testing.T) {
	s, root := editSample(t, groupingSamples+`
INSERT INTO manga (gid,title,source_path,status,created_at,updated_at)
VALUES ('ehv:7','[A] 失败','','pending','2026-01-01','2026-01-01');
CREATE TRIGGER refuse_group AFTER UPDATE OF target_folder ON manga WHEN NEW.gid='ehv:7'
BEGIN SELECT RAISE(FAIL,'拒绝分组'); END;`)
	id, err := s.StartOrganize([]string{"ehv:1", "ehv:2", "ehv:7", "ehv:3", "ehv:4", "ehv:5", "ehv:6"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	p, err := s.TaskProgress(id)
	if err != nil || p.Status != "completed" || p.Result == nil || p.Result.Total != 7 || p.Result.Success != 6 || p.Result.Failed != 1 {
		t.Fatalf("任务进度: %+v %v", p, err)
	}
	warnings := strings.Join(p.Result.Warnings, " ")
	if !strings.Contains(warnings, "ehv:7") || !strings.Contains(warnings, "拒绝分组") || !strings.Contains(warnings, "ehv:4") || !strings.Contains(warnings, "无法入库") {
		t.Fatalf("失败及未分组明细: %s", warnings)
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Detail("ehv:7"); err != nil || d.Status != "pending" || d.TargetFolder != "" || d.FinalTitle != "" {
		t.Fatalf("失败的单本需回滚: %+v %v", d, err)
	}
	for _, want := range grouped {
		d, err := s.Detail(want.gid)
		if err != nil || d.TargetFolder != want.folder || d.FinalTitle != want.title || d.Status != want.status {
			t.Errorf("重开后核对 %s: %+v %v", want.gid, d, err)
		}
	}
}

func TestMoveMangaReplacesAuthorTagsAndClearsPlacement(t *testing.T) {
	s, _ := editSample(t, groupingSamples)
	if err := s.MoveManga("ehv:1", library.MangaMove{Artist: new("artist1"), Group: new("新社团"), Category: new("Manga"), TargetFolder: new("忽略")}); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail("ehv:1")
	if err != nil || d.TargetFolder != "" || d.Category != "Manga" || d.Status != "organized" || d.PackedPath != "作者/原件.cbz" || len(d.Tags) != 2 || d.Tags[0].Origin != "manual" || d.Tags[1].Name != "新社团" || d.Tags[1].Origin != "manual" {
		t.Fatalf("作者和社团应为手工标签，原分组失效: %+v %v", d, err)
	}
	if err := s.MoveManga("ehv:1", library.MangaMove{Group: new("")}); err != nil {
		t.Fatal(err)
	}
	d, err = s.Detail("ehv:1")
	if err != nil || len(d.Tags) != 1 || d.Tags[0].Name != "artist1" || d.Tags[0].DisplayName != "画师" {
		t.Fatalf("应只移除社团: %+v %v", d, err)
	}
}
