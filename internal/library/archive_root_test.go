package library_test

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
)

func TestLostPublicationInNewLibraryPreservesOriginalForRetry(t *testing.T) {
	s, p := packSetup(t)
	old := priorCBZ(t, p.Kavita, ordinary)
	editPack(t, s, "UPDATE manga SET packed_path=?,status='packed'", ordinary)
	newRoot := t.TempDir()
	s = switchArchiveRoot(t, s, newRoot)
	disk := library.PackStorage{Commit: func(tx *sql.Tx) error {
		if err := tx.Commit(); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(newRoot, ordinary), filepath.Join(newRoot, "moved.cbz")); err != nil {
			t.Fatal(err)
		}
		return nil
	}}
	if _, err := packWith(t, s, disk); err == nil {
		t.Fatal("提交后目标丢失仍报告成功")
	}
	s = switchArchiveRoot(t, s, p.Kavita)
	d, err := s.Detail("ehv:42")
	if err != nil || d.PackedPath != ordinary || d.Status != "organized" || !bytes.Equal(old, readBytes(t, filepath.Join(p.Kavita, ordinary))) {
		t.Fatalf("未恢复原库旧件登记：%+v %v", d, err)
	}
	if result, err := s.Pack("ehv:42"); err != nil || result.Path != ordinary {
		t.Fatalf("重试没有沿用原件：%+v %v", result, err)
	}
}

func switchArchiveRoot(t *testing.T, s *library.Service, root string) *library.Service {
	t.Helper()
	p := s.Settings()
	p.Kavita = root
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
		t.Fatal(err)
	}
	next := desktop(t, filepath.Dir(p.Database))
	if _, err := next.Resume(); err != nil {
		t.Fatal(err)
	}
	return next
}

func TestScanAfterLibrarySwitchRetainsMissingSourceAndRegisteredPath(t *testing.T) {
	s, p := rebuildSetup(t, ordinary)
	before := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
	editPack(t, s, "UPDATE manga SET status='packed'")
	s = switchArchiveRoot(t, s, t.TempDir())
	for range 2 {
		got := scan(t, s)
		d, err := s.Detail("ehv:42")
		if got.Status != "completed" || got.Result.Removed != 0 || err != nil || d.Status != "organized" || d.PackedPath != ordinary || d.Notes != "Updated notes" {
			t.Fatalf("切换空书库后复扫：%+v %+v %v", got.Result, d, err)
		}
	}
	if !bytes.Equal(before, readBytes(t, filepath.Join(p.Kavita, ordinary))) {
		t.Fatal("复扫改变了旧书库")
	}
	s = switchArchiveRoot(t, s, p.Kavita)
	if err := os.Rename(filepath.Join(p.Kavita, ordinary), filepath.Join(p.Kavita, "moved.cbz")); err != nil {
		t.Fatal(err)
	}
	if got := scan(t, s); got.Status != "completed" || got.Result.Removed != 1 {
		t.Fatalf("原书库确认双缺失后未清理：%+v", got)
	}
}

func TestLibrarySwitchCannotClaimForeignArchiveWithoutID(t *testing.T) {
	for _, withSource := range []bool{false, true} {
		var s *library.Service
		var p library.Paths
		if withSource {
			s, p = packSetup(t)
			editPack(t, s, "UPDATE manga SET packed_path=?,status='packed'", ordinary)
		} else {
			s, p = rebuildSetup(t, ordinary)
		}
		old := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
		newRoot := t.TempDir()
		foreign := priorCBZ(t, newRoot, ordinary)
		s = switchArchiveRoot(t, s, newRoot)
		if withSource {
			r, err := s.Pack("ehv:42")
			if err != nil || r.Rebuild || r.Path != suffixed {
				t.Errorf("有源改用带 GID 的候选名：%+v %v", r, err)
			}
		} else {
			id, err := s.StartBatchPack([]string{"ehv:42"})
			if err != nil {
				t.Fatal(err)
			}
			if got := awaitPack(t, s, id); got.Success != 0 || got.Failed != 1 {
				t.Errorf("缺源不得重建未核验的旧包：%+v", got)
			}
			if d, err := s.Detail("ehv:42"); err != nil || d.Status != "organized" || d.PackedPath != ordinary {
				t.Errorf("未保留原登记：%+v %v", d, err)
			}
		}
		if !bytes.Equal(old, readBytes(t, filepath.Join(p.Kavita, ordinary))) || !bytes.Equal(foreign, readBytes(t, filepath.Join(newRoot, ordinary))) {
			t.Error("覆盖了旧库原件或新库外来件")
		}
	}
}

func TestOnlyVerifiedOrRepackedWorksFollowNewLibrary(t *testing.T) {
	for _, verify := range []bool{false, true} {
		s, p := rebuildSetup(t, ordinary)
		old := priorCBZ(t, p.Kavita, "Artist/Untouched.cbz")
		editPack(t, s, `INSERT INTO manga(gid,title,source_path,target_folder,packed_path,status,created_at,updated_at)
		 VALUES('ehv:43','Untouched',?,'Artist','Artist/Untouched.cbz','packed',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, filepath.Join(p.Download, "43-Untouched"))
		newRoot := t.TempDir()
		path := filepath.Join(newRoot, ordinary)
		if verify {
			writeLegacy(t, path, oldEntry{"1.jpg", "owned", 0}, oldEntry{"ComicInfo.xml", currentXML, 0})
		} else {
			priorCBZ(t, newRoot, ordinary, "ehv:42")
		}
		s = switchArchiveRoot(t, s, newRoot)
		if verify {
			if got := scan(t, s); got.Status != "completed" || got.Result.RestoredPacked != 1 {
				t.Fatalf("新书库核验失败：%+v", got)
			}
		} else if r, err := s.Pack("ehv:42"); err != nil || !r.Rebuild {
			t.Fatalf("新书库重建失败：%+v %v", r, err)
		}
		if err := os.Rename(path, filepath.Join(newRoot, "moved.cbz")); err != nil {
			t.Fatal(err)
		}
		s = switchArchiveRoot(t, s, newRoot)
		if got := scan(t, s); got.Status != "completed" || got.Result.Removed != 1 {
			t.Fatalf("仅可清理已迁入新库且确认双缺失的作品：%+v", got.Result)
		}
		s = switchArchiveRoot(t, s, p.Kavita)
		if !bytes.Equal(old, readBytes(t, filepath.Join(p.Kavita, "Artist/Untouched.cbz"))) {
			t.Fatal("旧件已变化")
		}
		if r, err := s.Pack("ehv:43"); err != nil || !r.Rebuild {
			t.Fatalf("原库已登记的无 GID 旧包无法重建：%+v %v", r, err)
		}
	}
}

func TestYAMLImportRebuildsOnlyRegisteredOrIdenticalCopiesWithoutID(t *testing.T) {
	for _, choice := range []string{"original", "copy", "foreign"} {
		t.Run(choice, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			t.Setenv("HOME", root)
			t.Setenv("USERPROFILE", root)
			legacy := makeLegacy(t, root, "UPDATE manga SET target_folder='作者'")
			cfg := filepath.Join(root, "old.yaml")
			if err := os.WriteFile(cfg, []byte("paths:\n  database: legacy.db\n  ehviewer_download: downloads\n  kavita_library: original\n"), 0600); err != nil {
				t.Fatal(err)
			}
			const rel = "作者/原件.cbz"
			oldRoot := filepath.Join(root, "original")
			old := priorCBZ(t, oldRoot, rel)
			path := filepath.Join(root, choice, rel)
			if choice != "original" {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, old, 0600); err != nil {
					t.Fatal(err)
				}
				if choice == "foreign" {
					writeLegacy(t, path, oldEntry{"1.jpg", "foreign", 0})
				}
			}
			selected := readBytes(t, path)
			s := desktop(t, root)
			req, err := s.Preview(cfg)
			if err != nil {
				t.Fatal(err)
			}
			req.Paths.Database = filepath.Join(root, "work.db")
			req.Paths.Kavita = filepath.Join(root, choice)
			if choice == "copy" {
				req.LegacyDatabase = filepath.Join(root, "copy.db")
				if err := os.WriteFile(req.LegacyDatabase, readBytes(t, legacy), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.Configure(req); err != nil {
				t.Fatal(err)
			}
			s = desktop(t, root)
			if _, err := s.Resume(); err != nil {
				t.Fatal(err)
			}
			r, err := s.Pack("ehv:1")
			if choice == "foreign" {
				if err == nil || !bytes.Equal(selected, readBytes(t, path)) {
					t.Fatalf("新书库外来包被采用：%+v %v", r, err)
				}
			} else if err != nil || !r.Rebuild || r.Pages != 1 {
				t.Fatalf("无 GID 的原件或副本重建失败：%+v %v", r, err)
			}
			if choice != "original" && !bytes.Equal(old, readBytes(t, filepath.Join(oldRoot, rel))) {
				t.Fatal("跨书库改动了原件")
			}
		})
	}
}

func TestSwitchToEmptyLibraryCannotReplacePagesWithSidecars(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	s, p := rebuildSetup(t, ordinary)
	editPack(t, s, "UPDATE manga SET source_path=?", src)
	before := priorCBZ(t, p.Kavita, ordinary)
	s = switchArchiveRoot(t, s, t.TempDir())
	if _, err := s.Pack("ehv:42"); err == nil {
		t.Fatal("新库仅靠附属文件登记成功")
	}
	s = switchArchiveRoot(t, s, p.Kavita)
	if !bytes.Equal(before, readBytes(t, filepath.Join(p.Kavita, ordinary))) {
		t.Fatal("旧件已变化")
	}
	if r, err := s.Pack("ehv:42"); err != nil || !r.Rebuild {
		t.Fatalf("原库未沿用已登记旧包：%+v %v", r, err)
	}
}

func TestYAMLDoesNotTransferArchiveOwnershipToAnotherDatabase(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	makeLegacy(t, root, "DELETE FROM manga_series; DELETE FROM tags; DELETE FROM manga")
	other := makeLegacy(t, t.TempDir(), "UPDATE manga SET target_folder='作者'")
	cfg := filepath.Join(root, "old.yaml")
	if err := os.WriteFile(cfg, []byte("paths:\n  database: legacy.db\n  ehviewer_download: downloads\n  kavita_library: original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	oldRoot := filepath.Join(root, "original")
	const rel = "作者/原件.cbz"
	before := priorCBZ(t, oldRoot, rel)
	s := desktop(t, root)
	req, err := s.Preview(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req.LegacyDatabase, req.Paths.Database = other, filepath.Join(root, "work.db")
	if _, err := s.Configure(req); err == nil {
		if _, err := s.Pack("ehv:1"); err == nil {
			t.Error("混用了另一书库的无 GID 旧件")
		}
	}
	if !bytes.Equal(before, readBytes(t, filepath.Join(oldRoot, rel))) {
		t.Fatal("另一书库原件已被改写")
	}
}

func TestChangingLibraryVerifiesPackedBooksWithoutScanning(t *testing.T) {
	for _, choice := range []string{"empty", "copy", "offline"} {
		t.Run(choice, func(t *testing.T) {
			s, p := packSetup(t)
			if _, err := s.Pack("ehv:42"); err != nil {
				t.Fatal(err)
			}
			old := readBytes(t, filepath.Join(p.Kavita, ordinary))
			newRoot := t.TempDir()
			want := "organized"
			switch choice {
			case "copy":
				dest := filepath.Join(newRoot, ordinary)
				if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dest, old, 0600); err != nil {
					t.Fatal(err)
				}
				want = "packed"
			case "offline":
				newRoot = filepath.Join(newRoot, "offline")
				want = "packed"
			}
			s = switchArchiveRoot(t, s, newRoot)
			d, err := s.Detail("ehv:42")
			if err != nil || d.Status != want || d.PackedPath != ordinary || !bytes.Equal(old, readBytes(t, filepath.Join(p.Kavita, ordinary))) {
				t.Fatalf("切换书库后的旧件和状态：%+v %v", d, err)
			}
		})
	}
}

func TestRevealPackedFolderUsesHistoricalRootAndBothSeparators(t *testing.T) {
	s, p := rebuildSetup(t, `Artist\Book.cbz`)
	priorCBZ(t, p.Kavita, ordinary)
	s = switchArchiveRoot(t, s, t.TempDir())
	var opened string
	files := library.Dialogs{Library: s, OpenFolder: func(path string) error { opened = path; return nil }}
	for _, rel := range []string{ordinary, `Artist\Book.cbz`} {
		editPack(t, s, "UPDATE manga SET packed_path=?", rel)
		opened = ""
		if err := files.RevealPacked("ehv:42"); err != nil {
			t.Fatal(err)
		}
		expected, err := filepath.EvalSymlinks(filepath.Join(p.Kavita, "Artist"))
		if err != nil || opened != expected {
			t.Fatalf("打开目录 %q，期望 %q", opened, expected)
		}
	}
	for _, rel := range []string{"../foreign.cbz", "missing/Book.cbz", ""} {
		editPack(t, s, "UPDATE manga SET packed_path=?", rel)
		opened = ""
		if err := files.RevealPacked("ehv:42"); err == nil || opened != "" {
			t.Fatalf("打开越界或缺失的目录 %q", opened)
		}
	}
}

func TestOnlyScanRestoresOrganizedBookAfterLibrarySwitch(t *testing.T) {
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
	// Leave a valid copy in both roots. A different packed book ensures
	// switching runs its verification even though this one awaits repacking.
	editPack(t, s, `UPDATE manga SET status='organized' WHERE gid='ehv:42';
		INSERT INTO manga(gid,title,source_path,target_folder,packed_path,status,created_at,updated_at)
		VALUES('ehv:43','Other',?,'Artist','Artist/Other.cbz','packed',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, filepath.Join(p.Download, "43-Other"))
	next := t.TempDir()
	if err := os.CopyFS(next, os.DirFS(p.Kavita)); err != nil {
		t.Fatal(err)
	}
	s = switchArchiveRoot(t, s, next)
	for _, gid := range []string{"ehv:42", "ehv:43"} {
		if d, err := s.Detail(gid); err != nil || d.Status != "organized" || d.PackedPath == "" {
			t.Fatalf("切库后应保留待重打路径 %s: %+v %v", gid, d, err)
		}
	}
	got := scan(t, s)
	if got.Result == nil || got.Result.RestoredPacked != 1 || got.Result.Verified != 1 {
		t.Fatal(got)
	}
	if d, err := s.Detail("ehv:42"); err != nil || d.Status != "packed" || d.PackedPath != ordinary {
		t.Fatal(d, err)
	}
}
