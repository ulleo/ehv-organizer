package cbz_test

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func archive(t *testing.T, root, rel string, entries ...string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for i := 0; i < len(entries); i += 2 {
		w, err := z.Create(entries[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(entries[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func check(t *testing.T, db *sql.DB, root, problem string) {
	t.Helper()
	l, err := cbz.NewLibrary(db, root)
	if err != nil {
		t.Fatal(err)
	}
	book, err := cbz.Load(db, "ehv:101")
	if err != nil {
		t.Fatal(err)
	}
	err = l.Verify(book)
	if (err == nil) != (problem == "") || err != nil && !strings.Contains(err.Error(), problem) {
		t.Errorf("%s: expected %q, got %v", book.PackedPath, problem, err)
	}
}

const rel = "作者/Café・A & B_问_.cbz"

func TestReadOnlyVerification(t *testing.T) {
	db, root := fixture(t), t.TempDir()
	fallback := "作者/Café・A & B_问_ [ehv_101].cbz"
	path := archive(t, root, fallback, "comicinfo.XML", standaloneXML, "2.jpg", "page")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE manga SET packed_path=?,status='organized'", strings.ReplaceAll(fallback, "/", "\\"))
	exec(t, db, "PRAGMA query_only=ON")
	check(t, db, root, "")
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("archive changed", err)
	}
}

func TestVerifyChecksClaimsBeforeMissingFilesAndCandidates(t *testing.T) {
	db, root := fixture(t), t.TempDir()
	check(t, db, root, "不存在")
	exec(t, db, `INSERT INTO manga (gid, packed_path) VALUES ('ehv:9',?)`, "作者\\CAFE\u0301・A & B_问_.CBZ")
	check(t, db, root, "占用")
	archive(t, root, rel, "ComicInfo.xml", standaloneXML, "2.jpg", "2")
	check(t, db, root, "占用")
	exec(t, db, `UPDATE manga SET packed_path=NULL WHERE gid='ehv:9';
       UPDATE manga SET target_folder='别人' WHERE gid='ehv:101'`)
	check(t, db, root, "路径与当前整理结果不一致")
	exec(t, db, `UPDATE manga SET packed_path=NULL WHERE gid='ehv:101'`)
	check(t, db, root, "不存在")
}

func TestVerifyRootMetadataAndPayload(t *testing.T) {
	db := fixture(t)
	different := strings.Replace(standaloneXML, `version='1.0' encoding='utf-8'`, `version="1.0" encoding="utf-8"`, 1)
	for _, tc := range []struct {
		reason  string
		entries []string
	}{
		{"元数据缺失", []string{"sub/ComicInfo.xml", standaloneXML, "2.jpg", "page"}},
		{"多个", []string{"ComicInfo.xml", standaloneXML, "COMICINFO.xml", standaloneXML, "2.jpg", "page"}},
		{"缺少元数据以外的内容", []string{"ComicInfo.xml", standaloneXML, "empty/", ""}},
		{"ComicInfo 与当前数据库不一致", []string{"ComicInfo.xml", different, "2.jpg", "page"}},
	} {
		root := t.TempDir()
		archive(t, root, rel, tc.entries...)
		check(t, db, root, tc.reason)
	}
}

func TestRejectCorruptMetadata(t *testing.T) {
	db, root := fixture(t), t.TempDir()
	path := archive(t, root, rel, "ComicInfo.xml", standaloneXML, "2.jpg", "page")
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	off, err := z.File[0].DataOffset()
	z.Close()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[off] = 7 // invalid DEFLATE block
	for _, damaged := range [][]byte{data, []byte("not a zip")} {
		if err := os.WriteFile(path, damaged, 0600); err != nil {
			t.Fatal(err)
		}
		check(t, db, root, "元数据无法读取")
	}
}
