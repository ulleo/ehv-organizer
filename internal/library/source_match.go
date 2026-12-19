package library

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/ulleo/ehv-organizer/internal/cbz"
	"github.com/ulleo/ehv-organizer/internal/tasks"
)

// Use exactly the names and natural order the packer would write.
func sourceFingerprint(path string) (string, error) {
	files, err := sourceFiles(path, &PackResult{}, nil)
	if err != nil {
		return "", err
	}
	dir, err := os.OpenRoot(path)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	var p cbz.Payload
	image := false
	for _, name := range files {
		image = image || cbz.ImageName(name)
		f, err := dir.Open(name)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(p.Entry(name), f)
		f.Close()
		if err != nil {
			return "", err
		}
	}
	if !image {
		if len(files) == 0 {
			return "", errors.New("下载目录为空或没有可打包的文件")
		}
		return "", errors.New("下载目录只有附件，没有图片")
	}
	return p.Fingerprint(), nil
}

func unlinkedBooks(tx *sql.Tx) (map[string]string, error) {
	rows, err := tx.Query("SELECT gid,coalesce(packed_path,'') FROM manga WHERE source_path=''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	books := make(map[string]string)
	for rows.Next() {
		var gid, path string
		if err := rows.Scan(&gid, &path); err != nil {
			return nil, err
		}
		books[gid] = path
	}
	return books, rows.Err()
}

func registeredPayload(tx *sql.Tx, lib *cbz.Library, gid, path string) (string, error) {
	root, err := archiveRoot(tx, gid)
	if err != nil {
		return "", err
	}
	if lib == nil || root != lib.Root() || path == "" {
		return "", errors.New("无法核对原登记书库或包路径")
	}
	dest, err := lib.Resolve(gid, path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(dest)
	if err != nil {
		return "", err
	}
	old := archivePath{path, dest, info}
	if err := checkCandidate(tx, old); err != nil {
		return "", err
	}
	f, z, err := old.openArchive()
	if err != nil {
		return "", err
	}
	defer f.Close()
	doc, _, err := readTargetDescription(z)
	if err != nil {
		return "", err
	}
	if doc.IDs[0] != gid {
		return "", errUnknownArchive
	}
	digest, err := cbz.PayloadFingerprint(z)
	if err != nil {
		return "", err
	}
	prior, err := archivePayload(tx, gid)
	if err != nil {
		return "", err
	}
	if prior != "" && prior != digest {
		return "", errPayloadChanged
	}
	return digest, nil
}

func reconnectSource(tx *sql.Tx, lib *cbz.Library, folder scanFolder, path string, result *tasks.Result) error {
	digest, err := sourceFingerprint(folder.path)
	if err == nil {
		var packed string
		packed, err = registeredPayload(tx, lib, folder.gid, path)
		if err == nil && digest != packed {
			err = errors.New("图片或附件的名称、内容或顺序与 CBZ 不一致")
		}
	}
	if err != nil {
		if digest != "" {
			result.SourceCandidates = append(result.SourceCandidates, tasks.SourceCandidate{GID: folder.gid, SourcePath: folder.path, Fingerprint: digest, Reason: err.Error()})
		}
		result.Warnings = append(result.Warnings, fmt.Sprintf("%s · %s：%v，未接回来源。", folder.gid, folder.path, err))
		return nil
	}
	result.Updated++
	result.Total++
	return attachSource(tx, folder)
}

func attachSource(tx *sql.Tx, folder scanFolder) error {
	res, err := tx.Exec("UPDATE manga SET source_path=?,updated_at=? WHERE gid=? AND source_path=''", folder.path, timestamp(), folder.gid)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("来源已变化，请重新扫描。")
	}
	return nil
}

// Never take a path supplied by the desktop as authority. Repeat discovery
// and the file comparison under the same write lock used by the scan.
func (s *Service) ConfirmSource(candidate tasks.SourceCandidate) error {
	return Write(s, func(tx *sql.Tx, p Paths) error {
		stale := errors.New("来源候选已失效或有冲突，请重新扫描并核对。")
		progress, _ := s.TaskProgress("")
		if progress.Result == nil || !slices.Contains(progress.Result.SourceCandidates, candidate) {
			return stale
		}
		var result tasks.Result
		folders, err := s.scanFolders(p, &result)
		if err != nil {
			return err
		}
		folders, _ = skipConflicts(folders, &result)
		for _, folder := range folders {
			if folder.gid == candidate.GID && folder.path == candidate.SourcePath {
				digest, err := sourceFingerprint(folder.path)
				if err != nil || digest != candidate.Fingerprint {
					return stale
				}
				return attachSource(tx, folder)
			}
		}
		return stale
	})
}
