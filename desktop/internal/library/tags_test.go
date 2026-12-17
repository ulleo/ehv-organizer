package library_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

func TestTagDefinitions(t *testing.T) {
	s, _ := editSample(t, `INSERT INTO tag_definitions VALUES
    (8,'artist','zeta',NULL,'user','2026-01-01','2026-01-01'),
    (9,'artist','alpha','甲','ehtagtranslation','2026-01-01','2026-01-01');`)
	definitions, err := s.TagDefinitions("")
	if err != nil || len(definitions) != 3 || definitions[0].ID != 9 || definitions[0].Name != "alpha" || *definitions[0].DisplayName != "甲" || definitions[0].Source != "ehtagtranslation" || definitions[1].DisplayName != nil || definitions[2].ID != 7 {
		t.Fatalf("按命名空间和原名列出定义: %+v %v", definitions, err)
	}
	group, err := s.TagDefinitions("group")
	if err != nil || len(group) != 1 || group[0].ID != 7 || group[0].Namespace != "group" {
		t.Fatalf("按命名空间筛选: %+v %v", group, err)
	}
	namespaces, err := s.TagNamespaces()
	if err != nil || !slices.Equal(namespaces, []string{"artist", "group"}) {
		t.Fatalf("命名空间: %v %v", namespaces, err)
	}
}

func TestTagDeletion(t *testing.T) {
	s, _ := editSample(t, `INSERT INTO tag_definitions VALUES
    (8,'group','free',NULL,'user','2026-01-01','2026-01-01');`)
	for _, tc := range []struct {
		id     int
		status string
	}{{7, "not_found"}, {8, "ok"}, {8, "not_found"}} {
		deletion, err := s.DeleteTagDefinition(tc.id)
		if err != nil || deletion.Status != tc.status {
			t.Fatalf("删除定义 %d: %+v %v", tc.id, deletion, err)
		}
	}
	definitions, err := s.TagDefinitions("")
	if err != nil || len(definitions) != 1 || definitions[0].ID != 7 {
		t.Fatalf("保留已引用定义: %+v %v", definitions, err)
	}
}

func TestTagSearch(t *testing.T) {
	s, _ := editSample(t, `
    INSERT INTO manga (gid,title,source_path,status,created_at,updated_at)
        VALUES ('ehv:2','另一册','','pending','2026-01-01','2026-01-01');
    INSERT INTO tag_definitions VALUES
        (8,'artist','homunculus','霍尔蒙克鲁斯','user','2026-01-01','2026-01-01'),
        (9,'artist','homura','小暑','user','2026-01-01','2026-01-01'),
        (10,'group','homeland',NULL,'user','2026-01-01','2026-01-01'),
        (11,'female','horns','角','user','2026-01-01','2026-01-01'),
        (12,'parody','other-name','homestuck','user','2026-01-01','2026-01-01'),
        (13,'male','abchomd','无','user','2026-01-01','2026-01-01'),
        (14,'tag','a%_\b',NULL,'user','2026-01-01','2026-01-01');
    INSERT INTO tags VALUES (10,'ehv:1',8,'ehviewer','2026-01-01'),
        (11,'ehv:1',9,'manual','2026-01-01'),(12,'ehv:2',9,'exhentai','2026-01-01');`)
	for _, tc := range []struct {
		q, ns string
		limit int
		names []string
	}{
		{"HoM", "", 20, []string{"homura", "homunculus", "homeland", "other-name", "abchomd"}},
		{"hom", "group", 20, []string{"homeland"}},
		{"hom", "artist", 1, []string{"homura"}},
		{"角", "", 20, []string{"horns"}},
		{"暑", "", 20, []string{"homura"}},
		{"%_\\", "", 20, []string{"a%_\\b"}},
		{"zzz-not-a-tag", "", 20, []string{}},
	} {
		found, err := s.SearchTags(tc.q, tc.ns, tc.limit)
		if err != nil || found == nil {
			t.Fatal(tc, err)
		}
		names := []string{}
		for _, d := range found {
			names = append(names, d.Name)
			if d.Name == "homura" && (d.Namespace != "artist" || *d.DisplayName != "小暑" || d.Usage != 2) {
				t.Fatalf("候选译名和使用次数: %+v", d)
			}
		}
		if !slices.Equal(names, tc.names) {
			t.Fatalf("%+v 得到 %v", tc, names)
		}
	}
	if _, err := s.SearchTags("", "", 20); err == nil {
		t.Fatal("空查询应被拒绝")
	}
	if _, err := s.SearchTags("hom", "", 51); err == nil {
		t.Fatal("超出候选数限制")
	}
}

func translations(t *testing.T, s *library.Service, root string) string {
	t.Helper()
	p := s.Settings()
	p.Translations = filepath.Join(root, "翻译.json")
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
		t.Fatal(err)
	}
	return p.Translations
}

func TestTagSync(t *testing.T) {
	s, root := editSample(t, "")
	path := translations(t, s, root)
	data := `{"artist:原始标签":"名称","artist:----":"----","artist:test:more":"样例","invalid":"坏键","artist:bad":{},"group:new":"新社团"}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, imports := range []int{2, 0} {
		s = desktop(t, root)
		if _, err := s.Resume(); err != nil {
			t.Fatal(err)
		}
		result, err := s.SyncTags()
		if err != nil || result.Total != 6 || result.Imported != imports || result.Updated != 0 || len(result.Errors) != 2 || result.Errors[0] != "Invalid tag key: invalid" {
			t.Fatalf("重复同步及错误报告: %+v %v", result, err)
		}
		definitions, err := s.TagDefinitions("")
		if err != nil || len(definitions) != 3 || definitions[0].Namespace != "artist" || definitions[0].Name != "test:more" || *definitions[0].DisplayName != "样例" || definitions[0].Source != "ehtagtranslation" || definitions[2].Name != "new" {
			t.Fatalf("保留首个冒号后面的名称并跳过表头: %+v %v", definitions, err)
		}
	}
	d, err := s.SaveManga("ehv:1", library.MangaEdit{Tags: []library.TagKey{{Namespace: "group", Name: "circle"}, {Namespace: "artist", Name: "test:more"}, {Namespace: "artist", Name: "test:more"}}})
	if err != nil || len(d.Tags) != 2 || d.Tags[1].DisplayName != "样例" || d.Tags[1].Origin != "manual" {
		t.Fatalf("复用翻译定义: %+v %v", d, err)
	}
	found, err := s.SearchTags("样例", "", 20)
	if err != nil || len(found) != 1 || found[0].Usage != 1 {
		t.Fatalf("保存后仅有一次引用: %+v %v", found, err)
	}
}

func TestTagSyncOnlyMarksPackedBooksWithChangedOutput(t *testing.T) {
	s, root := editSample(t, `
    INSERT INTO manga (gid,title,source_path,packed_path,status,created_at,updated_at) VALUES
        ('ehv:2','另一册','','作者/另一册.cbz','packed','2026-01-01','2026-01-01'),
        ('ehv:3','待整理','',NULL,'pending','2026-01-01','2026-01-01');
    INSERT INTO tag_definitions VALUES
        (8,'artist','creator','![](a)作者','user','2026-01-01','2026-01-01'),
        (9,'tag','plain',NULL,'user','2026-01-01','2026-01-01');
    INSERT INTO tags VALUES (10,'ehv:2',8,'exhentai','2026-01-01'),
        (11,'ehv:2',9,'manual','2026-01-01'),(12,'ehv:3',7,'ehviewer','2026-01-01');`)
	path := translations(t, s, root)
	data := `{"artist:creator":"![](b) 作者  ","tag:plain":"plain","group:circle":"新社团"}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := s.SyncTags()
	if err != nil || result.Updated != 3 || result.Imported != 0 || len(result.Errors) > 0 {
		t.Fatalf("更新翻译: %+v %v", result, err)
	}
	definitions, err := s.TagDefinitions("group")
	if err != nil || len(definitions) != 1 || definitions[0].ID != 7 || definitions[0].Source != "user" {
		t.Fatalf("应保留原定义: %+v %v", definitions, err)
	}
	d, err := s.Detail("ehv:1")
	if err != nil || d.Status != "organized" || d.PackedPath != "作者/原件.cbz" || d.Tags[0].DisplayName != "新社团" || d.Tags[0].Origin != "manual" {
		t.Fatalf("保留标签、来源和旧路径: %+v %v", d, err)
	}
	d, err = s.Detail("ehv:2")
	if err != nil || d.Status != "packed" || d.PackedPath != "作者/另一册.cbz" || d.Tags[0].DisplayName != "![](b) 作者  " || d.Tags[0].Origin != "exhentai" {
		t.Fatalf("图标、空白和同名翻译不影响输出: %+v %v", d, err)
	}
	d, err = s.Detail("ehv:3")
	if err != nil || d.Status != "pending" || d.Tags[0].DisplayName != "新社团" || d.Tags[0].Origin != "ehviewer" {
		t.Fatalf("待整理状态不变: %+v %v", d, err)
	}
}

func TestTagTranslationEdit(t *testing.T) {
	s, _ := editSample(t, "")
	missing, err := s.UpdateTagDefinition(77, new("另一社团"))
	if err != nil || missing != nil {
		t.Fatalf("不存在的定义: %+v %v", missing, err)
	}
	for _, tc := range []struct{ display, status string }{{"![](new)社团", "packed"}, {"另一社团", "organized"}} {
		definition, err := s.UpdateTagDefinition(7, &tc.display)
		if err != nil || definition.ID != 7 || definition.Source != "user" || *definition.DisplayName != tc.display {
			t.Fatalf("更新后定义: %+v %v", definition, err)
		}
		d, err := s.Detail("ehv:1")
		if err != nil || d.Status != tc.status || d.PackedPath != "作者/原件.cbz" || d.Tags[0].DisplayName != tc.display {
			t.Fatalf("修改译名: %+v %v", d, err)
		}
	}
}

func TestTagSyncFailurePreservesPreviousDefinitions(t *testing.T) {
	s, root := editSample(t, `
        CREATE TRIGGER stop_sync BEFORE UPDATE OF status ON manga
        BEGIN SELECT RAISE(ABORT,'模拟状态更新失败'); END;`)
	path := translations(t, s, root)
	for _, payload := range []string{"", `{"artist:test":"新增"} extra`, `{"artist:test":"新增","group:circle":"新译名"}`} {
		if payload != "" {
			if err := os.WriteFile(path, []byte(payload), 0600); err != nil {
				t.Fatal(err)
			}
		}
		result, err := s.SyncTags()
		if err != nil || len(result.Errors) != 1 {
			t.Fatalf("同步失败应在结果中报告: %+v %v", result, err)
		}
		definitions, err := s.TagDefinitions("")
		if err != nil || len(definitions) != 1 || *definitions[0].DisplayName != "社团" {
			t.Fatalf("未回滚定义: %+v %v", definitions, err)
		}
		d, err := s.Detail("ehv:1")
		if err != nil || d.Status != "packed" || d.PackedPath != "作者/原件.cbz" {
			t.Fatalf("旧件信息变更: %+v %v", d, err)
		}
	}
}
