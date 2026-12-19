package library

import (
	"database/sql"
	"errors"

	"github.com/ulleo/ehv-organizer/internal/cbz"
	"github.com/ulleo/ehv-organizer/internal/safepath"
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
		_, err := tx.Exec("DELETE FROM config WHERE key IN (?,?)", key, payloadKey+gid)
		return err
	}
	result, err := tx.Exec(`INSERT INTO config(key,value,updated_at) VALUES(?,?,?)
	    ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, root, timestamp())
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("未能登记作品所属书库")
	}
	return nil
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

// An explicit library switch can invalidate packed status. Never scan
// downloads, delete records, or promote an organized book during setup.
func verifyLibrarySwitch(p Paths) error {
	db, err := openWritable(p.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	return inTransaction(db, func(tx *sql.Tx) error {
		lib, err := cbz.NewLibrary(tx, p.Kavita, p.Download, p.Export)
		if err != nil {
			return err
		}
		rows, err := tx.Query("SELECT gid FROM manga WHERE status='packed' AND "+rootQuery+"<>?2", initialArchiveRoot, lib.Root())
		if err != nil {
			return err
		}
		defer rows.Close()
		var gids []string
		for rows.Next() {
			var gid string
			if err := rows.Scan(&gid); err != nil {
				return err
			}
			gids = append(gids, gid)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, gid := range gids {
			book, err := cbz.Load(tx, gid)
			if err != nil {
				return err
			}
			// The query above selects only books registered to a different root.
			review := reviewArchive(lib, book, "", switchLibrary)
			if err := review.apply(tx, gid); err != nil {
				return err
			}
		}
		return nil
	})
}
