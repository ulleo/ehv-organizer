package acceptance_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	check(t, err)
	return data
}

// The schema, metadata, XML and final records are outputs of the last Python
// workflow. Only the temporary root in source_path varies between runs.
func seed(t *testing.T, root string) {
	paths := map[string]string{
		"database": "organizer.db", "ehviewer_download": "downloads",
		"ehviewer_database": "export.db", "kavita_library": "library",
		"translations": "translations.json",
	}
	for key, name := range paths {
		paths[key] = filepath.Join(root, name)
	}
	config, err := json.Marshal(map[string]any{"paths": paths})
	check(t, err)
	check(t, os.WriteFile(filepath.Join(root, "config.yaml"), config, 0600))
	for _, name := range []string{"export", "organizer"} {
		db, err := sql.Open("sqlite", filepath.Join(root, name+".db"))
		check(t, err)
		_, err = db.Exec(string(read(t, "testdata/"+name+".sql")))
		check(t, err)
		if name == "organizer" {
			_, err = db.Exec("UPDATE manga SET source_path=? || replace(source_path, '/', ?)", root+string(os.PathSeparator), string(os.PathSeparator))
			check(t, err)
		}
		check(t, db.Close())
	}
	for _, row := range records(t, root, paths["database"])["manga"] {
		n := strings.TrimPrefix(row[0].(string), "ehv:")
		if n != "105" { // Missing download, recoverable only from the old archive.
			dir := filepath.Join(root, row[1].(string))
			check(t, os.MkdirAll(filepath.Join(dir, "sub"), 0700))
			for _, name := range []string{"10.jpg", "2.jpg", ".ignore", "sub/1.jpg", "COMICINFO.xml"} {
				check(t, os.WriteFile(filepath.Join(dir, name), fixturePage(n, name), 0600))
			}
		}
		if packed, ok := row[2].(string); ok {
			writeArchive(t, filepath.Join(paths["kavita_library"], packed), entries(t, n, true))
		}
	}
}

func writeArchive(t *testing.T, path string, contents []entry) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0700))
	file, err := os.Create(path)
	check(t, err)
	archive := zip.NewWriter(file)
	for _, entry := range contents {
		w, err := archive.Create(entry.name)
		check(t, err)
		_, err = w.Write(entry.data)
		check(t, err)
	}
	check(t, archive.Close())
	check(t, file.Close())
}

func fixturePage(n, name string) []byte {
	return []byte("fixture-" + n + "-" + name)
}

type entry struct {
	name string
	data []byte
}

func entries(t *testing.T, n string, original bool) []entry {
	xml := n + ".xml"
	if original && (n == "105" || n == "106") {
		xml = n + "-old.xml"
	}
	return []entry{
		{"ComicInfo.xml", read(t, "testdata/"+xml)},
		{"2.jpg", fixturePage(n, "2.jpg")},
		{"10.jpg", fixturePage(n, "10.jpg")},
	}
}

func checkArchive(t *testing.T, path, n string, original bool) {
	t.Helper()
	checkArchiveEntries(t, path, entries(t, n, original))
}

func checkArchiveEntries(t *testing.T, path string, want []entry) {
	t.Helper()
	cb, err := zip.OpenReader(path)
	check(t, err)
	defer cb.Close()
	if len(cb.File) != len(want) {
		t.Fatalf("%s 条目数 %d", path, len(cb.File))
	}
	for i, f := range cb.File {
		r, err := f.Open()
		check(t, err)
		data, err := io.ReadAll(r)
		check(t, err)
		check(t, r.Close())
		if f.Name != want[i].name || !bytes.Equal(data, want[i].data) {
			t.Fatalf("%s 条目 %d 与旧版结果不一致：%s", path, i, f.Name)
		}
	}
}

type tables map[string][][]any

func records(t *testing.T, root, file string) tables {
	t.Helper()
	db, err := sql.Open("sqlite", file)
	check(t, err)
	defer db.Close()
	var ok bool
	check(t, db.QueryRow("SELECT (SELECT integrity_check FROM pragma_integrity_check)='ok' AND NOT EXISTS(SELECT * FROM pragma_foreign_key_check)").Scan(&ok))
	if !ok {
		t.Fatalf("数据库完整性或引用异常 %s", file)
	}
	data := tables{}
	for key, query := range map[string]string{
		"manga": `SELECT json_array(gid,source_path,packed_path,status,title,title_japanese,final_title,sub_title,notes,target_folder,is_special,token,url,category,language)
			FROM manga ORDER BY gid`,
		"series":  "SELECT json_array(id,name,description,target_folder) FROM series ORDER BY id",
		"members": "SELECT json_array(manga_gid,series_id,chapter,sort_order) FROM manga_series ORDER BY manga_gid,series_id",
		"tags": `SELECT json_array(manga_gid,namespace,name,display_name,source,origin)
			FROM tags t JOIN tag_definitions d ON t.tag_def_id=d.id ORDER BY manga_gid,t.id`,
	} {
		rows, err := db.Query(query)
		check(t, err)
		for rows.Next() {
			var raw []byte
			var row []any
			check(t, rows.Scan(&raw))
			check(t, json.Unmarshal(raw, &row))
			if key == "manga" {
				rel, err := filepath.Rel(root, row[1].(string))
				check(t, err)
				if !filepath.IsLocal(rel) || (row[2] != nil && !filepath.IsLocal(row[2].(string))) {
					t.Fatal("样本路径越界")
				}
				row[1] = filepath.ToSlash(rel)
			}
			data[key] = append(data[key], row)
		}
		check(t, rows.Err())
		check(t, rows.Close())
	}
	return data
}

func checkLibrary(t *testing.T, folder string, rows tables, original bool) {
	t.Helper()
	count := 0
	for _, row := range rows["manga"] {
		if rel, ok := row[2].(string); ok {
			checkArchive(t, filepath.Join(folder, rel), strings.TrimPrefix(row[0].(string), "ehv:"), original)
			count++
		}
	}
	check(t, filepath.WalkDir(folder, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(d.Name(), ".cbz") {
			count--
		}
		return err
	}))
	if count != 0 {
		t.Fatal("书库包数量与数据库不一致")
	}
}

func hashes(t *testing.T, root string) map[string][32]byte {
	result := map[string][32]byte{}
	check(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("非普通样本文件 %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		result[rel] = sha256.Sum256(read(t, path))
		return nil
	}))
	return result
}
