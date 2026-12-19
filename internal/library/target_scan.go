package library

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ulleo/ehv-organizer/internal/cbz"
	"github.com/ulleo/ehv-organizer/internal/tasks"
	"modernc.org/sqlite"
)

const targetScanPhase = "target_scanning"

func (s *Service) StartTargetScan() (string, error) {
	return s.startTask(targetScanPhase, scanTarget)
}

func scanTarget(db *sql.DB, p Paths, report tasks.Report) (tasks.Result, error) {
	var result tasks.Result
	report(0, 0, "正在盘点目标书库")
	lib, err := cbz.NewLibrary(db, p.Kavita, p.Download, p.Export)
	if err != nil {
		return result, err
	}
	inv, err := inventoryTarget(lib.Root(), report)
	if err != nil {
		return result, err
	}
	result.Total = len(inv.files)
	tx, err := db.Begin()
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	for i, file := range inv.files {
		report(i+1, len(inv.files), "正在核验 "+file.rel)
		if _, err := tx.Exec("SAVEPOINT candidate"); err != nil {
			return result, err
		}
		if _, err := tx.Exec("DELETE FROM config WHERE key=?", reviewKey(file.dest)); err != nil {
			return result, err
		}
		added, err := false, file.problem
		if err == nil {
			added, err = restoreArchive(tx, lib, file)
		}
		if err != nil {
			var dbErr *sqlite.Error
			if errors.As(err, &dbErr) {
				return tasks.Result{}, err
			}
			if _, rollbackErr := tx.Exec("ROLLBACK TO candidate"); rollbackErr != nil {
				return result, rollbackErr
			}
			if !errors.Is(err, errStaleMetadata) {
				if err := protectCandidate(tx, file.dest); err != nil {
					return result, err
				}
			}
			result.Review++
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s：%v", file.rel, err))
		} else {
			result.Verified++
			if added {
				result.New++
			}
		}
		if _, err := tx.Exec("RELEASE candidate"); err != nil {
			return result, err
		}
	}
	if err := tx.Commit(); err != nil {
		return tasks.Result{}, fmt.Errorf("目标书库扫描提交失败，已回滚：%w", err)
	}
	return result, nil
}

var errStaleMetadata = errors.New("与当前整理结果不一致，保留工作库资料，等待重打")

func restoreArchive(tx *sql.Tx, lib *cbz.Library, file targetCandidate) (bool, error) {
	f, z, err := file.openArchive()
	if err != nil {
		return false, err
	}
	defer f.Close()
	doc, raw, err := readTargetDescription(z)
	if err != nil {
		return false, err
	}
	gid := doc.IDs[0]
	if gid != file.gid {
		return false, errors.New("盘点后编号已变化")
	}
	dest, err := lib.Resolve(gid, file.rel)
	if err != nil {
		return false, err
	}
	if dest != file.dest {
		return false, errors.New("CBZ 路径已经变化")
	}
	if _, err := cbz.PayloadFingerprint(z); err != nil {
		return false, err
	}
	if !file.unchanged() {
		return false, errors.New("CBZ 已变化，请重新扫描")
	}
	book, err := cbz.Load(tx, gid)
	added := errors.Is(err, sql.ErrNoRows)
	if added {
		if err := doc.insert(tx, file.rel); err != nil {
			return false, err
		}
		book, err = cbz.Load(tx, gid)
	}
	if err != nil {
		return false, err
	}
	if book.PackedPath != "" && book.PackedPath != file.rel {
		return false, errors.New("此前已登记其他路径，需核对内容")
	}
	if book.PackedPath == file.rel && (!book.MatchesPath(file.rel) || !bytes.Equal(book.ComicInfo, raw)) {
		return false, fmt.Errorf("CBZ 路径或 ComicInfo %w", errStaleMetadata)
	}
	if !book.MatchesPath(file.rel) {
		return false, errors.New("CBZ 路径与整理结果不一致")
	}
	if !bytes.Equal(book.ComicInfo, raw) {
		return false, errors.New("ComicInfo 与整理结果不一致，已保留工作库资料")
	}
	if err := registerArchive(tx, gid, lib.Root()); err != nil {
		return false, err
	}
	_, err = tx.Exec(`UPDATE manga SET packed_path=?,status='packed',updated_at=? WHERE gid=? AND (status<>'packed' OR packed_path IS NOT ?)`, file.rel, timestamp(), gid, file.rel)
	return added || book.PackedPath == "", err
}
