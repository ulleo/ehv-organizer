package library

import (
	"cmp"
	"math"
	"strconv"
	"strings"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

type seriesEntry struct {
	id           int
	name, folder string
	chapter      *string
}

// Group by member so that historical series spanning folders appear once per actual folder.
func readTreeSeries(db sqliteReader) (map[string][]seriesEntry, map[int]seriesEntry, error) {
	rows, err := db.Query(`SELECT s.id,s.name,coalesce(s.target_folder,''),ms.manga_gid,ms.chapter
        FROM series s LEFT JOIN manga_series ms ON s.id=ms.series_id ORDER BY s.id,ms.rowid`)
	if err != nil {
		return nil, nil, unsupported
	}
	defer rows.Close()
	members := make(map[string][]seriesEntry)
	fallback := make(map[int]seriesEntry)
	for rows.Next() {
		var gid *string
		var entry seriesEntry
		if err := rows.Scan(&entry.id, &entry.name, &entry.folder, &gid, &entry.chapter); err != nil {
			return nil, nil, unsupported
		}
		if gid != nil {
			members[*gid] = append(members[*gid], entry)
		}
		if entry.folder != "" {
			fallback[entry.id] = entry
		}
	}
	if rows.Err() != nil {
		return nil, nil, unreadable
	}
	return members, fallback, nil
}

func (e seriesEntry) leaf(node TreeNode, subtitle string, special bool) *TreeNode {
	node.IsSpecial = special
	node.chapterOrder = -1
	if special {
		node.Name = cmp.Or(subtitle, node.Name)
	}
	if e.chapter == nil {
		return &node
	}
	chapter := *e.chapter
	start, _, _ := strings.Cut(chapter, "-")
	node.chapterOrder, _ = strconv.ParseFloat(strings.TrimSpace(start), 64)
	num, err := strconv.ParseFloat(strings.TrimSpace(chapter), 64)
	integer := err == nil && !math.IsInf(num, 0) && math.Trunc(num) == num
	if special {
		if label := cbz.ChapterLabel(chapter, true); label != "" {
			node.numbered = true
			node.Name = strings.TrimSpace(label + " " + node.Name)
		}
	} else {
		if integer && strings.Contains(chapter, ".") {
			chapter = strconv.FormatFloat(num, 'f', 0, 64)
		}
		node.Name = "Ch." + chapter
		if subtitle != "" {
			node.Name += " " + subtitle
		}
	}
	return &node
}

func compareChapter(a, b *TreeNode) int {
	if a.IsSpecial != b.IsSpecial {
		if a.IsSpecial {
			return 1
		}
		return -1
	}
	if a.numbered != b.numbered {
		if a.numbered {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.chapterOrder, b.chapterOrder)
}
