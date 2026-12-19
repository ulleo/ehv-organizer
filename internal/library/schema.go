package library

import (
	"fmt"
	"slices"
	"strings"
)

// Keep the legacy table and column names so a working copy can be inspected
// with the existing tooling. The EHV1 file header distinguishes desktop copies.
const schema = `
BEGIN;
CREATE TABLE manga (
    gid VARCHAR(64) NOT NULL PRIMARY KEY, token VARCHAR(128),
    title VARCHAR(512) NOT NULL, title_japanese VARCHAR(512),
    final_title VARCHAR(512), sub_title VARCHAR(512), target_folder VARCHAR(256),
    url VARCHAR(1024), source_path VARCHAR(1024) NOT NULL,
    category VARCHAR(128), language VARCHAR(64), status VARCHAR(32) NOT NULL,
    packed_path VARCHAR(1024), notes TEXT,
    is_special BOOLEAN NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL
);
CREATE TABLE series (
    id INTEGER NOT NULL PRIMARY KEY, name VARCHAR(256) NOT NULL,
    description TEXT, target_folder VARCHAR(256), created_at DATETIME NOT NULL
);
CREATE TABLE manga_series (
    manga_gid VARCHAR(64) NOT NULL REFERENCES manga(gid),
    series_id INTEGER NOT NULL REFERENCES series(id),
    chapter VARCHAR(32), sort_order INTEGER,
    PRIMARY KEY (manga_gid, series_id)
);
CREATE TABLE tag_definitions (
    id INTEGER NOT NULL PRIMARY KEY, namespace VARCHAR(64) NOT NULL, name VARCHAR(128) NOT NULL,
    display_name VARCHAR(256), source VARCHAR(32) NOT NULL,
    created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL,
    CONSTRAINT uq_tag_namespace_name UNIQUE(namespace, name)
);
CREATE TABLE tags (
    id INTEGER NOT NULL PRIMARY KEY, manga_gid VARCHAR(64) NOT NULL REFERENCES manga(gid),
    tag_def_id INTEGER NOT NULL REFERENCES tag_definitions(id), origin VARCHAR(16), created_at DATETIME NOT NULL
);
CREATE TABLE config (key VARCHAR(256) NOT NULL PRIMARY KEY, value TEXT, updated_at DATETIME NOT NULL);
PRAGMA application_id = 0x45485631;
COMMIT;`

// series is rebuilt during import. Reject unknown shapes instead of silently
// losing fields, and allow exactly the historical omission of manga.is_special.
func checkSchema(db sqliteReader, legacy bool) error {
	for table, required := range map[string]string{
		"manga":           "gid token title title_japanese final_title sub_title target_folder url source_path category language status packed_path notes created_at updated_at",
		"manga_series":    "manga_gid series_id chapter sort_order",
		"series":          "id name description target_folder created_at",
		"tag_definitions": "id namespace name display_name source created_at updated_at",
		"tags":            "id manga_gid tag_def_id origin created_at",
		"config":          "key value updated_at",
	} {
		var names string
		err := db.QueryRow("SELECT group_concat(name,' ') FROM pragma_table_xinfo(?)", table).Scan(&names)
		columns := strings.Fields(names)
		if table == "manga" && (!legacy || slices.Contains(columns, "is_special")) {
			required += " is_special"
		}
		if err != nil || len(columns) != len(strings.Fields(required)) {
			return fmt.Errorf("不支持的整理库结构，请检查 %s 表。", table)
		}
		for _, col := range strings.Fields(required) {
			if !slices.Contains(columns, col) {
				return fmt.Errorf("不支持的整理库结构，缺少 %s.%s。", table, col)
			}
		}
	}
	return nil
}
