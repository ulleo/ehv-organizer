package library_test

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func awaitPack(t *testing.T, s *library.Service, id string) tasks.Result {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		p, err := s.TaskProgress(id)
		if err != nil || id == "" || p.ID != id || p.Phase != "packing" {
			t.Fatal(p, err)
		}
		if p.Status == "running" {
			time.Sleep(time.Millisecond)
			continue
		}
		if p.Status != "completed" || p.Result == nil || p.Current != p.Total || p.Total != p.Result.Total {
			t.Fatal(p)
		}
		return *p.Result
	}
	t.Fatal("打包超时")
	return tasks.Result{}
}

func TestPackAllGroupedRegardlessOfStatus(t *testing.T) {
	s, p := packSetup(t)
	editPack(t, s, `UPDATE manga SET status='pending';
 INSERT INTO manga(gid,title,source_path,target_folder,status,created_at,updated_at) VALUES
 ('ehv:1','未分组','','_unknown','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('ehv:2','未分组','',NULL,'organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`)
	id, err := s.StartPackAll()
	if err != nil {
		t.Fatal(err)
	}
	r := awaitPack(t, s, id)
	if r.Total != 1 || r.Success != 1 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "子目录跳过") || !strings.Contains(r.Warnings[0], "保留元数据文件跳过") {
		t.Fatalf("全库范围 %+v", r)
	}
	d, err := s.Detail("ehv:42")
	if err != nil || d.Status != "packed" || d.PackedPath != ordinary {
		t.Fatal(d, err)
	}
	readBytes(t, filepath.Join(p.Kavita, ordinary))
}

func TestPackAllRechecksStatusPathAndMetadata(t *testing.T) {
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(p.Kavita, ordinary)
	before, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	run := func() tasks.Result {
		t.Helper()
		id, err := s.StartPackAll()
		if err != nil {
			t.Fatal(err)
		}
		return awaitPack(t, s, id)
	}
	if r := run(); r.Skipped != 1 || r.Success != 0 {
		t.Fatalf("未跳过原包 %+v", r)
	}
	if after, err := os.Stat(original); err != nil || !os.SameFile(before, after) {
		t.Fatal("跳过的原包被改写")
	}
	for _, change := range []string{"status='organized'", "notes='需要重打'", "target_folder='New'"} {
		editPack(t, s, "UPDATE manga SET "+change)
		if r := run(); r.Success != 1 || r.Skipped != 0 {
			t.Fatalf("%s 被误跳过 %+v", change, r)
		}
	}
	if _, err := os.Stat(original); !os.IsNotExist(err) {
		t.Fatal("改目录后仍残留旧件")
	}
	d, err := s.Detail("ehv:42")
	if err != nil || d.PackedPath != "New/Book.cbz" || d.Status != "packed" {
		t.Fatal(d, err)
	}
	if r := run(); r.Skipped != 1 {
		t.Fatal(r)
	}
}

func TestBatchPackMixedDirectory(t *testing.T) {
	s, p := packSetup(t)
	if _, err := s.Pack("ehv:42"); err != nil {
		t.Fatal(err)
	}
	editPack(t, s, `INSERT INTO manga(gid,title,source_path,target_folder,packed_path,status,created_at,updated_at) VALUES
 ('ehv:43','Book',?,'Artist',NULL,'organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('ehv:44','Rebuilt',?,'Artist','Old\Copy.cbz','organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('ehv:45','Broken',?,'Artist','Artist/Broken.cbz','packed',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('ehv:46','Last',?,'Artist',NULL,'organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('ehv:47','Outside',?,'Elsewhere',NULL,'organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
		filepath.Join(p.Download, "43"), filepath.Join(p.Download, "44"), filepath.Join(p.Download, "45"), filepath.Join(p.Download, "42-Book"), filepath.Join(p.Download, "47"))
	conflict := "Artist/Book [ehv_43].cbz"
	foreign := priorCBZ(t, p.Kavita, conflict, "ehv:99")
	priorCBZ(t, p.Kavita, "Old/Copy.cbz", "ehv:44")
	broken := filepath.Join(p.Kavita, "Artist/Broken.cbz")
	if err := os.WriteFile(broken, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}

	id, err := s.StartBatchPack([]string{"ehv:42", "ehv:43", "ehv:44", "ehv:45", "ehv:404", "ehv:46"})
	if err != nil {
		t.Fatal(err)
	}
	r := awaitPack(t, s, id)
	if r.Total != 6 || r.Success != 2 || r.Skipped != 1 || r.Failed != 3 || len(r.Errors) != 3 {
		t.Fatalf("部分完成 %+v", r)
	}
	for i, want := range []string{"ehv:43：名称冲突", "ehv:45：名称冲突，保留旧件 Artist/Broken.cbz", "ehv:404：漫画不存在"} {
		if !strings.Contains(r.Errors[i], want) {
			t.Fatalf("缺少失败详情 %q %+v", want, r)
		}
	}
	for _, want := range []struct{ gid, status, path string }{
		{"ehv:42", "packed", ordinary}, {"ehv:43", "organized", ""}, {"ehv:44", "packed", "Artist/Rebuilt.cbz"},
		{"ehv:45", "organized", "Artist/Broken.cbz"}, {"ehv:46", "packed", "Artist/Last.cbz"}, {"ehv:47", "organized", ""},
	} {
		d, err := s.Detail(want.gid)
		if err != nil || d.Status != want.status || d.PackedPath != want.path {
			t.Fatalf("%s 结果 %v %v", want.gid, d, err)
		}
	}
	if !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, conflict)), foreign) || string(readBytes(t, broken)) != "broken" {
		t.Fatal("覆盖了其他作品或损坏的旧包")
	}
	z, err := zip.OpenReader(filepath.Join(p.Kavita, "Artist/Rebuilt.cbz"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if data, err := fs.ReadFile(&z.Reader, "1.jpg"); err != nil || string(data) != "unique" {
		t.Fatal("重建内容丢失", err)
	}
	if _, err := os.Stat(filepath.Join(p.Kavita, "Old/Copy.cbz")); !os.IsNotExist(err) {
		t.Fatal("未清理原包")
	}
	readBytes(t, filepath.Join(p.Kavita, "Artist/Last.cbz"))
}

func TestBatchPackSameTitleInRequestOrder(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		setup               func(*testing.T, *library.Service)
	}{
		{"new", ordinary, suffixed, nil},
		{"rollback", "", ordinary, func(t *testing.T, s *library.Service) {
			editPack(t, s, `CREATE TRIGGER reject BEFORE UPDATE OF packed_path ON manga WHEN NEW.gid='ehv:43'
 BEGIN SELECT RAISE(ABORT,'reject'); END;`)
		}},
		{"move", "Artist/Moved.cbz", ordinary, func(t *testing.T, s *library.Service) {
			if _, err := s.Pack("ehv:43"); err != nil {
				t.Fatal(err)
			}
			editPack(t, s, "UPDATE manga SET final_title='Moved',status='organized' WHERE gid='ehv:43'")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := packSetup(t)
			editPack(t, s, `INSERT INTO manga(gid,title,source_path,target_folder,status,created_at,updated_at)
 SELECT 'ehv:43',title,source_path,target_folder,status,created_at,updated_at FROM manga`)
			if tc.setup != nil {
				tc.setup(t, s)
			}
			id, err := s.StartBatchPack([]string{"ehv:43", "ehv:42", "ehv:42"})
			if err != nil {
				t.Fatal(err)
			}
			r := awaitPack(t, s, id)
			failed := 0
			if tc.first == "" {
				failed = 1
			}
			if r.Total != 3 || r.Success != 2-failed || r.Failed != failed || r.Skipped != 1 {
				t.Fatalf("重复项应跳过一次：%+v", r)
			}
			for gid, path := range map[string]string{"ehv:43": tc.first, "ehv:42": tc.second} {
				d, err := s.Detail(gid)
				if err != nil || d.PackedPath != path {
					t.Fatalf("%s 应登记 %q，得到 %v %v", gid, path, d, err)
				}
				if path == "" {
					if d.Status != "organized" {
						t.Fatal(d)
					}
					continue
				}
				z, err := zip.OpenReader(filepath.Join(p.Kavita, path))
				if err != nil {
					t.Fatal(err)
				}
				defer z.Close()
				xml, err := fs.ReadFile(&z.Reader, "ComicInfo.xml")
				if err != nil || d.Status != "packed" || !bytes.Contains(xml, []byte("<Gid>"+gid+"</Gid>")) {
					t.Fatalf("%s 归属或状态错误：%v %s %v", path, d, xml, err)
				}
			}
		})
	}
}

func TestPackAllWarnsWhenOldCopyClaimedAtCommit(t *testing.T) {
	s, p := rebuildSetup(t, "Old/Copy.cbz")
	old := priorCBZ(t, p.Kavita, "Old/Copy.cbz", "ehv:42")
	// A legacy trigger claims the previous path inside the publishing transaction.
	editPack(t, s, `CREATE TRIGGER claim AFTER UPDATE OF packed_path ON manga
 BEGIN
 INSERT INTO manga(gid,title,source_path,packed_path,status,created_at,updated_at)
 VALUES('ehv:1','Other','',OLD.packed_path,'organized',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
 END;`)
	id, err := s.StartPackAll()
	if err != nil {
		t.Fatal(err)
	}
	r := awaitPack(t, s, id)
	if r.Success != 1 || r.Failed != 0 || r.Skipped != 0 || len(r.Errors) != 0 || !strings.Contains(strings.Join(r.Warnings, " "), "ehv:42：旧件清理失败：Old/Copy.cbz") {
		t.Fatalf("清理失败应报告警告并计入成功 %+v", r)
	}
	d, err := s.Detail("ehv:42")
	if err != nil || d.Status != "packed" || d.PackedPath != ordinary {
		t.Fatal(d, err)
	}
	if !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, "Old/Copy.cbz")), old) {
		t.Fatal("清理了已预占的旧件")
	}
	readBytes(t, filepath.Join(p.Kavita, ordinary))
}

func TestBatchPackReportsMultipleSeries(t *testing.T) {
	s, _ := packSetup(t)
	editPack(t, s, `INSERT INTO series(id,name,target_folder,created_at) VALUES(1,'A','Artist',CURRENT_TIMESTAMP),(2,'B','Artist',CURRENT_TIMESTAMP);
 INSERT INTO manga_series VALUES ('ehv:42',1,'2',3),('ehv:42',2,'1',0);`)
	id, err := s.StartBatchPack([]string{"ehv:42"})
	if err != nil {
		t.Fatal(err)
	}
	r := awaitPack(t, s, id)
	warnings := strings.Join(r.Warnings, " ")
	if !strings.Contains(warnings, "ehv:42：属于 2 个系列") || !strings.Contains(warnings, "子目录跳过") {
		t.Fatal(r)
	}
	d, err := s.Detail("ehv:42")
	if err != nil || d.PackedPath != "Artist/B/1.cbz" {
		t.Fatal(d, err)
	}
}

func TestBatchPackShutdownWaitsForRollbackAndCommit(t *testing.T) {
	s, p := packSetup(t)
	old := priorCBZ(t, p.Kavita, ordinary, "ehv:42")
	editPack(t, s, `UPDATE manga SET packed_path='Artist/Book.cbz';
 INSERT INTO manga(gid,title,source_path,target_folder,status,created_at,updated_at)
 SELECT 'ehv:43','Next',source_path,target_folder,status,created_at,updated_at FROM manga;
 CREATE TABLE fault(gid REFERENCES manga(gid) DEFERRABLE INITIALLY DEFERRED);
 CREATE TRIGGER reject AFTER UPDATE ON manga WHEN NEW.gid='ehv:42' AND NEW.status='packed'
 BEGIN INSERT INTO fault VALUES('missing'); END;`)
	id, err := s.StartBatchPack([]string{"ehv:42", "ehv:43"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	done, err := s.TaskProgress(id)
	if err != nil || done.Status != "completed" || done.Result == nil || done.Result.Success != 1 || done.Result.Failed != 1 || len(done.Result.Errors) != 1 || !strings.Contains(done.Result.Errors[0], "ehv:42") {
		t.Fatal(done, done.Result, err)
	}
	next := desktop(t, filepath.Dir(p.Database))
	if _, err := next.Resume(); err != nil {
		t.Fatal(err)
	}
	if d, err := next.Detail("ehv:42"); err != nil || d.PackedPath != ordinary || d.Status != "organized" || !bytes.Equal(readBytes(t, filepath.Join(p.Kavita, ordinary)), old) {
		t.Fatal(d, err)
	}
	if d, err := next.Detail("ehv:43"); err != nil || d.PackedPath != "Artist/Next.cbz" || d.Status != "packed" {
		t.Fatal(d, err)
	}
	if names, err := os.ReadDir(filepath.Join(p.Kavita, "Artist")); err != nil || len(names) != 2 {
		t.Fatal(names, err)
	}
	recovered, err := next.TaskProgress("")
	if err != nil || !reflect.DeepEqual(recovered, done) || !next.TaskSeen(id) || next.TaskSeen(id) {
		t.Fatalf("未恢复同一任务的未读结果：%+v %v", recovered, err)
	}
	if err := next.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	reopened := desktop(t, filepath.Dir(p.Database))
	if _, err := reopened.Resume(); err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.TaskProgress(""); err != nil || got.ID != "" && !got.Seen {
		t.Fatalf("重复提示已读的任务：%+v %v", got, err)
	}
}

func TestTaskAcknowledgmentAfterShutdownDoesNotClaimUnreadResult(t *testing.T) {
	s, p := packSetup(t)
	id, err := s.StartPackAll()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.ServiceShutdown(); err != nil {
			t.Fatal(err)
		}
		if s.TaskSeen(id) {
			t.Error("退出落盘后仍确认已读")
		}
		s = desktop(t, filepath.Dir(p.Database))
		if _, err := s.Resume(); err != nil {
			t.Fatal(err)
		}
		if got, err := s.TaskProgress(""); err != nil || got.ID != id || got.Seen {
			t.Fatalf("未保留未读终态：%+v %v", got, err)
		}
	}
	if !s.TaskSeen(id) || s.TaskSeen(id) {
		t.Fatal("未读结果应只确认一次")
	}
}
