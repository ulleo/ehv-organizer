package library

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkLibraryWrites(b *testing.B) {
	for _, size := range []int{100, 1000} {
		b.Run(fmt.Sprintf("books=%d", size), func(b *testing.B) {
			download := b.TempDir()
			page := make([]byte, 1024)
			gids := make([]string, 20)
			for i := 1; i <= size; i++ {
				dir := filepath.Join(download, fmt.Sprintf("%d-Book%d", i, i))
				if err := os.Mkdir(dir, 0700); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "1.jpg"), page, 0600); err != nil {
					b.Fatal(err)
				}
				if i <= len(gids) {
					gids[i-1] = fmt.Sprintf("ehv:%d", i)
				}
			}
			b.Run("SaveNotes", func(b *testing.B) {
				s := benchmarkLibrary(b, download, size)
				note := "a"
				for b.Loop() {
					d, err := s.SaveManga(gids[0], MangaEdit{Notes: &note})
					if err != nil || d.Notes != note {
						b.Fatal(d, err)
					}
					if note == "a" {
						note = "b"
					} else {
						note = "a"
					}
				}
			})
			b.Run("FirstBatchPack20", func(b *testing.B) {
				for b.Loop() {
					// Reuse only the read-only sources. Each run starts with no CBZs.
					b.StopTimer()
					s := benchmarkLibrary(b, download, size)
					b.StartTimer()
					id, err := s.StartBatchPack(gids)
					if err != nil {
						b.Fatal(err)
					}
					s.tasks.Wait()
					p, err := s.TaskProgress(id)
					if err != nil || p.Result == nil || p.Result.Success != len(gids) || p.Result.Skipped != 0 {
						b.Fatal(p.Message, p.Result, err)
					}
				}
			})
		})
	}
}

func benchmarkLibrary(b testing.TB, download string, size int) *Service {
	b.Helper()
	root := b.TempDir()
	s := NewDesktop(nil, filepath.Join(root, "desktop.yaml"))
	p := Paths{Database: filepath.Join(root, "work.db"), Download: download, Kavita: filepath.Join(root, "books")}
	if _, err := s.Configure(Setup{Mode: "create", Paths: p}); err != nil {
		b.Fatal(err)
	}
	id, err := s.StartScan()
	if err != nil {
		b.Fatal(err)
	}
	s.tasks.Wait()
	scan, err := s.TaskProgress(id)
	if err != nil || scan.Result == nil || scan.Result.New != size {
		b.Fatal(scan.Message, scan.Result, err)
	}
	if err := Write(s, func(tx *sql.Tx, _ Paths) error {
		_, err := tx.Exec("UPDATE manga SET target_folder='Artist', status='organized'")
		return err
	}); err != nil {
		b.Fatal(err)
	}
	return s
}

// Run these guards in the ordinary test suite. Elapsed times vary greatly
// between local disks and hosted runners, so check work rather than latency.
func TestKnownGalleriesDoNotRepeatPathResolution(t *testing.T) {
	s := NewDesktop(nil, filepath.Join(t.TempDir(), "profile.yaml"))
	p := Paths{Database: filepath.Join(t.TempDir(), "db"), Download: t.TempDir(), Kavita: t.TempDir()}
	allocs := func() float64 {
		return testing.AllocsPerRun(3, func() {
			if err := s.checkKnownSources(p); err != nil {
				t.Fatal(err)
			}
		})
	}
	base := allocs()
	const count = 128
	for i := range count {
		dir := filepath.Join(p.Download, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		s.remember(dir)
	}
	// Listing entries costs a few allocations each. Even one full path
	// traversal per gallery would exceed this budget many times over.
	if extra := (allocs() - base) / count; extra > 24 {
		t.Fatalf("每本额外分配 %.1f 次，检查是否反复解析了整个源路径", extra)
	}
}

func TestBatchReusesCatalogAndReservesCommittedNames(t *testing.T) {
	download := t.TempDir()
	for _, title := range []string{"1-Book", "2-Book"} {
		dir := filepath.Join(download, title)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "1.jpg"), []byte(title), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := benchmarkLibrary(t, download, 2)
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		conn, err := pool.Conn(t.Context())
		if err != nil {
			return err
		}
		defer conn.Close()
		db := &packSession{Conn: conn}
		if _, err := db.checkPaths(db, p); err != nil {
			return err
		}
		catalog := db.catalog
		for _, gid := range []string{"ehv:1", "ehv:2"} {
			result, err := (packStorage{}).packOne(db, p, gid)
			if err != nil {
				return err
			}
			if db.catalog != catalog {
				t.Fatal("正常打包期间重复读取了全库路径表")
			}
			lib, err := db.checkPaths(db, p)
			if err != nil {
				return err
			}
			if _, err := lib.Resolve("ehv:3", result.Path); err == nil {
				t.Fatal("已提交的路径未登记占用")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
