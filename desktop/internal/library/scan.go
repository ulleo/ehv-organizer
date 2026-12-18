package library

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

type scanMode string

const (
	quickScan scanMode = "scanning"
	deepScan  scanMode = "deep_scanning"
)

func (s *Service) StartScan() (string, error) {
	return s.startScan(quickScan)
}

func (s *Service) StartDeepScan() (string, error) {
	return s.startScan(deepScan)
}

func (s *Service) startScan(mode scanMode) (string, error) {
	return s.startTask(string(mode), func(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
		return s.scan(db, p, report, mode)
	})
}

var galleryPrefix = regexp.MustCompile(`^(\p{Nd}+)-`)

type scanFolder struct{ gid, title, path string }

func (s *Service) scanFolders(p Paths, result *tasks.Result) ([]scanFolder, error) {
	entries, err := os.ReadDir(p.Download)
	if err != nil {
		return nil, errors.New("下载目录不存在或无法读取，请检查设置。")
	}
	var folders []scanFolder
	var aliases []string
	for _, entry := range entries {
		path := filepath.Join(p.Download, entry.Name())
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("无法检查下载目录：%w", err)
		}
		if !info.IsDir() {
			continue
		}
		if !entry.IsDir() {
			aliases = append(aliases, path)
		}
		match := galleryPrefix.FindStringSubmatch(entry.Name())
		if match == nil {
			result.Warnings = append(result.Warnings, "无法识别作品目录："+entry.Name())
			continue
		}
		gid := "ehv:" + match[1]
		folders = append(folders, scanFolder{gid, strings.TrimPrefix(entry.Name(), match[0]), path})
	}
	// A directory link may point outside the protected download root. Check
	// it before opening a write transaction and retain the physical location.
	if len(aliases) > 0 {
		s.activity.protect(aliases...)
		if err := isolate([]string{p.Database, p.Database + ".backup", p.Kavita, s.settingsFile}, aliases...); err != nil {
			return nil, err
		}
		s.remember(aliases...)
	}
	// Guard sources even after a rescan moves or removes their last database
	// reference. Settings must be durable before changing those references.
	s.remember(p.Download, p.Export)
	if s.savedSources != len(s.sources) {
		if err := s.saveProfile(s.settingsFile, p); err != nil {
			return nil, err
		}
	}
	return folders, nil
}

// os.ReadDir sorts by name, so all candidates for one "<gid>-" prefix
// are adjacent. Exclude the entire group before importing even its first row.
func skipConflicts(folders []scanFolder, result *tasks.Result) ([]scanFolder, map[string]bool) {
	unique := folders[:0]
	conflicts := make(map[string]bool)
	var warnings []string
	for len(folders) > 0 {
		gid := folders[0].gid
		n := 1
		for n < len(folders) && folders[n].gid == gid {
			n++
		}
		if n == 1 {
			unique = append(unique, folders[0])
		} else {
			conflicts[gid] = true
			paths := make([]string, n)
			for i, f := range folders[:n] {
				paths[i] = f.path
			}
			warnings = append(warnings, fmt.Sprintf("%s 对应多个下载目录，已跳过。请核对后重新扫描。\n%s", gid, strings.Join(paths, "\n")))
		}
		folders = folders[n:]
	}
	result.SourceConflicts = len(conflicts)
	result.Warnings = append(warnings, result.Warnings...)
	return unique, conflicts
}

func (s *Service) scan(db *sql.DB, p Paths, report tasks.Report, mode scanMode) (tasks.Result, error) {
	var result tasks.Result
	report(0, 0, "正在读取下载源和导出库")
	folders, err := s.scanFolders(p, &result)
	if err != nil {
		return result, err
	}
	folders, conflicts := skipConflicts(folders, &result)
	data, err := loadExport(p.Export)
	if err != nil {
		return result, err
	}
	if data == nil {
		result.Warnings = append(result.Warnings, "EhViewer 导出库未配置或不存在。新增漫画按文件夹名建档，已有漫画保留原资料。")
	}
	available := archiveRootAvailable(p.Kavita)
	missing := make(map[string]bool)
	tx, err := db.Begin()
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	for i, folder := range folders {
		report(i+1, len(folders), "正在扫描 "+filepath.Base(folder.path))
		g := data[folder.gid]
		// Without the library, only an effective metadata change can
		// invalidate an existing archive. Preserve all other previous states.
		var before cbz.Book
		if !available && g != nil {
			before, err = cbz.Load(tx, folder.gid)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return result, err
			}
		}
		added, err := importGallery(tx, folder.gid, folder.path, folder.title, g)
		if err != nil {
			return result, err
		}
		if data != nil && g == nil {
			missing[folder.gid] = added
		}
		if before.Status == "packed" {
			if err := MarkChanged(tx, before); err != nil {
				return result, err
			}
			var stale bool
			if err := tx.QueryRow("SELECT status='organized' FROM manga WHERE gid=?", folder.gid).Scan(&stale); err != nil {
				return result, err
			}
			if stale {
				result.StalePacked++
			}
		}
		if added {
			result.New++
		} else {
			result.Updated++
		}
		result.Total++
	}
	if err := reconcile(tx, p, available, conflicts, mode, report, &result); err != nil {
		return result, err
	}
	if len(missing) > 0 {
		warning, err := missingExportWarning(tx, missing)
		if err != nil {
			return result, err
		}
		if warning != "" {
			result.Warnings = append(result.Warnings, warning)
		}
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("扫描结果提交失败，已回滚：%w", err)
	}
	return result, nil
}

// Read the list titles and final statuses in one query, after CBZ reconciliation.
func missingExportWarning(tx *sql.Tx, addedByGID map[string]bool) (string, error) {
	ids, err := json.Marshal(addedByGID)
	if err != nil {
		return "", err
	}
	rows, err := tx.Query(`SELECT m.gid, coalesce(nullif(m.final_title,''),m.title), m.status
		FROM json_each(?) j JOIN manga m ON m.gid=j.key ORDER BY m.gid`, string(ids))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	labels := map[string]string{"pending": "待整理", "organized": "已整理", "packed": "已入库", "error": "有错误"}
	var lines strings.Builder
	total, pending := 0, 0
	for rows.Next() {
		var gid, title, status string
		if err := rows.Scan(&gid, &title, &status); err != nil {
			return "", err
		}
		total++
		if status == "pending" {
			pending++
		}
		action := "保留原资料"
		if addedByGID[gid] {
			action = "按文件夹名新建"
		}
		fmt.Fprintf(&lines, "\n· %s · %s · %s · %s", gid, cmp.Or(labels[status], status), action, title)
	}
	if err := rows.Err(); err != nil || total == 0 {
		return "", err
	}
	return fmt.Sprintf("EhViewer 导出库缺少 %d 本漫画的下载记录，其中 %d 本待整理。%s", total, pending, lines.String()), nil
}

func importGallery(tx *sql.Tx, gid, source, title string, g *gallery) (bool, error) {
	now := timestamp()
	if g != nil && g.title != "" {
		title = g.title
	}
	inserted, err := tx.Exec(`INSERT INTO manga(gid,title,source_path,status,created_at,updated_at)
   VALUES(?,?,?,'pending',?,?) ON CONFLICT(gid) DO NOTHING`, gid, title, source, now, now)
	if err != nil {
		return false, err
	}
	count, err := inserted.RowsAffected()
	if err != nil {
		return false, err
	}
	if g == nil {
		if count == 0 {
			_, err = tx.Exec("UPDATE manga SET source_path=?, updated_at=? WHERE gid=? AND source_path<>?", source, now, gid, source)
		}
		return count > 0, err
	}
	// Don't bump updated_at (and reorder the list) when the scan changes nothing.
	_, err = tx.Exec(`UPDATE manga SET source_path=?1,token=?2,
   title=coalesce(nullif(?3,''),title), title_japanese=coalesce(nullif(?4,''),title_japanese),
   category=nullif(?5,''), language=coalesce(nullif(?6,''),language), updated_at=?7
   WHERE gid=?8 AND (source_path IS NOT ?1 OR token IS NOT ?2 OR
   (?3<>'' AND title IS NOT ?3) OR (?4<>'' AND title_japanese IS NOT ?4) OR
   category IS NOT nullif(?5,'') OR (?6<>'' AND language IS NOT ?6))`,
		source, g.token, g.title, g.japanese, g.category, g.language, now, gid)
	if err != nil {
		return false, err
	}
	for _, k := range g.tags {
		if _, err := tx.Exec(`INSERT INTO tag_definitions(namespace,name,source,created_at,updated_at)
     VALUES(?,?,'ehtagtranslation',?,?) ON CONFLICT(namespace,name) DO NOTHING`, k.Namespace, k.Name, now, now); err != nil {
			return false, err
		}
		if _, err := tx.Exec(`INSERT INTO tags(manga_gid,tag_def_id,origin,created_at)
     SELECT ?1,id,'ehviewer',?2 FROM tag_definitions d WHERE namespace=?3 AND name=?4
     AND NOT EXISTS(SELECT 1 FROM tags WHERE manga_gid=?1 AND tag_def_id=d.id)`, gid, now, k.Namespace, k.Name); err != nil {
			return false, err
		}
	}
	return count > 0, nil
}
