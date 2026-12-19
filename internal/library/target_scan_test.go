package library_test

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
	"github.com/ulleo/ehv-organizer/internal/tasks"
)

func targetScan(t *testing.T, s *library.Service) *tasks.Result {
	t.Helper()
	p := runScan(t, s, "target_scanning", s.StartTargetScan)
	if p.Status != "completed" || p.Result == nil {
		t.Fatal(p)
	}
	return p.Result
}

func emptyTargetLibrary(t *testing.T, target string) *library.Service {
	t.Helper()
	return scanLibrary(t, library.Paths{Database: filepath.Join(t.TempDir(), "scan.db"), Kavita: target})
}

func TestTargetScanRestoresOnlyTheEffectiveTitleAndPreservesEdits(t *testing.T) {
	source, p := packSetup(t)
	if r, err := source.Pack("ehv:42"); err != nil || r.Path != ordinary {
		t.Fatal(r, err)
	}
	path := filepath.Join(p.Kavita, ordinary)
	before := readBytes(t, path)
	s := emptyTargetLibrary(t, p.Kavita)
	for _, want := range []int{1, 0} {
		got := targetScan(t, s)
		if got.Total != 1 || got.New != want || got.Verified != 1 || len(got.Warnings) != 0 {
			t.Fatal(got)
		}
		d, err := s.Detail("ehv:42")
		if err != nil || d.Status != "packed" || d.Title != "" || d.FinalTitle != "Book" || d.TargetFolder != "Artist" || d.PackedPath != ordinary || d.SourcePath != "" || len(d.Series) > 0 {
			t.Fatal(d, err)
		}
	}
	if _, err := s.SaveManga("ehv:42", library.MangaEdit{Notes: new("保留手记")}); err != nil {
		t.Fatal(err)
	}
	if got := targetScan(t, s); got.Review != 1 || got.Verified != 0 || got.New != 0 {
		t.Fatal(got)
	}
	if d, err := s.Detail("ehv:42"); err != nil || d.Status != "organized" || d.Notes != "保留手记" || d.PackedPath != ordinary {
		t.Fatal(d, err)
	}
	if !bytes.Equal(before, readBytes(t, path)) {
		t.Fatal("扫描改动了书库")
	}
	if r, err := s.Pack("ehv:42"); err != nil || !r.Rebuild || r.Pages != 3 {
		t.Fatal(r, err)
	}
}

func TestTargetScanRecoversSeriesRangesSpecialsAndDistinctTags(t *testing.T) {
	source, p := packSetup(t)
	editPack(t, source, `INSERT INTO manga(gid,title,source_path,target_folder,status,created_at,updated_at)
 SELECT 'ehv:'||value,'别册'||value,source_path,target_folder,status,created_at,updated_at FROM manga,json_each('[43,44,45]')`)
	id, err := source.CreateSeries(library.NewSeries{Name: "四季"})
	if err != nil {
		t.Fatal(err)
	}
	samples := []struct {
		gid, chapter, subtitle, final string
		special                       bool
	}{
		{"ehv:42", "2-3", "秋 & 冬", "四季 2-3 秋 & 冬", false},
		{"ehv:43", "4", "", "别册43", true},
		{"ehv:44", "", "插页", "别册44", false},
		{"ehv:45", "", "", "别册45", true},
	}
	for _, sample := range samples {
		if err := source.AddSeriesMembers(id, []library.SeriesEdit{{GID: sample.gid, Chapter: &sample.chapter}}); err != nil {
			t.Fatal(err)
		}
		if _, err := source.SaveManga(sample.gid, library.MangaEdit{SubTitle: &sample.subtitle, IsSpecial: &sample.special, Tags: []library.TagKey{{Namespace: "artist", Name: "a"}, {Namespace: "cosplayer", Name: "b"}}}); err != nil {
			t.Fatal(err)
		}
	}
	editPack(t, source, "UPDATE tag_definitions SET display_name='甲 & 乙' WHERE name='a'")
	for _, sample := range samples {
		if _, err := source.Pack(sample.gid); err != nil {
			t.Fatal(err)
		}
	}
	s := emptyTargetLibrary(t, p.Kavita)
	if got := targetScan(t, s); got.New != 4 || got.Verified != 4 {
		t.Fatal(got)
	}
	if all, err := s.ListSeries(); err != nil || len(all) != 1 || all[0].Name != "四季" || all[0].Count != 4 {
		t.Fatal(all, err)
	}
	for _, sample := range samples {
		d, err := s.Detail(sample.gid)
		if err != nil || d.FinalTitle != sample.final || d.IsSpecial != sample.special || d.SubTitle != sample.subtitle || len(d.Series) != 1 || d.Series[0].Chapter != sample.chapter || len(d.Tags) != 2 || d.Tags[0].DisplayName != "甲 & 乙" || d.Tags[0].Origin != "" {
			t.Fatal(d, err)
		}
		path := filepath.Join(p.Kavita, d.PackedPath)
		before := readBytes(t, path)
		if result, err := s.Pack(sample.gid); err != nil || result.Path != d.PackedPath || !bytes.Equal(before, readBytes(t, path)) {
			t.Fatal(result, err)
		}
	}
	if got := targetScan(t, s); got.New != 0 || got.Verified != 4 {
		t.Fatal(got)
	}
}

func TestTargetScanRejectsEveryConflictingCandidateBeforePackAll(t *testing.T) {
	for _, duplicate := range []string{"A", "Z"} {
		t.Run(duplicate, func(t *testing.T) {
			s, p := packSetup(t)
			contents := strings.ReplaceAll(currentXML, "\n  <Notes>Updated notes</Notes>", "")
			good := strings.ReplaceAll(contents, "ehv:42", "ehv:9")
			files := map[string][]byte{}
			for rel, xml := range map[string]string{ordinary: contents, duplicate + "/Book.cbz": contents, "其他/Book.cbz": good} {
				path := filepath.Join(p.Kavita, rel)
				writeLegacy(t, path, oldEntry{"COMICINFO.XML", xml, zip.Deflate}, oldEntry{"1.jpg", "old", zip.Store})
				files[path] = readBytes(t, path)
			}
			priorCBZ(t, p.Kavita, "来源不明.cbz")
			priorCBZ(t, p.Kavita, "重复描述.cbz", "ehv:1", "ehv:1")
			writeLegacy(t, filepath.Join(p.Kavita, "仅附件/Book.cbz"), oldEntry{"ComicInfo.xml", strings.ReplaceAll(contents, "ehv:42", "ehv:2"), zip.Store}, oldEntry{"text.txt", "notes", zip.Store})
			bad := filepath.Join(p.Kavita, "损坏/Book.cbz")
			writeLegacy(t, bad, oldEntry{"ComicInfo.xml", strings.ReplaceAll(contents, "ehv:42", "ehv:3"), zip.Store}, oldEntry{"1.jpg", "page42", zip.Store})
			if err := os.WriteFile(bad, bytes.Replace(readBytes(t, bad), []byte("page42"), []byte("page43"), 1), 0600); err != nil {
				t.Fatal(err)
			}
			got := targetScan(t, s)
			if got.Total != 7 || got.New != 1 || got.Verified != 1 || got.Review != 6 || len(got.Warnings) != 6 || !strings.Contains(strings.Join(got.Warnings, " "), "CRC") {
				t.Fatal(got)
			}
			if d, err := s.Detail("ehv:42"); err != nil || d.PackedPath != "" {
				t.Fatal(d, err)
			}
			if p, err := s.List(1); err != nil || p.Total != 2 {
				t.Fatal(p, err)
			}
			if done := runScan(t, s, "packing", s.StartPackAll); done.Status != "completed" {
				t.Fatal(done)
			}
			for path, want := range files {
				if !bytes.Equal(readBytes(t, path), want) {
					t.Fatal("全库打包写入了候选", path)
				}
			}
		})
	}
}

func TestTargetScanFollowsOnlyProvenMoves(t *testing.T) {
	for _, mode := range []string{"packed", "recovered", "edited", "regrouped", "changed", "copy", "unproven", "deep"} {
		t.Run(mode, func(t *testing.T) {
			s, p := packSetup(t)
			if mode == "unproven" || mode == "deep" {
				xml := strings.ReplaceAll(currentXML, "\n  <Notes>Updated notes</Notes>", "")
				writeLegacy(t, filepath.Join(p.Kavita, ordinary), oldEntry{"ComicInfo.xml", xml, zip.Store}, oldEntry{"1.jpg", "old", zip.Store})
				editPack(t, s, "UPDATE manga SET packed_path=?,status='packed'", ordinary)
				if mode == "deep" {
					if done := runScan(t, s, "deep_scanning", s.StartDeepScan); done.Result == nil || done.Result.Verified != 1 {
						t.Fatal(done)
					}
				}
			} else {
				if _, err := s.Pack("ehv:42"); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "recovered" || mode == "edited" {
				s = emptyTargetLibrary(t, p.Kavita)
				if got := targetScan(t, s); got.New != 1 {
					t.Fatal(got)
				}
			}
			if mode == "edited" {
				if _, err := s.SaveManga("ehv:42", library.MangaEdit{Notes: new("我的改动")}); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "regrouped" {
				if err := s.MoveManga("ehv:42", library.MangaMove{TargetFolder: new("用户选择")}); err != nil {
					t.Fatal(err)
				}
			}
			next := desktop(t, filepath.Dir(s.Settings().Database))
			if _, err := next.Resume(); err != nil {
				t.Fatal(err)
			}
			s = next
			const changed = "Team/Book.cbz"
			from, to := filepath.Join(p.Kavita, ordinary), filepath.Join(p.Kavita, changed)
			if err := os.Mkdir(filepath.Dir(to), 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "copy" {
				if err := os.WriteFile(to, readBytes(t, from), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
			if mode == "changed" {
				xml := strings.ReplaceAll(currentXML, "\n  <Notes>Updated notes</Notes>", "")
				writeLegacy(t, to, oldEntry{"ComicInfo.xml", xml, zip.Store}, oldEntry{"1.jpg", "new", zip.Store})
			}
			got := targetScan(t, s)
			d, err := s.Detail("ehv:42")
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "packed", "recovered", "deep":
				if got.Moved != 1 || got.Verified != 1 || d.TargetFolder != "Team" || d.PackedPath != changed || d.Status != "packed" {
					t.Fatal(got, d)
				}
			case "edited":
				if got.Moved != 1 || d.Notes != "我的改动" || d.TargetFolder != "Team" || d.PackedPath != changed || d.Status != "organized" {
					t.Fatal(got, d)
				}
				if r, err := s.Pack(d.GID); err != nil || r.Path != changed || !r.Rebuild {
					t.Fatal(r, err)
				}
			default:
				if got.Moved != 0 || got.Review == 0 || d.PackedPath != ordinary || d.TargetFolder == "Team" {
					t.Fatal(got, d)
				}
			}
		})
	}
}

func TestTargetScanDistinguishesMissingFromUnverifiedAndKeepsReservation(t *testing.T) {
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
	offline := p.Kavita + "-offline"
	if err := os.Rename(p.Kavita, offline); err != nil {
		t.Fatal(err)
	}
	if got := targetScan(t, s); got.Missing != 0 || got.Unverified != 1 {
		t.Fatal(got)
	}
	if d, err := s.Detail("ehv:42"); err != nil || d.Status != "packed" || d.PackedPath != ordinary {
		t.Fatal(d, err)
	}
	if err := os.Mkdir(p.Kavita, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(p.Kavita, "Artist")
	if err := os.Symlink(filepath.Join(offline, "Artist"), link); err == nil {
		if got := targetScan(t, s); got.Missing != 0 || got.Unverified == 0 || got.Verified != 0 {
			t.Fatal(got)
		}
		if d, err := s.Detail("ehv:42"); err != nil || d.Status != "packed" {
			t.Fatal(d, err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	if got := targetScan(t, s); got.Missing != 1 || got.Unverified != 0 || got.StalePacked != 1 {
		t.Fatal(got)
	}
	if d, err := s.Detail("ehv:42"); err != nil || d.Status != "organized" || d.PackedPath != ordinary {
		t.Fatal(d, err)
	}
	editPack(t, s, `INSERT INTO manga(gid,title,source_path,status,target_folder,created_at,updated_at)
 SELECT 'ehv:43',title,source_path,status,target_folder,created_at,updated_at FROM manga`)
	if r, err := s.Pack("ehv:43"); err != nil || r.Path != "Artist/Book [ehv_43].cbz" {
		t.Fatal(r, err)
	}
}

func TestTargetScanKeepsOriginalProofAcrossReplacementAndLibrarySwitch(t *testing.T) {
	for _, mode := range []string{"replaced", "different-library", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			old := filepath.Join(root, ordinary)
			writeLegacy(t, old, oldEntry{"ComicInfo.xml", currentXML, zip.Store}, oldEntry{"1.jpg", "original", zip.Store})
			original := readBytes(t, old)
			s := emptyTargetLibrary(t, root)
			if got := targetScan(t, s); got.New != 1 {
				t.Fatal(got)
			}
			current := old
			if mode == "different-library" {
				root = t.TempDir()
				current = filepath.Join(root, ordinary)
			}
			data := "replacement"
			if mode == "duplicate" {
				current = filepath.Join(root, "副本", ordinary)
				data = "original"
			}
			writeLegacy(t, current, oldEntry{"ComicInfo.xml", currentXML, zip.Store}, oldEntry{"1.jpg", data, zip.Store})
			candidate := readBytes(t, current)
			originalDownload := t.TempDir()
			gallery := filepath.Join(originalDownload, "42-Book")
			if err := os.Mkdir(gallery, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(gallery, "1.jpg"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			settings := s.Settings()
			settings.Download = originalDownload
			settings.Kavita = root
			if _, err := s.Configure(library.Setup{Mode: "save", Paths: settings}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if got := targetScan(t, s); got.Review == 0 || got.Verified != 0 {
					t.Fatal(got)
				}
				if got := runScan(t, s, "deep_scanning", s.StartDeepScan); got.Result == nil || got.Result.RestoredPacked != 0 || len(got.Result.SourceCandidates) != 1 {
					t.Fatal(got, got.Result)
				}
				d, err := s.Detail("ehv:42")
				if err != nil || d.SourcePath != "" || d.PackedPath != ordinary || d.Status != "organized" {
					t.Fatal(d, err)
				}
				if _, err := s.Pack(d.GID); err == nil {
					t.Fatal("不应写入存疑包")
				}
				if !bytes.Equal(readBytes(t, current), candidate) {
					t.Fatal("存疑包被改写")
				}
			}
			if mode == "duplicate" {
				if err := os.Rename(current, filepath.Join(root, "backup.zip")); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(current, original, 0600); err != nil {
				t.Fatal(err)
			}
			if got := targetScan(t, s); got.Verified != 1 || got.Review != 0 {
				t.Fatal(got)
			}
		})
	}
}

func TestTargetScanRollsBackFailedCommitAndRetainsNoPartialSeries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "作者", "四季", "2-3.cbz")
	const seriesXML = `<?xml version='1.0' encoding='utf-8'?>
<ComicInfo>
  <Title>四季 2-3</Title>
  <Series>四季</Series>
  <Number>2-3</Number>
  <Tags>tag:秋</Tags>
  <Gid>ehv:42</Gid>
</ComicInfo>`
	writeLegacy(t, path, oldEntry{"ComicInfo.xml", seriesXML, zip.Store}, oldEntry{"1.jpg", "only page", zip.Store})
	content := readBytes(t, path)
	s := emptyTargetLibrary(t, root)
	editPack(t, s, `CREATE TABLE fail(gid TEXT REFERENCES manga(gid) DEFERRABLE INITIALLY DEFERRED);
 CREATE TRIGGER reject AFTER INSERT ON manga BEGIN INSERT INTO fail VALUES('missing'); END;`)
	done := runScan(t, s, "target_scanning", s.StartTargetScan)
	if done.Status != "failed" || done.Result != nil || !strings.Contains(done.Message, "回滚") {
		t.Fatal(done)
	}
	if !bytes.Equal(readBytes(t, path), content) {
		t.Fatal("提交失败影响了存本")
	}
	reopened := desktop(t, filepath.Dir(s.Settings().Database))
	if page, err := reopened.Resume(); err != nil || page.Total != 0 {
		t.Fatal(page, err)
	}
	if all, err := reopened.ListSeries(); err != nil || len(all) > 0 {
		t.Fatal(all, err)
	}
	if tags, err := reopened.TagDefinitions("tag"); err != nil || len(tags) > 0 {
		t.Fatal(tags, err)
	}
	editPack(t, reopened, "DROP TRIGGER reject")
	if got := targetScan(t, reopened); got.Verified != 1 || got.New != 1 {
		t.Fatal(got)
	}
}

func TestTargetScanCannotProveAMoveWithUncoveredSourceGroup(t *testing.T) {
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(p.Kavita, "Artist"), filepath.Join(p.Kavita, "Team")); err != nil {
		t.Fatal(err)
	}
	hidden := filepath.Join(p.Kavita, "Artist")
	empty := filepath.Join(p.Kavita, "empty")
	if err := os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(empty, hidden); err != nil {
		t.Skip(err)
	}
	got := targetScan(t, s)
	d, err := s.Detail("ehv:42")
	if err != nil || got.Moved != 0 || got.Unverified == 0 || got.Missing != 0 || d.PackedPath != ordinary || d.Status != "packed" {
		t.Fatal(got, d, err)
	}
}

func TestTargetScanOnlyXMLChangesKeepTheRegisteredCopyUsable(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ordinary)
	writeLegacy(t, path, oldEntry{"ComicInfo.xml", currentXML, zip.Store}, oldEntry{"1.jpg", "page", zip.Store})
	s := emptyTargetLibrary(t, root)
	if got := targetScan(t, s); got.New != 1 {
		t.Fatal(got)
	}
	modified := strings.ReplaceAll(currentXML, "Updated notes", "外部改动")
	writeLegacy(t, path, oldEntry{"ComicInfo.xml", modified, zip.Store}, oldEntry{"1.jpg", "page", zip.Store})
	if got := targetScan(t, s); got.Review != 1 || got.Verified != 0 || got.StalePacked != 1 {
		t.Fatal(got)
	}
	if d, err := s.Detail("ehv:42"); err != nil || d.Notes != "Updated notes" || d.PackedPath != ordinary || d.Status != "organized" {
		t.Fatal(d, err)
	}
	if r, err := s.Pack("ehv:42"); err != nil || !r.Rebuild || r.Path != ordinary {
		t.Fatal(r, err)
	}
	if got := targetScan(t, s); got.Verified != 1 || got.New != 0 {
		t.Fatal(got)
	}
}

func TestTargetScanRequiresWritableLibraryAndAConfiguredTarget(t *testing.T) {
	s := emptyTargetLibrary(t, "")
	if id, err := s.StartTargetScan(); err == nil || id != "" || !strings.Contains(err.Error(), "目标书库") {
		t.Fatal(id, err)
	}
	readonly := library.New(func() (string, error) { return s.Settings().Database, nil })
	if page, err := readonly.Open(); err != nil || page.Writable {
		t.Fatal(page, err)
	}
	if id, err := readonly.StartTargetScan(); err == nil || id != "" || !strings.Contains(err.Error(), "可写") {
		t.Fatal(id, err)
	}
}

func TestDeepScanProtectsChangedPagesUntilConfirmedByTargetScan(t *testing.T) {
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Kavita, ordinary)
	original := readBytes(t, path)
	xml := strings.ReplaceAll(currentXML, "\n  <Notes>Updated notes</Notes>", "")
	writeLegacy(t, path, oldEntry{"ComicInfo.xml", xml, zip.Store}, oldEntry{"2.jpg", "other book", zip.Store})
	replaced := readBytes(t, path)
	if got := runScan(t, s, "deep_scanning", s.StartDeepScan); got.Result == nil || got.Result.StalePacked != 1 || got.Result.Verified != 0 {
		t.Fatal(got, got.Result)
	}
	if _, err := s.Pack("ehv:42"); err == nil || !bytes.Equal(readBytes(t, path), replaced) {
		t.Fatal("重打覆盖了深度校验发现的存疑包", err)
	}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if got := targetScan(t, s); got.Verified != 1 || got.RestoredPacked != 1 {
		t.Fatal(got)
	}
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
}

func TestIncompleteTargetScanKeepsDuplicateProtection(t *testing.T) {
	root := t.TempDir()
	s := emptyTargetLibrary(t, root)
	for _, folder := range []string{"A", "B"} {
		writeLegacy(t, filepath.Join(root, folder, "Book.cbz"), oldEntry{"ComicInfo.xml", currentXML, zip.Store}, oldEntry{"1.jpg", folder, zip.Store})
	}
	if got := targetScan(t, s); got.Review != 2 || got.Verified != 0 {
		t.Fatal(got)
	}
	hidden := filepath.Join(root, "B")
	saved := filepath.Join(t.TempDir(), "B")
	if err := os.Rename(hidden, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(saved, hidden); err != nil {
		t.Skip(err)
	}
	if got := targetScan(t, s); got.Unverified == 0 || got.Verified != 0 || got.New != 0 || got.Review != 1 {
		t.Fatal("未完整复扫不应确认重复编号的归属", got)
	}
	if _, err := s.PrepareRemoval("ehv:42"); err == nil {
		t.Fatal("存疑包不应允许移除")
	}
	if err := os.Remove(hidden); err != nil {
		t.Fatal(err)
	}
	if got := targetScan(t, s); got.Verified != 1 || got.New != 1 {
		t.Fatal(got)
	}
	if _, err := s.PrepareRemoval("ehv:42"); err != nil {
		t.Fatal(err)
	}
}

func TestNewPackAtVacatedPathDoesNotInheritConflict(t *testing.T) {
	s, p := packSetup(t)
	path := filepath.Join(p.Kavita, ordinary)
	priorCBZ(t, p.Kavita, ordinary, "ehv:42", "ehv:9")
	if got := targetScan(t, s); got.Review != 1 || got.Verified != 0 {
		t.Fatal(got)
	}
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if packed, err := s.Pack("ehv:42"); err != nil || packed.Path != ordinary {
		t.Fatal(packed, err)
	}
	if _, err := s.PrepareRemoval("ehv:42"); err != nil {
		t.Fatal("新包误继承了已移走文件的冲突", err)
	}
	if got := runScan(t, s, "deep_scanning", s.StartDeepScan); got.Result == nil || got.Result.Verified != 1 {
		t.Fatal(got, got.Result)
	}
}

func TestTargetScanRestoresTagIdentityWhenTranslationContainsColon(t *testing.T) {
	root := t.TempDir()
	xml := strings.Replace(currentXML, "  <Notes>", "  <Tags>A:B(female:foo), 译名(artist-name:test:more), tag:sample (alt)</Tags>\n  <Notes>", 1)
	writeLegacy(t, filepath.Join(root, ordinary), oldEntry{"ComicInfo.xml", xml, zip.Store}, oldEntry{"1.jpg", "page", zip.Store})
	s := emptyTargetLibrary(t, root)
	if got := targetScan(t, s); got.Verified != 1 || got.New != 1 {
		t.Fatal(got)
	}
	for _, tag := range []library.TagKey{{Namespace: "female", Name: "foo"}, {Namespace: "artist-name", Name: "test:more"}, {Namespace: "tag", Name: "sample (alt)"}} {
		if page, err := s.SearchByTag(1, tag, "packed"); err != nil || page.Total != 1 {
			t.Fatal("无法按恢复的类别和原名查找", tag, page, err)
		}
	}
}

func TestTargetScanReportsIncompleteTranslatedTag(t *testing.T) {
	root := t.TempDir()
	xml := strings.Replace(currentXML, "  <Notes>", "  <Tags>A:B(female:foo</Tags>\n  <Notes>", 1)
	writeLegacy(t, filepath.Join(root, ordinary), oldEntry{"ComicInfo.xml", xml, zip.Store}, oldEntry{"1.jpg", "page", zip.Store})
	s := emptyTargetLibrary(t, root)
	if got := targetScan(t, s); got.New != 0 || got.Review != 1 {
		t.Fatal("标签不完整时不应猜测类别", got)
	}
}

func TestSpecialLiteralTitleOfLegacyWorkStaysIntact(t *testing.T) {
	s, p := packSetup(t)
	const original = "Artist/四季/SP04 四季 SP04 插曲104.cbz"
	writeLegacy(t, filepath.Join(p.Kavita, original), oldEntry{"ComicInfo.xml", priorXML, zip.Store}, oldEntry{"1.jpg", "page", zip.Store})
	editPack(t, s, `INSERT INTO series(id,name,target_folder,created_at) VALUES(1,'四季','Artist',CURRENT_TIMESTAMP);
 INSERT INTO manga_series(manga_gid,series_id,chapter) VALUES('ehv:42',1,'4');
 UPDATE manga SET title='',final_title='四季 SP04 插曲104',is_special=1,packed_path=?`, original)
	if got, err := s.Pack("ehv:42"); err != nil || got.Path != original {
		t.Fatal("旧记录的手工标题被误认为自动拼接的标题", got, err)
	}
}
