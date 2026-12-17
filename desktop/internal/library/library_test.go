package library_test

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

const schema = `CREATE TABLE manga (
    gid TEXT PRIMARY KEY, token TEXT, title TEXT, final_title TEXT,
    category TEXT, language TEXT, status TEXT, updated_at DATETIME,
    source_path TEXT, packed_path TEXT
)`

func database(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "中文 #1%.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(script); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenEmptyLibrary(t *testing.T) {
	path := database(t, schema)
	books := library.New(func() (string, error) { return path, nil })
	page, err := books.Open()
	if err != nil {
		t.Fatal(err)
	}
	if page == nil || page.Total != 0 || page.Page != 1 || page.PageSize != 20 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("空库首页 = %+v", page)
	}
}

func TestReadMangaWithoutChangingDatabase(t *testing.T) {
	path := database(t, schema+`;
      INSERT INTO manga (gid, token, title, final_title, category, language, status, updated_at)
      VALUES ('ehv:24','secret','原题','新标题','漫画','中文','packed','2026-01-02 12:30:19.123456')`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	books := library.New(func() (string, error) { return path, nil })
	page, err := books.Open()
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("浏览改变了整理库文件")
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatal("不应生成数据库辅助文件")
	}
	want := library.Manga{
		GID: "ehv:24", HasToken: true, Title: "原题", FinalTitle: "新标题",
		Category: "漫画", Language: "中文", Status: "packed", UpdatedAt: "2026-01-02T12:30:19.123456",
	}
	if page.Total != 1 || page.Name != filepath.Base(path) || len(page.Items) != 1 || page.Items[0] != want {
		t.Fatalf("单页列表 = %+v", page)
	}
}

func TestBrowseAllPagesInLegacyOrder(t *testing.T) {
	path := database(t, schema+`;
      WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n < 41)
      INSERT INTO manga (gid, title, status, updated_at)
      SELECT 'ehv:' || n, '漫画', 'pending', CASE WHEN n = 41 THEN '2026-01-02' ELSE '2026-01-01' END FROM seq`)
	books := library.New(func() (string, error) { return path, nil })
	page, err := books.Open()
	for index, size := range []int{20, 20, 1} {
		if index > 0 {
			page, err = books.List(index + 1)
		}
		if err != nil {
			t.Fatal(err)
		}
		if page.Page != index+1 || page.Total != 41 || len(page.Items) != size {
			t.Fatalf("第 %d 页 = %+v", index+1, page)
		}
		for i, m := range page.Items {
			n := index*20 + i
			if n == 0 {
				n = 41
			}
			if m.GID != fmt.Sprintf("ehv:%d", n) || m.HasToken || m.FinalTitle != "" {
				t.Fatalf("第 %d 页第 %d 项 = %+v", index+1, i+1, m)
			}
		}
	}
}

func TestCancelOrWrongFileKeepsOpenLibrary(t *testing.T) {
	path := database(t, schema)
	books := library.New(func() (string, error) { return path, nil })
	if _, err := books.Open(); err != nil {
		t.Fatal(err)
	}

	path = ""
	if page, err := books.Open(); err != nil || page != nil {
		t.Errorf("取消选择应保留当前页，得到 %+v %v", page, err)
	}
	missing := filepath.Join(t.TempDir(), "missing.db")
	for _, tc := range []struct{ file, hint string }{
		{database(t, "CREATE TABLE DOWNLOADS (gid TEXT)"), "EhViewer"},
		{database(t, "CREATE TABLE manga (gid TEXT)"), "结构"},
		{missing, "读取"},
		{t.TempDir(), "读取"},
	} {
		path = tc.file
		if page, err := books.Open(); page != nil || err == nil || !strings.Contains(err.Error(), tc.hint) {
			t.Errorf("预期包含 %q 的提示，得到 %+v %v", tc.hint, page, err)
		}
		if page, err := books.List(1); err != nil || page.Total != 0 {
			t.Errorf("打开失败后原库仍应可用，得到 %+v %v", page, err)
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("不应创建不存在的整理库")
	}
}

func TestRefuseUncheckpointedWAL(t *testing.T) {
	path := database(t, schema)
	writer, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.Exec(`PRAGMA journal_mode=WAL;
        INSERT INTO manga (gid,title,status,updated_at) VALUES('ehv:1','在写入','pending','2026-12-12')`); err != nil {
		t.Fatal(err)
	}
	books := library.New(func() (string, error) { return path, nil })
	if page, err := books.Open(); page != nil || err == nil || !strings.Contains(err.Error(), "关闭") {
		t.Fatalf("应提示先关闭写入程序，得到 %+v %v", page, err)
	}
}
