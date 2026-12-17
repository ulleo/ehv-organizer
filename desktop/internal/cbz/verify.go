package cbz

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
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
	if metadata.UncompressedSize64 != uint64(len(b.ComicInfo)) {
		return errors.New("ComicInfo 与当前数据库不一致")
	}
	var data bytes.Buffer
	if err := CopyVerifiedEntry(&data, metadata); err != nil {
		return fmt.Errorf("CBZ 元数据无法读取：%w", err)
	}
	if !bytes.Equal(data.Bytes(), b.ComicInfo) {
		return errors.New("ComicInfo 与当前数据库不一致")
	}
	for _, entry := range z.File {
		if entry != metadata && entry.Mode().IsRegular() {
			if err := CopyVerifiedEntry(io.Discard, entry); err != nil {
				return err
			}
		}
	}
	return nil
}

// CopyVerifiedEntry verifies the unpacked bytes as they are written.
// archive/zip treats a zero CRC as unspecified in ZIPs without a
// data descriptor, including Python's output.
func CopyVerifiedEntry(dst io.Writer, entry *zip.File) error {
	r, err := entry.Open()
	if err != nil {
		return fmt.Errorf("无法打开 CBZ 条目 %s：%w", entry.Name, err)
	}
	defer r.Close()
	if entry.CRC32 == 0 {
		h := crc32.NewIEEE()
		_, err = io.Copy(io.MultiWriter(dst, h), r)
		if err == nil && h.Sum32() != 0 {
			err = zip.ErrChecksum
		}
	} else {
		_, err = io.Copy(dst, r)
	}
	if errors.Is(err, zip.ErrChecksum) {
		return fmt.Errorf("CBZ 条目 %s 的 CRC 校验失败：%w", entry.Name, err)
	}
	if err != nil {
		return fmt.Errorf("CBZ 条目 %s 读写失败：%w", entry.Name, err)
	}
	return nil
}
