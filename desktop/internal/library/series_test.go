package library_test

import (
	"database/sql"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

func TestSeriesCreateAndReopen(t *testing.T) {
	s, root := editSample(t, "")
	if _, err := s.CreateSeries(library.NewSeries{Name: "四季", TargetFolder: "作者"}); err == nil {
		t.Fatal("允许在同目录创建同名系列")
	}
	id, err := s.CreateSeries(library.NewSeries{Name: "四季", Description: "新系列", TargetFolder: "另一位作者"})
	if err != nil {
		t.Fatal(err)
	}
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	series, err := s.Series(id)
	if err != nil || series.Name != "四季" || series.Description != "新系列" || series.TargetFolder != "另一位作者" || len(series.Members) != 0 {
		t.Fatalf("空系列应保留目录和说明: %+v %v", series, err)
	}
}

const moreMembers = `
 INSERT INTO manga(gid,title,source_path,target_folder,status,created_at,updated_at)
 VALUES('ehv:2','春','/gone/2','社团','organized','2026-01-01','2026-01-01'),
 ('ehv:3','夏','/gone/3','作者','organized','2026-01-01','2026-01-01');`

func TestSeriesCreateAndRenameUseAllMemberFolders(t *testing.T) {
	s, _ := editSample(t, moreMembers)
	req := library.NewSeries{Name: "四季", TargetFolder: "保存目录", GIDs: []string{"ehv:2", "ehv:3"}}
	if _, err := s.CreateSeries(req); err == nil {
		t.Fatal("创建未检查第二个成员的目录冲突")
	}
	d, err := s.Detail("ehv:2")
	if err != nil || len(d.Series) > 0 {
		t.Fatalf("冲突后残留成员: %+v %v", d, err)
	}
	req.Name = "春夏"
	id, err := s.CreateSeries(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateSeries(id, library.SeriesUpdate{Name: new("四季")}); err == nil {
		t.Fatal("改名未检查跨目录冲突")
	}
	series, err := s.Series(id)
	if err != nil || !series.CrossFolder || series.TargetFolder != "" || series.Name != "春夏" || len(series.Members) != 2 || series.Members[0].GID != "ehv:2" || series.Members[1].SortOrder != 1 {
		t.Fatalf("跨目录系列: %+v %v", series, err)
	}
	if _, err := s.CreateSeries(library.NewSeries{Name: "春夏", TargetFolder: "保存目录"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateSeries(42, library.SeriesUpdate{Description: new("描述")}); err != nil {
		t.Fatal(err)
	}
	checkSeriesPack(t, s, "packed")
	if err := s.UpdateSeries(42, library.SeriesUpdate{Name: new("秋冬")}); err != nil {
		t.Fatal(err)
	}
	checkSeriesPack(t, s, "organized")
}

func checkSeriesPack(t *testing.T, s *library.Service, status string) {
	t.Helper()
	d, err := s.Detail("ehv:1")
	if err != nil || d.Status != status || d.PackedPath != "作者/原件.cbz" {
		t.Fatalf("应保留旧路径并处于 %s: %+v %v", status, d, err)
	}
}

func TestSeriesAddChapterAndReorder(t *testing.T) {
	s, root := editSample(t, moreMembers+`
 INSERT INTO series VALUES(43,'四月',NULL,'作者','2026-01-01');
 INSERT INTO manga_series VALUES('ehv:1',43,'1',9);`)
	if err := s.AddSeriesMembers(42, []library.SeriesEdit{
		{GID: "ehv:2", Chapter: new("1")}, {GID: "ehv:3", Chapter: new("2-3")}, {GID: "ehv:1", Chapter: new("9")},
	}); err != nil {
		t.Fatal(err)
	}
	checkSeriesPack(t, s, "packed")
	series, err := s.Series(42)
	if err != nil || len(series.Members) != 3 || series.Members[0].Chapter != "2-3" || series.Members[1].SortOrder != 8 || series.Members[2].SortOrder != 9 {
		t.Fatalf("应按加入顺序追加并跳过已有成员: %+v %v", series, err)
	}
	if err := s.ReorderSeries(42, []library.SeriesEdit{{GID: "ehv:1", SortOrder: new(9)}}); err != nil {
		t.Fatal(err)
	}
	checkSeriesPack(t, s, "packed")
	if err := s.ReorderSeries(42, []library.SeriesEdit{
		{GID: "ehv:1", SortOrder: new(10)}, {GID: "ehv:2", Chapter: new("4-6")}, {GID: "ehv:3", Chapter: new("")},
	}); err != nil {
		t.Fatal(err)
	}
	checkSeriesPack(t, s, "organized")
	s = desktop(t, root)
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	series, err = s.Series(42)
	if err != nil || len(series.Members) != 3 || series.Members[0].GID != "ehv:2" || series.Members[0].SortOrder != 8 ||
		series.Members[0].Chapter != "4-6" || series.Members[1].Chapter != "" || series.Members[2].Chapter != "2-3" {
		t.Fatalf("改章和排序应相互独立: %+v %v", series, err)
	}
	db, err := sql.Open("sqlite", s.Settings().Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var types string
	if err := db.QueryRow(`SELECT group_concat(typeof(chapter),',' ORDER BY sort_order) FROM manga_series WHERE series_id=42`).Scan(&types); err != nil || types != "text,null,text" {
		t.Fatalf("应以字符串和 NULL 存储: %q %v", types, err)
	}
}

func TestSeriesSpecialNumberAndMembership(t *testing.T) {
	s, _ := editSample(t, moreMembers+`
 INSERT INTO manga_series VALUES('ehv:2',42,'4',1);
 INSERT INTO manga_series VALUES('ehv:3',42,'2.0',8);`)
	for _, gid := range []string{"ehv:1", "ehv:2", "ehv:3"} {
		d, err := s.SaveManga(gid, library.MangaEdit{IsSpecial: new(true)})
		if err != nil || !d.IsSpecial {
			t.Fatalf("特典设置: %+v %v", d, err)
		}
	}
	checkSeriesPack(t, s, "organized")
	series, err := s.Series(42)
	if err != nil || len(series.Members) != 3 || series.Members[0].SP != "SP02" || series.Members[1].SP != "SP04" || series.Members[2].SP != "" || !series.Members[2].IsSpecial {
		t.Fatalf("特典应按编号排序，无编号排在最后: %+v %v", series, err)
	}
	if _, err := s.SaveManga("ehv:1", library.MangaEdit{IsSpecial: new(false)}); err != nil {
		t.Fatal(err)
	}
	series, err = s.Series(42)
	if err != nil || series.Members[0].IsSpecial || series.Members[0].Chapter != "2-3" || series.Members[0].Title != "原题" {
		t.Fatalf("普通章节应排在特典之前: %+v %v", series, err)
	}
}

func TestSeriesRejectStandaloneSpecial(t *testing.T) {
	s, _ := editSample(t, moreMembers)
	if _, err := s.SaveManga("ehv:2", library.MangaEdit{IsSpecial: new(true)}); err == nil {
		t.Fatal("独立作品不应允许标记特典")
	}
}

func TestSeriesClearSpecialOnlyOnLastExit(t *testing.T) {
	for _, action := range []string{"移出漫画", "删除系列"} {
		t.Run(action, func(t *testing.T) {
			s, _ := editSample(t, `
 UPDATE manga SET is_special=1;
 UPDATE series SET target_folder='保存目录';
 INSERT INTO series VALUES(43,'第一季',NULL,'作者','2026-01-01');
 INSERT INTO manga_series VALUES('ehv:1',43,'1',9);`)
			if err := s.RemoveSeriesMember(43, "ehv:1"); err != nil {
				t.Fatal(err)
			}
			d, err := s.Detail("ehv:1")
			if err != nil || !d.IsSpecial || len(d.Series) != 1 || d.Status != "organized" {
				t.Fatalf("仍有系列应保留特典: %+v %v", d, err)
			}
			if action == "移出漫画" {
				if err := s.RemoveSeriesMember(42, "ehv:1"); err != nil {
					t.Fatal(err)
				}
				series, err := s.Series(42)
				if err != nil || series.TargetFolder != "保存目录" || len(series.Members) != 0 {
					t.Fatalf("空系列未恢复目录: %+v %v", series, err)
				}
			} else {
				if err := s.DeleteSeries(42); err != nil {
					t.Fatal(err)
				}
				if _, err := s.Series(42); err == nil {
					t.Fatal("系列未删除")
				}
			}
			d, err = s.SaveManga("ehv:1", library.MangaEdit{Title: new("独立作品"), Notes: new("编辑备注")})
			if err != nil || d.IsSpecial || len(d.Series) != 0 || d.Title != "独立作品" || d.Notes != "编辑备注" {
				t.Fatalf("退出后应能继续编辑: %+v %v", d, err)
			}
			checkSeriesPack(t, s, "organized")
		})
	}
}

func TestSeriesFailureRollsBackAllMembers(t *testing.T) {
	s, _ := editSample(t, moreMembers+`
 CREATE TRIGGER rejectMember BEFORE INSERT ON manga_series WHEN NEW.manga_gid='ehv:3'
 BEGIN SELECT RAISE(ABORT,'模拟写入失败'); END;`)
	id, err := s.CreateSeries(library.NewSeries{Name: "全年", TargetFolder: "作者"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddSeriesMembers(id, []library.SeriesEdit{{GID: "ehv:1"}, {GID: "ehv:3"}}); err == nil {
		t.Fatal("写入失败应报错")
	}
	series, err := s.Series(id)
	if err != nil || len(series.Members) != 0 {
		t.Fatalf("失败后残留成员: %+v %v", series, err)
	}
	checkSeriesPack(t, s, "packed")
}

func TestSeriesListUpdatesAsMembersMoveOrLeave(t *testing.T) {
	s, _ := editSample(t, moreMembers+"UPDATE series SET target_folder='保存目录';")
	check := func(folder string, cross bool, count int) {
		t.Helper()
		series, err := s.ListSeries()
		if err != nil || len(series) != 1 || series[0].ID != 42 || series[0].Name != "四季" || series[0].TargetFolder != folder || series[0].CrossFolder != cross || series[0].Count != count {
			t.Fatalf("系列目录或成员数错误: %+v %v", series, err)
		}
	}
	check("作者", false, 1)
	if err := s.AddSeriesMembers(42, []library.SeriesEdit{{GID: "ehv:2"}}); err != nil {
		t.Fatal(err)
	}
	check("", true, 2)
	if err := s.RemoveSeriesMember(42, "ehv:1"); err != nil {
		t.Fatal(err)
	}
	check("社团", false, 1)
	if err := s.RemoveSeriesMember(42, "ehv:2"); err != nil {
		t.Fatal(err)
	}
	check("保存目录", false, 0)
}

func TestSeriesOnlyActualChapterEditInvalidatesOldPackage(t *testing.T) {
	s, _ := editSample(t, "")
	for _, chapter := range []string{"2-3", "1"} {
		if err := s.ReorderSeries(42, []library.SeriesEdit{{GID: "ehv:1", Chapter: &chapter}}); err != nil {
			t.Fatal(err)
		}
		if chapter == "2-3" {
			checkSeriesPack(t, s, "packed")
		} else {
			checkSeriesPack(t, s, "organized")
		}
	}
	series, err := s.Series(42)
	if err != nil || series.Members[0].SortOrder != 7 || series.Members[0].Chapter != "1" {
		t.Fatalf("单章编辑影响排序: %+v %v", series, err)
	}
}
