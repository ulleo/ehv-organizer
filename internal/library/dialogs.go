package library

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ulleo/ehv-organizer/internal/cbz"
)

type Dialogs struct {
	Library    *Service
	Pick       func(kind string) (string, error)
	OpenFolder func(path string) error
	OpenURL    func(address string) error
}

func (d *Dialogs) Select(kind string) (string, error) {
	if kind != "new" {
		return d.Pick(kind)
	}
	// A native save panel may test-create the file before we can check it.
	// Only ask for an existing directory and suggest an editable filename.
	dir, err := d.Pick("directory")
	if err != nil || dir == "" {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", errors.New("请选择已存在的目录。")
	}
	return filepath.Join(dir, "workspace.db"), nil
}

func (d *Dialogs) Reveal(value string) error {
	path, err := absolute(value)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return errors.New("目录不存在或无法访问，请核对路径。")
	}
	return d.OpenFolder(path)
}

// The recorded path can refer to a previous library while a book awaits
// repacking. Resolve the reservation with the same rules as the packer.
func (d *Dialogs) RevealPacked(gid string) error {
	s := d.Library
	location, err := readSnapshot(s, func(db sqliteReader) (packedLocation, error) {
		return readPackedLocation(db, s.current, gid)
	})
	if err != nil {
		return err
	}
	lib, err := location.catalog.Check(location.root, location.export)
	if err != nil {
		return err
	}
	path, err := lib.Resolve(gid, location.rel)
	if err != nil {
		return err
	}
	parent := filepath.Dir(path)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return errors.New("上次打包的目标目录不存在或无法访问。请核对书库位置，或重新打包后再打开。")
	}
	return d.OpenFolder(parent)
}

type packedLocation struct {
	rel, root, export string
	catalog           *cbz.Catalog
}

func readPackedLocation(db sqliteReader, p Paths, gid string) (packedLocation, error) {
	loc := packedLocation{export: p.Export}
	err := db.QueryRow("SELECT coalesce(packed_path,''),"+rootQuery+" FROM manga WHERE gid=?2", initialArchiveRoot, gid).Scan(&loc.rel, &loc.root)
	loc.root = cmp.Or(loc.root, p.Kavita)
	if err != nil || loc.rel == "" || loc.root == "" {
		return packedLocation{}, errors.New("未找到对应的书库，请先打开工作库并检查设置。")
	}
	loc.catalog, err = cbz.ReadCatalog(db, p.Download)
	return loc, err
}

var galleryID = regexp.MustCompile(`^ehv:[0-9]+$`)
var galleryToken = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// Build the URL only on an explicit click. Never expose the stored token to
// the WebView or open a URL supplied by the imported database.
func (d *Dialogs) VisitGallery(gid string) error {
	if !galleryID.MatchString(gid) {
		return errors.New("漫画编号无效。")
	}
	address, err := d.Library.galleryAddress(gid)
	if err != nil {
		return err
	}
	if err := d.OpenURL(address); err != nil {
		return errors.New("无法在默认浏览器中打开原站。")
	}
	return nil
}

func (s *Service) galleryAddress(gid string) (string, error) {
	return readSnapshot(s, func(db sqliteReader) (string, error) {
		var token string
		if err := db.QueryRow("SELECT coalesce(token,'') FROM manga WHERE gid=?", gid).Scan(&token); err != nil || !galleryToken.MatchString(token) {
			return "", errors.New("缺少有效的 EhViewer 元数据，请核对导出库并重新扫描。")
		}
		return "https://exhentai.org/g/" + strings.TrimPrefix(gid, "ehv:") + "/" + token, nil
	})
}
