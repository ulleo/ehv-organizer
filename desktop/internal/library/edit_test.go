package library_test

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

func editSample(t *testing.T, extra string) (*library.Service, string) {
	t.Helper()
	root := t.TempDir()
	legacy := makeLegacy(t, root, "UPDATE manga SET target_folder='作者',language='JA';"+extra)
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "gone"), Export: filepath.Join(root, "export.db"), Kavita: filepath.Join(root, "书库")}
	// Synthetic sample files belong to the isolated fixture before it is opened.
	source := filepath.Join(p.Download, "1", "1.jpg")
	archive := filepath.Join(p.Kavita, "作者", "原件.cbz")
	for _, path := range []string{source, archive, p.Export} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{source, archive, p.Export, legacy} {
		before := readBytes(t, path)
		t.Cleanup(func() {
			if !bytes.Equal(before, readBytes(t, path)) {
				t.Errorf("编辑改写了 %s", path)
			}
		})
	}
	s := desktop(t, root)
	if _, err := s.Configure(library.Setup{Mode: "import", LegacyDatabase: legacy, Paths: p}); err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestEditSaveAndReopen(t *testing.T) {
	s, root := editSample(t, "")
	d, err := s.SaveManga("ehv:1", library.MangaEdit{Title: new("新题"), FinalTitle: new("四季"), TitleJapanese: new("原題"), Language: new("japanese")})
	if err != nil || d.Status != "packed" || d.Title != "新题" || d.Notes != "手工" || len(d.Tags) != 1 || len(d.Series) != 1 {
		t.Fatalf("编号章节的输出没有变化: %+v %v", d, err)
	}
	d, err = s.SaveManga("ehv:1", library.MangaEdit{SubTitle: new("夏秋"), Notes: new(""), Category: new("Manga")})
	if err != nil || d.Status != "organized" || d.PackedPath != "作者/原件.cbz" {
		t.Fatalf("应待重打并保留旧路径: %+v %v", d, err)
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	d, err = s.Detail("ehv:1")
	if err != nil || d.TitleJapanese != "原題" || d.Title != "新题" || d.FinalTitle != "四季" || d.SubTitle != "夏秋" || d.Notes != "" || d.Language != "japanese" || d.Category != "Manga" || d.Status != "organized" || !d.SourceExists {
		t.Fatalf("重启后详情: %+v %v", d, err)
	}
	db, err := sql.Open("sqlite", s.Settings().Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var cleared bool
	if err := db.QueryRow("SELECT notes IS NULL FROM manga WHERE gid='ehv:1'").Scan(&cleared); err != nil || !cleared {
		t.Fatal("清空备注应写为 NULL", err)
	}
}

func TestEditStatusCannotGrantPackedOrWriteToReadOnly(t *testing.T) {
	s, _ := editSample(t, "UPDATE manga_series SET chapter=NULL")
	d, err := s.SaveManga("ehv:1", library.MangaEdit{FinalTitle: new("变更文件名")})
	if err != nil || d.Status != "organized" || d.PackedPath != "作者/原件.cbz" {
		t.Fatalf("只有路径改变时也需待重打: %+v %v", d, err)
	}
	for _, status := range []string{"packed", "error", "organized", "pending", "packed"} {
		old := d.Status
		d, err = s.SaveManga("ehv:1", library.MangaEdit{Status: &status})
		if status == "packed" {
			status = old
		}
		if err != nil || d.Status != status {
			t.Fatalf("编辑状态 %s: %+v %v", status, d, err)
		}
	}
	if _, err = s.SaveManga("ehv:1", library.MangaEdit{Status: new("other")}); err == nil {
		t.Fatal("接受了无效状态")
	}
	readonly := library.New(func() (string, error) { return s.Settings().Database, nil })
	if _, err := readonly.Open(); err != nil {
		t.Fatal(err)
	}
	if _, err := readonly.SaveManga("ehv:1", library.MangaEdit{Notes: new("只读")}); err == nil {
		t.Fatal("只读打开不应允许保存")
	}
}

func TestEditTagsPreserveOriginsAndDeduplicateByNamespace(t *testing.T) {
	s, _ := editSample(t, `INSERT INTO tag_definitions VALUES(8,'artist','circle','作者','ehtagtranslation','2026-01-01','2026-01-01');
 INSERT INTO tags VALUES(10,'ehv:1',8,'ehviewer','2026-01-01');`)
	artist := library.TagKey{Namespace: "artist", Name: "circle"}
	group := library.TagKey{Namespace: "group", Name: "circle"}
	custom := library.TagKey{Namespace: "tag", Name: "自定义"}
	d, err := s.SaveManga("ehv:1", library.MangaEdit{Tags: []library.TagKey{artist, group, artist}})
	if err != nil || d.Status != "packed" || len(d.Tags) != 2 || d.Tags[1].Origin != "ehviewer" || d.Tags[0].ID != 9 {
		t.Fatalf("同一组标签应保留原顺序、来源和状态: %+v %v", d, err)
	}
	for _, manual := range []bool{true, false} {
		d, err = s.SetTagManual("ehv:1", artist, manual)
		if err != nil || d.Status != "packed" || (d.Tags[1].Origin == "manual") != manual || !manual && d.Tags[1].Origin != "" {
			t.Fatalf("仅修改来源: %+v %v", d, err)
		}
	}
	if _, err = s.SetTagManual("ehv:1", custom, true); err == nil {
		t.Fatal("不存在的标签不应接受来源变更")
	}
	d, err = s.SaveManga("ehv:1", library.MangaEdit{Tags: []library.TagKey{artist, custom, custom}})
	if err != nil || d.Status != "organized" || len(d.Tags) != 2 || d.Tags[0].DisplayName != "作者" || d.Tags[0].Origin != "" || d.Tags[1].Origin != "manual" || d.Tags[1].Name != "自定义" {
		t.Fatalf("替换、去重与新增手动标签: %+v %v", d, err)
	}
	if _, err = s.SaveManga("ehv:1", library.MangaEdit{Notes: new("失败"), Tags: []library.TagKey{{Namespace: "artist", Name: " "}}}); err == nil {
		t.Fatal("接受了空名称")
	}
	d, err = s.Detail("ehv:1")
	if err != nil || d.Notes != "手工" || len(d.Tags) != 2 {
		t.Fatalf("失败时回滚整次编辑: %+v %v", d, err)
	}
	d, err = s.SaveManga("ehv:1", library.MangaEdit{Tags: []library.TagKey{}})
	if err != nil || len(d.Tags) != 0 {
		t.Fatalf("显式清空: %+v %v", d, err)
	}
}

func TestEditMergesConcurrentAutoTagsEvenWithoutTimestampChange(t *testing.T) {
	s, _ := editSample(t, `INSERT INTO tag_definitions VALUES(8,'artist','circle','作者','user','2026-01-01','2026-01-01');
 INSERT INTO tags VALUES(10,'ehv:1',8,'exhentai','2026-01-01');`)
	original := []library.TagKey{{Namespace: "group", Name: "circle"}}
	d, err := s.SaveManga("ehv:1", library.MangaEdit{OriginalTags: original, Tags: []library.TagKey{{Namespace: "tag", Name: "新手动"}}})
	if err != nil || len(d.Tags) != 2 || d.Tags[0].Origin != "exhentai" || d.Tags[1].Origin != "manual" {
		t.Fatalf("标签草稿应合并后来新增的自动标签: %+v %v", d, err)
	}
}

func TestEditLegacyWebAddress(t *testing.T) {
	s, _ := editSample(t, "UPDATE manga SET token='abc'")
	d, err := s.SaveManga("ehv:1", library.MangaEdit{URL: new("https://exhentai.org/g/1/abc")})
	if err != nil || d.Status != "packed" {
		t.Fatalf("相同的来源网址: %+v %v", d, err)
	}
	d, err = s.SaveManga("ehv:1", library.MangaEdit{URL: new("https://example.invalid/test")})
	if err != nil || d.Status != "organized" {
		t.Fatalf("更改网址影响 ComicInfo: %+v %v", d, err)
	}
}

func TestManualAdditionWinsConcurrentAutomaticTag(t *testing.T) {
	s, _ := editSample(t, `INSERT INTO tag_definitions VALUES(8,'tag','new','新增','user','2026-01-01','2026-01-01');
 INSERT INTO tags VALUES(10,'ehv:1',8,'exhentai','2026-01-01');`)
	original := []library.TagKey{{Namespace: "group", Name: "circle"}}
	tags := append(original, library.TagKey{Namespace: "tag", Name: "new"})
	d, err := s.SaveManga("ehv:1", library.MangaEdit{OriginalTags: original, Tags: tags})
	if err != nil || len(d.Tags) != 2 || d.Tags[1].ID != 10 || d.Tags[1].Origin != "manual" || d.Status != "packed" {
		t.Fatalf("同名自动标签没有保留手动来源和入库状态：%+v %v", d, err)
	}
}
