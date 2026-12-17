package library

import (
	"archive/zip"
	"cmp"
	"errors"
	"github.com/ulleo/ehv-organizer/desktop/internal/cbz"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"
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
		m, n := strings.TrimLeft(a[:len(a)-len(x)], "0"), strings.TrimLeft(b[:len(b)-len(y)], "0")
		if c := cmp.Or(cmp.Compare(len(m), len(n)), cmp.Compare(m, n)); c != 0 {
			return c
		}
		a, b = x, y
	}
}

func writeArchive(out io.Writer, book cbz.Book, result *PackResult) error {
	entries, err := os.ReadDir(book.SourcePath)
	if err != nil {
		return err
	}
	slices.SortStableFunc(entries, func(a, b os.DirEntry) int { return natural(a.Name(), b.Name()) })
	source, err := os.OpenRoot(book.SourcePath)
	if err != nil {
		return err
	}
	defer source.Close()
	z := zip.NewWriter(out)
	xml, err := z.Create("ComicInfo.xml")
	if err != nil {
		return err
	}
	if _, err := xml.Write(book.ComicInfo); err != nil {
		return err
	}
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
	}
	if result.Pages == 0 {
		return errors.New("源目录没有可打包的文件")
	}
	return z.Close()
}
