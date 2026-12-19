package library_test

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
)

func packWith(t *testing.T, s *library.Service, disk library.PackStorage) (*library.PackResult, error) {
	t.Helper()
	var result *library.PackResult
	err := library.WithWritable(s, func(db *sql.DB, p library.Paths) error {
		var err error
		result, err = disk.PackOne(db, p, "ehv:42")
		return err
	})
	return result, err
}

func TestPackStorageFailure(t *testing.T) {
	for _, test := range []struct {
		name string
		disk library.PackStorage
	}{
		{"磁盘空间", library.PackStorage{Sync: func(*os.File) error { return errors.New("磁盘空间不足") }}},
		{"硬链接", library.PackStorage{Link: func(*os.Root, string, string) error { return errors.New("not supported") }}},
	} {
		s, p := packSetup(t)
		old := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
		editPack(t, s, "UPDATE manga SET packed_path=?", ordinary)
		if _, err := packWith(t, s, test.disk); err == nil || !strings.Contains(err.Error(), test.name) {
			t.Fatalf("%s %v", test.name, err)
		}
		if !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, ordinary)), old) {
			t.Fatal("旧件损坏")
		}
		if files, err := os.ReadDir(filepath.Join(p.Kavita, "Artist")); err != nil || len(files) != 1 {
			t.Fatalf("临时文件未清理 %v %v", files, err)
		}
	}
}

func TestPackDatabaseChangedDuringWrite(t *testing.T) {
	for _, query := range []string{
		"UPDATE manga SET notes='changed'",
		`INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
   VALUES('ehv:1','Other','','artist\book.cbz','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
	} {
		s, p := packSetup(t)
		disk := library.PackStorage{Sync: func(file *os.File) error {
			db, err := sql.Open("sqlite", p.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(query); err != nil {
				t.Fatal(err)
			}
			return file.Sync()
		}}
		if _, err := packWith(t, s, disk); err == nil {
			t.Fatal("打包期间整理记录已变化，仍然发布了新件")
		}
		d, err := s.Detail("ehv:42")
		if err != nil || d.Status != "organized" || d.PackedPath != "" {
			t.Fatalf("意外变更 %v %v", d, err)
		}
		if _, err := os.Stat(filepath.Join(p.Kavita, ordinary)); !os.IsNotExist(err) {
			t.Fatalf("已预占 %v", err)
		}
	}
}

func TestPackRedirectedDirectory(t *testing.T) {
	for _, toSource := range []bool{false, true} {
		s, p := packSetup(t)
		src := filepath.Join(p.Download, "42-Book")
		first := filepath.Join(p.Kavita, "Artist")
		moved := filepath.Join(p.Kavita, "moved")
		disk := library.PackStorage{Sync: func(file *os.File) error {
			if err := os.Rename(first, moved); err != nil {
				t.Skipf("系统已锁定目录，不能重命名 %v", err)
			}
			if toSource {
				if err := os.Symlink(src, first); err != nil {
					t.Skip(err)
				}
			} else if err := os.Mkdir(first, 0700); err != nil {
				t.Fatal(err)
			}
			return file.Sync()
		}}
		if _, err := packWith(t, s, disk); err == nil {
			t.Fatal("目标目录已被替换仍发布")
		}
		if files, err := os.ReadDir(src); err != nil || len(files) != 6 {
			t.Fatalf("下载源发生变化 %v %v", files, err)
		}
		if files, err := os.ReadDir(moved); err != nil || len(files) != 0 {
			t.Fatalf("临时文件未清理 %v %v", files, err)
		}
	}
}

func TestPackNameTakenPreservesRetry(t *testing.T) {
	for _, stage := range []string{"before", "after", "commit", "rollback"} {
		t.Run(stage, func(t *testing.T) {
			s, p := packSetup(t)
			old := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
			editPack(t, s, "UPDATE manga SET packed_path=?", ordinary)
			dest := filepath.Join(p.Kavita, ordinary)
			takeName := func() {
				other := filepath.Join(p.Kavita, "other")
				if err := os.WriteFile(other, []byte("external"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(other, dest); err != nil {
					t.Fatal(err)
				}
			}
			disk := library.PackStorage{}
			if stage == "before" || stage == "after" {
				disk.Link = func(dir *os.Root, from, to string) error {
					publish := to == filepath.Base(dest) && strings.HasSuffix(from, ".tmp")
					if publish && stage == "before" {
						takeName()
					}
					err := dir.Link(from, to)
					if publish && stage == "after" {
						takeName()
					}
					return err
				}
			} else {
				disk.Commit = func(tx *sql.Tx) error {
					if stage == "rollback" {
						takeName()
						tx.Rollback()
						return errors.New("busy")
					}
					if err := tx.Commit(); err != nil {
						return err
					}
					takeName()
					return nil
				}
			}
			_, err := packWith(t, s, disk)
			if err == nil {
				t.Fatal("被替换后报告成功")
			}
			if string(readBytes(t, dest)) != "external" {
				t.Fatal("外来文件被覆盖")
			}
			d, readErr := s.Detail("ehv:42")
			if readErr != nil || d.Status != "organized" || d.PackedPath == ordinary || d.PackedPath == "" || !strings.Contains(err.Error(), d.PackedPath) || !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, d.PackedPath)), old) {
				t.Fatalf("恢复路径 %v %v %v", d, readErr, err)
			}
			result, err := s.Pack("ehv:42")
			if err != nil || result.Path != suffixed || string(readBytes(t, dest)) != "external" {
				t.Fatalf("改用候选名重试 %v %v", result, err)
			}
			if _, err := os.Stat(filepath.Join(p.Kavita, d.PackedPath)); !os.IsNotExist(err) {
				t.Fatal("未清理已恢复的备份")
			}
		})
	}
}

func TestPackCleanupAndAliasAfterCommit(t *testing.T) {
	for _, mode := range []string{"old", "tmp", "alias"} {
		t.Run(mode, func(t *testing.T) {
			s, p := packSetup(t)
			rel := "Old/old.cbz"
			old := priorCBZ(t, p.Kavita, rel, "ehv:42")
			editPack(t, s, "UPDATE manga SET packed_path=?", rel)
			alias := filepath.Join(p.Kavita, "Artist")
			real := filepath.Join(p.Kavita, "Real")
			if mode == "alias" {
				if err := os.Mkdir(real, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(real, alias); err != nil {
					t.Skip(err)
				}
			}
			external := filepath.Join(p.Kavita, rel)
			disk := library.PackStorage{Commit: func(tx *sql.Tx) error {
				if err := tx.Commit(); err != nil {
					return err
				}
				if mode == "alias" {
					if err := os.Remove(alias); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(p.Download, alias); err != nil {
						t.Fatal(err)
					}
					return nil
				}
				if mode == "tmp" {
					names, err := filepath.Glob(filepath.Join(alias, "*.tmp"))
					if err != nil || len(names) == 0 {
						t.Fatalf("找不到暂存文件 %v", err)
					}
					external = names[0]
				}
				other := filepath.Join(p.Kavita, "other")
				if err := os.WriteFile(other, []byte("external"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(other, external); err != nil {
					t.Fatal(err)
				}
				return nil
			}}
			r, err := packWith(t, s, disk)
			d, detailErr := s.Detail("ehv:42")
			if detailErr != nil {
				t.Fatal(detailErr)
			}
			if mode == "alias" {
				if err == nil || d.Status != "organized" || d.PackedPath != rel || !bytes.Equal(readBytes(t, external), old) {
					t.Fatalf("提交后重定向丢失原件 %v %v", d, err)
				}
				return
			}
			if err != nil || r.Path != ordinary || !strings.Contains(strings.Join(r.Skipped, " "), "清理失败") || d.Status != "packed" || d.PackedPath != ordinary {
				t.Fatalf("清理警告 %v %v %v", r, d, err)
			}
			if string(readBytes(t, external)) != "external" {
				t.Fatal("误删外来件")
			}
		})
	}
}

// A rename to the same path can preserve both byte length and modification time.
func TestPackIdenticalReplacementIsStillForeign(t *testing.T) {
	s, p := packSetup(t)
	original := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
	editPack(t, s, "UPDATE manga SET packed_path=?,status='packed'", ordinary)
	path := filepath.Join(p.Kavita, ordinary)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	disk := library.PackStorage{Sync: func(file *os.File) error {
		replacement := filepath.Join(p.Kavita, "replacement")
		if err := os.WriteFile(replacement, original, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(replacement, before.ModTime(), before.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, path); err != nil {
			t.Fatal(err)
		}
		return file.Sync()
	}}
	_, err = packWith(t, s, disk)
	if err == nil || !bytes.Equal(original, readBytes(t, path)) {
		t.Fatalf("覆盖了同长度、同时间戳的新文件 %v", err)
	}
}

func TestPackCommitFailureRestoresEvenAfterOldPathAliasMoves(t *testing.T) {
	s, p := packSetup(t)
	old := priorCBZ(t, p.Kavita, "Real/Book.cbz", "ehv:42")
	alias := filepath.Join(p.Kavita, "Artist")
	if err := os.Symlink(filepath.Join(p.Kavita, "Real"), alias); err != nil {
		t.Skip(err)
	}
	editPack(t, s, "UPDATE manga SET packed_path=?", ordinary)
	disk := library.PackStorage{Commit: func(tx *sql.Tx) error {
		if err := os.Remove(alias); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(alias, 0700); err != nil {
			t.Fatal(err)
		}
		priorCBZ(t, p.Kavita, ordinary, "ehv:9")
		tx.Rollback()
		return errors.New("commit rejected")
	}}
	_, err := packWith(t, s, disk)
	d, readErr := s.Detail("ehv:42")
	if err == nil || readErr != nil || d.PackedPath != "Real/Book.cbz" || !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, d.PackedPath)), old) {
		t.Fatalf("恢复后应能定位原件 %v %v %v", d, readErr, err)
	}
}

func TestLostPublicationRestoresOnlyPreviousContentProof(t *testing.T) {
	for _, proof := range []string{"verified", "legacy"} {
		t.Run(proof, func(t *testing.T) {
			s, p := packSetup(t)
			path := filepath.Join(p.Kavita, ordinary)
			writeLegacy(t, path, oldEntry{"ComicInfo.xml", currentXML, 0}, oldEntry{"1.jpg", "old", 0})
			old := readBytes(t, path)
			editPack(t, s, "UPDATE manga SET packed_path=?,status='packed',notes='Updated notes'", ordinary)
			if proof == "verified" {
				if got := targetScan(t, s); got.Verified != 1 {
					t.Fatal(got)
				}
			}
			disk := library.PackStorage{Commit: func(tx *sql.Tx) error {
				if err := tx.Commit(); err != nil {
					return err
				}
				if err := os.Rename(path, path+".lost"); err != nil {
					t.Fatal(err)
				}
				return nil
			}}
			if _, err := packWith(t, s, disk); err == nil || !bytes.Equal(old, readBytes(t, path)) {
				t.Fatal("未恢复旧件", err)
			}
			wantMoves := 0
			if proof == "verified" {
				wantMoves = 1
				if err := os.Rename(filepath.Dir(path), filepath.Join(p.Kavita, "Team")); err != nil {
					t.Fatal(err)
				}
			}
			if got := targetScan(t, s); got.Verified != 1 || got.Moved != wantMoves {
				t.Fatal("回退的旧件沿用了已丢失的新指纹", got)
			}
		})
	}
}
