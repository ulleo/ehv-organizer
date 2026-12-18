package library

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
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
	s.mu.RLock()
	rel, root, catalog, err := s.packedLocation(gid)
	current := s.current
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	lib, err := catalog.Check(root, current.Export)
	if err != nil {
		return err
	}
	path, err := lib.Resolve(gid, rel)
	if err != nil {
		return err
	}
	parent := filepath.Dir(path)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return errors.New("上次打包的目标目录不存在或无法访问。请核对书库位置，或重新打包后再打开。")
	}
	return d.OpenFolder(parent)
}

func (s *Service) packedLocation(gid string) (string, string, *cbz.Catalog, error) {
	db, err := s.openView()
	if err != nil {
		return "", "", nil, err
	}
	defer db.Close()
	var rel, root string
	err = db.QueryRow("SELECT coalesce(packed_path,''),"+rootQuery+" FROM manga WHERE gid=?2", initialArchiveRoot, gid).Scan(&rel, &root)
	root = cmp.Or(root, s.current.Kavita)
	if err != nil || rel == "" || root == "" {
		return "", "", nil, errors.New("未找到对应的书库，请先打开工作库并检查设置。")
	}
	catalog, err := cbz.ReadCatalog(db, s.current.Download)
	return rel, root, catalog, err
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
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.openView()
	if err != nil {
		return "", err
	}
	defer db.Close()
	var token string
	if err := db.QueryRow("SELECT coalesce(token,'') FROM manga WHERE gid=?", gid).Scan(&token); err != nil || !galleryToken.MatchString(token) {
		return "", errors.New("缺少有效的 EhViewer 元数据，请核对导出库并重新扫描。")
	}
	return "https://exhentai.org/g/" + strings.TrimPrefix(gid, "ehv:") + "/" + token, nil
}
