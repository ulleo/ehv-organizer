package library

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func BenchmarkLibraryWrites(b *testing.B) {
	for _, size := range []int{100, 1000} {
		b.Run(fmt.Sprintf("books=%d", size), func(b *testing.B) {
			download := sampleBooks(b, size)
			gids := make([]string, 20)
			for i := range gids {
				gids[i] = fmt.Sprintf("ehv:%d", i+1)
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

func sampleBooks(t testing.TB, size int) string {
	t.Helper()
	download := t.TempDir()
	page := make([]byte, 1024)
	for i := 1; i <= size; i++ {
		dir := filepath.Join(download, fmt.Sprintf("%d-Book%d", i, i))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "1.jpg"), page, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return download
}

// A cleared target still has reservations for every book. Use -benchtime=1x
// to measure the full repair and its subsequent verification separately.
func BenchmarkRebuildLibrary(b *testing.B) {
	const size = 2048
	download := sampleBooks(b, size)
	var rebuild, verify time.Duration
	for b.Loop() {
		b.StopTimer()
		s := benchmarkLibrary(b, download, size)
		if err := Write(s, func(tx *sql.Tx, _ Paths) error {
			_, err := tx.Exec(`UPDATE manga SET target_folder='Group'||(rowid%128),
     packed_path='Group'||(rowid%128)||'/'||title||'.cbz';
     WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x<16)
     INSERT INTO tag_definitions (name,namespace,source,created_at,updated_at)
       SELECT 'sample'||x,'tag','manual',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM seq;
     INSERT INTO tags(manga_gid,tag_def_id,origin,created_at)
       SELECT m.gid,d.id,'manual',CURRENT_TIMESTAMP FROM manga m CROSS JOIN tag_definitions d;`)
			return err
		}); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		for i := range 2 {
			start := time.Now()
			id, err := s.StartPackAll()
			if err != nil {
				b.Fatal(err)
			}
			s.tasks.Wait()
			p, err := s.TaskProgress(id)
			if err != nil || p.Result == nil || p.Result.Success != size*(1-i) || p.Result.Skipped != size*i || p.Result.Failed != 0 {
				b.Fatal(p.Message, p.Result, err)
			}
			if i == 0 {
				rebuild += time.Since(start)
			} else {
				verify += time.Since(start)
			}
		}
	}
	b.ReportMetric(rebuild.Seconds()/float64(b.N), "s/rebuild")
	b.ReportMetric(verify.Seconds()/float64(b.N), "s/verify")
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

// A legacy trigger can change metadata for another title inside the
// publication. An external writer can do so between staging and commit.
func TestBatchTagChangesInvalidatePrefetch(t *testing.T) {
	for _, change := range []string{"trigger", "external"} {
		t.Run(change, func(t *testing.T) {
			download := t.TempDir()
			for _, name := range []string{"1-One", "2-Two"} {
				dir := filepath.Join(download, name)
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "1.jpg"), []byte(name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s := benchmarkLibrary(t, download, 2)
			err := WithWritable(s, func(pool *sql.DB, p Paths) error {
				const edit = "UPDATE tag_definitions SET display_name='Changed' WHERE id=1"
				if _, err := pool.Exec(`INSERT INTO tag_definitions(id,name,namespace,source,created_at,updated_at)
 VALUES(1,'Artist','artist','manual',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
 INSERT INTO tags(manga_gid,tag_def_id,created_at) SELECT gid,1,CURRENT_TIMESTAMP FROM manga`); err != nil {
					return err
				}
				if change == "trigger" {
					if _, err := pool.Exec("CREATE TRIGGER change_tags AFTER UPDATE OF packed_path ON manga WHEN NEW.gid='ehv:1' BEGIN " + edit + "; END"); err != nil {
						return err
					}
				}
				conn, err := pool.Conn(t.Context())
				if err != nil {
					return err
				}
				defer conn.Close()
				db := &packSession{Conn: conn}
				db.preloadTags(p.Download)
				if len(db.tags) != 2 {
					return fmt.Errorf("未预读两本漫画的标签")
				}
				if change == "external" {
					disk := packStorage{Sync: func(f *os.File) error {
						if err := f.Sync(); err != nil {
							return err
						}
						other, err := openWritable(p.Database)
						if err != nil {
							return err
						}
						defer other.Close()
						_, err = other.Exec(edit)
						return err
					}}
					if _, err := disk.packOne(db, p, "ehv:1"); err == nil || !strings.Contains(err.Error(), "整理信息已变化") {
						return fmt.Errorf("未阻止发布已过期的标签 %v", err)
					}
					if _, err := os.Stat(filepath.Join(p.Kavita, "Artist", "One.cbz")); !os.IsNotExist(err) {
						return fmt.Errorf("旧标签包仍存在 %v", err)
					}
				} else if _, err := (packStorage{}).packOne(db, p, "ehv:1"); err != nil {
					return err
				}
				r, err := (packStorage{}).packOne(db, p, "ehv:2")
				if err != nil {
					return err
				}
				z, err := zip.OpenReader(filepath.Join(p.Kavita, r.Path))
				if err != nil {
					return err
				}
				defer z.Close()
				xml, err := fs.ReadFile(&z.Reader, "ComicInfo.xml")
				if err != nil || !bytes.Contains(xml, []byte("<Writer>Changed(artist:Artist)</Writer>")) {
					return fmt.Errorf("打包使用了过期标签 %s %v", xml, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBatchRechecksReservationsBetweenSkippedBooks(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 2), 2)
	id, err := s.StartPackAll()
	if err != nil {
		t.Fatal(err)
	}
	s.tasks.Wait()
	if p, err := s.TaskProgress(id); err != nil || p.Result == nil || p.Result.Success != 2 {
		t.Fatal(p, err)
	}
	err = WithWritable(s, func(pool *sql.DB, p Paths) error {
		report := func(i, _ int, _ string) {
			if i != 2 {
				return
			}
			other, err := openWritable(p.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			if _, err := other.Exec("UPDATE manga SET packed_path='Artist/Book2.cbz' WHERE gid='ehv:1'"); err != nil {
				t.Fatal(err)
			}
		}
		result, err := packBatch(pool, p, report, []string{"ehv:1", "ehv:2"})
		if err == nil && (result.Skipped != 1 || result.Failed != 1) {
			return fmt.Errorf("遗漏了其他连接对第二本的路径占用 %+v", result)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
