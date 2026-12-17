package tasks_test

import (
	"errors"
	"testing"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func TestOneWorkerAndConsistentResultOnReopen(t *testing.T) {
	var m tasks.Manager
	started, finish := make(chan struct{}), make(chan struct{})
	id, err := m.Start("scanning", func(report tasks.Report) (tasks.Result, error) {
		report(1, 2, "读取目录")
		close(started)
		<-finish
		report(2, 2, "核对完成")
		return tasks.Result{Total: 2, New: 1, Updated: 1, Warnings: []string{"未配置导出库"}}, nil
	})
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	<-started
	other, rejected := m.Start("packing", func(tasks.Report) (tasks.Result, error) { return tasks.Result{}, nil })
	p, err := m.Progress("")
	close(finish)
	if err != nil || p.ID != id || p.Status != "running" || p.Current != 1 || p.Total != 2 || p.Message != "读取目录" || rejected == nil || other != "" {
		t.Fatal(p, err, other, rejected)
	}
	done := wait(t, &m, id)
	if done.Status != "completed" || done.Result == nil || done.Result.New != 1 || done.Result.Updated != 1 || done.Current != 2 || done.Result.Warnings[0] != "未配置导出库" {
		t.Fatal(done)
	}
	done.Result.Warnings[0] = ""
	again, err := m.Progress("")
	if err != nil || again.ID != id || again.Result.Warnings[0] != "未配置导出库" || again.Seen {
		t.Fatal(again, err)
	}
	m.Seen(id)
	if p, _ := m.Progress(""); !p.Seen {
		t.Fatal(p)
	}
}

func wait(t *testing.T, m *tasks.Manager, id string) tasks.Progress {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		p, err := m.Progress(id)
		if err != nil || p.ID != id {
			t.Fatal(p, err)
		}
		if p.Status != "running" {
			return p
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("任务未完成")
	return tasks.Progress{}
}

func TestDelayedNotificationsCannotReplaceNewResultsAndOldIDsExpire(t *testing.T) {
	var m tasks.Manager
	var late tasks.Report
	first, _ := m.Start("scanning", func(report tasks.Report) (tasks.Result, error) {
		late = report
		return tasks.Result{}, nil
	})
	wait(t, &m, first)
	second, _ := m.Start("packing", func(tasks.Report) (tasks.Result, error) {
		return tasks.Result{Total: 1, New: 1}, errors.New("提交失败")
	})
	wait(t, &m, second)
	late(1, 1, "迟到的进度")
	m.Seen(first)
	latest, err := m.Progress("")
	if err != nil || latest.ID != second || latest.Message != "提交失败" || latest.Seen || latest.Status != "failed" || latest.Result != nil {
		t.Fatal(latest, err)
	}
	if p, err := m.Progress(first); err != nil || p.ID != first || p.Status != "completed" {
		t.Fatal(p, err)
	}
	for range 16 {
		id, _ := m.Start("scanning", func(tasks.Report) (tasks.Result, error) { return tasks.Result{}, nil })
		wait(t, &m, id)
	}
	if _, err := m.Progress(first); err == nil {
		t.Fatal("过期任务不应返回其他任务的进度")
	}
}
