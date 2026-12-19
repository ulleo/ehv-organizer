package library

import (
	"context"
	"database/sql"
	"errors"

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

	// Remaining jobs retain the catalog they were planned against, even
	// if an earlier job in this group has to be prepared again.
	ahead       []*packJob
	plannedWith *cbz.Catalog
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

// Record expected SQLite changes next to the writes. Unexpected rows (for
// example from a trigger) still invalidate the catalog on the next check.
func (db *packSession) commitArchive(tx *sql.Tx, job *packJob, root string) error {
	book, rel := job.book, job.target.rel
	previous, err := archivePayload(tx, book.GID)
	if err != nil {
		return err
	}
	job.originalPayload = previous
	update, err := tx.Exec("UPDATE manga SET packed_path=?,status='packed',updated_at=strftime('%Y-%m-%d %H:%M:%f000','now') WHERE gid=?", rel, book.GID)
	if err != nil {
		return err
	}
	if n, _ := update.RowsAffected(); n != 1 {
		return errors.New("整理记录已变化")
	}
	if err := savePayload(tx, book.GID, job.payload.Fingerprint()); err != nil {
		return err
	}
	expected := int64(2)
	if job.target.info == nil {
		// Exclusive publication proved this path was vacant before the new file.
		cleared, err := clearReview(tx, job.target.dest)
		if err != nil {
			return err
		}
		expected += cleared
	}
	if job.originalRoot != root {
		if err := registerArchive(tx, book.GID, root); err != nil {
			return err
		}
		expected++
	}
	if err := job.Commit(tx); err != nil {
		job.stage = "commit"
		return err
	}
	db.catalog.Reserve(book.GID, book.PackedPath, rel)
	db.changes += expected
	return nil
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

// Reuse a resolved library only across consecutive read-only verifications.
// Even a failed attempt to repair a book can change the next reservation.
func (db *packSession) batchBook(p Paths, gid string, staged *packJob) (book cbz.Book, skip bool, err error) {
	if staged != nil {
		book = staged.book
	} else {
		book, err = db.loadBook(db, p, gid)
	}
	if staged == nil && err == nil && book.Status == "packed" {
		if db.verified == nil {
			db.verified, err = db.checkPaths(db, p)
		}
		if err == nil && reviewArchive(db.verified, book, "", skipPacking).verified {
			return book, true, nil
		}
	}
	db.verified = nil
	return book, false, err
}
