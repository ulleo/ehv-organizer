package library_test

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
)

func rebuildSetup(t *testing.T, rel string) (*library.Service, library.Paths) {
	t.Helper()
	root := t.TempDir()
	p := library.Paths{Database: filepath.Join(root, "work.db"), Download: filepath.Join(root, "downloads"), Export: filepath.Join(root, "export.db"), Kavita: filepath.Join(root, "books")}
	if err := os.Mkdir(p.Download, 0700); err != nil {
		t.Fatal(err)
	}
	s := scanLibrary(t, p)
	editPack(t, s, `INSERT INTO manga(gid,title,source_path,target_folder,packed_path,notes,status,created_at,updated_at)
 VALUES('ehv:42','Book',?,'Artist',?,'Updated notes','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, filepath.Join(p.Download, "42-Book"), rel)
	return s, p
}

type oldEntry struct {
	name, data string
	method     uint16
}

func writeLegacy(t *testing.T, path string, entries ...oldEntry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, entry := range entries {
		w, err := z.CreateHeader(&zip.FileHeader{Name: entry.name, Method: entry.method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

const priorXML = "<ComicInfo><Gid>ehv:42</Gid></ComicInfo>"

const currentXML = `<?xml version='1.0' encoding='utf-8'?>
<ComicInfo>
  <Title>Book</Title>
  <Series>Book</Series>
  <Volume>1</Volume>
  <Notes>Updated notes</Notes>
  <Gid>ehv:42</Gid>
</ComicInfo>`

func TestPackRebuildMissingDownload(t *testing.T) {
	const old = "Previous/Original.cbz"
	s, p := rebuildSetup(t, old)
	oldPath := filepath.Join(p.Kavita, old)
	writeLegacy(t, oldPath,
		oldEntry{"10.JPG", "ten", zip.Deflate}, oldEntry{"ComicInfo.xml", priorXML, zip.Deflate},
		oldEntry{"2.jpg", "two", zip.Store}, oldEntry{"COMICINFO.XML", priorXML, zip.Store},
		oldEntry{"extra/", "", zip.Store}, oldEntry{"extra/ComicInfo.xml", "nested", zip.Deflate},
		oldEntry{"备注.txt", "notes", zip.Deflate})
	result, err := s.Pack("ehv:42")
	if err != nil || !result.Rebuild || result.Pages != 4 || result.Path != ordinary {
		t.Fatalf("重建结果 %v %v", result, err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("提交后未清理旧件 %v", err)
	}
	z, err := zip.OpenReader(filepath.Join(p.Kavita, result.Path))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	want := []oldEntry{
		{"ComicInfo.xml", currentXML, zip.Deflate},
		{"10.JPG", "ten", zip.Store}, {"2.jpg", "two", zip.Store},
		{"extra/", "", zip.Store}, {"extra/ComicInfo.xml", "nested", zip.Store}, {"备注.txt", "notes", zip.Store},
	}
	if len(z.File) != len(want) {
		t.Fatal(z.File)
	}
	for i, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil || (oldEntry{f.Name, string(data), f.Method}) != want[i] {
			t.Fatalf("条目 %d %q %q %d %v", i, f.Name, data, f.Method, err)
		}
	}
	s = desktop(t, filepath.Dir(p.Database))
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	if got := scan(t, s); got.Status != "completed" || got.Result.Removed != 0 || got.Result.StalePacked != 0 || got.Result.RestoredPacked != 0 {
		t.Fatal(got)
	}
	d, err := s.Detail("ehv:42")
	if err != nil || d.Status != "packed" || d.PackedPath != ordinary || d.SourceExists {
		t.Fatalf("重启复扫 %v %v", d, err)
	}
	if got := runScan(t, s, "deep_scanning", s.StartDeepScan); got.Result == nil || got.Result.Verified != 1 {
		t.Fatalf("目录条目导致深度校验失败：%+v", got.Result)
	}
	if got := targetScan(t, s); got.Verified != 1 || got.Review != 0 {
		t.Fatalf("目录条目导致目标扫描失败：%+v", got)
	}
	if plan, err := s.PrepareRemoval("ehv:42"); err != nil || plan.Warning == "" {
		t.Fatal(plan, err)
	}
}

func TestPackRebuildBadCRC(t *testing.T) {
	for _, name := range []string{"1.jpg", "ComicInfo.xml"} {
		for _, invalid := range []uint32{0, 123} {
			s, p := rebuildSetup(t, ordinary)
			// Old seekable ZIPs have their CRC in the header without a data descriptor.
			var buf bytes.Buffer
			z := zip.NewWriter(&buf)
			for _, file := range []oldEntry{{"ComicInfo.xml", currentXML, zip.Store}, {"1.jpg", "only copy", zip.Store}} {
				size := uint64(len(file.data))
				crc := crc32.ChecksumIEEE([]byte(file.data))
				if file.name == name {
					crc = invalid
				}
				w, err := z.CreateRaw(&zip.FileHeader{Name: file.name, CRC32: crc, CompressedSize64: size, UncompressedSize64: size})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(w, file.data); err != nil {
					t.Fatal(err)
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(p.Kavita, ordinary)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			editPack(t, s, "UPDATE manga SET status='packed'")
			quick := scan(t, s)
			if quick.Status != "completed" || quick.Result == nil {
				t.Fatal(quick)
			}
			if name == "1.jpg" {
				if quick.Result.StalePacked != 0 || strings.Contains(strings.Join(quick.Result.Warnings, " "), "CRC") {
					t.Fatalf("离线扫描不应逐页读取已入库的 CBZ：%+v", quick.Result)
				}
			} else if quick.Result.StalePacked != 1 || !strings.Contains(strings.Join(quick.Result.Warnings, " "), "CRC") {
				t.Fatalf("离线扫描未识别 ComicInfo 损坏：%+v", quick.Result)
			}
			editPack(t, s, "UPDATE manga SET status='packed'")
			if got := runScan(t, s, "deep_scanning", s.StartDeepScan); got.Status != "completed" || got.Result.StalePacked != 1 || !strings.Contains(strings.Join(got.Result.Warnings, " "), "CRC") {
				t.Fatalf("深度校验未识别 %s 损坏的 CRC=%d %v", name, invalid, got.Result)
			}
			if got := scan(t, s); got.Status != "completed" || got.Result.RestoredPacked != 0 {
				t.Fatalf("离线扫描误恢复已知损坏的包：%+v", got)
			}
			if d, err := s.Detail("ehv:42"); err != nil || d.Status != "organized" || d.PackedPath != ordinary {
				t.Fatalf("未保留损坏包的待重打状态：%+v %v", d, err)
			}
			editPack(t, s, "UPDATE manga SET status='packed'")
			id, err := s.StartPackAll()
			if err != nil {
				t.Fatal(err)
			}
			if all := awaitPack(t, s, id); all.Failed != 1 || all.Skipped != 0 {
				t.Errorf("全库跳过损坏条目 %s CRC=%d %v", name, invalid, all)
			}
			editPack(t, s, "UPDATE manga SET status='packed'")
			_, err = s.Pack("ehv:42")
			if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "CRC") {
				t.Errorf("%s CRC=%d 的损坏报告 %v", name, invalid, err)
			}
			if !bytes.Equal(readBytes(t, path), buf.Bytes()) {
				t.Errorf("损坏包被覆盖 %s CRC=%d", name, invalid)
			}
			if d, err := s.Detail("ehv:42"); err != nil || d.Status != "organized" || d.PackedPath != ordinary {
				t.Errorf("损坏后的重试信息 %v %v", d, err)
			}
		}
	}
}

func TestPackRebuildRejectsMissingPayloadOrForeignCopy(t *testing.T) {
	for _, tc := range []struct {
		reason  string
		entries []oldEntry
	}{
		{"没有可重建", []oldEntry{{"ComicInfo.xml", priorXML, zip.Deflate}, {"empty/", "", zip.Store}}},
		{"GID", []oldEntry{{"ComicInfo.xml", "<ComicInfo><Gid>ehv:9</Gid></ComicInfo>", zip.Store}, {"1.jpg", "foreign", zip.Store}}},
	} {
		s, p := rebuildSetup(t, ordinary)
		path := filepath.Join(p.Kavita, ordinary)
		writeLegacy(t, path, tc.entries...)
		before := readBytes(t, path)
		if _, err := s.Pack("ehv:42"); err == nil || !strings.Contains(err.Error(), tc.reason) || !bytes.Equal(before, readBytes(t, path)) {
			t.Fatalf("未拒绝无效旧件 %v", err)
		}
	}
}

func TestPackRebuildAfterRejectedCommit(t *testing.T) {
	for _, taken := range []bool{false, true} {
		s, p := rebuildSetup(t, ordinary)
		old := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
		var other []byte
		disk := library.PackStorage{Commit: func(tx *sql.Tx) error {
			if taken {
				other = priorCBZ(t, p.Kavita, "other.cbz", "ehv:9")
				if err := os.Rename(filepath.Join(p.Kavita, "other.cbz"), filepath.Join(p.Kavita, ordinary)); err != nil {
					t.Fatal(err)
				}
			}
			tx.Rollback()
			return errors.New("commit failed")
		}}
		_, err := packWith(t, s, disk)
		if err == nil || !strings.Contains(err.Error(), "commit failed") {
			t.Fatalf("提交失败 %v", err)
		}
		s = desktop(t, filepath.Dir(p.Database))
		if _, err := s.Resume(); err != nil {
			t.Fatal(err)
		}
		if got := scan(t, s); got.Status != "completed" || got.Result.Removed != 0 {
			t.Fatal(got)
		}
		d, readErr := s.Detail("ehv:42")
		if readErr != nil || d.Status != "organized" || d.PackedPath == "" || (d.PackedPath != ordinary) != taken || !strings.Contains(err.Error(), d.PackedPath) || !bytes.Equal(old, readBytes(t, filepath.Join(p.Kavita, d.PackedPath))) {
			t.Fatalf("重启后旧包恢复路径 %v %v %v", d, readErr, err)
		}
		want := ordinary
		if taken {
			want = suffixed
		}
		r, err := s.Pack("ehv:42")
		if err != nil || !r.Rebuild || r.Path != want || r.Pages != 1 {
			t.Fatalf("缺源重试 %v %v", r, err)
		}
		if taken && !bytes.Equal(other, readBytes(t, filepath.Join(p.Kavita, ordinary))) {
			t.Fatal("覆盖了另一部作品")
		}
	}
}
