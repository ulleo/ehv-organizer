package library

import (
	"archive/zip"
	"cmp"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/ulleo/ehv-organizer/internal/cbz"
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

func decimal(digits string) string {
	return strings.TrimLeft(cbz.ASCIIDigits(digits), "0")
}

func (j *packJob) writeArchive(out io.Writer, prior archivePath) error {
	z := zip.NewWriter(out)
	xml, err := z.Create("ComicInfo.xml")
	if err != nil {
		return err
	}
	if _, err := xml.Write(j.book.ComicInfo); err != nil {
		return err
	}
	if err := j.writePayload(z, prior); err != nil {
		return err
	}
	if j.result.Pages == 0 {
		return errors.New("源目录没有可打包的文件，且没有可重建的 CBZ 内容")
	}
	return z.Close()
}

func (j *packJob) writePayload(z *zip.Writer, prior archivePath) error {
	book, result := j.book, &j.result
	files, err := sourceFiles(book.SourcePath, result, j.meter)
	if err != nil {
		return err
	}
	// Sidecars alone must never displace the only copy of the pages.
	if j.requirePages && !slices.ContainsFunc(files, cbz.ImageName) {
		return errors.New("源目录没有图片，当前书库也未找到可确认归属的 CBZ，请核对原书库或完整副本。")
	}
	if prior.info != nil && !slices.ContainsFunc(files, cbz.ImageName) {
		f, previous, err := prior.openOwned(book.GID, prior.rel == book.PackedPath)
		if err != nil {
			return err
		}
		defer f.Close()
		if len(files) == 0 {
			return j.rebuildArchive(z, previous)
		}
		for _, entry := range previous.File {
			if !entry.FileInfo().IsDir() && cbz.ImageName(entry.Name) {
				result.Skipped = append(result.Skipped, "源目录未找到图片，已沿用旧 CBZ 内容")
				return j.rebuildArchive(z, previous)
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
		_, err = io.Copy(io.MultiWriter(page, j.payload.Entry(name)), f)
		f.Close()
		if err != nil {
			return err
		}
		result.Pages++
	}
	return nil
}

func (j *packJob) rebuildArchive(z *zip.Writer, previous *zip.Reader) error {
	j.result.Rebuild = true
	if meter := j.meter; meter != nil {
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
		if entry.Mode().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() {
			return errors.New("CBZ 包含非普通文件条目")
		}
		if err := cbz.CopyVerifiedEntry(io.MultiWriter(page, j.payload.Entry(entry.Name)), entry); err != nil {
			return err
		}
		j.result.Pages++
	}
	return nil
}

func sourceFiles(path string, result *PackResult, meter *archiveMeter) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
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

	return files, nil
}
