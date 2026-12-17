package library_test

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

func packSetup(t *testing.T) (*library.Service, library.Paths) {
	t.Helper()
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "downloads"), Export: filepath.Join(root, "export.db"), Kavita: filepath.Join(root, "books")}
	// Construct the sample before designating it as the read-only download.
	src := filepath.Join(p.Download, "42-Book")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"nested/1.jpg": "nested", ".hidden": "hidden", "CoMiCInfo.Xml": "old", "10.jpg": "ten", "2.jpg": "two", "Z.txt": "notes"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := desktop(t, root)
	if _, err := s.Configure(library.Setup{Mode: "create", Paths: p}); err != nil {
		t.Fatal(err)
	}
	editPack(t, s, "INSERT INTO manga(gid,title,source_path,target_folder,status,created_at,updated_at) VALUES('ehv:42','Book',?,'Artist','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)", src)
	return s, p
}

func editPack(t *testing.T, s *library.Service, query string, args ...any) {
	t.Helper()
	if err := library.Write(s, func(tx *sql.Tx, p library.Paths) error { _, err := tx.Exec(query, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func TestPackDownloadAndReopen(t *testing.T) {
	s, p := packSetup(t)
	r, err := s.Pack("ehv:42")
	if err != nil || r.Rebuild || r.Path != "Artist/Book.cbz" || r.Pages != 3 || len(r.Skipped) != 2 {
		t.Fatalf("单本打包 %v %v", r, err)
	}
	z, err := zip.OpenReader(filepath.Join(p.Kavita, r.Path))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 4 {
		t.Fatal(z.File)
	}
	for i, want := range []struct {
		name, data string
		method     uint16
	}{
		{"ComicInfo.xml", `<?xml version='1.0' encoding='utf-8'?>
<ComicInfo>
  <Title>Book</Title>
  <Series>Book</Series>
  <Volume>1</Volume>
  <Gid>ehv:42</Gid>
</ComicInfo>`, zip.Deflate},
		{"2.jpg", "two", zip.Store}, {"10.jpg", "ten", zip.Store}, {"Z.txt", "notes", zip.Store},
	} {
		f := z.File[i]
		reader, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil || f.Name != want.name || f.Method != want.method || string(data) != want.data {
			t.Fatalf("entry %d %s %q %v", i, f.Name, data, err)
		}
	}
	s = desktop(t, filepath.Dir(p.Database))
	page, err := s.Resume()
	if err != nil || page.Items[0].Status != "packed" {
		t.Fatalf("重启列表 %v %v", page, err)
	}
	d, err := s.Detail("ehv:42")
	if err != nil || d.Status != "packed" || d.PackedPath != r.Path {
		t.Fatalf("详情 %v %v", d, err)
	}
}

const ordinary = "Artist/Book.cbz"
const suffixed = "Artist/Book [ehv_42].cbz"

func priorCBZ(t *testing.T, root, rel string, gids ...string) []byte {
	t.Helper()
	dest := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(dest)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for i, gid := range gids {
		entry, err := z.Create([]string{"ComicInfo.xml", "COMICINFO.XML"}[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, "<ComicInfo><Gid>"+gid+"</Gid></ComicInfo>"); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := z.Create("1.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(entry, "unique"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return readBytes(t, dest)
}

func TestPackConflict(t *testing.T) {
	s, p := packSetup(t)
	foreign := priorCBZ(t, p.Kavita, ordinary, "ehv:2")
	other := priorCBZ(t, p.Kavita, suffixed)
	if _, err := s.Pack("ehv:42"); err == nil || !strings.Contains(err.Error(), "冲突") {
		t.Fatalf("同名冲突 %v", err)
	}
	if !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, suffixed)), other) {
		t.Fatal("覆盖了未登记文件")
	}
	priorCBZ(t, p.Kavita, suffixed, "ehv:42", "ehv:42")
	result, err := s.Pack("ehv:42")
	if err != nil || result.Path != suffixed || !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, ordinary)), foreign) {
		t.Fatalf("GID 回退 %v %v", result, err)
	}
	// The occupied ordinary name is now absent. Keep the original suffix on retry.
	if err := os.Rename(filepath.Join(p.Kavita, ordinary), filepath.Join(p.Kavita, "other.cbz")); err != nil {
		t.Fatal(err)
	}
	if result, err := s.Pack("ehv:42"); err != nil || result.Path != suffixed {
		t.Fatalf("同名重打 %v %v", result, err)
	}
}

func TestPackForeignOldPath(t *testing.T) {
	s, p := packSetup(t)
	old := priorCBZ(t, p.Kavita, ordinary, "ehv:42", "ehv:99")
	editPack(t, s, "UPDATE manga SET status='packed',packed_path=?,final_title='New'", `Artist\Book.cbz`)
	if _, err := s.Pack("ehv:42"); err == nil || !strings.Contains(err.Error(), "冲突") {
		t.Fatalf("旧件归属冲突 %v", err)
	}
	d, err := s.Detail("ehv:42")
	if err != nil || d.Status != "organized" || d.PackedPath != `Artist\Book.cbz` {
		t.Fatalf("待重打 %v %v", d, err)
	}
	if !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, ordinary)), old) {
		t.Fatal("原件被修改")
	}
	if _, err := os.Stat(filepath.Join(p.Kavita, "Artist/New.cbz")); !os.IsNotExist(err) {
		t.Fatalf("意外写入 %v", err)
	}
}

func TestPackRecheckReservedPaths(t *testing.T) {
	s, p := packSetup(t)
	editPack(t, s, `UPDATE manga SET packed_path='Artist/Book.cbz';
 INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
 VALUES ('ehv:1','old','','ARTIST\book.CBZ','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`)
	result, err := s.Pack("ehv:42")
	if err != nil || result.Path != suffixed {
		t.Fatalf("暂缺旧包也预占路径 %v %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(p.Kavita, ordinary)); !os.IsNotExist(err) {
		t.Fatalf("已占路径 %v", err)
	}
}

func TestPackMoveOnlyAfterCommit(t *testing.T) {
	for _, same := range []bool{false, true} {
		s, p := packSetup(t)
		rel := "Previous/Series/Old.cbz"
		if same {
			rel = ordinary
		}
		path := filepath.Join(p.Kavita, rel)
		old := priorCBZ(t, p.Kavita, rel, "ehv:42")
		editPack(t, s, "UPDATE manga SET packed_path=?", rel)
		// Deferred foreign key errors surface on COMMIT, well after the UPDATE.
		editPack(t, s, `CREATE TABLE fault(gid REFERENCES manga(gid) DEFERRABLE INITIALLY DEFERRED);
   CREATE TRIGGER reject AFTER UPDATE ON manga WHEN NEW.status='packed'
   BEGIN INSERT INTO fault VALUES('missing'); END;`)
		if _, err := s.Pack("ehv:42"); err == nil {
			t.Fatal("提交失败却报告成功")
		}
		d, err := s.Detail("ehv:42")
		if err != nil || d.Status != "organized" || d.PackedPath != rel || !bytes.Equal(readBytes(t, path), old) {
			t.Fatalf("提交失败后旧件或状态丢失 %v %v", d, err)
		}
		if !same {
			if _, err := os.Stat(filepath.Join(p.Kavita, ordinary)); !os.IsNotExist(err) {
				t.Fatalf("未撤回新件 %v", err)
			}
		}
		editPack(t, s, "DROP TRIGGER reject")
		result, err := s.Pack("ehv:42")
		if err != nil || result.Path != ordinary {
			t.Fatalf("重试 %v %v", result, err)
		}
		if !same {
			if _, err := os.Stat(filepath.Join(p.Kavita, "Previous")); !os.IsNotExist(err) {
				t.Fatalf("提交后未清理旧件或空目录 %v", err)
			}
		} else if bytes.Equal(readBytes(t, path), old) {
			t.Fatal("未更新旧包")
		}
	}
}

func TestPackNeedsGroupAndIsolatedLibrary(t *testing.T) {
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:404"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Errorf("漫画不存在 %v", err)
	}
	for _, folder := range []string{"", "_unknown"} {
		editPack(t, s, "UPDATE manga SET target_folder=?", folder)
		if _, err := s.Pack("ehv:42"); err == nil || !strings.Contains(err.Error(), "分组") {
			t.Fatalf("未分组 %v", err)
		}
	}
	editPack(t, s, "UPDATE manga SET target_folder='Artist'")
	blank := p
	blank.Kavita = ""
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: blank}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pack("ehv:42"); err == nil || !strings.Contains(err.Error(), "书库") {
		t.Errorf("未设置书库 %v", err)
	}
	if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
		t.Fatal(err)
	}
	editPack(t, s, `INSERT INTO manga(gid,title,source_path,status,created_at,updated_at)
   VALUES('ehv:1','Other',?,'organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, filepath.Join(p.Kavita, "Historical"))
	if _, err := s.Pack("ehv:42"); err == nil {
		t.Fatal("允许写入历史下载源的上级目录")
	}
	if _, err := os.Stat(p.Kavita); !os.IsNotExist(err) {
		t.Fatal("不应写入书库目录")
	}
}

func TestPackSidecarCannotReplaceOnlyPages(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	s, p := packSetup(t)
	old := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
	editPack(t, s, "UPDATE manga SET source_path=?", src)
	result, err := s.Pack("ehv:42")
	if err != nil || !result.Rebuild || result.Path != ordinary || result.Pages != 1 || !strings.Contains(strings.Join(result.Skipped, " "), "已沿用旧 CBZ") {
		t.Fatalf("只剩附属文件应提示已沿用旧包 %v %v", result, err)
	}
	if string(readBytes(t, filepath.Join(src, "notes.txt"))) != "text" {
		t.Fatal("源文件被修改")
	}
	z, err := zip.OpenReader(filepath.Join(p.Kavita, ordinary))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	page, err := z.Open("1.jpg")
	if err != nil {
		t.Fatalf("附属文件覆盖了旧包中唯一的图片 %v，旧包 %d 字节", err, len(old))
	}
	defer page.Close()
	data, err := io.ReadAll(page)
	if err != nil || string(data) != "unique" {
		t.Fatalf("唯一的图片损坏 %q %v", data, err)
	}
}

func TestPackDamagedIdentityDoesNotBelongToBook(t *testing.T) {
	s, p := packSetup(t)
	old := priorCBZ(t, p.Kavita, ordinary, "ehv:42</Gid></ComicInfo><ComicInfo><Gid>ehv:9")
	editPack(t, s, "UPDATE manga SET packed_path=?", ordinary)
	if _, err := s.Pack("ehv:42"); err == nil || !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, ordinary)), old) {
		t.Fatalf("覆盖了身份损坏的旧件 %v", err)
	}
}

func TestPackRejectedDuringActiveScan(t *testing.T) {
	s, p := packSetup(t)
	t.Cleanup(func() { s.ServiceShutdown() })
	id, err := s.StartScan()
	if err != nil {
		t.Fatal(err)
	}
	progress, err := s.TaskProgress(id)
	if err != nil {
		t.Fatal(err)
	}
	if progress.Status != "running" {
		t.Skip("扫描已经完成")
	}
	if _, err := s.Pack("ehv:42"); err == nil || !strings.Contains(err.Error(), "后台任务") {
		t.Fatalf("后台任务期间应拒绝单本请求 %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.Kavita, ordinary)); !os.IsNotExist(err) {
		t.Fatal("后台任务期间意外打包")
	}
}

func TestPackSortsMixedDecimalWidths(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "42-Book")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	want := []string{"２.jpg", "٠٣.jpg", "10.jpg", "１２.jpg"}
	for _, name := range want {
		if err := os.WriteFile(filepath.Join(src, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, p := packSetup(t)
	editPack(t, s, "UPDATE manga SET source_path=?", src)
	r, err := s.Pack("ehv:42")
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(filepath.Join(p.Kavita, r.Path))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != len(want)+1 {
		t.Fatal(z.File)
	}
	for i, name := range want {
		if got := z.File[i+1].Name; got != name {
			t.Errorf("第 %d 页是 %s，应为 %s", i+1, got, name)
		}
	}
}
