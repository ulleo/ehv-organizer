package library

import (
	"database/sql"
	"errors"

	"github.com/ulleo/ehv-organizer/internal/cbz"
)

// A metadata check can maintain an existing claim but cannot restore one.
// Checking whether an archive belongs to a book for rebuilding is separate:
// stale metadata may still identify the only surviving copy.
type archiveUse uint8

const (
	quickReconcile archiveUse = iota
	deepReconcile
	switchLibrary
	skipPacking
	failedPacking
)

type archiveReview struct {
	problem         error
	verified        bool // every page passed CRC
	stale, restored bool
	newRoot         string
}

func reviewArchive(lib *cbz.Library, book cbz.Book, registeredRoot string, use archiveUse) archiveReview {
	packed := book.Status == "packed"
	scanning := use == quickReconcile || use == deepReconcile
	if !packed && !(scanning && book.Status == "organized") {
		return archiveReview{}
	}

	var review archiveReview
	switch {
	case lib == nil:
		review.problem = errors.New("CBZ 不存在")
	case use == quickReconcile && packed && registeredRoot == lib.Root():
		review.problem = lib.VerifyMetadata(book)
	default:
		review.problem = lib.Verify(book)
		review.verified = review.problem == nil
	}
	// The batch may repair an invalid archive. Only recheck after a failed
	// repair, never demote it merely because it could not be skipped.
	if use == skipPacking {
		return review
	}
	if review.problem != nil {
		review.stale = packed
		return review
	}
	if review.verified && (scanning || use == switchLibrary) {
		if registeredRoot != lib.Root() {
			review.newRoot = lib.Root()
		}
		review.restored = scanning && !packed
	}
	return review
}

// Apply changes in the caller's transaction. A failed check never drops the
// previous path or its original library.
func (r archiveReview) apply(tx *sql.Tx, gid string) error {
	if r.stale {
		return MarkStale(tx, gid)
	}
	if r.newRoot != "" {
		if err := registerArchive(tx, gid, r.newRoot); err != nil {
			return err
		}
	}
	if r.restored {
		_, err := tx.Exec("UPDATE manga SET status='packed',updated_at=? WHERE gid=? AND status='organized'", timestamp(), gid)
		return err
	}
	return nil
}
