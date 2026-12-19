package library

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ulleo/ehv-organizer/internal/cbz"
	"github.com/ulleo/ehv-organizer/internal/safepath"
	"github.com/ulleo/ehv-organizer/internal/tasks"
	"modernc.org/sqlite"
)

const targetScanPhase = "target_scanning"

func (s *Service) StartTargetScan() (string, error) {
	return s.startTask(targetScanPhase, scanTarget)
}

func scanTarget(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
	report(0, 0, "正在盘点目标书库")
	lib, err := cbz.NewLibrary(db, p.Kavita, p.Download, p.Export)
	if err != nil {
		return tasks.Result{}, err
	}
	rootInfo, _ := os.Stat(lib.Root())
	inv, err := inventoryTarget(lib.Root(), report)
	if err != nil {
		return tasks.Result{}, err
	}
	result := tasks.Result{Total: len(inv.files), Unverified: len(inv.gaps), Warnings: inv.gaps}
	if rootInfo == nil || !rootInfo.IsDir() {
		return result, nil
	}
	err = inTransaction(db, func(tx *sql.Tx) error {
		for i, file := range inv.files {
			report(i+1, len(inv.files), "正在核验 "+file.rel)
			if err := file.process(tx, lib, &result); err != nil {
				return err
			}
		}
		if err := inv.checkRegistrations(tx, lib, &result); err != nil {
			return err
		}
		if current, err := os.Stat(lib.Root()); err != nil || !os.SameFile(rootInfo, current) {
			return errors.New("扫描期间书库已变化或离线")
		}
		return nil
	})
	if err != nil {
		return tasks.Result{}, fmt.Errorf("目标书库扫描提交失败，已回滚：%w", err)
	}
	return result, nil
}

type targetUpdate struct {
	new, moved, stale, restored bool
	warning                     string
}

func (file targetCandidate) process(tx *sql.Tx, lib *cbz.Library, result *tasks.Result) error {
	if _, err := tx.Exec("SAVEPOINT candidate"); err != nil {
		return err
	}
	var update targetUpdate
	err := file.problem
	if err == nil && result.Unverified > 0 {
		// An inaccessible directory may still contain the conflicting copy.
		err = checkReview(tx, file.dest)
	}
	if err == nil {
		update, err = file.verify(tx, lib, result.Unverified == 0)
	}
	if err != nil {
		var dbErr *sqlite.Error
		if errors.As(err, &dbErr) {
			return err
		}
		if _, rollbackErr := tx.Exec("ROLLBACK TO candidate"); rollbackErr != nil {
			return rollbackErr
		}
		if err := protectCandidate(tx, file.dest); err != nil {
			return err
		}
		update = targetUpdate{warning: err.Error()}
	} else {
		if _, err := clearReview(tx, file.dest); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("RELEASE candidate"); err != nil {
		return err
	}
	if update.warning != "" {
		result.Review++
		result.Warnings = append(result.Warnings, fmt.Sprintf("%s：%s", file.rel, update.warning))
	} else {
		result.Verified++
	}
	if update.new {
		result.New++
	}
	if update.moved {
		result.Moved++
	}
	if update.stale {
		result.StalePacked++
	}
	if update.restored {
		result.RestoredPacked++
	}
	return nil
}

func (file targetCandidate) verify(tx *sql.Tx, lib *cbz.Library, complete bool) (targetUpdate, error) {
	var update targetUpdate
	dest, err := lib.Resolve(file.gid, file.rel)
	if err != nil {
		return update, err
	}
	if dest != file.dest {
		return update, errors.New("CBZ 路径已经变化")
	}
	f, z, err := file.openArchive()
	if err != nil {
		return update, err
	}
	defer f.Close()
	doc, raw, err := readTargetDescription(z)
	if err != nil {
		return update, err
	}
	if doc.IDs[0] != file.gid {
		return update, errors.New("盘点后编号已变化")
	}
	digest, err := cbz.PayloadFingerprint(z)
	if err != nil {
		return update, err
	}
	if !file.unchanged() {
		return update, errors.New("CBZ 已变化，请重新扫描")
	}
	previous, err := archivePayload(tx, file.gid)
	if err != nil {
		return update, err
	}
	if previous != "" && previous != digest {
		return update, errPayloadChanged
	}
	book, err := cbz.Load(tx, file.gid)
	if errors.Is(err, sql.ErrNoRows) {
		if err := doc.insert(tx, file.rel); err != nil {
			return update, err
		}
		book, err = cbz.Load(tx, file.gid)
	}
	if err != nil {
		return update, err
	}
	update.new = book.PackedPath == ""
	root, err := archiveRoot(tx, file.gid)
	if err != nil {
		return update, err
	}
	if !update.new && targetKey(book.PackedPath) != targetKey(file.rel) {
		if !complete {
			return update, errors.New("书库仍有未核验范围，暂不能确认移动")
		}
		if root != lib.Root() || previous == "" {
			return update, errors.New("缺少原书库的内容核验记录，无法确认移动")
		}
		if err := file.followMove(tx, lib, book); err != nil {
			return update, err
		}
		update.moved = true
		book, err = cbz.Load(tx, file.gid)
		if err != nil {
			return update, err
		}
		if len(book.Candidates) == 0 {
			return update, errors.New("新分组名称不合规范")
		}
		group, _, _ := strings.Cut(targetKey(book.Candidates[0]), "/")
		actual, _, _ := strings.Cut(targetKey(file.rel), "/")
		if group != actual {
			return update, errors.New("新分组名称不合规范")
		}
	}
	if !book.MatchesPath(file.rel) || !bytes.Equal(book.ComicInfo, raw) {
		if update.new || root != lib.Root() {
			return update, errors.New("CBZ 路径或 ComicInfo 与整理结果不一致")
		}
		update.warning = "路径或 ComicInfo 与当前整理结果不一致，已保留工作库资料，等待重打"
		update.stale = book.Status == "packed"
		return update, MarkStale(tx, file.gid)
	}
	if root != lib.Root() || update.new {
		if err := registerArchive(tx, file.gid, lib.Root()); err != nil {
			return update, err
		}
	}
	if previous == "" {
		if err := savePayload(tx, file.gid, digest); err != nil {
			return update, err
		}
	}
	update.restored = !update.new && book.Status != "packed"
	_, err = tx.Exec(`UPDATE manga SET packed_path=?,status='packed',updated_at=? WHERE gid=? AND (status<>'packed' OR packed_path IS NOT ?)`, file.rel, timestamp(), file.gid, file.rel)
	return update, err
}

func targetKey(rel string) string { return safepath.Key(strings.ReplaceAll(rel, "\\", "/")) }

// Only follow a move of the same canonical filename to another group.
// An outstanding edit to any other field stays intact and may require a repack.
func (file targetCandidate) followMove(tx *sql.Tx, lib *cbz.Library, book cbz.Book) error {
	old, err := lib.Resolve(file.gid, book.PackedPath)
	if err != nil {
		return err
	}
	if old != filepath.Join(lib.Root(), strings.ReplaceAll(book.PackedPath, "\\", "/")) {
		return errors.New("原登记路径有链接重定向，无法确认移动")
	}
	if _, err := os.Lstat(old); !os.IsNotExist(err) {
		return errors.New("无法确认原位置已空：" + book.PackedPath)
	}
	oldGroup, oldName, _ := strings.Cut(targetKey(book.PackedPath), "/")
	group, name, _ := strings.Cut(file.rel, "/")
	if oldName != targetKey(name) || group == "_unknown" || len(book.Candidates) == 0 || book.SeriesCount > 1 {
		return errors.New("文件名或作品归属不符，无法确认移动")
	}
	planned, _, _ := strings.Cut(targetKey(book.Candidates[0]), "/")
	if planned != oldGroup {
		return errors.New("已有待重打的分组修改，请手动核对")
	}
	_, err = tx.Exec("UPDATE manga SET target_folder=?,packed_path=?,updated_at=? WHERE gid=?", group, file.rel, timestamp(), file.gid)
	if err != nil {
		return err
	}
	if book.SeriesCount == 1 {
		var id int
		if err := tx.QueryRow("SELECT series_id FROM manga_series WHERE manga_gid=?", file.gid).Scan(&id); err != nil {
			return err
		}
		return checkSeriesName(tx, id)
	}
	return nil
}

// Check after following moves so that the old, now vacant paths are not
// reported as missing. An incomplete inventory cannot rule out another copy.
func (inv targetInventory) checkRegistrations(tx *sql.Tx, lib *cbz.Library, result *tasks.Result) error {
	rows, err := tx.Query(`SELECT gid,packed_path,status,`+rootQuery+` FROM manga WHERE coalesce(packed_path,'')<>'' ORDER BY gid`, initialArchiveRoot)
	if err != nil {
		return err
	}
	defer rows.Close()
	var records []scanRecord
	for rows.Next() {
		var r scanRecord
		if err := rows.Scan(&r.gid, &r.archive, &r.status, &r.root); err != nil {
			return err
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range records {
		if r.root != lib.Root() {
			result.Unverified++
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s · %s 未核验：原登记书库与当前书库不同", r.gid, r.archive))
			continue
		}
		if inv.paths[targetKey(r.archive)] > 0 {
			if r.status != "packed" {
				continue
			}
			dest, err := lib.Resolve(r.gid, r.archive)
			if err == nil {
				blocked, err := reviewPending(tx, dest)
				if err != nil {
					return err
				}
				if !blocked {
					continue
				}
			}
		} else {
			if len(inv.gaps) > 0 {
				continue
			}
			dest, err := lib.Resolve(r.gid, r.archive)
			if err != nil {
				result.Unverified++
				result.Warnings = append(result.Warnings, fmt.Sprintf("%s · %s 未核验：%v", r.gid, r.archive, err))
				continue
			}
			if _, err := os.Lstat(dest); !os.IsNotExist(err) {
				result.Unverified++
				result.Warnings = append(result.Warnings, r.archive+" 未核验：盘点后路径有变化或不可访问")
				continue
			}
			if inv.ids[r.gid] == 0 {
				result.Missing++
				result.Warnings = append(result.Warnings, fmt.Sprintf("%s 缺包，保留原路径：%s", r.gid, r.archive))
			}
		}
		if r.status == "packed" {
			if err := MarkStale(tx, r.gid); err != nil {
				return err
			}
			result.StalePacked++
		}
	}
	return nil
}
