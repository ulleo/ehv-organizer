package library

import (
	"context"
	"database/sql"

	"github.com/ulleo/ehv-organizer/internal/cbz"
)

// SQLite's data_version and total_changes are connection-local. Keep the
// connection pinned until the batch finishes, including recovery and cleanup.
type packSession struct {
	*sql.Conn
	catalog          *cbz.Catalog
	verified         *cbz.Library // consecutive read-only verifications only
	tags             cbz.TagIndex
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
	if err := db.refresh(reader, p); err != nil {
		return nil, err
	}
	return db.catalog.Check(p.Kavita, p.protectedSources().other...)
}

func (db *packSession) committed(book cbz.Book, rel string, changedRoot bool) {
	db.catalog.Reserve(book.GID, book.PackedPath, rel)
	db.changes++ // UPDATE manga
	if changedRoot {
		db.changes++ // registerArchive
	}
}

// An unexpected change invalidates physical reservations and prefetched
// tags together. Fall back to per-book tag reads for the rest of this batch.
func (db *packSession) refresh(reader cbz.Reader, p Paths) error {
	var version, changes int64
	if err := reader.QueryRow("PRAGMA main.data_version").Scan(&version); err != nil {
		return err
	}
	if err := reader.QueryRow("SELECT total_changes()").Scan(&changes); err != nil {
		return err
	}
	// Another writer, a legacy trigger, or a recovery may have changed
	// reservations anywhere in the catalog, not just the current book.
	if db.catalog == nil || db.version != version || db.changes != changes {
		db.tags = nil
		db.verified = nil
		catalog, err := cbz.ReadCatalogWithDownloads(reader, p.protectedSources().downloads)
		if err != nil {
			return err
		}
		db.catalog, db.version, db.changes = catalog, version, changes
	}
	return nil
}

// Anchor tag data to the same change counters as the reservations.
// Failed preloading falls back to independent reads so a malformed row
// cannot fail the entire batch.
func (db *packSession) preloadTags(p Paths) {
	if err := db.refresh(db, p); err != nil {
		return
	}
	if tags, err := cbz.ReadTagIndex(db); err == nil {
		db.tags = tags
	}
}

func (db *packSession) loadBook(reader cbz.Reader, p Paths, gid string) (cbz.Book, error) {
	if db.tags != nil || db.verified != nil {
		if err := db.refresh(reader, p); err != nil {
			return cbz.Book{}, err
		}
	}
	return db.tags.Load(reader, gid)
}
