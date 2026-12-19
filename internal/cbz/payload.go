package cbz

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"path/filepath"
	"strings"
)

func ImageName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".avif", ".jxl", ".tif", ".tiff", ".heic", ".heif", ".apng":
		return true
	}
	return false
}

// A Payload identifies the ordered files, independent of compression, ZIP
// timestamps and ComicInfo. Fixed-size name and content digests frame entries
// unambiguously, including empty files and adjacent names with common prefixes.
type Payload struct {
	entries, current hash.Hash
}

func (p *Payload) Entry(name string) io.Writer {
	if p.entries == nil {
		p.entries = sha256.New()
		p.current = sha256.New()
	} else {
		p.entries.Write(p.current.Sum(nil))
		p.current.Reset()
	}
	key := sha256.Sum256([]byte(name))
	p.entries.Write(key[:])
	return p.current
}

func (p *Payload) Fingerprint() string {
	if p.current == nil {
		return ""
	}
	p.entries.Write(p.current.Sum(nil))
	result := hex.EncodeToString(p.entries.Sum(nil))
	*p = Payload{}
	return result
}

// PayloadFingerprint checks every page and attachment while reading its bytes.
// The caller is responsible for checking ComicInfo and ownership separately.
func PayloadFingerprint(z *zip.Reader) (string, error) {
	var p Payload
	image, err := verifyPayload(z, &p)
	if err != nil {
		return "", err
	}
	if !image {
		return "", errors.New("CBZ 中没有图片")
	}
	return p.Fingerprint(), nil
}

// Legacy archives may contain directories. Only regular files contribute to
// the fingerprint, in the same order in which a rebuild copies them.
func verifyPayload(z *zip.Reader, p *Payload) (bool, error) {
	image := false
	for _, e := range z.File {
		if strings.EqualFold(e.Name, "ComicInfo.xml") || e.Mode().IsDir() {
			continue
		}
		if !e.Mode().IsRegular() {
			return false, errors.New("CBZ 包含非普通文件条目")
		}
		image = image || ImageName(e.Name)
		out := io.Discard
		if p != nil {
			out = p.Entry(e.Name)
		}
		if err := CopyVerifiedEntry(out, e); err != nil {
			return false, err
		}
	}
	return image, nil
}
