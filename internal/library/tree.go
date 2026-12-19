package library

import (
	"cmp"
	"slices"
	"strings"
)

// A nonempty GID identifies a leaf. Empty directories have neither a GID nor a status.
type TreeNode struct {
	SeriesID     int  `json:"series_id,omitempty"`
	IsSpecial    bool `json:"is_special,omitempty"`
	chapterOrder float64
	numbered     bool
	Name         string      `json:"name"`
	SearchTitles []string    `json:"search_titles,omitempty"`
	SearchTags   []string    `json:"search_tags,omitempty"`
	Status       string      `json:"status"`
	GID          string      `json:"gid,omitempty"`
	Ambiguous    bool        `json:"ambiguous,omitempty"`
	Children     []*TreeNode `json:"children,omitempty"`
}

func (n *TreeNode) add(child *TreeNode) {
	n.Children = append(n.Children, child)
	if statusPriority(child.Status) > statusPriority(n.Status) {
		n.Status = child.Status
	}
}

func statusPriority(status string) int {
	switch status {
	case "error":
		return 4
	case "pending":
		return 3
	case "organized":
		return 2
	case "packed":
		return 1
	}
	return 0
}

// The old tree falls back to tag names only if the saved folder is empty.
func authorFolder(tags []Tag) string {
	var artists, cosplayers []string
	var group string
	for _, t := range tags {
		switch t.Namespace {
		case "artist":
			artists = append(artists, t.Name)
		case "cosplayer":
			cosplayers = append(cosplayers, t.Name)
		case "group":
			if group == "" {
				group = t.Name
			}
		}
	}
	if len(artists) == 1 {
		return artists[0]
	}
	if len(artists) == 0 && len(cosplayers) == 1 {
		return cosplayers[0]
	}
	if group != "" {
		return group
	}
	if len(artists) > 1 || len(cosplayers) > 1 {
		return "多作者"
	}
	return "_unknown"
}

type treeTags struct {
	authors []Tag
	names   []string
}

func readTreeTags(db sqliteReader) (map[string]treeTags, error) {
	rows, err := db.Query(`SELECT t.manga_gid,d.namespace,d.name,coalesce(d.display_name,'')
       FROM tags t JOIN tag_definitions d ON d.id=t.tag_def_id ORDER BY t.id`)
	if err != nil {
		return nil, unsupported
	}
	defer rows.Close()
	tags := make(map[string]treeTags)
	for rows.Next() {
		var gid string
		var tag Tag
		if err := rows.Scan(&gid, &tag.Namespace, &tag.Name, &tag.DisplayName); err != nil {
			return nil, unsupported
		}
		entry := tags[gid]
		if slices.Contains(folderNamespaces, tag.Namespace) {
			entry.authors = append(entry.authors, tag)
		}
		for _, value := range []string{tag.Name, tag.DisplayName} {
			if name := tagSearchText(value); name != "" && !slices.Contains(entry.names, name) {
				entry.names = append(entry.names, name)
			}
		}
		tags[gid] = entry
	}
	if rows.Err() != nil {
		return nil, unreadable
	}
	return tags, nil
}

func (s *Service) Tree() ([]*TreeNode, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.openView()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	tags, err := readTreeTags(db)
	if err != nil {
		return nil, err
	}
	memberships, fallback, err := readTreeSeries(db)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT gid,title,coalesce(title_japanese,''),coalesce(final_title,''),coalesce(sub_title,''),
        status,coalesce(target_folder,''), ` + specialColumn(db) + ` FROM manga ORDER BY rowid`)
	if err != nil {
		return nil, unsupported
	}
	defer rows.Close()

	pending := &TreeNode{Name: "待整理"}
	folders := map[string]*TreeNode{}
	folderFor := func(name string) *TreeNode {
		if folders[name] == nil {
			folders[name] = &TreeNode{Name: name}
		}
		return folders[name]
	}
	type seriesKey struct {
		folder string
		id     int
	}
	series := map[seriesKey]*TreeNode{}
	for rows.Next() {
		var node TreeNode
		var title, japanese, final, subtitle, folder string
		var special bool
		if err := rows.Scan(&node.GID, &title, &japanese, &final, &subtitle, &node.Status, &folder, &special); err != nil {
			return nil, unsupported
		}
		node.Name = cmp.Or(final, title)
		node.SearchTags = tags[node.GID].names
		// Series labels can replace the display name, so collect other titles after formatting each leaf.
		addLeaf := func(parent, leaf *TreeNode) {
			for _, value := range []string{title, japanese, final, subtitle} {
				if value != "" && value != leaf.Name && !slices.Contains(leaf.SearchTitles, value) {
					leaf.SearchTitles = append(leaf.SearchTitles, value)
				}
			}
			parent.add(leaf)
		}
		if node.Status == "pending" {
			addLeaf(pending, &node)
			continue
		}
		authors := tags[node.GID].authors
		node.Ambiguous = len(authors) > 1 && folder != "" && folder != "_unknown" && folder != "多作者"
		if folder == "" {
			folder = authorFolder(authors)
		}
		dir := folderFor(folder)
		if folder == "_unknown" || len(memberships[node.GID]) == 0 {
			addLeaf(dir, &node)
			continue
		}
		for _, member := range memberships[node.GID] {
			key := seriesKey{folder, member.id}
			if series[key] == nil {
				series[key] = &TreeNode{Name: member.name, SeriesID: member.id}
			}
			addLeaf(series[key], member.leaf(node, subtitle, special))
		}
	}
	if rows.Err() != nil {
		return nil, unreadable
	}
	for key, dir := range series {
		delete(fallback, key.id)
		slices.SortStableFunc(dir.Children, compareChapter)
		folders[key.folder].add(dir)
	}
	// Keep an entry for empty series and those with only pending or ungrouped members.
	// Leave the books in their own folders so directory actions never include them here.
	for _, saved := range fallback {
		folderFor(saved.folder).add(&TreeNode{SeriesID: saved.id, Name: saved.name})
	}

	result := []*TreeNode{pending}
	for _, name := range []string{"_unknown", "多作者"} {
		if f := folders[name]; f != nil {
			result = append(result, f)
			delete(folders, name)
		}
	}
	start := len(result)
	for _, dir := range folders {
		result = append(result, dir)
	}
	slices.SortFunc(result[start:], func(a, b *TreeNode) int { return cmp.Compare(a.Name, b.Name) })
	for _, dir := range result {
		slices.SortStableFunc(dir.Children, func(a, b *TreeNode) int {
			if (a.GID == "") != (b.GID == "") {
				if a.GID == "" {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.SeriesID, b.SeriesID))
		})
	}
	return result, nil
}
