package library_test

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

// A gallery can appear between two edits without a catalog change.
func TestSaveRefusesNewGalleryLinkToWorkingDirectory(t *testing.T) {
	s, p := packSetup(t)
	text := "first"
	if _, err := s.SaveManga("ehv:42", library.MangaEdit{Notes: &text}); err != nil {
		t.Fatal(err)
	}
	before := readBytes(t, p.Database)
	galleryLink(t, filepath.Dir(p.Database), filepath.Join(p.Download, "43-alias"))
	text = "second"
	if _, err := s.SaveManga("ehv:42", library.MangaEdit{Notes: &text}); err == nil || !bytes.Equal(before, readBytes(t, p.Database)) {
		t.Fatal("新增漫画链接后仍向源目录写入工作库")
	}
}

func TestPackRechecksPathsWithoutDatabaseChanges(t *testing.T) {
	for _, step := range []string{"download", "historical", "reservation"} {
		t.Run(step, func(t *testing.T) {
			s, p := packSetup(t)
			source := filepath.Join(p.Download, "43-other")
			if step == "historical" {
				source = filepath.Join(t.TempDir(), "43-other")
			}
			editPack(t, s, `INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
				VALUES('ehv:43','Other',?,'Shared/Book.cbz','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, source)
			disk := library.PackStorage{Sync: func(f *os.File) error {
				if step == "reservation" {
					galleryLink(t, filepath.Join(p.Kavita, "Artist"), filepath.Join(p.Kavita, "Shared"))
				} else {
					galleryLink(t, p.Kavita, source)
				}
				return f.Sync()
			}}
			if _, err := packWith(t, s, disk); err == nil {
				t.Fatal("写包期间新增路径冲突，仍然发布了新件")
			}
			if _, err := os.Stat(filepath.Join(p.Kavita, ordinary)); !os.IsNotExist(err) {
				t.Fatalf("不应写入目标：%v", err)
			}
		})
	}
}

func TestPackRechecksExternalClaimAfterCommit(t *testing.T) {
	s, p := packSetup(t)
	disk := library.PackStorage{Commit: func(tx *sql.Tx) error {
		if err := tx.Commit(); err != nil {
			return err
		}
		db, err := sql.Open("sqlite", p.Database)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
			VALUES('ehv:43','Other','','artist\BOOK.cbz','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`); err != nil {
			t.Fatal(err)
		}
		return nil
	}}
	if _, err := packWith(t, s, disk); err == nil {
		t.Fatal("提交后其他作品占用路径，仍然报告成功")
	}
}

func TestNewDatabaseThroughOutputAliasCannotTouchGallery(t *testing.T) {
	s, p := packSetup(t)
	note := "remember this source"
	if _, err := s.SaveManga("ehv:42", library.MangaEdit{Notes: &note}); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(p.Download, "42-Book")
	galleryLink(t, source, p.Kavita)
	for _, sub := range []string{"", "nested"} {
		dest := filepath.Join(p.Kavita, sub, "new.db")
		if _, err := s.Configure(library.Setup{Mode: "create", Paths: library.Paths{Database: dest}}); err == nil {
			t.Fatal("允许通过输出目录别名写入漫画目录")
		}
		if _, err := os.Stat(filepath.Join(source, sub, "new.db")); !os.IsNotExist(err) {
			t.Fatalf("退出前已产生工作库：%v", err)
		}
	}
}

func TestPackRequiresRootRegistrationEvenIfTriggerWritesOneRow(t *testing.T) {
	s, p := packSetup(t)
	editPack(t, s, `DELETE FROM config WHERE key='desktop.archive_root';
		CREATE TRIGGER redirect BEFORE INSERT ON config WHEN NEW.key='desktop.archive_root:ehv:42'
		BEGIN
			INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
				VALUES('ehv:43','Other','','Artist/Book.cbz','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
			SELECT RAISE(IGNORE);
		END;`)
	if _, err := s.Pack("ehv:42"); err == nil {
		t.Fatal("登记书库被忽略但仍报告成功")
	}
	if _, err := os.Stat(filepath.Join(p.Kavita, ordinary)); !os.IsNotExist(err) {
		t.Fatalf("未撤回新件：%v", err)
	}
}

func TestPackThroughLibraryDirectoryAlias(t *testing.T) {
	s, p := packSetup(t)
	realDir := filepath.Join(p.Kavita, "Real")
	if err := os.MkdirAll(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	galleryLink(t, realDir, filepath.Join(p.Kavita, "Artist"))
	for range 2 {
		if result, err := s.Pack("ehv:42"); err != nil || result.Path != ordinary {
			t.Fatalf("书库内目录别名应始终指向同一份文件：%v %v", result, err)
		}
	}
	readBytes(t, filepath.Join(realDir, "Book.cbz"))
}
