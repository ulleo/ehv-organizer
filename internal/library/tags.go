package library

import (
	"database/sql"
	"errors"
)

type TagDefinition struct {
	TagKey
	ID          int     `json:"id"`
	DisplayName *string `json:"display_name"`
	Source      string  `json:"source"`
}

func (s *Service) TagDefinitions(namespace string) ([]TagDefinition, error) {
	return readSnapshot(s, func(db sqliteReader) ([]TagDefinition, error) {
		return readTagDefinitions(db, namespace)
	})
}

func readTagDefinitions(db sqliteReader, namespace string) ([]TagDefinition, error) {
	rows, err := db.Query(`SELECT id,namespace,name,display_name,source FROM tag_definitions
        WHERE ?1='' OR namespace=?1 ORDER BY namespace,name`, namespace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	definitions := []TagDefinition{}
	for rows.Next() {
		var d TagDefinition
		if err := rows.Scan(&d.ID, &d.Namespace, &d.Name, &d.DisplayName, &d.Source); err != nil {
			return nil, err
		}
		definitions = append(definitions, d)
	}
	return definitions, rows.Err()
}

func (s *Service) TagNamespaces() ([]string, error) {
	return readSnapshot(s, readTagNamespaces)
}

func readTagNamespaces(db sqliteReader) ([]string, error) {
	rows, err := db.Query("SELECT DISTINCT namespace FROM tag_definitions ORDER BY namespace")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	namespaces := []string{}
	for rows.Next() {
		var ns string
		if err := rows.Scan(&ns); err != nil {
			return nil, err
		}
		namespaces = append(namespaces, ns)
	}
	return namespaces, rows.Err()
}

type TagDeletion struct {
	Status string `json:"status"`
}

func (s *Service) DeleteTagDefinition(id int) (TagDeletion, error) {
	result := TagDeletion{Status: "not_found"}
	err := Write(s, func(tx *sql.Tx, _ Paths) error {
		// Referenced and missing definitions share the legacy response.
		deleted, err := tx.Exec(`DELETE FROM tag_definitions WHERE id=?1
            AND NOT EXISTS(SELECT 1 FROM tags WHERE tag_def_id=?1)`, id)
		if err != nil {
			return err
		}
		count, err := deleted.RowsAffected()
		if count > 0 {
			result.Status = "ok"
		}
		return err
	})
	return result, err
}

type TagSuggestion struct {
	TagKey
	DisplayName *string `json:"display_name"`
	Usage       int     `json:"usage"`
}

func (s *Service) SearchTags(query, namespace string, limit int) ([]TagSuggestion, error) {
	if query == "" || limit < 1 || limit > 50 {
		return nil, errors.New("请输入标签名称，候选数须在 1 至 50 之间。")
	}
	return readSnapshot(s, func(db sqliteReader) ([]TagSuggestion, error) {
		return readTagSuggestions(db, query, namespace, limit)
	})
}

func readTagSuggestions(db sqliteReader, query, namespace string, limit int) ([]TagSuggestion, error) {
	// instr treats %, _ and backslashes literally. Preserve insertion order on ties.
	rows, err := db.Query(`SELECT d.namespace,d.name,d.display_name,count(t.id) AS usage
        FROM tag_definitions d LEFT JOIN tags t ON t.tag_def_id=d.id
        WHERE (?2='' OR d.namespace=?2)
            AND (instr(lower(d.name),lower(?1)) OR instr(lower(d.display_name),lower(?1)))
        GROUP BY d.id
        ORDER BY CASE WHEN instr(lower(d.name),lower(?1))=1 THEN 0
                      WHEN instr(lower(d.display_name),lower(?1))=1 THEN 1 ELSE 2 END,
                 usage DESC,lower(d.name),d.id LIMIT ?3`, query, namespace, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	suggestions := []TagSuggestion{}
	for rows.Next() {
		var d TagSuggestion
		if err := rows.Scan(&d.Namespace, &d.Name, &d.DisplayName, &d.Usage); err != nil {
			return nil, err
		}
		suggestions = append(suggestions, d)
	}
	return suggestions, rows.Err()
}
