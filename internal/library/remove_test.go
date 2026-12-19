package library_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/internal/library"
	"github.com/ulleo/ehv-organizer/internal/trash"
)

func packedRemoval(t *testing.T) (*library.Service, library.Paths, string, string) {
	t.Helper()
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "recycled.cbz")
	library.UseTrash(s, func(path string) (string, error) { return bin, os.Rename(path, bin) })
	return s, p, filepath.Join(p.Kavita, ordinary), bin
}

func TestRemoveRegisteredArchive(t *testing.T) {
	s, p, path, bin := packedRemoval(t)
	old := readBytes(t, path)
	root, err := filepath.EvalSymlinks(p.Kavita)
	if err != nil {
		t.Fatal(err)
	}
	editPack(t, s, "UPDATE manga SET source_path='', notes='手工备注'")
	r, err := s.PrepareRemoval("ehv:42")
	if err != nil || r.Confirmation == "" || r.GID != "ehv:42" || r.Title != "Book" || r.Root != root || r.Path != filepath.Join(root, ordinary) || !strings.Contains(r.Warning, "原件") || r.Permanent || r.Removed {
		t.Fatalf("核对目标和风险 %+v %v", r, err)
	}
	if !bytes.Equal(old, readBytes(t, path)) {
		t.Fatal("确认前改动了目标")
	}
	result, err := s.RemoveArchive(r.GID, r.Confirmation)
	if err != nil || !result.Removed || !bytes.Equal(old, readBytes(t, bin)) {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("登记包仍在", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 0 {
		t.Fatal("原目录应保留且为空", entries, err)
	}
	s = desktop(t, filepath.Dir(p.Database))
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail(r.GID)
	if err != nil || d.PackedPath != "" || d.Status != "organized" || d.Notes != "手工备注" || d.TargetFolder != "Artist" {
		t.Fatal(d, err)
	}
}

func TestRemoveRequiresFreshConfirmation(t *testing.T) {
	for _, change := range []string{"改写", "替换", "移走", "来源离线", "新占用", "切库"} {
		t.Run(change, func(t *testing.T) {
			s, p, path, bin := packedRemoval(t)
			if change == "改写" {
				editPack(t, s, "UPDATE manga SET source_path=''")
			}
			r, err := s.PrepareRemoval("ehv:42")
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "改写":
				old := readBytes(t, path)
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				// Preserve size, timestamp, registration and metadata.
				old[bytes.Index(old, []byte("two"))]++
				if err := os.WriteFile(path, old, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			case "替换", "移走":
				if err := os.Rename(path, path+".old"); err != nil {
					t.Fatal(err)
				}
				if change == "替换" {
					if err := os.WriteFile(path, readBytes(t, path+".old"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "来源离线":
				editPack(t, s, "UPDATE manga SET source_path=?", filepath.Join(t.TempDir(), "offline"))
			case "新占用":
				editPack(t, s, `INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
 VALUES ('ehv:9','同名','','ARTIST\book.CBZ','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`)
			case "切库":
				p.Kavita = t.TempDir()
				priorCBZ(t, p.Kavita, ordinary, "ehv:42")
				if _, err := s.Configure(library.Setup{Mode: "save", Paths: p}); err != nil {
					t.Fatal(err)
				}
			}
			if res, err := s.RemoveArchive(r.GID, r.Confirmation); err == nil || res.Removed || res.Permanent {
				t.Fatal("旧确认未失效", res, err)
			}
			if _, err := os.Stat(bin); !os.IsNotExist(err) {
				t.Fatal("意外回收", err)
			}
			d, err := s.Detail(r.GID)
			if err != nil || d.PackedPath != ordinary {
				t.Fatal(d, err)
			}
		})
	}
}

func TestRemovalCommitFailure(t *testing.T) {
	for _, occupied := range []bool{false, true} {
		s, p, path, bin := packedRemoval(t)
		old := readBytes(t, path)
		editPack(t, s, `CREATE TABLE fault(gid REFERENCES manga(gid) DEFERRABLE INITIALLY DEFERRED);
CREATE TRIGGER reject AFTER UPDATE ON manga WHEN NEW.packed_path IS NULL
BEGIN INSERT INTO fault VALUES('missing'); END;`)
		if occupied {
			library.UseTrash(s, func(path string) (string, error) {
				if err := os.Rename(path, bin); err != nil {
					return "", err
				}
				return bin, os.WriteFile(path, []byte("new"), 0600)
			})
		}
		r, err := s.PrepareRemoval("ehv:42")
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.RemoveArchive(r.GID, r.Confirmation)
		if err == nil || res.Removed || !strings.Contains(err.Error(), "登记") {
			t.Fatalf("回退未说明登记状态 %v %v", res, err)
		}
		if occupied {
			if string(readBytes(t, path)) != "new" || !bytes.Equal(readBytes(t, bin), old) || !strings.Contains(err.Error(), bin) {
				t.Fatal("新占用被覆盖或旧包无法找回", err)
			}
		} else if !bytes.Equal(readBytes(t, path), old) {
			t.Fatal("未恢复原件", err)
		}
		s = desktop(t, filepath.Dir(p.Database))
		if _, err := s.Resume(); err != nil {
			t.Fatal(err)
		}
		d, err := s.Detail(r.GID)
		if err != nil || d.PackedPath != ordinary || d.Status != "packed" {
			t.Fatal(d, err)
		}
	}
}

func TestRemoveOnlyAfterExplicitPermanentConfirmation(t *testing.T) {
	for _, mode := range []string{"永久删除", "重放", "重新核对", "提交失败", "系统取消", "权限", "结果不明", "已移走但未确认"} {
		t.Run(mode, func(t *testing.T) {
			s, p, path, bin := packedRemoval(t)
			old := readBytes(t, path)
			library.UseTrash(s, func(name string) (string, error) {
				switch mode {
				case "系统取消":
					return "", errors.New("用户取消")
				case "权限":
					return "", os.ErrPermission
				case "结果不明":
					return "", nil
				case "已移走但未确认":
					return "", os.Rename(name, bin)
				}
				return "", trash.ErrUnsupported
			})
			if mode == "提交失败" {
				editPack(t, s, `CREATE TABLE fault(gid REFERENCES manga(gid) DEFERRABLE INITIALLY DEFERRED);
CREATE TRIGGER reject AFTER UPDATE ON manga WHEN NEW.packed_path IS NULL
BEGIN INSERT INTO fault VALUES('missing'); END;`)
			}
			first, err := s.PrepareRemoval("ehv:42")
			if err != nil {
				t.Fatal(err)
			}
			second, err := s.RemoveArchive(first.GID, first.Confirmation)
			if second.Removed || !bytes.Equal(readBytes(t, path), old) {
				t.Fatal("未同意永久删除", second, err)
			}
			d, detailErr := s.Detail(first.GID)
			if detailErr != nil || d.PackedPath != ordinary || d.Status != "packed" {
				t.Fatal(d, detailErr)
			}
			switch mode {
			case "系统取消", "权限", "结果不明", "已移走但未确认":
				if err == nil || second.Permanent || !strings.Contains(err.Error(), "登记保留") {
					t.Fatal(second, err)
				}
				return
			}
			if err != nil || !second.Permanent || second.Path != first.Path || second.Warning != first.Warning || second.Confirmation == "" || second.Confirmation == first.Confirmation {
				t.Fatal(second, err)
			}
			switch mode {
			case "重放":
				second = first
			case "重新核对":
				editPack(t, s, "UPDATE manga SET source_path=''")
			}
			result, err := s.RemoveArchive(first.GID, second.Confirmation)
			if mode == "永久删除" {
				if err != nil || !result.Removed || !result.Permanent {
					t.Fatal(result, err)
				}
				if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 0 {
					t.Fatal(entries, err)
				}
			} else if err == nil || result.Removed || !bytes.Equal(readBytes(t, path), old) {
				t.Fatal("旧包未恢复", result, err)
			}
			s = desktop(t, filepath.Dir(p.Database))
			if _, err := s.Resume(); err != nil {
				t.Fatal(err)
			}
			d, err = s.Detail(first.GID)
			if err != nil || (mode == "永久删除") != (d.PackedPath == "") {
				t.Fatal(d, err)
			}
		})
	}
}

func TestRemovalRejectsUncertainOwnership(t *testing.T) {
	for _, mode := range []string{"同号换页", "重复候选", "描述重复", "编号矛盾", "归属缺失", "链接指向下载源", "硬链接", "缺包"} {
		t.Run(mode, func(t *testing.T) {
			s, p, path, bin := packedRemoval(t)
			switch mode {
			case "同号换页":
				priorCBZ(t, p.Kavita, ordinary, "ehv:42")
			case "重复候选":
				if err := os.WriteFile(filepath.Join(p.Kavita, "copy.cbz"), readBytes(t, path), 0600); err != nil {
					t.Fatal(err)
				}
				if report := targetScan(t, s); report.Review != 2 {
					t.Fatal(report)
				}
			case "描述重复":
				priorCBZ(t, p.Kavita, ordinary, "ehv:42", "ehv:42")
			case "编号矛盾":
				priorCBZ(t, p.Kavita, ordinary, "ehv:45")
			case "归属缺失":
				priorCBZ(t, p.Kavita, ordinary)
			case "链接指向下载源", "缺包":
				if err := os.Rename(path, path+".moved"); err != nil {
					t.Fatal(err)
				}
				if mode == "链接指向下载源" {
					if err := os.Symlink(filepath.Join(p.Download, "42-Book", "2.jpg"), path); err != nil {
						t.Skip(err)
					}
				}
			case "硬链接":
				if err := os.Link(path, path+".link"); err != nil {
					t.Skip(err)
				}
			}
			if r, err := s.PrepareRemoval("ehv:42"); err == nil || r.Confirmation != "" {
				t.Fatal("对不明目标给出了确认", r, err)
			}
			if _, err := os.Stat(bin); !os.IsNotExist(err) {
				t.Fatal("意外回收", err)
			}
			if d, err := s.Detail("ehv:42"); err != nil || d.PackedPath != ordinary {
				t.Fatal(d, err)
			}
		})
	}
}

func TestRemovalDescribesUncertainOriginal(t *testing.T) {
	for _, mode := range []string{"原件离线", "空目录", "只有附件", "内容不一致"} {
		t.Run(mode, func(t *testing.T) {
			s, _, _, _ := packedRemoval(t)
			source := t.TempDir()
			var reason string
			switch mode {
			case "原件离线":
				source = filepath.Join(source, "离线")
				reason = "离线"
			case "空目录":
				reason = "空"
			case "只有附件":
				if err := os.WriteFile(filepath.Join(source, "说明.txt"), []byte("text"), 0600); err != nil {
					t.Fatal(err)
				}
				reason = "附件"
			case "内容不一致":
				if err := os.WriteFile(filepath.Join(source, "1.jpg"), []byte("another page"), 0600); err != nil {
					t.Fatal(err)
				}
				reason = "不一致"
			}
			editPack(t, s, "UPDATE manga SET source_path=?", source)
			r, err := s.PrepareRemoval("ehv:42")
			if err != nil || !strings.Contains(r.Warning, reason) {
				t.Fatal(r, err)
			}
		})
	}
}

func TestRemovalRefusesPartialRegistrationRelease(t *testing.T) {
	s, _, path, bin := packedRemoval(t)
	old := readBytes(t, path)
	editPack(t, s, `CREATE TRIGGER refuse BEFORE DELETE ON config WHEN OLD.key LIKE 'desktop.archive_payload:%' BEGIN SELECT RAISE(IGNORE); END;`)
	r, err := s.PrepareRemoval("ehv:42")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := s.RemoveArchive(r.GID, r.Confirmation); err == nil || res.Removed || !strings.Contains(err.Error(), "登记") {
		t.Fatal("登记未完整释放却报告成功", res, err)
	}
	if _, err := os.Stat(bin); !os.IsNotExist(err) || !bytes.Equal(old, readBytes(t, path)) {
		t.Fatal("登记失败仍回收", err)
	}
	if d, err := s.Detail(r.GID); err != nil || d.PackedPath != ordinary || d.Status != "packed" {
		t.Fatal(d, err)
	}
}
