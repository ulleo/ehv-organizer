package library

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBatchSyncsTogetherAndPublishesInOrder(t *testing.T) {
	for _, status := range []string{"organized", "packed"} {
		t.Run(status, func(t *testing.T) {
			s := benchmarkLibrary(t, sampleBooks(t, 3), 3)
			err := WithWritable(s, func(pool *sql.DB, p Paths) error {
				// The catalog remembers the paths, but the target was cleared.
				if _, err := pool.Exec("UPDATE manga SET status=?, packed_path='Artist/'||title||'.cbz'", status); err != nil {
					return err
				}
				var started atomic.Int32
				both := make(chan struct{})
				var published []string
				disk := packStorage{
					Sync: func(f *os.File) error {
						switch started.Add(1) {
						case 1:
							select {
							case <-both:
							case <-time.After(5 * time.Second):
								return errors.New("第二本未并发同步")
							}
						case 2:
							close(both)
						}
						return f.Sync()
					},
					Link: func(dir *os.Root, from, to string) error {
						if len(published) == 0 {
							files, err := os.ReadDir(dir.Name())
							if err != nil || len(files) != 3 || started.Load() != 3 {
								return fmt.Errorf("首次发布前应已同步整组三份临时包 %v %v", files, err)
							}
						}
						published = append(published, to)
						return dir.Link(from, to)
					},
				}
				r, err := disk.batch(pool, p, func(int, int, string) {}, []string{"ehv:2", "ehv:1", "ehv:3"})
				if err != nil || r.Success != 3 || started.Load() != 3 || !slices.Equal(published, []string{"Book2.cbz", "Book1.cbz", "Book3.cbz"}) {
					return fmt.Errorf("发布顺序 %v，结果 %+v %v", published, r, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBatchReplansWhenTriggerClaimsLaterName(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 3), 3)
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		if _, err := pool.Exec(`CREATE TRIGGER claim AFTER UPDATE OF packed_path ON manga WHEN NEW.gid='ehv:1'
 BEGIN INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
 VALUES('ehv:4','Other','','Artist/Book3.cbz','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP); END;`); err != nil {
			return err
		}
		var metrics packMetrics
		r, err := (packStorage{}).runBatch(pool, p, func(int, int, string) {}, []string{"ehv:1", "ehv:2", "ehv:3"}, false, func(m packMetrics) { metrics = m })
		if metrics.Prefetched != 2 || metrics.Replanned != 1 {
			return fmt.Errorf("只应重排被占名的第三本，实际为 %+v", metrics)
		}
		if err != nil || r.Success != 3 || len(r.Warnings) != 0 {
			return fmt.Errorf("重新选择名称失败 %+v %v", r, err)
		}
		var path string
		if err := pool.QueryRow("SELECT packed_path FROM manga WHERE gid='ehv:3'").Scan(&path); err != nil {
			return err
		}
		if path != "Artist/Book3 [ehv_3].cbz" {
			return fmt.Errorf("第三本名称错误 %q", path)
		}
		files, err := os.ReadDir(filepath.Join(p.Kavita, "Artist"))
		if err != nil || len(files) != 3 || !strings.HasSuffix(path, "/"+files[2].Name()) {
			return fmt.Errorf("临时件残留或目标错误 %v %v", files, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBatchReplansFailedWriteAfterSourceChange(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 2), 2)
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		_, err := pool.Exec(`UPDATE manga SET source_path=? WHERE gid='ehv:2';
 CREATE TRIGGER repair AFTER UPDATE OF packed_path ON manga WHEN NEW.gid='ehv:1'
 BEGIN UPDATE manga SET source_path=NEW.source_path WHERE gid='ehv:2'; END;`, filepath.Join(p.Download, "missing"))
		if err != nil {
			return err
		}
		r, err := packBatch(pool, p, func(int, int, string) {}, []string{"ehv:1", "ehv:2"})
		if err != nil || r.Success != 2 || r.Failed != 0 {
			return fmt.Errorf("源路径恢复后未重新打包 %+v %v", r, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBatchKeepsRestoredArchiveWhileNextIsStaged(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 2), 2)
	original, err := s.Pack("ehv:2")
	if err != nil {
		t.Fatal(err)
	}
	err = WithWritable(s, func(pool *sql.DB, p Paths) error {
		path := filepath.Join(p.Kavita, original.Path)
		before, err := os.Stat(path)
		if err != nil {
			return err
		}
		if err := os.Rename(path, path+".away"); err != nil {
			return err
		}
		var restoreErr error
		report := func(i, total int, message string) {
			if i == 2 {
				restoreErr = os.Rename(path+".away", path)
			}
		}
		r, err := packBatch(pool, p, report, []string{"ehv:1", "ehv:2"})
		if err != nil || restoreErr != nil || r.Success != 1 || r.Skipped != 1 || len(r.Warnings) != 0 {
			return fmt.Errorf("未跳过已恢复的文件 %+v %v %v", r, restoreErr, err)
		}
		after, err := os.Stat(path)
		if err != nil || !os.SameFile(before, after) {
			return fmt.Errorf("覆盖了已恢复的文件 %v", err)
		}
		files, err := os.ReadDir(filepath.Dir(path))
		if err != nil || len(files) != 2 {
			return fmt.Errorf("临时件未清理 %v %v", files, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBatchRechecksLibraryAfterStagedWrite(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 4), 4)
	second, err := s.Pack("ehv:2")
	if err != nil {
		t.Fatal(err)
	}
	fourth, err := s.Pack("ehv:4")
	if err != nil {
		t.Fatal(err)
	}
	err = WithWritable(s, func(pool *sql.DB, p Paths) error {
		path := filepath.Join(p.Kavita, second.Path)
		if err := os.Rename(path, path+".away"); err != nil {
			return err
		}
		alias := filepath.Join(t.TempDir(), "library")
		if err := os.Symlink(p.Kavita, alias); err != nil {
			t.Skip(err)
		}
		p.Kavita = alias
		next := t.TempDir()
		report := func(i, _ int, _ string) {
			switch i {
			case 2: // Skip the restored second book, then publish the staged third.
				if err := os.Rename(path+".away", path); err != nil {
					t.Fatal(err)
				}
			case 4: // Only the old library has a copy of the fourth book.
				if err := os.Remove(alias); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(next, alias); err != nil {
					t.Fatal(err)
				}
			}
		}
		var metrics packMetrics
		gids := []string{"ehv:1", "ehv:2", "ehv:3", "ehv:4"}
		r, err := (packStorage{}).runBatch(pool, p, report, gids, false, func(m packMetrics) { metrics = m })
		if err != nil || metrics.Prefetched != 2 || metrics.Replanned != 1 {
			return fmt.Errorf("应只重新检查已恢复的第二本 %+v %v", metrics, err)
		}
		if _, err := os.Stat(filepath.Join(next, fourth.Path)); err != nil || r.Success != 3 || r.Skipped != 1 {
			return fmt.Errorf("切换书库后未重打第四本 %+v %v", r, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
