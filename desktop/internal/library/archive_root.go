package library

import (
	"database/sql"

	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
)

// packed_path is relative to the library in which it was registered.
// Preserve that root in the working copy, independently of desktop settings.
// A scan or pack can move a single work to another library. Its override
// must commit with packed_path, without transferring the other reservations.
const initialArchiveRoot = "desktop.archive_root"

const rootQuery = `coalesce((SELECT value FROM config WHERE key=?1||':'||manga.gid),
    (SELECT value FROM config WHERE key=?1),'')`

func archiveRoot(db sqliteReader, gid string) (string, error) {
	var path string
	err := db.QueryRow("SELECT "+rootQuery+" FROM manga WHERE gid=?2", initialArchiveRoot, gid).Scan(&path)
	return path, err
}

func registerArchive(tx *sql.Tx, gid, root string) error {
	key := initialArchiveRoot + ":" + gid
	if root == "" {
		_, err := tx.Exec("DELETE FROM config WHERE key=?", key)
		return err
	}
	_, err := tx.Exec(`INSERT INTO config(key,value,updated_at) VALUES(?,?,?)
	    ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, root, timestamp())
	return err
}

func rememberArchiveRoot(db interface {
	Exec(string, ...any) (sql.Result, error)
}, path string) error {
	// A bare legacy database has no proof of the library it came from.
	if path == "" {
		return nil
	}
	root, err := safepath.Physical(path)
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO config(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO NOTHING", initialArchiveRoot, root, timestamp())
	return err
}
