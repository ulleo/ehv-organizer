package library

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"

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
		return "", errors.New("下载目录没有图片")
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
	f, z, err := old.openOwned(gid, false)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return cbz.PayloadFingerprint(z)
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
		result.Warnings = append(result.Warnings, fmt.Sprintf("%s · %s：%v，未接回来源。", folder.gid, folder.path, err))
		return nil
	}
	_, err = tx.Exec("UPDATE manga SET source_path=?,updated_at=? WHERE gid=? AND source_path=''", folder.path, timestamp(), folder.gid)
	result.Updated++
	result.Total++
	return err
}
