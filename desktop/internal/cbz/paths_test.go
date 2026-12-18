package cbz_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

func TestMissingFileReservesPortableNames(t *testing.T) {
	db := fixture(t)
	root := filepath.Join(t.TempDir(), "library")
	l, err := cbz.NewLibrary(db, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"作者/Café・A & B_问_.cbz", "作者\\CAFE\u0301・A & B_问_.CBZ"} {
		if _, err := l.Resolve("ehv:102", name); err == nil || !strings.Contains(err.Error(), "占用") {
			t.Errorf("expected %q reserved, got %v", name, err)
		}
	}
	for _, name := range []string{"作者\\Café・A & B_问_.cbz", "作者/Café・A & B_问_ [ehv_101].cbz"} {
		resolved, err := l.Resolve("ehv:101", name)
		if err != nil || filepath.Base(resolved) != strings.Split(strings.ReplaceAll(name, "\\", "/"), "/")[1] {
			t.Errorf("expected available %q, got %q, %v", name, resolved, err)
		}
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("created library: %v", err)
	}
}

func TestRejectSourceOverlaps(t *testing.T) {
	db := fixture(t)
	root := t.TempDir()
	source := filepath.Join(root, "历史下载", "1-book")
	exec(t, db, "INSERT INTO manga (gid,source_path) VALUES ('ehv:2',?)", source)
	for _, library := range []string{"", source, filepath.Dir(source), filepath.Join(source, "CBZ")} {
		if _, err := cbz.NewLibrary(db, library); err == nil {
			t.Errorf("unsafe root %q", library)
		}
	}
	alias := filepath.Join(root, "alias")
	if err := os.MkdirAll(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, alias); err != nil {
		t.Skip(err)
	}
	for _, library := range []string{alias, alias + string(filepath.Separator) + ".." + string(filepath.Separator) + "1-book", filepath.Join(root, "new")} {
		if _, err := cbz.NewLibrary(db, library, filepath.Join(root, "new", "download")); err == nil {
			t.Errorf("unsafe alias or download overlap %q", library)
		}
	}
}

func TestPhysicalReservationAndUnsafeAliases(t *testing.T) {
	db := fixture(t)
	root, download := t.TempDir(), t.TempDir()
	actual := filepath.Join(root, "real")
	if err := os.Mkdir(actual, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(actual, filepath.Join(root, "作者")); err != nil {
		t.Skip(err)
	}
	for name, dest := range map[string]string{"source": download, "loop": "loop", "file.cbz": actual, "dangling": "missing"} {
		if err := os.Symlink(dest, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, db, "INSERT INTO manga (gid,packed_path) VALUES ('ehv:3','loop/book.cbz')")
	l, err := cbz.NewLibrary(db, root, download)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Resolve("ehv:9", "real/Café・A & B_问_.cbz"); err == nil || !strings.Contains(err.Error(), "占用") {
		t.Errorf("physical reservation: %v", err)
	}
	for _, bad := range []string{"source/book.cbz", "loop/book.cbz", "file.cbz", "dangling/book.cbz", "../outside", "folder\\..\\book.cbz", "C:\\other\\book.cbz", "/absolute", `\\server\share\book.cbz`, "book.cbz:stream", ""} {
		if _, err := l.Resolve("ehv:3", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	path, err := l.Resolve("ehv:101", "作者/Other.cbz")
	if err != nil || filepath.Base(filepath.Dir(path)) != "real" {
		t.Fatalf("safe alias: %q, %v", path, err)
	}
}

func TestOtherRecordUsingFileAliasReservesTheTarget(t *testing.T) {
	db, root := fixture(t), t.TempDir()
	dest := archive(t, root, rel, "ComicInfo.xml", standaloneXML, "1.jpg", "1")
	if err := os.Symlink(dest, filepath.Join(root, "alias.cbz")); err != nil {
		t.Skip(err)
	}
	exec(t, db, "INSERT INTO manga (gid,packed_path) VALUES ('ehv:2','alias.cbz')")
	check(t, db, root, "占用")
}

func TestUnavailableSourceStillProtectsEquivalentUnicodeName(t *testing.T) {
	db, root := fixture(t), t.TempDir()
	exec(t, db, "UPDATE manga SET source_path=?", filepath.Join(root, "Cafe\u0301"))
	if _, err := cbz.NewLibrary(db, filepath.Join(root, "CAFÉ", "output")); err == nil {
		t.Fatal("allowed a library beneath a missing source")
	}
}

func TestCatalogRechecksFileLinksAndReleasesOnlyMovedOwner(t *testing.T) {
	db, root := fixture(t), t.TempDir()
	exec(t, db, "INSERT INTO manga(gid,packed_path) VALUES('ehv:102','other.cbz'),('ehv:103','OTHER.CBZ')")
	catalog, err := cbz.ReadCatalog(db, "")
	if err != nil {
		t.Fatal(err)
	}
	checkOwner := func(name string, blocked bool) {
		t.Helper()
		lib, err := catalog.Check(root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lib.Resolve("ehv:999", name); (err != nil) != blocked {
			t.Fatalf("路径 %s 应阻止其他作品使用=%t，实际错误 %v", name, blocked, err)
		}
	}
	catalog.Reserve("ehv:103", "OTHER.CBZ", "new.cbz")
	checkOwner("other.cbz", true)
	checkOwner("new.cbz", true)
	checkOwner("book.cbz", false)
	dest := filepath.Join(root, "book.cbz")
	if err := os.WriteFile(dest, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, filepath.Join(root, "other.cbz")); err != nil {
		t.Skip(err)
	}
	checkOwner("book.cbz", true)
	catalog.Reserve("ehv:102", "other.cbz", "folder/book.cbz")
	checkOwner("book.cbz", false)
	checkOwner("folder/book.cbz", true)
}

func TestCatalogRechecksSparseFoldersAndMissingDescendants(t *testing.T) {
	root := t.TempDir()
	catalog, err := cbz.ReadCatalog(fixture(t), "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 32 {
		dir := fmt.Sprintf("Author%d", i)
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		catalog.Reserve(dir, "", dir+`\Book.cbz`)
	}
	catalog.Reserve("series", "", "Author0/Series/1.cbz")
	check := func(name string, blocked bool) {
		t.Helper()
		lib, err := catalog.Check(root)
		if err != nil {
			t.Fatal(err)
		}
		_, err = lib.Resolve("other", name)
		if (err != nil) != blocked || err != nil && !strings.Contains(err.Error(), "占用") {
			t.Fatalf("%s 应被预占=%v，实际错误 %v", name, blocked, err)
		}
	}
	check("Author0/Series/1.cbz", true)
	check("Moved/Series/1.cbz", false)
	check("Author1/Book.cbz", true)
	dest := filepath.Join(root, "Different.cbz")
	if err := os.WriteFile(dest, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, filepath.Join(root, "Author1", "Book.cbz")); err != nil {
		t.Skip(err)
	}
	check("Different.cbz", true)
	author, moved := filepath.Join(root, "Author0"), filepath.Join(root, "Moved")
	if err := os.Rename(author, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, author); err != nil {
		t.Fatal(err)
	}
	check("Moved/Book.cbz", true)
	check("Moved/Series/1.cbz", true)
}
