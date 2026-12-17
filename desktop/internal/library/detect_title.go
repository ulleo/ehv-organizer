package library

import (
	"regexp"
	"strings"
)

// The order matches series_detector.py. For instance, Part 2-3 is part 2,
// whereas Ch.2-3 is a range. A numeric suffix may have a subtitle.
const (
	numeral  = `(\p{Nd}+\.?\p{Nd}*)`
	interval = numeral + ` *[-~] *` + numeral
	chPrefix = `(?i)^(.+?) *(?:Ch\.?|Chapter) *`
)

var titlePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^(.+?) *(?:Another|EX|After)? *Part *` + numeral),
	regexp.MustCompile(chPrefix + interval),
	regexp.MustCompile(chPrefix + numeral),
	regexp.MustCompile(`^(.+?) *# *` + interval + `$`),
	regexp.MustCompile(`^(.+?) *# *` + numeral + `$`),
	regexp.MustCompile(`^(.+?) *([①-⑩])$`),
	regexp.MustCompile(`^(.+?)\? *` + numeral + `$`),
	regexp.MustCompile(`^(.+?) *第` + interval + `話`),
	regexp.MustCompile(`^(.+?) *第` + numeral + `話`),
	regexp.MustCompile(`(?i)^(.+?) +(I{1,3}|IV|V|VI{0,3}|IX|X)$`),
	regexp.MustCompile(`^(.+?) +` + interval),
	regexp.MustCompile(`^(.+?) +` + numeral),
	regexp.MustCompile(`^(.+?) *(前編|後編|上編|下編|中編|序章|終章|前半|後半|上|下|中)$`),
}

// Go regexps do not support lookahead. Only After excludes a following hyphen.
var extraPattern = regexp.MustCompile(`(?i)^(.+?) *(?:(番外編?|EX|Another)|(After)(?:[^-]|$))`)

var punctuation = strings.NewReplacer("？", "?", "！", "!", "～", "~", "（", "(", "）", ")")
var editions = []string{"重置版", "重制版", "Remake", "REMAKE", "Redux"}
var chapterNumbers = map[string]string{
	"I": "1", "II": "2", "III": "3", "IV": "4", "V": "5", "VI": "6", "VII": "7", "VIII": "8", "IX": "9", "X": "10",
	"①": "1", "②": "2", "③": "3", "④": "4", "⑤": "5", "⑥": "6", "⑦": "7", "⑧": "8", "⑨": "9", "⑩": "10",
}

func detectChapter(title string) (string, string) {
	title = punctuation.Replace(title)
	for _, suffix := range []string{"(Pixiv Fanbox)", "(End)"} {
		title = strings.TrimSuffix(strings.TrimSpace(title), suffix)
	}
	title = strings.Join(strings.Fields(strings.ReplaceAll(title, "_", " ")), " ")
	for _, marker := range editions {
		if name, rest, ok := strings.Cut(title, marker); ok {
			_, chapter := splitChapter(strings.TrimSpace(rest))
			return strings.TrimRight(name, ",， ") + " " + marker, chapter
		}
	}
	return splitChapter(title)
}

func splitChapter(title string) (string, string) {
	for _, pattern := range titlePatterns {
		match := pattern.FindStringSubmatch(title)
		if match == nil {
			continue
		}
		name := strings.TrimRight(match[1], ",， ")
		part := match[2]
		if len(match) == 4 {
			return name, rangeEnd(part) + "-" + rangeEnd(match[3])
		}
		if number := chapterNumbers[part]; number != "" {
			part = number
		}
		return name, part
	}
	if match := extraPattern.FindStringSubmatch(title); match != nil {
		return strings.TrimRight(match[1], ",， "), match[2] + match[3]
	}
	return title, ""
}

func rangeEnd(number string) string {
	if strings.Contains(number, ".") {
		return strings.TrimSuffix(strings.TrimRight(number, "0"), ".")
	}
	return number
}

func seriesKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), ""))
}

func sameEdition(a, b string) bool {
	a, b = seriesKey(a), seriesKey(b)
	if len(a) < len(b) {
		a, b = b, a
	}
	suffix, ok := strings.CutPrefix(a, b)
	if !ok {
		return false
	}
	for _, marker := range editions {
		if strings.Contains(suffix, strings.ToLower(marker)) {
			return false
		}
	}
	return true
}
