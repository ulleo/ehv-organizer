package library

import (
	"crypto/rand"
	"errors"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/ulleo/ehv-organizer/internal/tasks"
)

// EnableDiagnostics is called only by the desktop entry point, before serving
// requests. Wait for the profile's protected paths before creating any files.
func EnableDiagnostics(s *Service) {
	s.activity = &activityLog{session: rand.Text(), limit: 4 << 20}
}

func buildID() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && len(setting.Value) >= 12 {
				return setting.Value[:12]
			}
		}
	}
	return "dev"
}

// Do not pass call arguments, return values, arbitrary error strings or the
// contents of WebView events to the file writer.
var actions = strings.Fields(`
	Open Search SearchByTag Detail VisitGallery Tree TagNamespaces SearchTags SetTagManual SaveManga
	Pack Organize MoveToTag MoveManga StartOrganize StartFetchTags StartBatchPack
	StartPackAll StartScan StartDeepScan StartTargetScan ConfirmSource TaskProgress TaskSeen CreateSeries ListSeries AddSeriesMembers
	Series UpdateSeries RemoveSeriesMember DeleteSeries ReorderSeries DetectSeries
	ApplyDetectedSeries Resume Settings SyncTags Configure.create Configure.import
	Configure.open Configure.save Preview Select Reveal RevealLogs RevealPacked
	PrepareRemoval RemoveArchive TreeFilter TreeView ListView WindowError UnhandledRejection
`)
var outcomes = strings.Fields("ok cancelled error busy permission not_found conflict invalid network database disk_full partial")

func (d *Dialogs) RecordAction(action, outcome string, elapsedMS int64) {
	if !slices.Contains(actions, action) || !slices.Contains(outcomes, outcome) || elapsedMS < 0 {
		return
	}
	if action == "TaskProgress" && outcome == "ok" {
		return
	}
	d.Library.activity.record("action", map[string]any{"name": action, "outcome": outcome, "elapsed_ms": elapsedMS})
}

func (d *Dialogs) RevealLogs() error {
	path := d.Library.activity.directory()
	if path == "" {
		return errors.New("本地日志不可用，请检查应用设置目录是否可写，并确保它与下载源和书库分开。")
	}
	if err := d.OpenFolder(path); err != nil {
		return errors.New("无法打开日志目录。")
	}
	return nil
}

func (s *Service) logPackMetrics(metrics packMetrics) {
	if s.activity != nil {
		p, _ := s.tasks.Progress("")
		s.activity.record("pack_summary", map[string]any{"task": p.ID, "metrics": metrics})
	}
}

func (l *activityLog) launch() {
	l.write("app_start", map[string]any{"os": runtime.GOOS, "arch": runtime.GOARCH, "build": buildID()})
}

// Capture milestones, never Progress.Message or Result.Errors/Warnings. All
// three can contain titles, paths, tokens or text from a remote service.
func (s *Service) observeTask(phase string, report tasks.Report, run func(tasks.Report) (tasks.Result, error)) (tasks.Result, error) {
	l := s.activity
	if l == nil {
		return run(report)
	}
	p, _ := s.tasks.Progress("")
	start := time.Now()
	l.record("task_start", map[string]any{"task": p.ID, "phase": phase})
	last := start
	first := true
	r, err := run(func(current, total int, message string) {
		report(current, total, message)
		if first || time.Since(last) >= 10*time.Second {
			last, first = time.Now(), false
			l.record("task_progress", map[string]any{"task": p.ID, "phase": phase, "current": current, "total": total, "elapsed_ms": last.Sub(start).Milliseconds()})
		}
	})
	outcome := "ok"
	switch {
	case errors.Is(err, os.ErrPermission):
		outcome = "permission"
	case errors.Is(err, os.ErrNotExist):
		outcome = "not_found"
	case err != nil:
		outcome = taskFailure(err)
	case r.Review > 0 || r.Failed > 0 || r.SourceConflicts > 0 || len(r.Errors) > 0:
		outcome = "partial"
	}
	end := map[string]any{
		"task": p.ID, "phase": phase, "outcome": outcome, "elapsed_ms": time.Since(start).Milliseconds(),
		"total": r.Total, "success": r.Success, "failed": r.Failed, "skipped": r.Skipped,
		"new": r.New, "updated": r.Updated, "removed": r.Removed, "fetched": r.Fetched,
		"stale": r.StalePacked, "restored": r.RestoredPacked, "conflicts": r.SourceConflicts,
		"errors": len(r.Errors), "warnings": len(r.Warnings),
	}
	if phase == targetScanPhase || phase == string(quickScan) || phase == string(deepScan) {
		end["verified"] = r.Verified
	}
	l.record("task_end", end)
	return r, err
}

// Some errors are already user-facing explanations. Their details can
// contain file names, so persist only the category, never the explanation.
func taskFailure(err error) string {
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "no space left"), strings.Contains(message, "disk is full"), strings.Contains(message, "空间不足"):
		return "disk_full"
	case strings.Contains(message, "导出库"):
		return "export"
	case strings.Contains(message, "下载目录"):
		return "download"
	case strings.Contains(message, "目标书库"):
		return "target"
	case strings.Contains(message, "已回滚"):
		return "rollback"
	case strings.Contains(message, "工作库"), strings.Contains(message, "sqlite"), strings.Contains(message, "database"):
		return "database"
	}
	return "error"
}
