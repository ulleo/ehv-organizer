package library

import (
	"archive/zip"
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
)

// Compare alternating text and decimal runs as in the original packer.
// Comparing significant lengths first avoids integer overflow.
func natural(a, b string) int {
	for {
		i, j := strings.IndexFunc(a, unicode.IsDigit), strings.IndexFunc(b, unicode.IsDigit)
		if i < 0 {
			i = len(a)
		}
		if j < 0 {
			j = len(b)
		}
		if c := cmp.Compare(a[:i], b[:j]); c != 0 {
			return c
		}
		a, b = a[i:], b[j:]
		if a == "" || b == "" {
			return cmp.Compare(a, b)
		}
		x, y := strings.TrimLeftFunc(a, unicode.IsDigit), strings.TrimLeftFunc(b, unicode.IsDigit)
		m, n := decimal(a[:len(a)-len(x)]), decimal(b[:len(b)-len(y)])
		if c := cmp.Or(cmp.Compare(len(m), len(n)), cmp.Compare(m, n)); c != 0 {
			return c
		}
		a, b = x, y
	}
}

// Unicode Nd runs are one or more contiguous sets of ten digits.
func decimal(digits string) string {
	return strings.TrimLeft(strings.Map(func(r rune) rune {
		if r <= '9' {
			return r
		}
		start := r
		for unicode.IsDigit(start - 1) {
			start--
		}
		return '0' + (r-start)%10
	}, digits), "0")
}

func imageName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".avif", ".jxl", ".tif", ".tiff", ".heic", ".heif", ".apng":
		return true
	}
	return false
}

func writeArchive(out io.Writer, book cbz.Book, prior archivePath, result *PackResult, requirePages bool, meter *archiveMeter) error {
	z := zip.NewWriter(out)
	xml, err := z.Create("ComicInfo.xml")
	if err != nil {
		return err
	}
	if _, err := xml.Write(book.ComicInfo); err != nil {
		return err
	}
	if err := writePayload(z, book, prior, result, requirePages, meter); err != nil {
		return err
	}
	if result.Pages == 0 {
		return errors.New("源目录没有可打包的文件，且没有可重建的 CBZ 内容")
	}
	return z.Close()
}

func writePayload(z *zip.Writer, book cbz.Book, prior archivePath, result *PackResult, requirePages bool, meter *archiveMeter) error {
	entries, err := os.ReadDir(book.SourcePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	slices.SortStableFunc(entries, func(a, b os.DirEntry) int { return natural(a.Name(), b.Name()) })
	var files []string
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case strings.HasPrefix(name, "."):
			continue
		case entry.IsDir():
			result.Skipped = append(result.Skipped, "子目录跳过："+name+"/")
		case strings.EqualFold(name, "ComicInfo.xml"):
			result.Skipped = append(result.Skipped, "保留元数据文件跳过："+name)
		case entry.Type().IsRegular():
			files = append(files, name)
			if meter != nil {
				if info, err := entry.Info(); err == nil {
					meter.size += info.Size()
				}
			}
		}
	}

	// Sidecars alone must never displace the only copy of the pages.
	if requirePages && !slices.ContainsFunc(files, imageName) {
		return errors.New("源目录没有图片，当前书库也未找到可确认归属的 CBZ，请核对原书库或完整副本。")
	}
	if prior.info != nil && !slices.ContainsFunc(files, imageName) {
		f, previous, err := prior.openOwned(book.GID, prior.rel == book.PackedPath)
		if err != nil {
			return err
		}
		defer f.Close()
		if len(files) == 0 {
			return rebuildArchive(z, previous, result, meter)
		}
		for _, entry := range previous.File {
			if !entry.FileInfo().IsDir() && imageName(entry.Name) {
				result.Skipped = append(result.Skipped, "源目录未找到图片，已沿用旧 CBZ 内容")
				return rebuildArchive(z, previous, result, meter)
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	source, err := os.OpenRoot(book.SourcePath)
	if err != nil {
		return err
	}
	defer source.Close()
	for _, name := range files {
		page, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		f, err := source.Open(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(page, f)
		f.Close()
		if err != nil {
			return err
		}
		result.Pages++
	}
	return nil
}

func rebuildArchive(z *zip.Writer, previous *zip.Reader, result *PackResult, meter *archiveMeter) error {
	result.Rebuild = true
	if meter != nil {
		// Sidecars from the download directory are ignored when rebuilding.
		meter.size = 0
		for _, entry := range previous.File {
			if !strings.EqualFold(entry.Name, "ComicInfo.xml") {
				meter.size += int64(entry.UncompressedSize64)
			}
		}
	}
	for _, entry := range previous.File {
		if strings.EqualFold(entry.Name, "ComicInfo.xml") {
			continue
		}
		page, err := z.CreateHeader(&zip.FileHeader{Name: entry.Name, Method: zip.Store})
		if err != nil {
			return err
		}
		if err := cbz.CopyVerifiedEntry(page, entry); err != nil {
			return err
		}
		if !entry.FileInfo().IsDir() {
			result.Pages++
		}
	}
	return nil
}
