package cbz_test

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	_ "modernc.org/sqlite"
)

func fixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "organizer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec(t, db, `
    CREATE TABLE manga (gid TEXT PRIMARY KEY, title TEXT, final_title TEXT, target_folder TEXT, status TEXT, source_path TEXT, packed_path TEXT, sub_title TEXT, notes TEXT, category TEXT, language TEXT, token TEXT, url TEXT, is_special BOOL DEFAULT 0);
    CREATE TABLE series (id INTEGER PRIMARY KEY, name TEXT);
    CREATE TABLE manga_series (manga_gid TEXT, series_id INTEGER, chapter TEXT, sort_order INTEGER);
    CREATE TABLE tag_definitions (id INTEGER PRIMARY KEY, namespace TEXT, name TEXT, display_name TEXT);
    CREATE TABLE tags (id INTEGER PRIMARY KEY, manga_gid TEXT, tag_def_id INTEGER);
    INSERT INTO manga (gid,title,final_title,target_folder,status,packed_path,notes,category,language,token)
    VALUES ('ehv:101','导入101 %_','Café|A & B:问?','作者','packed','作者/Café・A & B_问_.cbz',
      '手工 <101> & ''备注''','Manga','JA','test101');
    INSERT INTO tag_definitions VALUES
      (1,'artist','zeta',NULL),(2,'group','club',NULL),(3,'language','japanese',NULL),
      (4,'tag','one',NULL),(5,'tag','two',NULL),(6,'artist','alpha','![](icon) 甲 & 乙'),
      (7,'cosplayer','echo',NULL),(8,'character','beta',NULL);
    INSERT INTO tags SELECT id,'ehv:101',id FROM tag_definitions;`)
	return db
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// Verbatim ComicInfo.xml from the Python packer's synthetic fixture.
const standaloneXML = `<?xml version='1.0' encoding='utf-8'?>
<ComicInfo>
  <Title>Café|A &amp; B:问?</Title>
  <Series>Café|A &amp; B:问?</Series>
  <Volume>1</Volume>
  <Writer>artist:zeta, 甲 &amp; 乙(artist:alpha), cosplayer:echo</Writer>
  <Characters>character:beta</Characters>
  <Teams>group:club</Teams>
  <Coser>cosplayer:echo</Coser>
  <Genre>Manga</Genre>
  <Tags>artist:zeta, 甲 &amp; 乙(artist:alpha), group:club, language:japanese, tag:one, tag:two, cosplayer:echo, character:beta</Tags>
  <LanguageISO>ja</LanguageISO>
  <Web>https://exhentai.org/g/101/test101</Web>
  <Notes>手工 &lt;101&gt; &amp; '备注'</Notes>
  <Gid>ehv:101</Gid>
</ComicInfo>`

func TestLoadStandalone(t *testing.T) {
	book, err := cbz.Load(fixture(t), "ehv:101")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(book.Candidates, []string{"作者/Café・A & B_问_.cbz", "作者/Café・A & B_问_ [ehv_101].cbz"}) || string(book.ComicInfo) != standaloneXML {
		t.Fatalf("paths %v\n%s", book.Candidates, book.ComicInfo)
	}
}

func TestLoadSeries(t *testing.T) {
	db := fixture(t)
	exec(t, db, `
   INSERT INTO series VALUES (1,'另一部'), (42,'四季');
   INSERT INTO manga (gid,title,final_title,target_folder,status,sub_title,is_special)
   VALUES ('ehv:104','导入104','整理104','作者','organized','插曲104',1);
   INSERT INTO manga_series VALUES ('ehv:104',1,'9',8),('ehv:104',42,'4.0',6);`)
	for _, tc := range []struct {
		special               bool
		chapter, stem, header string
	}{
		{true, "4.0", "SP04 插曲104", `  <Title>四季 SP04 插曲104</Title>
  <Series>四季</Series>
  <Format>Special</Format>
  <Number>SP04</Number>`},
		{true, "０４", "SP04 插曲104", `  <Title>四季 SP04 插曲104</Title>
  <Series>四季</Series>
  <Format>Special</Format>
  <Number>SP04</Number>`},
		{true, "١２.０", "SP12 插曲104", `  <Title>四季 SP12 插曲104</Title>
  <Series>四季</Series>
  <Format>Special</Format>
  <Number>SP12</Number>`},
		{true, "4.5", "插曲104", `  <Title>四季 插曲104</Title>
  <Series>四季</Series>
  <Format>Special</Format>`},
		{true, "４.５", "插曲104", `  <Title>四季 插曲104</Title>
  <Series>四季</Series>
  <Format>Special</Format>`},
		{false, "1.0", "1", `  <Title>四季 1 插曲104</Title>
  <Series>四季</Series>
  <Number>1</Number>`},
		{false, "2.0-3.00", "2-3", `  <Title>四季 2-3 插曲104</Title>
  <Series>四季</Series>
  <Number>2-3</Number>`},
		{false, "２-３", "２-３", `  <Title>四季 ２-３ 插曲104</Title>
  <Series>四季</Series>
  <Number>２-３</Number>`},
		{false, "", "整理104", `  <Title>四季 插曲104</Title>
  <Series>四季</Series>
  <Volume>1</Volume>`},
	} {
		exec(t, db, "UPDATE manga SET is_special=? WHERE gid='ehv:104'", tc.special)
		exec(t, db, "UPDATE manga_series SET chapter=? WHERE series_id=42", tc.chapter)
		book, err := cbz.Load(db, "ehv:104")
		if err != nil {
			t.Fatal(err)
		}
		want := `<?xml version='1.0' encoding='utf-8'?>
<ComicInfo>
` + tc.header + `
  <SubTitle>插曲104</SubTitle>
  <Gid>ehv:104</Gid>
</ComicInfo>`
		if book.Candidates[0] != "作者/四季/"+tc.stem+".cbz" || string(book.ComicInfo) != want {
			t.Errorf("%q: paths %v\n%s", tc.chapter, book.Candidates, book.ComicInfo)
		}
	}
}

func TestEffectiveMetadataInTransaction(t *testing.T) {
	db := fixture(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE manga SET category='Other',language='',url='https://example.test/?a=1&b=2',target_folder='_unknown';`); err != nil {
		t.Fatal(err)
	}
	book, err := cbz.Load(tx, "ehv:101")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(standaloneXML, "  <Genre>Manga</Genre>\n", "")
	want = strings.ReplaceAll(want, "https://exhentai.org/g/101/test101", "https://example.test/?a=1&amp;b=2")
	if len(book.Candidates) != 0 || string(book.ComicInfo) != want {
		t.Fatalf("ungrouped: paths %v\n%s", book.Candidates, book.ComicInfo)
	}
}

func TestLegacySeriesWithoutSpecialColumn(t *testing.T) {
	db := fixture(t)
	exec(t, db, `ALTER TABLE manga DROP COLUMN is_special;
       INSERT INTO series VALUES (42,'四季');
       INSERT INTO manga_series VALUES ('ehv:101',42,'4',0);`)
	b, err := cbz.Load(db, "ehv:101")
	if err != nil || len(b.Candidates) != 2 || b.Candidates[0] != "作者/四季/4.cbz" {
		t.Fatalf("legacy chapter: %v, %v", b.Candidates, err)
	}
}
