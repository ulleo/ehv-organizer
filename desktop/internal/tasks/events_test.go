package tasks_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func TestProgressEventsCoalesceRunningStagesAndDeliverCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var m tasks.Manager
		events := make(chan tasks.Progress, 128)
		m.OnProgress(func(p tasks.Progress) { events <- p })
		finish := make(chan struct{})
		id, err := m.Start("packing", func(report tasks.Report) (tasks.Result, error) {
			report(1, 1, "打包")
			m.UpdatePack(tasks.PackProgress{Stage: "writing"})
			<-finish
			return tasks.Result{Success: 1}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(events) != 1 || (<-events).Seq != 1 {
			t.Fatal("未推送任务开始")
		}
		stages := []string{"checking", "writing", "syncing", "publishing"}
		for i := range 100 {
			m.UpdatePack(tasks.PackProgress{Stage: stages[i%4], Bytes: int64(i + 1)})
		}
		synctest.Wait()
		now, _ := m.Progress(id)
		if len(events) != 0 || now.Seq <= 1 || now.Packing.Bytes != 100 {
			t.Fatal(len(events), now)
		}
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()
		if len(events) != 1 {
			t.Fatal("高频进度未合并", len(events))
		}
		progress := <-events
		if !reflect.DeepEqual(progress, now) {
			t.Fatal(progress, now)
		}
		progress.Packing.Stage = ""
		if got, _ := m.Progress(id); !reflect.DeepEqual(got, now) {
			t.Fatal(got)
		}
		m.UpdatePack(tasks.PackProgress{Stage: "checking"})
		close(finish)
		synctest.Wait()
		if len(events) != 1 {
			t.Fatal("未立即推送终态", len(events))
		}
		m.Wait()
		done, _ := m.Progress(id)
		terminal := <-events
		if !reflect.DeepEqual(terminal, done) || done.Seq <= now.Seq || done.Packing != nil || done.Result.Success != 1 {
			t.Fatal(terminal, done)
		}
		terminal.Result.Success = 0
		if got, _ := m.Progress(id); !reflect.DeepEqual(got, done) {
			t.Fatal(got)
		}
	})
}

func TestBusyListenerCannotBlockWorkerOrLoseFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var m tasks.Manager
		release := make(chan struct{})
		var events []tasks.Progress
		m.OnProgress(func(p tasks.Progress) {
			<-release
			events = append(events, p)
		})
		id, err := m.Start("scanning", func(report tasks.Report) (tasks.Result, error) {
			for i := range 100 {
				report(i+1, 100, "扫描")
			}
			return tasks.Result{}, errors.New("提交失败")
		})
		synctest.Wait()
		p, _ := m.Progress(id)
		close(release)
		m.Wait()
		if err != nil || p.Status != "failed" || p.Current != 100 || len(events) != 2 || !reflect.DeepEqual(events[1], p) {
			t.Fatal(err, p, events)
		}
	})
}

func TestRestoreLegacyUnreadProgress(t *testing.T) {
	var m tasks.Manager
	var old tasks.Progress
	if err := json.Unmarshal([]byte(`{"task_id":"old","phase":"packing","status":"completed","result":{"success":2}}`), &old); err != nil {
		t.Fatal(err)
	}
	m.Restore(old)
	p, err := m.Progress("")
	if err != nil || p.Seq != 0 || p.Packing != nil || p.Result.Success != 2 || !m.Seen("old") || m.Seen("old") {
		t.Fatal(p, err)
	}
}
