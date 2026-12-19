package library

import (
	"database/sql"
	"errors"
	"maps"
)

// A dedicated connection with FK actions off prevents cascades when the
// series parent is rebuilt. Check all references before committing.
func upgrade(db *sql.DB, original map[string]location, originalRoot string) error {
	if _, err := db.Exec("PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var sp bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('manga') WHERE name='is_special')").Scan(&sp); err != nil {
		return err
	}
	if !sp {
		if _, err := tx.Exec("ALTER TABLE manga ADD COLUMN is_special BOOLEAN NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if err := migrateSeries(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE manga SET is_special=0,
			status=CASE status WHEN 'packed' THEN 'organized' ELSE status END,
			updated_at=strftime('%Y-%m-%d %H:%M:%f000','now')
		WHERE is_special=1 AND NOT EXISTS (SELECT 1 FROM manga_series WHERE manga_gid=manga.gid);
		PRAGMA application_id = 0x45485631;`); err != nil {
		return err
	}
	if err := rememberArchiveRoot(tx, originalRoot); err != nil {
		return err
	}
	after, err := checkLocations(tx)
	if err != nil {
		return err
	}
	if !maps.Equal(original, after) {
		return errors.New("升级后 GID 与源目录或旧 CBZ 的对应关系发生变化。")
	}
	return tx.Commit()
}

func migrateSeries(tx *sql.Tx) error {
	var needed bool
	err := tx.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM pragma_index_list('series') i
		WHERE i."unique"=1 AND (SELECT count(*) FROM pragma_index_info(i.name))=1
		AND (SELECT name FROM pragma_index_info(i.name))='name'
	)`).Scan(&needed)
	if err != nil || !needed {
		return err
	}
	rows, err := tx.Query(`SELECT sql FROM sqlite_schema
		WHERE tbl_name='series' AND type IN ('index','trigger') AND sql IS NOT NULL
		AND name NOT IN (SELECT i.name FROM pragma_index_list('series') i
			WHERE i."unique"=1 AND (SELECT count(*) FROM pragma_index_info(i.name))=1
			AND (SELECT name FROM pragma_index_info(i.name))='name')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var definitions []string
	for rows.Next() {
		var ddl string
		if err := rows.Scan(&ddl); err != nil {
			return err
		}
		definitions = append(definitions, ddl)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		CREATE TABLE series_scoped (
			id INTEGER NOT NULL PRIMARY KEY, name VARCHAR(256) NOT NULL,
			description TEXT, target_folder VARCHAR(256), created_at DATETIME NOT NULL
		);
		INSERT INTO series_scoped SELECT id,name,description,target_folder,created_at FROM series;
		DROP TABLE series;
		ALTER TABLE series_scoped RENAME TO series;`); err != nil {
		return err
	}
	for _, ddl := range definitions {
		if _, err := tx.Exec(ddl); err != nil {
			return err
		}
	}
	return nil
}
