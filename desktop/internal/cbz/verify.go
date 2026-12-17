package cbz

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/ulleo/ehv-organizer/desktop/internal/safepath"
)

// Verify reports why a record cannot be marked packed. The caller retains
// the recorded path when changing status so a missing source can be rebuilt.
func (l *Library) Verify(b Book) error {
	missing := errors.New("CBZ 不存在")
	if b.PackedPath == "" {
		return missing
	}
	dest, err := l.Resolve(b.GID, b.PackedPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dest); err != nil {
		if os.IsNotExist(err) {
			return missing
		}
		return err
	}
	recorded := safepath.Key(slash(b.PackedPath))
	if !slices.ContainsFunc(b.Candidates, func(candidate string) bool { return safepath.Key(candidate) == recorded }) {
		return errors.New("CBZ 路径与当前整理结果不一致")
	}
	z, err := zip.OpenReader(dest)
	if err != nil {
		return fmt.Errorf("CBZ 元数据无法读取：%w", err)
	}
	defer z.Close()
	var metadata *zip.File
	payload := false
	for _, entry := range z.File {
		if strings.EqualFold(entry.Name, "ComicInfo.xml") {
			if metadata != nil {
				return errors.New("ComicInfo 元数据存在多个同名条目")
			}
			metadata = entry
		} else if entry.Mode().IsRegular() {
			payload = true
		}
	}
	if metadata == nil {
		return errors.New("ComicInfo 元数据缺失")
	}
	if !payload {
		return errors.New("CBZ 缺少元数据以外的内容")
	}
	r, err := metadata.Open()
	if err != nil {
		return fmt.Errorf("CBZ 元数据无法读取：%w", err)
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(len(b.ComicInfo))+1))
	if err != nil {
		return fmt.Errorf("CBZ 元数据无法读取：%w", err)
	}
	if !bytes.Equal(data, b.ComicInfo) {
		return errors.New("ComicInfo 与当前数据库不一致")
	}
	return nil
}
