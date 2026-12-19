package library

import (
	"archive/zip"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Even the last buffered ZIP must be readable when the group starts syncing.
func checkStagedArchives(t *testing.T, folder string, want int) {
	t.Helper()
	files, err := os.ReadDir(folder)
	if err != nil {
		t.Error(err)
		return
	}
	count := 0
	for _, file := range files {
		if filepath.Ext(file.Name()) == ".cbz" {
			continue
		}
		count++
		z, err := zip.OpenReader(filepath.Join(folder, file.Name()))
		if err != nil {
			t.Errorf("同步前临时包 %s 未写完：%v", file.Name(), err)
			continue
		}
		z.Close()
	}
	if count != want {
		t.Errorf("同步前有 %d 个临时包，预期 %d 个", count, want)
	}
}

func TestGroupedPackSyncBeforePublish(t *testing.T) {
	const total = 18
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprintf("all=%t", all), func(t *testing.T) {
			s := benchmarkLibrary(t, sampleBooks(t, total), total)
			err := WithWritable(s, func(pool *sql.DB, p Paths) error {
				order, err := allPackGIDs(pool)
				if err != nil {
					return err
				}
				var gids []string
				if !all {
					slices.Reverse(order)
					gids = slices.Clone(order)
				}
				folder := filepath.Join(p.Kavita, "Artist")
				var started atomic.Int32
				var mu sync.Mutex
				synced := make(map[string]bool)
				commits := 0
				disk := packStorage{
					Sync: func(f *os.File) error {
						switch started.Add(1) {
						case 1:
							checkStagedArchives(t, folder, 16)
						case 17:
							checkStagedArchives(t, folder, 2)
						}
						if err := f.Sync(); err != nil {
							return err
						}
						mu.Lock()
						synced[filepath.Base(f.Name())] = true
						mu.Unlock()
						return nil
					},
					Link: func(dir *os.Root, from, to string) error {
						mu.Lock()
						ready, completed := synced[from], len(synced)
						mu.Unlock()
						want := min((commits/16+1)*16, total)
						if !ready || completed != want {
							t.Errorf("发布 %s 前已同步 %d 本，预期 %d 本", to, completed, want)
						}
						if commits >= len(order) || to != "Book"+strings.TrimPrefix(order[commits], "ehv:")+".cbz" {
							t.Errorf("第 %d 本发布顺序错误 %s", commits+1, to)
						}
						return dir.Link(from, to)
					},
					Commit: func(tx *sql.Tx) error {
						commits++
						return tx.Commit()
					},
				}
				r, err := disk.runBatch(pool, p, func(int, int, string) {}, gids, all, nil)
				if err != nil || r.Success != total || started.Load() != total || commits != total {
					return fmt.Errorf("同步 %d 次，提交 %d 次，结果 %+v %v", started.Load(), commits, r, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGroupedPackSyncFailure(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 3), 3)
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		folder := filepath.Join(p.Kavita, "Artist")
		var syncs atomic.Int32
		var published []string
		disk := packStorage{
			Sync: func(f *os.File) error {
				defer syncs.Add(1)
				z, err := zip.OpenReader(filepath.Join(folder, filepath.Base(f.Name())))
				if err != nil {
					return err
				}
				defer z.Close()
				if checkOwnership(&z.Reader, "ehv:2", false) == nil {
					return errors.New("模拟同步失败")
				}
				return f.Sync()
			},
			Link: func(dir *os.Root, from, to string) error {
				if syncs.Load() != 3 {
					t.Errorf("发布 %s 时组内同步尚未全部结束", to)
				}
				published = append(published, to)
				return dir.Link(from, to)
			},
		}
		r, err := disk.batch(pool, p, func(int, int, string) {}, []string{"ehv:3", "ehv:2", "ehv:1"})
		if err != nil || r.Success != 2 || r.Failed != 1 || syncs.Load() != 3 || len(r.Errors) != 1 ||
			!strings.Contains(r.Errors[0], "ehv:2") || !strings.Contains(r.Errors[0], "模拟同步失败") ||
			!slices.Equal(published, []string{"Book3.cbz", "Book1.cbz"}) {
			return fmt.Errorf("同步 %d 次，发布顺序 %v，结果 %+v %v", syncs.Load(), published, r, err)
		}
		files, err := os.ReadDir(folder)
		if err != nil || len(files) != 2 || files[0].Name() != "Book1.cbz" || files[1].Name() != "Book3.cbz" {
			return fmt.Errorf("临时件残留或目标错误 %v %v", files, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
