package library_test

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

const detectSample = `
 INSERT INTO manga(gid,title,final_title,source_path,target_folder,status,packed_path,created_at,updated_at)
 VALUES('a','原题','星空 Ch.2～3','','作者','packed','作者/星空.cbz','2026-01-01','2026-01-01'),
 ('b','星空 第4話',NULL,'','作者','organized',NULL,'2026-01-01','2026-01-01'),
 ('c','星空 第5話',NULL,'','社团','pending',NULL,'2026-01-01','2026-01-01'),
 ('d','四季 Ch.5',NULL,'','作者','organized',NULL,'2026-01-01','2026-01-01');`

func TestDetectPreviewByDirectory(t *testing.T) {
	s, _ := editSample(t, detectSample)
	p, err := s.DetectSeries([]string{"b", "c", "a", "b", "missing", "ehv:1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Groups) != 1 || len(p.Singles) != 1 || p.Singles[0].GID != "c" || p.Singles[0].Chapter != "5" || len(p.Skipped) != 1 || p.Skipped[0].GID != "ehv:1" {
		t.Fatalf("应按目录分组，跳过缺失、重复和已有系列的成员: %+v", p)
	}
	g := p.Groups[0]
	if g.Name != "星空" || g.TargetFolder != "作者" || len(g.Members) != 2 || g.Members[0].GID != "b" || g.Members[0].Chapter != "4" || g.Members[1].Title != "星空 Ch.2～3" || g.Members[1].Chapter != "2-3" {
		t.Fatalf("应优先识别整理后的标题，保留选择顺序: %+v", g)
	}
	d, err := s.Detail("a")
	if err != nil || d.Status != "packed" || len(d.Series) != 0 {
		t.Fatalf("预览不能落库: %+v %v", d, err)
	}
}

// The Python detector keeps single-number precision, trims range zeroes,
// and appends matching singletons after the exact-name members.
func TestDetectLegacyTitleFormats(t *testing.T) {
	titles := []string{
		"空_之城 Another Part 1.0",
		"空 之城 Chapter 02.0 - 3.5 (End)",
		"空 之城 #4～5",
		"空 之城 ⑥",
		"空 之城？7",
		"空 之城 第8~9話",
		"空 之城 X",
		"空 之城_11-12 副题",
		"空 之城 13 （Pixiv Fanbox）",
		"空 之城 前編",
		"空 之城 番外編",
		"空 之城 EX",
		"空 之城 After",
		"空之城， Another",
		"空 之城 重制版 Ch.1",
		"空 之城 重制版 夏 第2話",
		"空 之城 Redux Ch.1",
		"空 之城 第０話",
		"空 之城 Part 2-3",
		"空 之城 After-Story Ch.4",
		"空 之城 EX-1",
		"空 之城 Another-2",
		"空 之城 After-1",
		"空 之城 番外編-3",
	}
	var sql strings.Builder
	var gids []string
	for i, title := range titles {
		gid := fmt.Sprint(i)
		gids = append(gids, gid)
		fmt.Fprintf(&sql, `INSERT INTO manga(gid,title,source_path,status,created_at,updated_at)
        VALUES('%s','%s','','pending','2026-01-01','2026-01-01');`, gid, title)
	}
	s, _ := editSample(t, sql.String())
	p, err := s.DetectSeries(gids)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Groups) != 2 || len(p.Singles) != 1 || p.Singles[0].GID != "16" || p.Singles[0].Chapter != "" {
		t.Fatalf("重制版应单独识别: %+v", p)
	}
	for i, want := range []struct {
		name     string
		chapters []string
	}{
		{"空 之城", []string{"1.0", "02-3.5", "4-5", "6", "7", "8-9", "10", "11-12", "13", "前編", "番外編", "EX", "After", "０", "2", "EX", "Another", "番外編", "Another", "4", ""}},
		{"空 之城 重制版", []string{"", "2"}},
	} {
		group := p.Groups[i]
		var chapters []string
		for _, member := range group.Members {
			chapters = append(chapters, member.Chapter)
		}
		if group.Name != want.name || !slices.Equal(chapters, want.chapters) {
			t.Errorf("识别结果不符: %s %q", group.Name, chapters)
		}
	}
}

func TestDetectSameDirectoryCandidates(t *testing.T) {
	s, _ := editSample(t, detectSample+`
    UPDATE series SET target_folder='社团';
    INSERT INTO series VALUES (43,'四季',NULL,'作者','2026-01-01'),
         (44,'四 季 Vol.2',NULL,'作者','2026-01-01'), (45,'四季',NULL,'社团','2026-01-01'),
         (46,'四季',NULL,'作者','2026-01-01');
    INSERT INTO manga_series VALUES ('ehv:1',46,NULL,0),('c',46,NULL,1);`)
	p, err := s.DetectSeries([]string{"c", "d", "ehv:1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Groups) != 1 || len(p.Singles) != 0 || len(p.Skipped) != 2 || p.Skipped[0].GID != "c" {
		t.Fatalf("单本应可加入同目录系列: %+v", p)
	}
	var ids []int
	for _, candidate := range p.Groups[0].Candidates {
		ids = append(ids, candidate.ID)
	}
	if !slices.Equal(ids, []int{42, 43, 44}) {
		t.Fatalf("漏掉同名或前缀候选，或错误匹配跨目录系列: %v", ids)
	}
}

func TestDetectApplyAndReopen(t *testing.T) {
	s, root := editSample(t, detectSample)
	gids := []string{"b", "d", "a", "ehv:1", "c"}
	p, err := s.DetectSeries(gids)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.ApplyDetectedSeries(gids, p.Token, []library.SeriesChoice{{NewName: "  春夏  "}, {ExistingID: 42}})
	if err != nil || result.Created != 1 || result.Linked != 3 {
		t.Fatalf("应用预览: %+v %v", result, err)
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	checkSeriesPack(t, s, "packed")
	d, err := s.Detail("a")
	if err != nil || d.Status != "organized" || d.PackedPath != "作者/星空.cbz" || len(d.Series) != 1 {
		t.Fatalf("新成员应待重打并保留旧路径: %+v %v", d, err)
	}
	created, err := s.Series(d.Series[0].ID)
	if err != nil || created.Name != "春夏" || created.TargetFolder != "作者" || len(created.Members) != 2 ||
		created.Members[0].GID != "b" || created.Members[0].SortOrder != 0 || created.Members[0].Chapter != "4" ||
		created.Members[1].GID != "a" || created.Members[1].SortOrder != 1 || created.Members[1].Chapter != "2-3" {
		t.Fatalf("应按预览顺序创建并保留章节范围: %+v %v", created, err)
	}
	existing, err := s.Series(42)
	if err != nil || existing.Name != "四季" || len(existing.Members) != 2 || existing.Members[0].GID != "d" ||
		existing.Members[0].Chapter != "5" || existing.Members[0].SortOrder != 0 || existing.Members[1].SortOrder != 7 {
		t.Fatalf("应保留已有成员及顺序: %+v %v", existing, err)
	}
	single, err := s.Detail("c")
	if err != nil || single.Status != "pending" || len(single.Series) != 0 {
		t.Fatalf("独立作品发生变化: %+v %v", single, err)
	}
}

func TestDetectStalePreviewRejectsWholeBatch(t *testing.T) {
	for _, change := range []struct{ name, sql string }{
		{"有效标题变化但章节未变", "UPDATE manga SET final_title='四季 Ch.5 (End)' WHERE gid='d'"},
		{"成员缺失", "DELETE FROM manga WHERE gid='d'"},
		{"成员移动", "UPDATE manga SET target_folder='社团' WHERE gid='d'"},
		{"已加入目标", "INSERT INTO manga_series VALUES ('d',42,NULL,0)"},
		{"候选增多", "INSERT INTO series VALUES(43,'四季 Vol.2',NULL,'作者','2026-01-01')"},
		{"候选改名", "UPDATE series SET name='四季 Vol.2' WHERE id=42"},
		{"候选移出", "UPDATE manga SET target_folder='社团' WHERE gid='ehv:1'"},
		{"候选成员变化", "UPDATE manga SET target_folder='作者' WHERE gid='c'; INSERT INTO manga_series VALUES('c',42,NULL,0)"},
		{"候选删除后复用编号", "DELETE FROM manga_series; DELETE FROM series; INSERT INTO series VALUES (42,'四季',NULL,'作者','2026-02-01'); INSERT INTO manga_series VALUES('ehv:1',42,'2-3',7)"},
	} {
		t.Run(change.name, func(t *testing.T) {
			s, _ := editSample(t, detectSample)
			gids := []string{"b", "a", "d"}
			p, err := s.DetectSeries(gids)
			if err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", s.Settings().Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err = db.Exec(change.sql); err != nil {
				t.Fatal(err)
			}
			result, err := s.ApplyDetectedSeries(gids, p.Token, []library.SeriesChoice{{NewName: "春夏"}, {NewName: "四季续"}})
			if err == nil || !strings.Contains(err.Error(), "重新识别") || result.Created != 0 || result.Linked != 0 {
				t.Fatalf("旧预览未拒绝: %+v %v", result, err)
			}
			d, err := s.Detail("a")
			if err != nil || len(d.Series) != 0 || d.Status != "packed" {
				t.Fatalf("首组已部分写入: %+v %v", d, err)
			}
		})
	}
}

func TestDetectAmbiguityRequiresSpecificSeriesOrRename(t *testing.T) {
	for _, choice := range []library.SeriesChoice{{ExistingID: 43}, {NewName: "四季外传"}} {
		s, _ := editSample(t, detectSample+`
        UPDATE series SET name='四季 卷一';
        INSERT INTO series VALUES (43,'四季 卷一',NULL,'作者','2026-01-01'),(44,'四季',NULL,'社团','2026-01-01');`)
		gids := []string{"a", "b", "d"}
		p, err := s.DetectSeries(gids)
		if err != nil {
			t.Fatal(err)
		}
		first := library.SeriesChoice{NewName: "星空"}
		for _, bad := range []library.SeriesChoice{
			{NewName: " 四季 "}, {NewName: " "}, {NewName: strings.Repeat("书", 257)}, {ExistingID: 44},
			{NewName: "星空"}, {ExistingID: 42, NewName: "四季外传"},
		} {
			if _, err := s.ApplyDetectedSeries(gids, p.Token, []library.SeriesChoice{first, bad}); err == nil {
				t.Fatalf("不应接受歧义或无效选择: %+v", bad)
			}
			d, err := s.Detail("a")
			if err != nil || d.Status != "packed" || len(d.Series) != 0 {
				t.Fatalf("冲突后首组未回滚: %+v %v", d, err)
			}
		}
		if _, err := s.ApplyDetectedSeries(gids, p.Token, []library.SeriesChoice{first, choice}); err != nil {
			t.Fatal(err)
		}
		d, err := s.Detail("d")
		if err != nil || len(d.Series) != 1 || choice.ExistingID != 0 && d.Series[0].ID != 43 || choice.NewName != "" && d.Series[0].Name != "四季外传" {
			t.Fatalf("未按所选结果加入或改名新建: %+v %v", d, err)
		}
	}
}

func TestDetectCannotReusePreviewAfterDirectoryChange(t *testing.T) {
	s, _ := editSample(t, detectSample+`
        UPDATE manga SET title='单篇' WHERE gid='c';
        INSERT INTO manga(gid,title,source_path,target_folder,status,created_at,updated_at)
        VALUES ('e','散记','','社团','pending','2026-01-01','2026-01-01');`)
	gids := []string{"a", "b", "c", "e"}
	p, err := s.DetectSeries(gids)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", s.Settings().Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE manga SET target_folder='作者' WHERE gid='c'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyDetectedSeries(gids, p.Token, []library.SeriesChoice{{NewName: "星空"}}); err == nil {
		t.Fatal("预览内作品已移入另一目录，即使分组不变也应重新识别")
	}
}
