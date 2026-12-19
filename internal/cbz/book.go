// Package cbz builds and verifies the legacy organizer's CBZ metadata.
// All operations are read-only. Callers retain ownership of the database.
package cbz

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Reader can be a *sql.DB or the scan/pack transaction (*sql.Tx).
type Reader interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

type Book struct {
	SeriesCount                         int
	GID, Status, SourcePath, PackedPath string
	Candidates                          []string // slash-separated, normal then GID fallback. Empty if ungrouped.
	ComicInfo                           []byte
}

type metadata struct {
	series, number                                                 string
	special                                                        bool
	title, folder, subtitle, notes, category, language, token, url string
	groups                                                         map[string][]string
	namespaces                                                     []string
}

func Load(db Reader, gid string) (Book, error) {
	return TagIndex(nil).Load(db, gid)
}

// RecoveredSubtitleKey identifies the subtitle that was used to compose a
// recovered special's Title. A literal title in a legacy library has no key.
func RecoveredSubtitleKey(gid string) string { return "desktop.recovered_subtitle:" + gid }

// A batch can read the unindexed legacy tags table in insertion order once.
// Callers must discard the index if the database changes outside the packer.
type TagIndex map[string][]tag
type tag struct{ namespace, name, display string }

func (tags TagIndex) Load(db Reader, gid string) (Book, error) {
	var book Book
	var m metadata
	err := db.QueryRow(`SELECT gid, status, coalesce(source_path,''), coalesce(packed_path,''),
      coalesce(nullif(final_title,''),title,''), coalesce(target_folder,''), coalesce(sub_title,''),
      coalesce(notes,''), coalesce(category,''), coalesce(language,''), coalesce(token,''), coalesce(url,'')
      FROM manga WHERE gid=?`, gid).Scan(&book.GID, &book.Status, &book.SourcePath, &book.PackedPath, &m.title,
		&m.folder, &m.subtitle, &m.notes, &m.category, &m.language, &m.token, &m.url)
	if err != nil {
		return Book{}, err
	}
	if err := m.readSeries(db, &book); err != nil {
		return Book{}, err
	}
	if m.special && m.subtitle == "" && strings.HasPrefix(m.title, join(m.series, m.number)+" ") {
		var recovered string
		err := db.QueryRow("SELECT value FROM config WHERE key=?", RecoveredSubtitleKey(gid)).Scan(&recovered)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Book{}, err
		}
		if recovered != "" && m.title == join(m.series, m.number, recovered) {
			m.title = recovered
		}
	}
	m.language = languageCode(m.language)
	if tags == nil {
		tags, err = readTags(db, " WHERE t.manga_gid=?", gid)
		if err != nil {
			return Book{}, err
		}
	}
	m.applyTags(tags[gid])
	folder := sanitize(m.folder)
	if folder != "" && m.folder != "_unknown" {
		stem := cmp.Or(m.title, gid)
		if book.SeriesCount > 0 {
			folder += "/" + sanitize(m.series)
			if m.special {
				stem = join(m.number, cmp.Or(m.subtitle, stem))
			} else {
				stem = cmp.Or(m.number, stem)
			}
		}
		base := folder + "/" + sanitize(stem)
		book.Candidates = []string{base + ".cbz", base + GIDSuffix(gid) + ".cbz"}
	}
	book.ComicInfo = m.comicInfo(gid, book.SeriesCount > 0)
	return book, nil
}

func GIDSuffix(gid string) string { return " [" + sanitize(gid) + "]" }

var illegal = regexp.MustCompile(`[/\\:*?"<>]`)

func sanitize(name string) string {
	name = strings.ReplaceAll(illegal.ReplaceAllString(name, "_"), "|", "・")
	return strings.TrimRightFunc(strings.TrimSpace(name), func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
}

var icons = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)

func ReadTagIndex(db Reader) (TagIndex, error) {
	return readTags(db, "")
}

func readTags(db Reader, filter string, args ...any) (TagIndex, error) {
	rows, err := db.Query(`SELECT t.manga_gid,d.namespace,d.name,coalesce(d.display_name,'') FROM tags t
 JOIN tag_definitions d ON d.id=t.tag_def_id`+filter+" ORDER BY t.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := make(TagIndex)
	for rows.Next() {
		var gid string
		var t tag
		if err := rows.Scan(&gid, &t.namespace, &t.name, &t.display); err != nil {
			return nil, err
		}
		tags[gid] = append(tags[gid], t)
	}
	return tags, rows.Err()
}

func (m *metadata) applyTags(tags []tag) {
	m.groups = make(map[string][]string)
	for _, t := range tags {
		ns, name, display := t.namespace, t.name, t.display
		if _, ok := m.groups[ns]; !ok {
			m.namespaces = append(m.namespaces, ns)
		}
		if ns == "language" && m.language == "" {
			m.language = languageNames[strings.ToLower(name)]
		}
		m.groups[ns] = append(m.groups[ns], FormatTag(ns, name, display))
	}
}

// FormatTag returns the text written to ComicInfo for a single tag.
func FormatTag(ns, name, display string) string {
	value := ns + ":" + name
	display = strings.Join(strings.Fields(icons.ReplaceAllString(display, "")), " ")
	if display != "" && display != name {
		return display + "(" + value + ")"
	}
	return value
}

func (m metadata) tags(namespaces ...string) string {
	var values []string
	for _, ns := range namespaces {
		values = append(values, m.groups[ns]...)
	}
	return strings.Join(values, ", ")
}

// ElementTree escapes only these characters in text nodes. Go's encoding/xml
// would also replace quotes and line breaks, invalidating existing archives.
var escape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func (m metadata) comicInfo(gid string, member bool) []byte {
	var xml strings.Builder
	xml.WriteString("<?xml version='1.0' encoding='utf-8'?>\n<ComicInfo>")
	add := func(key, value string) {
		if value != "" {
			xml.WriteString("\n  <" + key + ">" + escape.Replace(value) + "</" + key + ">")
		}
	}
	if member {
		subtitle := m.subtitle
		if m.special {
			subtitle = cmp.Or(subtitle, m.title)
		}
		add("Title", join(m.series, m.number, subtitle))
		add("Series", m.series)
		if m.special {
			add("Format", "Special")
		}
		add("Number", m.number)
		if m.number == "" && !m.special {
			add("Volume", "1")
		}
	} else {
		add("Title", m.title)
		add("Series", m.title)
		add("Volume", "1")
	}
	add("SubTitle", m.subtitle)
	add("Writer", m.tags("artist", "cosplayer"))
	add("Characters", m.tags("character"))
	add("Teams", m.tags("group"))
	add("Coser", m.tags("cosplayer"))
	for _, genre := range []string{"Manga", "Doujinshi", "Game CG", "Cosplay", "Artist CG", "Non-H", "Misc", "Western"} {
		if strings.EqualFold(genre, m.category) {
			add("Genre", genre)
			break
		}
	}
	add("Tags", m.tags(m.namespaces...))
	add("LanguageISO", m.language)
	if m.url == "" && m.token != "" && strings.HasPrefix(gid, "ehv:") {
		m.url = "https://exhentai.org/g/" + strings.TrimPrefix(gid, "ehv:") + "/" + m.token
	}
	add("Web", m.url)
	add("Notes", m.notes)
	add("Gid", gid)
	xml.WriteString("\n</ComicInfo>")
	return []byte(xml.String())
}

func join(parts ...string) string {
	var nonempty []string
	for _, part := range parts {
		if part != "" {
			nonempty = append(nonempty, part)
		}
	}
	return strings.Join(nonempty, " ")
}

func (m *metadata) readSeries(db Reader, b *Book) error {
	err := db.QueryRow(`SELECT s.name, coalesce(ms.chapter,''), count(*) OVER ()
      FROM manga_series ms JOIN series s ON s.id=ms.series_id
      WHERE ms.manga_gid=? ORDER BY ms.sort_order,ms.series_id LIMIT 1`, b.GID).Scan(&m.series, &m.number, &b.SeriesCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// The read-only legacy schema may predate is_special. Do not migrate it.
	var hasSpecial bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('manga') WHERE lower(name)='is_special')").Scan(&hasSpecial); err != nil {
		return err
	}
	if hasSpecial {
		if err := db.QueryRow("SELECT is_special FROM manga WHERE gid=?", b.GID).Scan(&m.special); err != nil {
			return err
		}
	}
	m.number = ChapterLabel(m.number, m.special)
	return nil
}

var numbers = regexp.MustCompile(`^\p{Nd}+(\.\p{Nd}+)?(-\p{Nd}+(\.\p{Nd}+)?)?$`)
var zeroFraction = regexp.MustCompile(`\.0+(-|$)`)

// ASCIIDigits maps Unicode decimal digits to ASCII, preserving all other text.
func ASCIIDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if r <= '9' || !unicode.IsDigit(r) {
			return r
		}
		// Unicode Nd runs are one or more contiguous sets of ten digits.
		start := r
		for unicode.IsDigit(start - 1) {
			start--
		}
		return '0' + (r-start)%10
	}, text)
}

// ChapterLabel formats chapter ranges and numbered specials for display and packing.
func ChapterLabel(chapter string, special bool) string {
	chapter = strings.TrimSpace(chapter)
	if numbers.MatchString(chapter) {
		chapter = zeroFraction.ReplaceAllString(chapter, "$1")
	}
	if !special {
		return chapter
	}
	n, err := strconv.ParseFloat(ASCIIDigits(chapter), 64)
	if err != nil || n < 0 || math.IsInf(n, 0) || n != math.Trunc(n) {
		return ""
	}
	return fmt.Sprintf("SP%02.0f", math.Abs(n))
}

var languageNames = map[string]string{
	"chinese": "zh", "japanese": "ja", "english": "en", "korean": "ko",
	"french": "fr", "german": "de", "spanish": "es", "russian": "ru",
	"italian": "it", "portuguese": "pt", "thai": "th", "vietnamese": "vi",
	"polish": "pl", "hungarian": "hu", "dutch": "nl", "czech": "cs",
	"indonesian": "id", "arabic": "ar", "hebrew": "he", "finnish": "fi",
	"danish": "da", "norwegian": "no", "swedish": "sv", "mongolian": "mn",
	"latin": "la", "esperanto": "eo", "tagalog": "tl", "bulgarian": "bg",
	"romanian": "ro", "turkish": "tr", "greek": "el", "lithuanian": "lt",
	"latvian": "lv", "estonian": "et", "slovak": "sk", "slovenian": "sl",
	"serbian": "sr", "croatian": "hr", "ukrainian": "uk",
}

func languageCode(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if code := []rune(raw); len(code) == 2 && unicode.IsLetter(code[0]) && unicode.IsLetter(code[1]) {
		return raw
	}
	return languageNames[raw]
}
