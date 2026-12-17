package library

import (
	"context"
	"database/sql"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

// SQLite's data_version and total_changes are connection-local. Keep the
// connection pinned until the batch finishes, including recovery and cleanup.
type packSession struct {
	*sql.Conn
	catalog          *cbz.Catalog
	version, changes int64
}

func (db *packSession) Query(q string, args ...any) (*sql.Rows, error) {
	return db.QueryContext(context.Background(), q, args...)
}

func (db *packSession) QueryRow(q string, args ...any) *sql.Row {
	return db.QueryRowContext(context.Background(), q, args...)
}

func (db *packSession) Begin() (*sql.Tx, error) {
	return db.BeginTx(context.Background(), nil)
}

func (db *packSession) checkPaths(reader cbz.Reader, p Paths) (*cbz.Library, error) {
	var version, changes int64
	if err := reader.QueryRow("PRAGMA main.data_version").Scan(&version); err != nil {
		return nil, err
	}
	if err := reader.QueryRow("SELECT total_changes()").Scan(&changes); err != nil {
		return nil, err
	}
	// Another writer, a legacy trigger, or a recovery may have changed
	// reservations anywhere in the catalog, not just the current book.
	if db.catalog == nil || db.version != version || db.changes != changes {
		catalog, err := cbz.ReadCatalog(reader, p.Download)
		if err != nil {
			return nil, err
		}
		db.catalog, db.version, db.changes = catalog, version, changes
	}
	return db.catalog.Check(p.Kavita, p.Export)
}

func (db *packSession) committed(book cbz.Book, rel string, changedRoot bool) {
	db.catalog.Reserve(book.GID, book.PackedPath, rel)
	db.changes++ // UPDATE manga
	if changedRoot {
		db.changes++ // registerArchive
	}
}
