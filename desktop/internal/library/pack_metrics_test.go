package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackMetricsBatchAndFullVerification(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 2), 2)
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		var logs []packMetrics
		record := func(m packMetrics) { logs = append(logs, m) }
		report := func(int, int, string) {}
		disk := packStorage{}
		gids := []string{"ehv:2", "ehv:1", "ehv:1", "ehv:404"}
		r, err := disk.runBatch(pool, p, report, gids, false, record)
		if err != nil || len(logs) != 1 || r.Success != 2 || r.Skipped != 1 || r.Failed != 1 {
			return fmt.Errorf("批量打包 %+v %+v %v", r, logs, err)
		}
		m := logs[0]
		var size int64
		for _, name := range []string{"Book1.cbz", "Book2.cbz"} {
			info, err := os.Stat(filepath.Join(p.Kavita, "Artist", name))
			if err != nil {
				return err
			}
			size += info.Size()
		}
		if m.Scope != "batch" || m.Total != 4 || m.Success != 2 || m.Skipped != 1 || m.Failed != 1 ||
			m.Failures["prepare"] != 1 || m.Prefetched != 1 || m.Pages != 2 || m.Bytes != size ||
			m.ElapsedMS <= 0 || m.WriteMS <= 0 || m.PublishMS <= 0 || m.SlowestIndex < 1 || m.SlowestIndex > 2 || m.SlowestMS <= 0 {
			return fmt.Errorf("批量汇总不符 %+v", m)
		}
		r, err = disk.runBatch(pool, p, report, nil, true, record)
		if err != nil || len(logs) != 2 || r.Skipped != 2 {
			return fmt.Errorf("全库校验 %+v %+v %v", r, logs, err)
		}
		m = logs[1]
		if m.Scope != "all" || m.Total != 2 || m.Skipped != 2 || m.Pages != 0 || m.Bytes != 0 ||
			m.WriteMS != 0 || m.SyncMS != 0 || m.PublishMS != 0 || m.SlowestIndex != 0 || len(m.Failures) != 0 {
			return fmt.Errorf("全库校验应无写入 %+v", m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPackMetricsFailureStagesHideDetails(t *testing.T) {
	s := benchmarkLibrary(t, sampleBooks(t, 1), 1)
	err := WithWritable(s, func(pool *sql.DB, p Paths) error {
		private := errors.New("private error")
		for _, tc := range []struct {
			stage string
			disk  packStorage
		}{
			{"sync", packStorage{Sync: func(*os.File) error { return private }}},
			{"publish", packStorage{Link: func(*os.Root, string, string) error { return private }}},
			{"commit", packStorage{Commit: func(*sql.Tx) error { return private }}},
			{"write", packStorage{}},
		} {
			if tc.stage == "write" {
				if _, err := pool.Exec("UPDATE manga SET source_path=?", filepath.Join(p.Download, "missing")); err != nil {
					return err
				}
			}
			var m packMetrics
			r, err := tc.disk.runBatch(pool, p, func(int, int, string) {}, []string{"ehv:1"}, false, func(log packMetrics) { m = log })
			if err != nil || r.Failed != 1 || len(r.Errors) != 1 || (tc.stage != "write" && !strings.Contains(r.Errors[0], private.Error())) ||
				m.Failures[tc.stage] != 1 || m.Bytes != 0 || m.Pages != 0 {
				return fmt.Errorf("失败阶段 %s %+v %+v %v", tc.stage, r, m, err)
			}
			data, err := json.Marshal(m)
			if err != nil {
				return err
			}
			for _, detail := range []string{"ehv:", "Book1", "Artist", private.Error(), p.Download, p.Kavita} {
				if strings.Contains(string(data), detail) {
					return fmt.Errorf("打包汇总意外包含私密信息 %s", data)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPackMetricsSetupFailure(t *testing.T) {
	var logs []packMetrics
	_, err := (packStorage{}).runBatch(nil, Paths{}, nil, []string{"ehv:1"}, false, func(m packMetrics) { logs = append(logs, m) })
	if err == nil || len(logs) != 1 || logs[0].Failures["setup"] != 1 || logs[0].Total != 1 || logs[0].Failed != 0 {
		t.Fatalf("未正确区分初始化和逐项失败 %+v %v", logs, err)
	}
}
