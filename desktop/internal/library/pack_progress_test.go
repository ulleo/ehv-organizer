package library

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func TestPackProgressLargePage(t *testing.T) {
	const pageSize = 6 << 20
	download := sampleBooks(t, 1)
	if err := os.WriteFile(filepath.Join(download, "1-Book1", "2.jpg"), make([]byte, pageSize), 0600); err != nil {
		t.Fatal(err)
	}
	s := benchmarkLibrary(t, download, 1)
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		var stages []string
		var prev tasks.PackProgress
		partial := false
		disk := packStorage{Progress: func(v tasks.PackProgress) {
			if prev.Stage != v.Stage {
				stages = append(stages, v.Stage)
			}
			if !v.All || v.Bytes < prev.Bytes || v.Fraction < prev.Fraction || v.Fraction >= 1 {
				t.Errorf("全库打包进度异常 %+v → %+v", prev, v)
			}
			if v.Stage == "writing" && prev.Bytes > 0 && v.Bytes > prev.Bytes && prev.Fraction > 0 && v.Fraction > prev.Fraction {
				partial = true
			}
			prev = v
		}}
		r, err := disk.runBatch(pool, p, func(int, int, string) {}, nil, true, nil)
		if err != nil || r.Success != 1 || !partial || !slices.Equal(stages, []string{"checking", "writing", "syncing", "publishing"}) {
			return fmt.Errorf("大页写入进度 %v，阶段 %v，结果 %+v %v", partial, stages, r, err)
		}
		info, err := os.Stat(filepath.Join(p.Kavita, "Artist", "Book1.cbz"))
		if err != nil {
			return err
		}
		if prev.Bytes != info.Size() {
			return fmt.Errorf("写入 %d 字节，实际 CBZ 大小 %d", prev.Bytes, info.Size())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPackProgressSkippedAndFailedCommit(t *testing.T) {
	const total = syncGroupSize + 2
	s := benchmarkLibrary(t, sampleBooks(t, total), total)
	if _, err := s.Pack("ehv:1"); err != nil {
		t.Fatal(err)
	}
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		gids := make([]string, total)
		for i := range gids {
			gids[i] = fmt.Sprintf("ehv:%d", i+1)
		}
		var prev tasks.PackProgress
		var groups []int
		commits, failures := 0, 0
		disk := packStorage{
			Progress: func(v tasks.PackProgress) {
				if v.All || v.Success != commits || v.Bytes < prev.Bytes || v.Fraction < prev.Fraction || v.Fraction >= 1 {
					t.Errorf("已提交 %d 本，批量打包进度异常 %+v → %+v", commits, prev, v)
				}
				if v.Stage == "writing" && prev.Stage != "writing" {
					groups = append(groups, v.GroupSize)
				}
				prev = v
			},
			Commit: func(tx *sql.Tx) error {
				if prev.Stage != "publishing" || prev.GroupDone != (commits+failures)%syncGroupSize || prev.Skipped != 1 || prev.Failed != failures {
					t.Errorf("已提交 %d 本、失败 %d 本，发布进度异常 %+v", commits, failures, prev)
				}
				if failures == 0 {
					failures++
					return errors.New("模拟提交失败")
				}
				if err := tx.Commit(); err != nil {
					return err
				}
				commits++
				return nil
			},
		}
		r, err := disk.batch(pool, p, func(int, int, string) {}, gids)
		if err != nil || r.Success != total-2 || r.Failed != 1 || r.Skipped != 1 || !slices.Equal(groups, []int{syncGroupSize, 1}) {
			return fmt.Errorf("写入分组 %v，结果 %+v %v", groups, r, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
