package acceptance_test

import (
	"bytes"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
)

func TestRecoverFromTargetLibrary(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	shelf := filepath.Join(root, "work-library")
	open := func() *library.Service { return library.NewDesktop(nil, filepath.Join(root, "desktop.yaml")) }

	// Use only the eight archived books. No original database, export or downloads.
	books := []struct {
		number, path, title, chapter, subtitle string
	}{
		{"101", "作者/Café・A & B_问_.cbz", "Café|A & B:问?", "", ""},
		{"102", "作者/四季/1.cbz", "四季 1 插曲102", "1", "插曲102"},
		{"103", "作者/四季/2-3.cbz", "四季 2-3 插曲103", "2-3", "插曲103"},
		{"104", "作者/四季/SP04 插曲104.cbz", "四季 SP04 插曲104", "4", "插曲104"},
		{"105", "作者/缺源重建.cbz", "缺源重建", "", ""},
		{"106", "作者/整理106.cbz", "整理106", "", ""},
		{"107", "作者/Café・A & B_问_ [ehv_107].cbz", "Café|A & B:问?", "", ""},
		{"108", "作者/四季/5-6.cbz", "四季 5-6", "5-6", ""},
	}
	combined := append(entries(t, "103", false), entry{"附录.txt", []byte("原版附录")})
	for _, book := range books[:6] {
		contents := entries(t, book.number, false)
		if book.number == "103" {
			contents = combined
		}
		writeArchive(t, filepath.Join(shelf, book.path), contents)
	}
	s := open()
	page, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{
		Database: filepath.Join(root, "work.db"), Kavita: shelf,
	}})
	check(t, err)
	if !page.Writable || page.Total != 0 {
		t.Fatalf("新建工作库应为空 %+v", page)
	}
	scan := func(total, added int) {
		t.Helper()
		before := hashes(t, shelf)
		r := complete(t, s, s.StartTargetScan)
		if r.Total != total || r.New != added || r.Verified != total || len(r.Errors)+len(r.Warnings) != 0 {
			t.Fatalf("扫描 %d 本，应新增 %d 本，实际 %+v", total, added, r)
		}
		if !maps.Equal(before, hashes(t, shelf)) {
			t.Fatal("扫描改变了目标书库")
		}
	}
	scan(6, 6)
	for _, book := range books[6:] {
		writeArchive(t, filepath.Join(shelf, book.path), entries(t, book.number, false))
	}
	scan(8, 2)
	scan(8, 0)
	shutdown(t, s)

	reopened := open()
	defer shutdown(t, reopened)
	resumeWork(t, reopened, root)
	page, err = reopened.List(1)
	check(t, err)
	if page.Total != 8 || page.Stats.Packed != 8 {
		t.Fatalf("重开后应有 8 本已入库作品 %+v", page.Stats)
	}
	series, err := reopened.ListSeries()
	check(t, err)
	if len(series) != 1 || series[0].Name != "四季" || series[0].TargetFolder != "作者" || series[0].Count != 4 {
		t.Fatalf("重开后系列不符 %+v", series)
	}
	for _, book := range books {
		d, err := reopened.Detail("ehv:" + book.number)
		check(t, err)
		if d.PackedPath != book.path || d.TargetFolder != "作者" || d.FinalTitle != book.title || d.SubTitle != book.subtitle ||
			d.Title != "" || d.TitleJapanese != "" || d.SourcePath != "" || d.Category != "Manga" || !strings.EqualFold(d.Language, "ja") {
			t.Fatalf("恢复的作品资料不符 %+v", d)
		}
		if book.chapter == "" {
			if len(d.Series) != 0 {
				t.Fatalf("单本被误认作系列 %+v", d)
			}
		} else if len(d.Series) != 1 || d.Series[0].ID != series[0].ID || d.Series[0].Chapter != book.chapter || d.IsSpecial != (book.number == "104") {
			t.Fatalf("系列章节或特典不符 %+v", d)
		}
	}
	tagged, err := reopened.SearchByTag(1, library.TagKey{Namespace: "artist", Name: "alpha"}, "packed")
	check(t, err)
	single, err := reopened.Detail("ehv:101")
	check(t, err)
	if tagged.Total != 2 || len(single.Tags) != 8 || single.Notes != "手工 <101> & '备注'" {
		t.Fatalf("标签或备注未正确恢复 %+v %+v", tagged, single)
	}

	const path = "作者/四季/2-3.cbz"
	before := hashes(t, shelf)
	_, err = reopened.SaveManga("ehv:103", library.MangaEdit{Notes: new("新版 & <补遗>")})
	check(t, err)
	complete(t, reopened, reopened.StartTargetScan)
	edited, err := reopened.Detail("ehv:103")
	check(t, err)
	if edited.Status != "organized" || edited.Notes != "新版 & <补遗>" || edited.PackedPath != path || !maps.Equal(before, hashes(t, shelf)) {
		t.Fatalf("复扫改变了待重打的资料或文件 %+v", edited)
	}
	packed, err := reopened.Pack("ehv:103")
	check(t, err)
	if !packed.Rebuild || packed.Path != path {
		t.Fatalf("未从原包重建合包 %+v", packed)
	}
	combined[0].data = bytes.Replace(combined[0].data, []byte("手工 &lt;103&gt; &amp; '备注'"), []byte("新版 &amp; &lt;补遗&gt;"), 1)
	checkArchiveEntries(t, filepath.Join(shelf, path), combined)
	after := hashes(t, shelf)
	delete(before, filepath.FromSlash(path))
	delete(after, filepath.FromSlash(path))
	if !maps.Equal(before, after) {
		t.Fatal("无源重打影响了其他文件")
	}
}

func TestRecoveredSpecialWithoutSubtitleRetainsSingleTitlePrefix(t *testing.T) {
	root := t.TempDir()
	shelf := filepath.Join(root, "shelf")
	const rel = "作者/四季/SP04 插曲104.cbz"
	original := entries(t, "104", false)
	writeArchive(t, filepath.Join(shelf, rel), original)
	s := library.NewDesktop(nil, filepath.Join(root, "desktop.yaml"))
	defer shutdown(t, s)
	_, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: filepath.Join(root, "work.db"), Kavita: shelf}})
	check(t, err)
	if got := complete(t, s, s.StartTargetScan); got.New != 1 {
		t.Fatal(got)
	}
	d, err := s.SaveManga("ehv:104", library.MangaEdit{SubTitle: new("")})
	check(t, err)
	if d.SubTitle != "" || d.FinalTitle != "四季 SP04 插曲104" {
		t.Fatal(d)
	}
	result, err := s.Pack(d.GID)
	check(t, err)
	if result.Path != rel || !result.Rebuild {
		t.Fatal("重打重复拼接了特典编号", result)
	}
	original[0].data = bytes.Replace(original[0].data, []byte("  <SubTitle>插曲104</SubTitle>\n"), nil, 1)
	checkArchiveEntries(t, filepath.Join(shelf, rel), original)
	_, err = s.SaveManga(d.GID, library.MangaEdit{FinalTitle: new("四季 SP04 手工书名")})
	check(t, err)
	result, err = s.Pack(d.GID)
	check(t, err)
	if result.Path != "作者/四季/SP04 四季 SP04 手工书名.cbz" {
		t.Fatal("手工标题不应被当作恢复时的组合标题", result)
	}
}
