package library_test

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
)

func TestVisitGalleryUsesKnownSiteAndSavedCredentialsOnly(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,token,title,status,updated_at) VALUES
        ('ehv:1','abc123','春','packed','2026-01-01'),
        ('ehv:2',NULL,'夏','organized','2026-01-01'),
        ('ehv:3','../other','秋','pending','2026-01-01'),
        ('other:4','abc123','冬','pending','2026-01-01');`)
	var opened string
	dialogs := library.Dialogs{Library: books, OpenURL: func(address string) error {
		opened = address
		return nil
	}}
	if err := dialogs.VisitGallery("ehv:1"); err != nil || opened != "https://exhentai.org/g/1/abc123" {
		t.Fatal(opened, err)
	}
	opened = ""
	for _, gid := range []string{"ehv:2", "ehv:3", "other:4", "ehv:404"} {
		if err := dialogs.VisitGallery(gid); err == nil || opened != "" {
			t.Fatalf("未校验源站地址 %s", gid)
		}
	}
	dialogs.OpenURL = func(address string) error { return errors.New(address) }
	if err := dialogs.VisitGallery("ehv:1"); err == nil || strings.Contains(err.Error(), "abc123") {
		t.Fatal("不应将源站链接回传给界面")
	}
}

func TestListAndSearchKeepCreationOrderAcrossPages(t *testing.T) {
	path := database(t, detailsSchema+`
      ALTER TABLE manga ADD COLUMN created_at DATETIME;
      WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<22)
      INSERT INTO manga (gid,title,status,created_at,updated_at)
      SELECT 'ehv:' || n, '第1册', 'packed',
        CASE n WHEN 1 THEN '2026-01-02 12:30:19.123456'
               WHEN 21 THEN '2026-01-03 00:00:00'
               WHEN 22 THEN NULL ELSE '2026-01-02 12:30:19.123457' END,
        CASE n WHEN 1 THEN '2026-12-15 15:30:18.654321'
               WHEN 20 THEN '2026-12-16' WHEN 22 THEN '2026-12-17' ELSE '2026-01-03' END
      FROM seq;
      INSERT INTO tag_definitions VALUES (1,'artist','alpha','甲');
      INSERT INTO tags (manga_gid,tag_def_id) SELECT gid,1 FROM manga;`)
	books := library.New(func() (string, error) { return path, nil })
	checkFirst := func(page *library.Page, err error) {
		t.Helper()
		if err != nil || page.Total != 22 || len(page.Items) != 20 || page.Items[0].GID != "ehv:21" ||
			page.Items[0].CreatedAt != "2026-01-03T00:00:00Z" || page.Items[1].GID != "ehv:2" || page.Items[19].GID != "ehv:20" {
			t.Fatalf("应按添加时间倒序，同一时刻保持原顺序，得到 %+v, %v", page, err)
		}
	}
	checkFirst(books.Open())
	checkFirst(books.Search(1, "册", "packed"))
	checkFirst(books.SearchByTag(1, library.TagKey{Namespace: "artist", Name: "alpha"}, "packed"))
	page, err := books.List(2)
	if err != nil || len(page.Items) != 2 || page.Items[0].GID != "ehv:1" || page.Items[1].GID != "ehv:22" ||
		page.Items[0].CreatedAt != "2026-01-02T12:30:19.123456Z" || page.Items[0].UpdatedAt != "2026-12-15T15:30:18.654321" ||
		page.Items[1].CreatedAt != "" {
		t.Fatalf("第二页应保留原始添加和更新时间，缺失添加时间不回填，得到 %+v, %v", page, err)
	}
	page, err = books.Search(1, "1", "")
	if err != nil || len(page.Items) < 2 || page.Items[0].GID != "ehv:1" || page.Items[1].GID != "ehv:21" {
		t.Fatalf("编号精确命中应优先于添加时间，得到 %+v, %v", page, err)
	}
}

func TestSearchBothTitlesAndKeepLibraryCounts(t *testing.T) {
	path := database(t, schema+`;
      INSERT INTO manga (gid, title, final_title, status, updated_at) VALUES
        ('ehv:1', 'Test 100%_A\B', NULL, 'pending', '2026-12-01'),
        ('ehv:2', '原题', 'test 100%_A\B', 'organized', '2026-12-02'),
        ('ehv:3', 'Test 100XZA\B', NULL, 'packed', '2026-12-03'),
        ('ehv:4', '100%ZA\B', NULL, 'error', '2026-12-04')`)
	books := library.New(func() (string, error) { return path, nil })
	page, err := books.Open()
	if err != nil {
		t.Fatal(err)
	}
	counts := library.Stats{Total: 4, Pending: 1, Organized: 1, Packed: 1, Error: 1}
	if page.Stats != counts {
		t.Fatalf("全库统计 = %+v", page.Stats)
	}
	for _, tc := range []struct {
		title, status string
		want          []string
	}{
		{`TEST 100%_A\B`, "", []string{"ehv:2", "ehv:1"}},
		{"%", "", []string{"ehv:4", "ehv:2", "ehv:1"}},
		{"_", "pending", []string{"ehv:1"}},
		{"原题", "organized", []string{"ehv:2"}},
		{"_", "packed", nil},
		{"1", "", []string{"ehv:1", "ehv:4", "ehv:3", "ehv:2"}},
		{"1", "packed", []string{"ehv:3"}},
		{" EHV:2 ", "", []string{"ehv:2"}},
		{"ehv:2", "pending", nil},
	} {
		page, err := books.Search(3, tc.title, tc.status)
		if err != nil {
			t.Fatal(err)
		}
		if page.Page != 1 || page.Total != len(tc.want) || page.Stats != counts || page.Items == nil || len(page.Items) != len(tc.want) {
			t.Fatalf("筛选 %+v = %+v", tc, page)
		}
		for i, m := range page.Items {
			if m.GID != tc.want[i] {
				t.Errorf("筛选 %+v 的第 %d 本 = %s", tc, i+1, m.GID)
			}
		}
	}
	page, err = books.SearchByTag(1, library.TagKey{Namespace: "artist", Name: "Test"}, "")
	if err != nil || page.Total != 0 || page.Stats != counts {
		t.Fatalf("无标签表的只读库应返回空页和全库统计，得到 %+v, %v", page, err)
	}
}

func TestSearchByTagMatchesOnlyExactLinkedKeys(t *testing.T) {
	books := openBrowsingSample(t, `
      WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<21)
      INSERT INTO manga (gid,title,status,updated_at)
      SELECT 'ehv:' || n, '春', CASE WHEN n=21 THEN 'packed' ELSE 'pending' END, '2026-01-01' FROM seq;
      INSERT INTO tag_definitions VALUES
        (1,'artist','alpha','甲'),(2,'group','alpha','甲'),(3,'artist','beta','甲'),
        (4,'artist','alphabet',NULL),(5,'artist','Alpha',NULL),
        (6,'language','japanese','日语'),(7,'cosplayer','alpha','甲'),(8,'custom','alpha','甲');
      INSERT INTO tags (manga_gid,tag_def_id) SELECT gid,1 FROM manga;
      INSERT INTO manga (gid,title,status,updated_at) VALUES
        ('ehv:22','alpha','packed','2026-12-01'),('ehv:23','夏','packed','2026-12-02'),
        ('ehv:24','秋','packed','2026-12-03'),('ehv:25','冬','packed','2026-12-04');
      UPDATE manga SET language='japanese' WHERE gid='ehv:22';
      INSERT INTO tags (manga_gid,tag_def_id,origin) VALUES
        ('ehv:1',1,'manual'),('ehv:22',2,NULL),('ehv:23',3,NULL),('ehv:24',4,NULL),('ehv:25',5,NULL),
        ('ehv:23',6,NULL),('ehv:24',7,NULL),('ehv:25',8,'manual');`)
	counts := library.Stats{Total: 25, Pending: 20, Packed: 5}
	for _, tc := range []struct {
		namespace, name, status string
		number, total, count    int
		first                   string
	}{
		{"artist", "alpha", "", 1, 21, 20, "ehv:1"},
		{"artist", "alpha", "", 2, 21, 1, "ehv:21"},
		{"artist", "alpha", "packed", 1, 1, 1, "ehv:21"},
		{"group", "alpha", "", 1, 1, 1, "ehv:22"},
		{"language", "japanese", "", 1, 1, 1, "ehv:23"},
		{"cosplayer", "alpha", "", 1, 1, 1, "ehv:24"},
		{"custom", "alpha", "", 1, 1, 1, "ehv:25"},
		{"artist", "甲", "", 1, 0, 0, ""},
	} {
		key := library.TagKey{Namespace: tc.namespace, Name: tc.name}
		page, err := books.SearchByTag(tc.number, key, tc.status)
		if err != nil || page.Page != tc.number || page.Total != tc.total || page.Stats != counts ||
			len(page.Items) != tc.count || tc.count > 0 && page.Items[0].GID != tc.first {
			t.Fatalf("精确标签筛选 %+v = %+v, %v", tc, page, err)
		}
	}
}

func TestSearchExactGIDBeforePagination(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,status,updated_at) VALUES
        ('ehv:42','春','organized','2026-01-01'),
        ('ehv:420','夏','packed','2026-01-01');
      WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<20)
      INSERT INTO manga (gid,title,status,updated_at)
      SELECT 'ehv:' || n, CASE WHEN n<20 THEN '第42话' ELSE '秋' END, 'packed', '2026-12-01' FROM seq;
      INSERT INTO tag_definitions VALUES (1,'group','circle','社团42');
      INSERT INTO tags (manga_gid,tag_def_id) VALUES ('ehv:1',1),('ehv:20',1);`)
	for number, want := range []string{"ehv:42", "ehv:20"} {
		page, err := books.Search(number+1, "42", "")
		if err != nil || page.Total != 21 || len(page.Items) == 0 || page.Items[0].GID != want {
			t.Fatalf("编号查询第 %d 页 = %+v, %v", number+1, page, err)
		}
	}
}

func TestSearchJapaneseTitleAndLinkedTagNames(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,title_japanese,status,updated_at) VALUES
        ('ehv:1','春','春の本','pending','2026-01-01'),
        ('ehv:2','夏',NULL,'packed','2026-01-02'),
        ('ehv:3','秋',NULL,'organized','2026-01-03');
      INSERT INTO tag_definitions VALUES
        (1,'artist','Alpha','甲![](https://example.invalid/a)画师'),
        (2,'group','Circle','甲社团'),
        (3,'cosplayer','Actor','扮演者'),
        (4,'character','A%_\B',NULL),
        (5,'custom','win![icon](https://example.invalid/b)ter','冬日'),
        (6,'custom','unused','未关联');
      INSERT INTO tags (manga_gid,tag_def_id,origin) VALUES
        ('ehv:1',1,'manual'),('ehv:1',2,NULL),('ehv:2',2,NULL),
        ('ehv:2',3,NULL),('ehv:2',4,NULL),('ehv:3',5,'manual');`)
	for _, tc := range []struct {
		query, status string
		want          []string
	}{
		{"の本", "", []string{"ehv:1"}},
		{"LPH", "", []string{"ehv:1"}},
		{"甲画", "", []string{"ehv:1"}},
		{"cir", "", []string{"ehv:2", "ehv:1"}},
		{"甲", "", []string{"ehv:2", "ehv:1"}},
		{"社团", "pending", []string{"ehv:1"}},
		{"actor", "", []string{"ehv:2"}},
		{"扮演", "", []string{"ehv:2"}},
		{`%_\`, "", []string{"ehv:2"}},
		{"Winter", "", []string{"ehv:3"}},
		{"冬日", "", []string{"ehv:3"}},
		{"example.invalid", "", nil},
		{"未关联", "", nil},
	} {
		page, err := books.Search(1, tc.query, tc.status)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, item := range page.Items {
			got = append(got, item.GID)
		}
		if !slices.Equal(got, tc.want) || page.Total != len(tc.want) || page.Stats.Total != 3 {
			t.Errorf("搜索 %q 状态 %q 得到 %v，命中 %d 本，全库 %d 本", tc.query, tc.status, got, page.Total, page.Stats.Total)
		}
	}
}

const detailsSchema = schema + `;
    ALTER TABLE manga ADD COLUMN notes TEXT;
    ALTER TABLE manga ADD COLUMN title_japanese TEXT;
    ALTER TABLE manga ADD COLUMN target_folder TEXT;
    ALTER TABLE manga ADD COLUMN sub_title TEXT;
    ALTER TABLE manga ADD COLUMN is_special BOOL NOT NULL DEFAULT 0;
    CREATE TABLE series (id INTEGER PRIMARY KEY,name TEXT,target_folder TEXT);
    CREATE TABLE manga_series (manga_gid TEXT,series_id INTEGER,chapter TEXT,sort_order INTEGER);
    CREATE TABLE tags (id INTEGER PRIMARY KEY,manga_gid TEXT,tag_def_id INTEGER,origin TEXT);
    CREATE TABLE tag_definitions (id INTEGER PRIMARY KEY,namespace TEXT,name TEXT,display_name TEXT);
`

func openBrowsingSample(t *testing.T, script string) *library.Service {
	t.Helper()
	path := database(t, detailsSchema+script)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Error("浏览改变了整理库")
		}
	})
	books := library.New(func() (string, error) { return path, nil })
	if _, err := books.Open(); err != nil {
		t.Fatal(err)
	}
	return books
}

func TestDetailWithMissingSourcePreservesPackAndTagOrigins(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,title_japanese,final_title,sub_title,target_folder,notes,status,packed_path,updated_at) VALUES
        ('ehv:1','Original','原題','整理','春','作者','待重打','organized','旧件.cbz','2026-12-01');
      INSERT INTO series VALUES (42,'四季','作者');
      INSERT INTO manga_series VALUES ('ehv:1',42,'2-3',8);
      INSERT INTO tags VALUES (1,'ehv:1',8,'manual'),(2,'ehv:1',9,NULL);
      INSERT INTO tag_definitions VALUES (8,'artist','alpha','甲'),(9,'group','club',NULL);`)
	d, err := books.Detail("ehv:1")
	if err != nil {
		t.Fatal(err)
	}
	if d.SourceExists || d.HasToken || d.Title != "Original" || d.TitleJapanese != "原題" || d.FinalTitle != "整理" || d.SubTitle != "春" || d.TargetFolder != "作者" || d.Notes != "待重打" || d.Status != "organized" || d.PackedPath != "旧件.cbz" {
		t.Fatalf("漫画详情 = %+v", d)
	}
	if len(d.Series) != 1 || d.Series[0].Name != "四季" || d.Series[0].ID != 42 || d.Series[0].Chapter != "2-3" {
		t.Fatalf("系列 = %+v", d.Series)
	}
	if len(d.Tags) != 2 || d.Tags[0].Namespace != "artist" || d.Tags[0].Name != "alpha" || d.Tags[0].DisplayName != "甲" || d.Tags[0].Origin != "manual" || d.Tags[1].Origin != "" {
		t.Fatalf("标签 = %+v", d.Tags)
	}
	if _, err := books.Detail("ehv:0"); err == nil {
		t.Fatal("不存在的漫画应报错")
	}
}

func TestTreeShowsUnsortedFoldersAndAmbiguousAuthors(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,final_title,target_folder,status,updated_at) VALUES
        ('ehv:1','原题','未整理','A','pending','2026-12-01'),
        ('ehv:2','未分组',NULL,'_unknown','organized','2026-12-02'),
        ('ehv:3','合集',NULL,NULL,'packed','2026-12-03'),
        ('ehv:4','作者手册',NULL,NULL,'packed','2026-12-04'),
        ('ehv:5','明确目录',NULL,'A','organized','2026-12-05'),
        ('ehv:6','错误',NULL,NULL,'error','2026-12-06'),
        ('ehv:7','扮演者',NULL,NULL,'packed','2026-12-07');
      INSERT INTO tag_definitions (id,namespace,name) VALUES
        (1,'artist','A'), (2,'artist','B'), (3,'group','Club'), (4,'cosplayer','D');
      INSERT INTO tags (manga_gid,tag_def_id) VALUES
        ('ehv:2',1),('ehv:3',1),('ehv:3',2),('ehv:4',1),
        ('ehv:5',1),('ehv:5',3),('ehv:6',1),('ehv:6',2),('ehv:6',3),('ehv:7',4);`)
	tree, err := books.Tree()
	if err != nil {
		t.Fatal(err)
	}
	expected := []struct{ name, status, first string }{
		{"待整理", "pending", "未整理"}, {"_unknown", "organized", "未分组"}, {"多作者", "packed", "合集"},
		{"A", "organized", "作者手册"}, {"Club", "error", "错误"}, {"D", "packed", "扮演者"},
	}
	if len(tree) != len(expected) {
		t.Fatalf("目录数量 = %d", len(tree))
	}
	for i, want := range expected {
		dir := tree[i]
		if dir.Name != want.name || dir.Status != want.status || len(dir.Children) == 0 || dir.Children[0].Name != want.first {
			t.Fatalf("目录 %d = %+v", i, dir)
		}
	}
	if list := tree[3].Children; len(list) != 2 || list[0].Ambiguous || !list[1].Ambiguous || list[1].GID != "ehv:5" {
		t.Fatalf("多作者提示 = %+v", list)
	}
}

func TestTreeSearchTitlesFollowEachLeafDisplayName(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,title_japanese,final_title,sub_title,target_folder,status,is_special,updated_at) VALUES
        ('ehv:1','Pending','未整理','待处理','序','A','pending',0,'2026-12-01'),
        ('ehv:2','Standalone','単行本','单行本','単行本','A','organized',0,'2026-12-02'),
        ('ehv:3','Chapter','本編','正篇','春','A','packed',0,'2026-12-03'),
        ('ehv:4','Bonus','おまけ','特典','附录','A','packed',1,'2026-12-04'),
        ('ehv:5','原名',NULL,'',NULL,'_unknown','organized',0,'2026-12-05');
      INSERT INTO series VALUES (42,'四季','A'),(43,'合集','A');
      INSERT INTO manga_series VALUES ('ehv:3',42,'1',1),('ehv:4',42,'1',2),('ehv:3',43,NULL,1);`)
	tree, err := books.Tree()
	if err != nil {
		t.Fatal(err)
	}
	check := func(leaf *library.TreeNode, name string, titles ...string) {
		t.Helper()
		if leaf.Name != name || !slices.Equal(leaf.SearchTitles, titles) {
			t.Errorf("期望显示名 %q 和搜索标题 %q，实际为 %+v", name, titles, leaf)
		}
	}
	check(tree[0].Children[0], "待处理", "Pending", "未整理", "序")
	check(tree[1].Children[0], "原名")
	dir := tree[2].Children
	check(dir[0].Children[0], "正篇", "Chapter", "本編", "春")
	check(dir[1].Children[0], "Ch.1 春", "Chapter", "本編", "正篇", "春")
	check(dir[1].Children[1], "SP01 附录", "Bonus", "おまけ", "特典", "附录")
	check(dir[2], "单行本", "Standalone", "単行本")
}

func TestTreeSearchTagsFollowPendingAndSeriesLeaves(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,target_folder,status,updated_at) VALUES
        ('ehv:1','春',NULL,'pending','2026-01-01'),('ehv:2','夏','A','packed','2026-01-02');
      INSERT INTO series VALUES (42,'四季','A'),(43,'合集','A');
      INSERT INTO manga_series VALUES ('ehv:2',42,'1',1),('ehv:2',43,NULL,1);
      INSERT INTO tag_definitions VALUES
        (1,'artist','Alpha','画![](https://example.invalid/a)师'),
        (2,'group','Circle','社团'),
        (3,'character','Rin','林'),
        (4,'custom','Other',NULL);
      INSERT INTO tags (manga_gid,tag_def_id) VALUES
        ('ehv:1',2),('ehv:2',1),('ehv:2',3),('ehv:2',4);`)
	tree, err := books.Tree()
	if err != nil {
		t.Fatal(err)
	}
	if got := tree[0].Children[0].SearchTags; !slices.Equal(got, []string{"Circle", "社团"}) {
		t.Errorf("待整理标签 = %v", got)
	}
	if len(tree[1].Children) != 2 {
		t.Fatal("同一作品应在两个系列中显示")
	}
	for _, series := range tree[1].Children {
		leaf := series.Children[0]
		if leaf.Ambiguous || !slices.Equal(leaf.SearchTags, []string{"Alpha", "画师", "Rin", "林", "Other"}) {
			t.Errorf("普通标签不应影响多作者判定，系列成员 = %+v", leaf)
		}
	}
}

func TestTreeOrdersChaptersAndSpecialsWithinEachFolder(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,sub_title,target_folder,status,is_special,updated_at) VALUES
        ('ehv:1','番外',NULL,'A','packed',1,'2026-12-01'),
        ('ehv:2','中篇','夏秋','A','packed',0,'2026-12-02'),
        ('ehv:3','另一目录',NULL,'B','error',0,'2026-12-03'),
        ('ehv:4','春',NULL,'A','organized',0,'2026-12-04'),
        ('ehv:5','特典','附录','A','packed',1,'2026-12-05'),
        ('ehv:6','冬',NULL,'A','packed',0,'2026-12-06'),
        ('ehv:7','序',NULL,'A','packed',0,'2026-12-07');
      INSERT INTO series VALUES (42,'四季','旧目录'), (43,'空系列','A'), (44,'无成员','C');
      INSERT INTO manga_series VALUES ('ehv:1',42,NULL,1),('ehv:2',42,'2-3',2),('ehv:3',42,'4',3),
          ('ehv:4',42,'1.0',4),('ehv:5',42,'02',5),('ehv:6',42,'10',6),('ehv:7',42,NULL,7);`)
	tree, err := books.Tree()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 4 || tree[0].Name != "待整理" || tree[0].Status != "" || tree[1].Status != "organized" || tree[2].Status != "error" || tree[3].Name != "C" {
		t.Fatalf("目录状态 = %+v", tree)
	}
	series := tree[1].Children
	if len(series) != 2 || series[0].SeriesID != 42 || series[0].Status != "organized" || series[1].Name != "空系列" || series[1].Status != "" || len(series[1].Children) > 0 {
		t.Fatalf("系列 = %+v", series)
	}
	want := []string{"序", "Ch.1", "Ch.2-3 夏秋", "Ch.10", "SP02 附录", "番外"}
	members := series[0].Children
	if len(members) != len(want) {
		t.Fatalf("成员数 = %d", len(members))
	}
	for i, m := range members {
		if m.Name != want[i] || m.IsSpecial != (i >= 4) {
			t.Errorf("第 %d 本 = %+v", i+1, m)
		}
	}
	if b := tree[2].Children[0]; b.SeriesID != 42 || len(b.Children) != 1 || b.Children[0].Name != "Ch.4" {
		t.Fatalf("跨目录系列 = %+v", b)
	}
	if c := tree[3].Children[0]; c.SeriesID != 44 || c.Name != "无成员" || len(c.Children) > 0 {
		t.Fatalf("单独保存的空系列 = %+v", c)
	}
}

func TestTreeKeepsSeriesAccessibleWhenAllMembersArePendingOrUngrouped(t *testing.T) {
	books, _ := editSample(t, moreMembers+"INSERT INTO manga_series VALUES('ehv:2',42,'4',8);")
	if _, err := books.SaveManga("ehv:1", library.MangaEdit{Status: new("pending")}); err != nil {
		t.Fatal(err)
	}
	if err := books.MoveManga("ehv:2", library.MangaMove{TargetFolder: new("_unknown")}); err != nil {
		t.Fatal(err)
	}
	tree, err := books.Tree()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 3 || len(tree[0].Children) != 1 || tree[0].Children[0].GID != "ehv:1" ||
		tree[1].Name != "_unknown" || len(tree[1].Children) != 1 || tree[1].Children[0].GID != "ehv:2" {
		t.Fatalf("待整理和未分组作品应各自保留在原目录中: %+v", tree)
	}
	author := tree[2]
	if author.Name != "作者" || len(author.Children) != 2 || author.Children[1].GID != "ehv:3" {
		t.Fatalf("作者目录应保留一个系列入口和一本独立作品: %+v", author)
	}
	entry := author.Children[0]
	if entry.SeriesID != 42 || entry.Name != "四季" || entry.GID != "" || entry.Status != "" || len(entry.Children) != 0 {
		t.Fatalf("系列入口不应把其他目录的作品计入批量操作: %+v", entry)
	}
	if series, err := books.Series(entry.SeriesID); err != nil || len(series.Members) != 2 {
		t.Fatalf("系列详情应保留全部成员: %+v %v", series, err)
	}

	if err := books.MoveManga("ehv:2", library.MangaMove{TargetFolder: new("社团")}); err != nil {
		t.Fatal(err)
	}
	tree, err = books.Tree()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 3 || len(tree[1].Children) != 1 || tree[1].Children[0].GID != "ehv:3" ||
		tree[2].Name != "社团" || len(tree[2].Children) != 1 || tree[2].Children[0].SeriesID != 42 {
		t.Fatalf("有成员恢复分组后，系列仅应出现在成员的实际目录: %+v", tree)
	}
}

func TestReadLibraryBeforeSpecialsWithoutUpgrading(t *testing.T) {
	books := openBrowsingSample(t, `
      ALTER TABLE manga DROP COLUMN is_special;
      INSERT INTO manga (gid,title,target_folder,status,updated_at)
          VALUES ('ehv:4','番外','作者','packed','2026-12-01');
      INSERT INTO series VALUES (42,'四季','作者');
      INSERT INTO manga_series VALUES ('ehv:4',42,'4',4);`)
	detail, err := books.Detail("ehv:4")
	if err != nil {
		t.Fatal(err)
	}
	if detail.IsSpecial {
		t.Error("旧库章节被误认作特典")
	}
	tree, err := books.Tree()
	if err != nil {
		t.Fatal(err)
	}
	if member := tree[1].Children[0].Children[0]; member.Name != "Ch.4" || member.IsSpecial {
		t.Fatalf("旧库章节显示 = %+v", member)
	}
}

func TestSpecialLabelKeepsEditableChapter(t *testing.T) {
	books := openBrowsingSample(t, `
      INSERT INTO manga (gid,title,target_folder,status,is_special,updated_at) VALUES ('ehv:1','附录','A','packed',1,'2026-12-01');
      INSERT INTO series VALUES (42,'四季','A');
      INSERT INTO manga_series VALUES ('ehv:1',42,'1',1);`)
	d, err := books.Detail("ehv:1")
	if err != nil || len(d.Series) != 1 || d.Series[0].Chapter != "1" || d.Series[0].Label != "SP01" {
		t.Fatalf("特典编号未区分编辑值和展示值：%+v %v", d, err)
	}
}
