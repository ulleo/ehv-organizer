package library

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

var (
	leadingGroups  = regexp.MustCompile(`^(?:(?:\[[^]]*\]|\([^)]*\)) *)+`)
	trailingGroups = regexp.MustCompile(`(?: *\[[^]]*\])+$`)
)

func cleanTitle(d *Detail) string {
	title := cmp.Or(strings.TrimSpace(d.TitleJapanese), d.Title)
	title = strings.Join(strings.Fields(title), " ")
	title = leadingGroups.ReplaceAllString(title, "")
	title = trailingGroups.ReplaceAllString(title, "")
	return cmp.Or(title, d.Title)
}

func tagFolder(t Tag) string {
	if t.DisplayName != "" && t.DisplayName != t.Name {
		return t.DisplayName + " (" + t.Name + ")"
	}
	return t.Name
}

func suggestedFolder(d *Detail) string {
	byNamespace := map[string][]Tag{}
	count := 0
	for _, t := range d.Tags {
		switch t.Namespace {
		case "artist", "group", "cosplayer":
			byNamespace[t.Namespace] = append(byNamespace[t.Namespace], t)
			count++
		}
	}
	if count > 1 && d.TargetFolder != "" && d.TargetFolder != "_unknown" {
		return d.TargetFolder
	}
	for _, tags := range byNamespace {
		if len(tags) > 1 {
			return "多作者"
		}
	}
	for _, namespace := range []string{"artist", "group", "cosplayer"} {
		if tags := byNamespace[namespace]; len(tags) > 0 {
			return tagFolder(tags[0])
		}
	}
	return "_unknown"
}

func (s *Service) Organize(gid string) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		_, err := organize(tx, gid)
		return err
	})
}

func organize(tx *sql.Tx, gid string) (string, error) {
	d, err := readDetail(tx, gid)
	if err != nil {
		return "", err
	}
	folder := suggestedFolder(d)
	return folder, (MangaMove{TargetFolder: &folder}).apply(tx, d, true)
}

func (s *Service) MoveToTag(gid string, key TagKey) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		d, err := readDetail(tx, gid)
		if err != nil {
			return err
		}
		switch key.Namespace {
		case "artist", "group", "cosplayer":
			for _, tag := range d.Tags {
				if tag.Namespace == key.Namespace && tag.Name == key.Name {
					return (MangaMove{TargetFolder: new(tagFolder(tag))}).apply(tx, d, false)
				}
			}
		}
		return errors.New("请选择本作已有的作者、社团或角色扮演者标签。")
	})
}

type MangaMove struct {
	TargetFolder *string `json:"target_folder"`
	Category     *string `json:"category"`
	Artist       *string `json:"artist"`
	Group        *string `json:"group"`
}

func (s *Service) MoveManga(gid string, move MangaMove) error {
	return Write(s, func(tx *sql.Tx, _ Paths) error {
		d, err := readDetail(tx, gid)
		if err != nil {
			return err
		}
		return move.apply(tx, d, false)
	})
}

func (m MangaMove) apply(tx *sql.Tx, d *Detail, automatic bool) error {
	var before cbz.Book
	var err error
	if d.Status == "packed" {
		before, err = cbz.Load(tx, d.GID)
		if err != nil {
			return err
		}
	}
	edit := MangaEdit{Category: m.Category}
	if automatic {
		if d.FinalTitle == "" {
			edit.FinalTitle = new(cleanTitle(d))
		}
		if d.Status != "packed" {
			edit.Status = new("organized")
		}
	}
	if err := edit.apply(tx, d); err != nil {
		return err
	}
	// Legacy artist/group replacement explicitly makes the new tags manual
	// and discards any placement calculated from the previous tags.
	if m.Artist != nil || m.Group != nil {
		m.TargetFolder = new("")
		for _, author := range []struct {
			namespace string
			name      *string
		}{{"artist", m.Artist}, {"group", m.Group}} {
			if author.name == nil {
				continue
			}
			if _, err := tx.Exec(`DELETE FROM tags WHERE manga_gid=? AND tag_def_id IN
				(SELECT id FROM tag_definitions WHERE namespace=?)`, d.GID, author.namespace); err != nil {
				return err
			}
			if *author.name != "" {
				if err := addManualTag(tx, d.GID, TagKey{author.namespace, *author.name}); err != nil {
					return err
				}
			}
		}
	} else if m.TargetFolder != nil && strings.TrimSpace(*m.TargetFolder) == "" {
		return errors.New("请选择目标目录。")
	}
	if m.TargetFolder != nil && *m.TargetFolder != d.TargetFolder {
		if _, err := tx.Exec("UPDATE manga SET target_folder=NULLIF(?,''),updated_at=? WHERE gid=?", *m.TargetFolder, timestamp(), d.GID); err != nil {
			return err
		}
	}
	return MarkChanged(tx, before)
}

func (s *Service) StartOrganize(gids []string) (string, error) {
	if len(gids) == 0 {
		return "", errors.New("请选择要整理的漫画。")
	}
	return s.startTask("organizing", func(db *sql.DB, _ Paths, report tasks.Report) (tasks.Result, error) {
		result := tasks.Result{Total: len(gids)}
		for i, gid := range gids {
			report(i+1, len(gids), "正在整理 "+gid)
			var folder string
			err := inTransaction(db, func(tx *sql.Tx) error {
				var err error
				folder, err = organize(tx, gid)
				return err
			})
			if err != nil {
				result.Failed++
				result.Warnings = append(result.Warnings, fmt.Sprintf("%s 整理失败，%v", gid, err))
				continue
			}
			result.Success++
			if folder == "_unknown" || folder == "" {
				result.Warnings = append(result.Warnings, gid+" 未分组，无法入库。")
			}
		}
		return result, nil
	})
}
