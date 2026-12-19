package library

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ulleo/ehv-organizer/internal/safepath"
	"github.com/ulleo/ehv-organizer/internal/tasks"
)

type targetCandidate struct {
	archivePath
	gid     string
	problem error
}

type targetInventory struct {
	files      []targetCandidate
	gaps       []string
	paths, ids map[string]int
}

// Count every readable Gid before claiming any candidate. Even an archive
// rejected for duplicate descriptions or a bad page can conflict with another.
func inventoryTarget(root string, report tasks.Report) (targetInventory, error) {
	inv := targetInventory{paths: make(map[string]int), ids: make(map[string]int)}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			inv.gaps = append(inv.gaps, fmt.Sprintf("%s 未核验：%v", path, err))
			return nil
		}
		if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 || path == root && !entry.IsDir() {
			inv.gaps = append(inv.gaps, path+" 未核验：非普通目录或链接，已跳过")
			return nil
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".cbz") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		report(len(inv.files)+1, 0, "正在盘点 "+rel)
		c := targetCandidate{archivePath: archivePath{rel: rel, dest: path}}
		inv.paths[safepath.Key(rel)]++
		c.info, c.problem = entry.Info()
		if c.problem == nil {
			var ids []string
			ids, c.problem = c.inspect()
			for _, id := range ids {
				inv.ids[strings.TrimSpace(id)]++
			}
			if c.problem == nil {
				c.gid = ids[0]
			}
		}
		if errors.Is(c.problem, fs.ErrPermission) || errors.Is(c.problem, fs.ErrNotExist) {
			inv.gaps = append(inv.gaps, fmt.Sprintf("%s 未核验：%v", path, c.problem))
		} else {
			inv.files = append(inv.files, c)
		}
		return nil
	})
	for i := range inv.files {
		c := &inv.files[i]
		if c.problem == nil {
			switch {
			case inv.paths[safepath.Key(c.rel)] > 1:
				c.problem = errors.New("书库路径冲突，请核对文件名大小写或别名")
			case inv.ids[c.gid] > 1:
				c.problem = fmt.Errorf("%s 对应多份 CBZ，请核对后重新扫描", c.gid)
			}
		}
	}
	return inv, err
}

func (c *targetCandidate) inspect() ([]string, error) {
	if c.info == nil || !c.info.Mode().IsRegular() {
		return nil, errors.New("CBZ 不是普通文件，已跳过链接")
	}
	actual, err := safepath.Physical(c.dest)
	if err != nil || actual != c.dest {
		return nil, errors.New("CBZ 路径存在重定向")
	}
	f, z, err := c.openArchive()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, _, err := readTargetDescription(z)
	return doc.IDs, err
}

// A rejected file can still have a matching Gid. Until a rescan settles its
// ownership, that Gid alone must not authorize replacing or deleting it.
func reviewKey(dest string) string {
	return "desktop.archive_review:" + safepath.Key(dest)
}

func protectCandidate(tx *sql.Tx, dest string) error {
	_, err := tx.Exec(`INSERT INTO config(key,value,updated_at) VALUES(?,'1',?) ON CONFLICT(key) DO NOTHING`, reviewKey(dest), timestamp())
	return err
}

func clearReview(tx *sql.Tx, dest string) (int64, error) {
	result, err := tx.Exec("DELETE FROM config WHERE key=?", reviewKey(dest))
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func checkCandidate(db sqliteReader, path archivePath) error {
	if path.info == nil {
		return nil
	}
	return checkReview(db, path.dest)
}

func reviewPending(db sqliteReader, dest string) (bool, error) {
	var blocked bool
	err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM config WHERE key=?)", reviewKey(dest)).Scan(&blocked)
	return blocked, err
}

func checkReview(db sqliteReader, dest string) error {
	blocked, err := reviewPending(db, dest)
	if err != nil {
		return err
	}
	if blocked {
		return fmt.Errorf("CBZ 归属待核对，请检查后重新扫描目标书库：%s", dest)
	}
	return nil
}

func (c targetCandidate) unchanged() bool {
	info, err := os.Lstat(c.dest)
	return err == nil && sameVersion(c.info, info) && singleLink(c.dest, info)
}
