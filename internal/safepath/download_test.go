package safepath

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGalleryLinksPreservesErrorsAndLinkOrder(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "ordinary")
	if links, err := GalleryLinks(path); err != nil || len(links) != 0 {
		t.Fatalf("缺失目录应视为空目录：%v %v", links, err)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := GalleryLinks(path); err == nil {
		t.Fatal("普通文件不能视为空目录")
	}
	first, last := filepath.Join(root, "a"), filepath.Join(root, "z")
	for _, link := range []string{last, first} {
		if err := os.Symlink(path, link); err != nil {
			t.Skip(err)
		}
	}
	if links, err := GalleryLinks(root); err != nil || !slices.Equal(links, []string{first, last}) {
		t.Fatalf("应按文件名仅返回链接：%v %v", links, err)
	}
}
