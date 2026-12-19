package library

import (
	"database/sql"
	"errors"

	"github.com/ulleo/ehv-organizer/internal/cbz"
)

const payloadKey = "desktop.archive_payload:"

var errPayloadChanged = errors.New("图片、附件或条目顺序与上次完整核验不同")

func archivePayload(db cbz.Reader, gid string) (string, error) {
	var digest string
	err := db.QueryRow("SELECT value FROM config WHERE key=?", payloadKey+gid).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return digest, err
}

func savePayload(tx *sql.Tx, gid, digest string) error {
	if digest == "" {
		// Restoring an unverified legacy registration also undoes the new proof.
		_, err := tx.Exec("DELETE FROM config WHERE key=?", payloadKey+gid)
		return err
	}
	result, err := tx.Exec(`INSERT INTO config(key,value,updated_at) VALUES(?,?,?)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, payloadKey+gid, digest, timestamp())
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("未能保存 CBZ 内容核验结果")
	}
	return nil
}
