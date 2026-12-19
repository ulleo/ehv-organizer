package library

import (
	"archive/zip"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ulleo/ehv-organizer/internal/cbz"
	"github.com/ulleo/ehv-organizer/internal/trash"
)

type Removal struct {
	GID          string `json:"gid"`
	Title        string `json:"title"`
	Root         string `json:"root"`
	Path         string `json:"path"`
	Warning      string `json:"warning"`
	Confirmation string `json:"confirmation"`
	Permanent    bool   `json:"permanent"`
	Removed      bool   `json:"removed"`
}

type removalPlan struct {
	Removal
	archive              archivePath
	db                   os.FileInfo
	source, sourceDigest string
	digest               [sha256.Size]byte
}

func (s *Service) PrepareRemoval(gid string) (Removal, error) {
	var result Removal
	err := Write(s, func(tx *sql.Tx, p Paths) error {
		s.removal = nil
		plan, err := inspectRemoval(tx, p, gid)
		if err != nil {
			return err
		}
		plan.Confirmation = rand.Text()
		plan.db = s.identity
		s.removal = plan
		result = plan.Removal
		return nil
	})
	return result, err
}

func inspectRemoval(tx *sql.Tx, p Paths, gid string) (*removalPlan, error) {
	d, err := readDetail(tx, gid)
	if err != nil {
		return nil, err
	}
	if d.PackedPath == "" {
		return nil, errors.New("没有登记的 CBZ。")
	}
	root, err := archiveRoot(tx, gid)
	if err != nil {
		return nil, err
	}
	protected := p.protectedSources()
	catalog, err := cbz.ReadCatalogWithDownloads(tx, protected.downloads)
	if err != nil {
		return nil, err
	}
	lib, err := catalog.Check(p.Kavita, protected.other...)
	if err != nil {
		return nil, err
	}
	if root == "" || root != lib.Root() {
		return nil, fmt.Errorf("登记书库与当前书库不一致，请先核对所属书库 %s", root)
	}
	path, err := lib.Resolve(gid, d.PackedPath)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(filepath.Ext(path), ".cbz") || filepath.Join(root, strings.ReplaceAll(d.PackedPath, "\\", "/")) != path {
		return nil, errors.New("CBZ 路径不安全或存在链接重定向。")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("无法找到登记的 CBZ，请核对文件和书库 %w", err)
	}
	a := archivePath{d.PackedPath, path, info}
	if err := checkCandidate(tx, a); err != nil {
		return nil, err
	}
	f, z, err := a.openOwned(gid, false)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, _, err := readTargetDescription(z); err != nil {
		return nil, err
	}
	r := Removal{GID: gid, Title: cmp.Or(d.FinalTitle, d.Title, "未命名"), Root: root, Path: path}
	plan := &removalPlan{Removal: r, archive: a, source: d.SourcePath}
	plan.sourceDigest, plan.Warning = removalRisk(tx, lib, d, z)
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return nil, err
	}
	hash.Sum(plan.digest[:0])
	return plan, nil
}

// A valid archive and a readable directory say nothing about whether all
// pages, attachments and saved metadata can be recreated from this source.
func removalRisk(tx *sql.Tx, lib *cbz.Library, d *Detail, z *zip.Reader) (string, string) {
	if d.SourcePath == "" {
		return "", "未登记原件位置。"
	}
	digest, err := sourceFingerprint(d.SourcePath)
	if os.IsNotExist(err) {
		return "", "找不到原件，下载盘可能已离线。"
	}
	if err != nil {
		return "", fmt.Sprintf("无法核对原件（%v）。", err)
	}
	packed, err := cbz.PayloadFingerprint(z)
	if err != nil {
		return digest, fmt.Sprintf("无法核对包内内容（%v）。", err)
	}
	if packed != digest {
		return digest, "原件与包内图片或附件的名称、顺序或内容不一致。"
	}
	if book, err := cbz.Load(tx, d.GID); err != nil || lib.VerifyMetadata(book) != nil {
		return digest, "当前整理信息与旧包无法核对一致。"
	}
	return digest, ""
}

var errRemovalChanged = errors.New("确认已失效，作品、文件或风险可能已变化，请重新核对。")

func (s *Service) RemoveArchive(gid, confirmation string) (Removal, error) {
	var result Removal
	err := WithWritable(s, func(db *sql.DB, p Paths) error {
		expected := s.removal
		s.removal = nil
		if expected == nil || expected.GID != gid || expected.Confirmation != confirmation || !os.SameFile(s.identity, expected.db) {
			return errRemovalChanged
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		plan, err := inspectRemoval(tx, p, gid)
		if err != nil {
			return err
		}
		plan.Confirmation = confirmation
		plan.Permanent = expected.Permanent
		if plan.Removal != expected.Removal || plan.digest != expected.digest || plan.source != expected.source || plan.sourceDigest != expected.sourceDigest || !sameVersion(plan.archive.info, expected.archive.info) {
			return errRemovalChanged
		}
		if err := registerArchive(tx, gid, ""); err != nil {
			return err
		}
		update, err := tx.Exec(`UPDATE manga SET packed_path=NULL,status=CASE WHEN status='packed' THEN 'organized' ELSE status END,
			updated_at=? WHERE gid=? AND packed_path=?`, timestamp(), gid, plan.archive.rel)
		if err != nil {
			return err
		}
		if n, _ := update.RowsAffected(); n != 1 {
			return errRemovalChanged
		}
		recycle := s.trash
		if recycle == nil {
			recycle = trash.Move
		}
		if err := plan.execute(tx, p, recycle); err == trash.ErrUnsupported {
			// No file changed. Roll back the pending release, and require
			// a different single-use token for the irreversible operation.
			if err := tx.Rollback(); err != nil {
				return err
			}
			expected.Confirmation = rand.Text()
			expected.Permanent = true
			s.removal = expected
			result = expected.Removal
			return nil
		} else if err != nil {
			return err
		}
		result = Removal{Removed: true, Permanent: plan.Permanent}
		return nil
	})
	return result, err
}
