package library

import (
	"database/sql"
	"errors"
	"os"
	"strings"
)

type gallery struct {
	title                     string
	japanese, language, token sql.NullString
	category                  string
	tags                      []TagKey
}

// A missing timestamped export is normal. An existing but unreadable export
// must fail the scan before any work is committed, including removals.
func loadExport(path string) (map[string]*gallery, error) {
	if _, err := os.Stat(path); path == "" || os.IsNotExist(err) {
		return nil, nil
	}
	failure := errors.New("无法读取 EhViewer 导出库，请检查文件权限、格式和完整性。")
	db, err := openImmutable(path)
	if err != nil {
		return nil, failure
	}
	defer db.Close()
	var check string
	if db.QueryRow("PRAGMA quick_check").Scan(&check) != nil || check != "ok" {
		return nil, failure
	}
	rows, err := db.Query(`SELECT GID,TOKEN,coalesce(TITLE,''),TITLE_JPN,CATEGORY,SIMPLE_LANGUAGE FROM DOWNLOADS`)
	if err != nil {
		return nil, failure
	}
	defer rows.Close()
	categories := map[int64]string{1: "Doujinshi", 2: "Manga", 3: "Artist CG", 4: "Game CG", 5: "Western", 6: "Non-H", 7: "Image Set", 8: "Cosplay", 9: "Asian Porn", 10: "Misc"}
	data := make(map[string]*gallery)
	for rows.Next() {
		var gid string
		var category sql.NullInt64
		g := new(gallery)
		if rows.Scan(&gid, &g.token, &g.title, &g.japanese, &category, &g.language) != nil {
			return nil, failure
		}
		g.category = categories[category.Int64]
		data["ehv:"+gid] = g
	}
	if rows.Err() != nil {
		return nil, failure
	}

	tags, err := db.Query(`SELECT GID,ARTIST,COSPLAYER,CHARACTER,[GROUP],LANGUAGE,PARODY,FEMALE,MALE,MISC,MIXED,OTHER FROM Gallery_Tags`)
	if err != nil {
		return nil, failure
	}
	defer tags.Close()
	for tags.Next() {
		var gid string
		var v [11]sql.NullString
		if tags.Scan(&gid, &v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7], &v[8], &v[9], &v[10]) != nil {
			return nil, failure
		}
		g := data["ehv:"+gid]
		if g == nil {
			continue
		}
		// Preserve the legacy tag order because it determines ComicInfo bytes.
		for i, ns := range []string{"artist", "cosplayer", "character", "group", "language", "parody", "tag", "tag", "tag", "tag", "tag"} {
			names := []string{v[i].String}
			if ns == "tag" {
				names = strings.Split(v[i].String, ",")
			}
			for _, name := range names {
				if name = strings.TrimSpace(name); name != "" {
					g.tags = append(g.tags, TagKey{ns, name})
				}
			}
		}
	}
	if tags.Err() != nil {
		return nil, failure
	}
	return data, nil
}
