package library_test

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
)

func removeConfirmed(t *testing.T, s *library.Service, gid string) library.Removal {
	t.Helper()
	r, err := s.PrepareRemoval(gid)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.RemoveArchive(gid, r.Confirmation)
	if err != nil || !res.Removed {
		t.Fatal(res, err)
	}
	return r
}

func TestRemovalUsesSavedPathAndLeavesUngroupedWorkAlone(t *testing.T) {
	s, p, path, bin := packedRemoval(t)
	old := readBytes(t, path)
	other := priorCBZ(t, p.Kavita, "New/Book.cbz", "ehv:45")
	for _, folder := range []string{"New", "_unknown"} {
		if err := s.MoveManga("ehv:42", library.MangaMove{TargetFolder: &folder}); err != nil {
			t.Fatal(err)
		}
		r, err := s.PrepareRemoval("ehv:42")
		if err != nil || filepath.Base(filepath.Dir(r.Path)) != "Artist" {
			t.Fatal(r, err)
		}
	}
	removeConfirmed(t, s, "ehv:42")
	if !bytes.Equal(readBytes(t, bin), old) || !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, "New/Book.cbz")), other) {
		t.Fatal("移除了错误的目标")
	}
	if pack, err := s.Pack("ehv:42"); err == nil {
		t.Fatal("未分组却可打包", pack)
	}
}

func TestRemovalAllowsPackingAgain(t *testing.T) {
	s, p, path, bin := packedRemoval(t)
	old := readBytes(t, path)
	if got := removeConfirmed(t, s, "ehv:42"); got.Warning != "" {
		t.Fatal("原件、附件和元数据都一致", got.Warning)
	}
	if r, err := s.Pack("ehv:42"); err != nil || r.Path != ordinary || r.Rebuild || !bytes.Equal(readBytes(t, path), old) || !bytes.Equal(readBytes(t, bin), old) {
		t.Fatal(r, err)
	}
	if string(readBytes(t, filepath.Join(p.Download, "42-Book", "2.jpg"))) != "two" {
		t.Fatal("原件被改写")
	}
}

func TestRemovalAndReplacementRemainIndependent(t *testing.T) {
	const old, newer = "ehv:42", "ehv:45"
	const rel = "作者/四季/2-3.cbz"
	for _, mode := range []string{"首次单本", "已带编号", "手工移走", "旧版有源"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			p := library.Paths{Database: filepath.Join(root, "旧工作库.db"), Kavita: filepath.Join(root, "书库"), Download: filepath.Join(root, "旧下载")}
			next := filepath.Join(root, "新下载")
			for path, content := range map[string]string{
				filepath.Join(p.Download, "42-旧版"): "旧页",
				filepath.Join(p.Download, "44-对照"): "对照页",
				filepath.Join(next, "45-新版"):       "新版页",
			} {
				if err := os.MkdirAll(path, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "1.jpg"), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s := scanLibrary(t, p)
			if report := scan(t, s); report.Result == nil || report.Result.New != 2 {
				t.Fatal(report)
			}
			series, err := s.CreateSeries(library.NewSeries{Name: "四季"})
			if err != nil {
				t.Fatal(err)
			}
			add := func(gid string) {
				t.Helper()
				if err := s.MoveManga(gid, library.MangaMove{TargetFolder: new("作者")}); err != nil {
					t.Fatal(err)
				}
				if gid != "ehv:44" {
					if err := s.AddSeriesMembers(series, []library.SeriesEdit{{GID: gid, Chapter: new("2-3")}}); err != nil {
						t.Fatal(err)
					}
				}
			}
			add(old)
			add("ehv:44")
			if _, err := s.SaveManga(old, library.MangaEdit{Notes: new("旧版备注"), Tags: []library.TagKey{{Namespace: "artist", Name: "甲"}}}); err != nil {
				t.Fatal(err)
			}
			if result, err := s.Pack(old); err != nil || result.Path != rel {
				t.Fatal(result, err)
			}
			control, err := s.Pack("ehv:44")
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(p.Kavita, rel)
			untouched := filepath.Join(p.Kavita, control.Path)
			before, original := readBytes(t, untouched), readBytes(t, path)
			p.Download = next
			if mode == "旧版有源" {
				if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
					t.Fatal(err)
				}
			} else {
				p.Database = filepath.Join(t.TempDir(), "新工作库.db")
				s = scanLibrary(t, p)
				for _, want := range []int{2, 0} {
					if report := targetScan(t, s); report.New != want || report.Verified != 2 {
						t.Fatal(report)
					}
				}
				d, err := s.Detail(old)
				if err != nil || len(d.Series) != 1 {
					t.Fatal(d, err)
				}
				series = d.Series[0].ID
			}
			if report := scan(t, s); report.Result == nil || report.Result.New != 1 {
				t.Fatal(report)
			}
			add(newer)
			bin := filepath.Join(root, "recycled.cbz")
			library.UseTrash(s, func(path string) (string, error) { return bin, os.Rename(path, bin) })
			want := rel
			if mode == "手工移走" {
				if err := os.Rename(path, bin); err != nil {
					t.Fatal(err)
				}
				targetScan(t, s)
				if _, err := s.PrepareRemoval(old); err == nil {
					t.Fatal("缺包仍可移除")
				}
			}
			if mode == "已带编号" || mode == "手工移走" {
				want = "作者/四季/2-3 [ehv_45].cbz"
				if r, err := s.Pack(newer); err != nil || r.Path != want {
					t.Fatal(r, err)
				}
			}
			if mode != "手工移走" {
				r := removeConfirmed(t, s, old)
				if mode != "旧版有源" && r.Warning == "" {
					t.Fatal("未提示唯一存本")
				}
			}
			if r, err := s.Pack(newer); err != nil || r.Path != want {
				t.Fatal(r, err)
			}
			newPath := filepath.Join(p.Kavita, want)
			newData := readBytes(t, newPath)
			if mode == "旧版有源" {
				id, err := s.StartPackAll()
				if err != nil {
					t.Fatal(err)
				}
				if all := awaitPack(t, s, id); all.Failed != 0 {
					t.Fatal(all)
				}
			}
			s = desktop(t, filepath.Dir(p.Database))
			if page, err := s.Resume(); err != nil || page.Total != 3 {
				t.Fatal(page, err)
			}
			oldPath := ""
			if mode == "旧版有源" {
				oldPath = "作者/四季/2-3 [ehv_42].cbz"
			}
			if mode == "手工移走" {
				oldPath = rel
			}
			d, err := s.Detail(old)
			if err != nil || d.PackedPath != oldPath || d.Notes != "旧版备注" || len(d.Tags) != 1 || len(d.Series) != 1 || d.Series[0].Chapter != "2-3" {
				t.Fatal(d, err)
			}
			d, err = s.Detail(newer)
			if err != nil || d.PackedPath != want || d.Notes != "" || len(d.Tags) != 0 {
				t.Fatal(d, err)
			}
			if !bytes.Equal(original, readBytes(t, bin)) || !bytes.Equal(before, readBytes(t, untouched)) || !bytes.Equal(newData, readBytes(t, newPath)) || string(readBytes(t, filepath.Join(next, "45-新版", "1.jpg"))) != "新版页" {
				t.Fatal("替换误写文件")
			}
			z, err := zip.OpenReader(newPath)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			f, err := z.Open("1.jpg")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			content, err := io.ReadAll(f)
			if err != nil || string(content) != "新版页" {
				t.Fatal(string(content), err)
			}
		})
	}
}
