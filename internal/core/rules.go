package core

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Small pure helpers. They hold the input rules from docs/ARCHITECTURE.md and have no database access.

// MARK: Text

// A Swift String cannot hold bytes that are not Unicode: what reaches it from outside is
// repaired on the way in. validText does the same for a Go string, so nothing the database
// cannot index or compare is ever stored.
func validText(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	return strings.ToValidUTF8(text, "\uFFFD")
}

// characterCount is the length the limits are measured in: Unicode code points.
func characterCount(text string) int { return utf8.RuneCountInString(text) }

// Prefix returns the first count characters (code points) of text. It never cuts right before
// a code point that belongs to the character in front of it (a combining mark, a zero-width
// joiner, a variation selector, a Hangul vowel or final consonant), nor right after a joiner:
// it backs off to the boundary before that character instead.
func Prefix(text string, count int) string {
	if count <= 0 {
		return ""
	}
	end := 0
	for seen := 0; seen < count; seen++ {
		if end >= len(text) {
			return text
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	if end >= len(text) {
		return text
	}
	for end > 0 {
		next, _ := utf8.DecodeRuneInString(text[end:])
		before, size := utf8.DecodeLastRuneInString(text[:end])
		if !joinsBackward(next) && before != zeroWidthJoiner {
			break
		}
		end -= size
	}
	return text[:end]
}

const zeroWidthJoiner = '\u200D'

// joinsBackward reports whether a code point is drawn as part of the character before it.
func joinsBackward(r rune) bool {
	switch {
	case r == zeroWidthJoiner:
		return true
	case r >= 0xFE00 && r <= 0xFE0F, r >= 0xE0100 && r <= 0xE01EF: // variation selectors
		return true
	case r >= 0x1F3FB && r <= 0x1F3FF: // emoji skin tones
		return true
	case r >= 0x1160 && r <= 0x11FF, r >= 0xD7B0 && r <= 0xD7FF: // Hangul vowels and final consonants
		return true
	}
	return unicode.Is(unicode.M, r)
}

// trimWhitespace is text without the white space and line ends around it. The set is the one the
// Swift version trimmed with (Foundation's CharacterSet.whitespacesAndNewlines). It differs
// from what strings.TrimSpace takes away in one code point: Foundation still counts U+200B,
// the zero-width space, as a space.
func trimWhitespace(text string) string { return strings.TrimFunc(text, isSpaceOrLineEnd) }

func isSpaceOrLineEnd(r rune) bool {
	return isBlank(r) || (r >= 0x000A && r <= 0x000D) || r == 0x0085 || r == 0x2028 || r == 0x2029
}

// isBlank: a space or a tab, without the line ends (Foundation's CharacterSet.whitespaces).
func isBlank(r rune) bool {
	switch r {
	case '\t', ' ', 0x00A0, 0x1680, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200B
}

// Text validation shared by every write.

func checkNoNUL(text, field string) error {
	if strings.IndexByte(text, 0) >= 0 {
		return invalid(field + " must not contain the character U+0000.")
	}
	return nil
}

// requiredText: trimmed, not empty, within max characters.
func requiredText(text, field string, max int) (string, error) {
	if err := checkNoNUL(text, field); err != nil {
		return "", err
	}
	trimmed := trimWhitespace(validText(text))
	if trimmed == "" {
		return "", invalid(field + " must not be empty.")
	}
	if err := checkLength(trimmed, field, max); err != nil {
		return "", err
	}
	return trimmed, nil
}

// verbatimText: kept as given (not trimmed), may be empty, within max characters.
func verbatimText(text, field string, max int) (string, error) {
	if err := checkNoNUL(text, field); err != nil {
		return "", err
	}
	text = validText(text)
	if err := checkLength(text, field, max); err != nil {
		return "", err
	}
	return text, nil
}

// optionalText: trimmed, may be empty, within max characters.
func optionalText(text, field string, max int) (string, error) {
	if err := checkNoNUL(text, field); err != nil {
		return "", err
	}
	trimmed := trimWhitespace(validText(text))
	if err := checkLength(trimmed, field, max); err != nil {
		return "", err
	}
	return trimmed, nil
}

func checkLength(text, field string, max int) error {
	// Cheap bound first: a string cannot have more characters than UTF-8 bytes.
	if len(text) <= max {
		return nil
	}
	if count := characterCount(text); count > max {
		return invalid(fmt.Sprintf("%s is %d characters long; the limit is %d.", field, count, max))
	}
	return nil
}

// MARK: Tags

// normalizeTags: trimmed, empty ones dropped, duplicates removed (first wins, compared without
// case), order kept. The result is never nil.
func normalizeTags(tags []string) ([]string, error) {
	seen := map[string]bool{}
	result := []string{}
	for _, raw := range tags {
		if err := checkNoNUL(raw, "A tag"); err != nil {
			return nil, err
		}
		tag := trimWhitespace(validText(raw))
		if tag == "" {
			continue
		}
		// Tags are stored as JSON and indexed as that text. A tag that needed escaping would be
		// findable by one search path and not by the other.
		if strings.ContainsFunc(tag, func(r rune) bool { return r == '"' || r == '\\' || r < 0x20 || r == 0x7F }) {
			return nil, invalid(fmt.Sprintf("Tag \"%s\" contains a quote, a backslash or a control character. Use plain words.", Prefix(tag, 20)))
		}
		if count := characterCount(tag); count > LimitTagLength {
			return nil, invalid(fmt.Sprintf("Tag \"%s…\" is %d characters long; the limit is %d.", Prefix(tag, 20), count, LimitTagLength))
		}
		if key := strings.ToLower(tag); !seen[key] {
			seen[key] = true
			result = append(result, tag)
		}
	}
	if len(result) > LimitTagCount {
		return nil, invalid(fmt.Sprintf("A record can have at most %d tags; got %d.", LimitTagCount, len(result)))
	}
	return result, nil
}

// MARK: Record paths

// RecordPath normalizes one record path: trimmed, leading `./` and trailing `/` removed,
// repeated `/` collapsed. From the first `*`, `?` or `[` on, the path is cut back to its last
// complete folder. On Windows a backslash is a separator too and is stored as `/`.
// Returns an empty string when nothing is left.
func RecordPath(raw string) string { return hostPaths.recordPath(raw) }

// recordPaths normalizes the paths of a record: empty and duplicate entries dropped, order kept.
// The result is never nil.
func recordPaths(paths []string) ([]string, error) {
	seen := map[string]bool{}
	result := []string{}
	for _, raw := range paths {
		if err := checkNoNUL(raw, "A path"); err != nil {
			return nil, err
		}
		path := RecordPath(validText(raw))
		if path == "" {
			continue
		}
		if count := characterCount(path); count > LimitRecordPathLength {
			return nil, invalid(fmt.Sprintf("Path \"%s…\" is %d characters long; the limit is %d.", Prefix(path, 40), count, LimitRecordPathLength))
		}
		if !seen[path] {
			seen[path] = true
			result = append(result, path)
		}
	}
	if len(result) > LimitRecordPaths {
		return nil, invalid(fmt.Sprintf("A record can touch at most %d paths; got %d.", LimitRecordPaths, len(result)))
	}
	return result, nil
}

// pathsOverlap: two record paths overlap when they are equal or one is a folder that contains the other.
func pathsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}

// sharedPath is the more specific of two overlapping paths.
func sharedPath(a, b string) string {
	if strings.HasPrefix(b, a+"/") {
		return b
	}
	return a
}

// sharedPaths: paths of a and b that overlap, as the more specific side of each pair, without repeats.
func sharedPaths(a, b []string) []string {
	var result []string
	for _, left := range a {
		for _, right := range b {
			if !pathsOverlap(left, right) {
				continue
			}
			path := sharedPath(left, right)
			if !containsString(result, path) {
				result = append(result, path)
			}
		}
	}
	return result
}

func containsString(list []string, wanted string) bool {
	for _, item := range list {
		if item == wanted {
			return true
		}
	}
	return false
}

// MARK: Project paths

// ProjectPath is the form a linked folder is stored in: absolute after expanding `~`, `.` and
// `..` resolved as text, no trailing separator.
func ProjectPath(raw string) (string, error) {
	if err := checkNoNUL(raw, "A path"); err != nil {
		return "", err
	}
	trimmed := trimWhitespace(validText(raw))
	if trimmed == "" {
		return "", invalid("A project path must not be empty.")
	}
	normalized, err := normalizeDirectory(trimmed)
	if err != nil {
		return "", err
	}
	if count := characterCount(normalized); count > LimitProjectPathLength {
		return "", invalid(fmt.Sprintf("A project path is %d characters long; the limit is %d.", count, LimitProjectPathLength))
	}
	return normalized, nil
}

// NormalizeFolder cleans an absolute folder path as text, without looking at the disk: `~`
// expanded, `.` and `..` resolved, repeated and trailing separators removed (on Windows also
// `/` written as `\`, the drive letter in upper case and a `\\?\` prefix dropped). A path that
// is not absolute is an error of kind ErrorInvalid.
func NormalizeFolder(path string) (string, error) { return normalizeDirectory(path) }

// normalizeDirectory cleans an absolute folder path as text. It never looks at the disk.
func normalizeDirectory(raw string) (string, error) {
	normalized, ok := hostPaths.normalize(ExpandTilde(raw))
	if !ok {
		return "", invalid(fmt.Sprintf("\"%s\" is not an absolute path. Use a full path such as %s.", raw, hostPaths.example()))
	}
	return normalized, nil
}

// projectPaths normalizes the folders of a project: duplicates dropped, order kept. Never nil.
func projectPaths(paths []string) ([]string, error) {
	seen := map[string]bool{}
	result := []string{}
	for _, raw := range paths {
		path, err := ProjectPath(raw)
		if err != nil {
			return nil, err
		}
		if !seen[path] {
			seen[path] = true
			result = append(result, path)
		}
	}
	if len(result) > LimitProjectPaths {
		return nil, invalid(fmt.Sprintf("A project can link at most %d folders; got %d.", LimitProjectPaths, len(result)))
	}
	return result, nil
}

// MARK: Search terms

// splitSearchTerms: whitespace separated terms, at most LimitSearchTerms.
func splitSearchTerms(text string) []string {
	terms := strings.Fields(text)
	if len(terms) > LimitSearchTerms {
		terms = terms[:LimitSearchTerms]
	}
	return terms
}

// likePattern is a LIKE pattern matching term anywhere. Use with `ESCAPE '\'`.
func likePattern(term string) string {
	// Code point by code point: `_` followed by a combining mark is still the wildcard `_`
	// to SQLite, and has to be escaped like any other.
	var pattern strings.Builder
	pattern.Grow(len(term) + 4)
	pattern.WriteByte('%')
	for index := 0; index < len(term); index++ {
		if character := term[index]; character == '\\' || character == '%' || character == '_' {
			pattern.WriteByte('\\')
		}
		pattern.WriteByte(term[index])
	}
	pattern.WriteByte('%')
	return pattern.String()
}

// ftsPhrase is an FTS5 phrase: quoted, with `"` doubled.
func ftsPhrase(term string) string {
	return "\"" + strings.ReplaceAll(term, "\"", "\"\"") + "\""
}

// usesIndex: the trigram index only knows substrings of three or more characters.
func usesIndex(term string) bool { return utf8.RuneCountInString(term) >= 3 }

// MARK: Similarity

// isWord: a word is a run of letters, digits and their combining marks.
func isWord(r rune) bool {
	if r < 128 {
		return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

// bigrams: character bigrams inside each word of the lowercased text. A one-character word
// counts as itself.
func bigrams(text string) map[uint64]struct{} {
	result := map[uint64]struct{}{}
	var previous rune
	hasPrevious := false
	length := 0
	endWord := func() {
		if length == 1 && hasPrevious {
			result[uint64(uint32(previous))<<32|uint64(^uint32(0))] = struct{}{}
		}
		hasPrevious = false
		length = 0
	}
	for _, r := range strings.ToLower(text) {
		if isWord(r) {
			if hasPrevious {
				result[uint64(uint32(previous))<<32|uint64(uint32(r))] = struct{}{}
			}
			previous = r
			hasPrevious = true
			length++
		} else {
			endWord()
		}
	}
	endWord()
	return result
}

// dice is the Dice coefficient of two bigram sets, 0…1.
func dice(a, b map[uint64]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	small, large := a, b
	if len(a) > len(b) {
		small, large = b, a
	}
	shared := 0
	for item := range small {
		if _, ok := large[item]; ok {
			shared++
		}
	}
	return 2 * float64(shared) / float64(len(a)+len(b))
}

// similarityScore compares two texts by their bigrams, 0…1.
func similarityScore(a, b string) float64 { return dice(bigrams(a), bigrams(b)) }

// MARK: Age

// AgeShort is how long ago then was, seen from now: "5m", "2h", "3d", "2w", then a date.
func AgeShort(then, now time.Time) string {
	elapsed := now.Sub(then)
	if elapsed < 0 {
		elapsed = 0
	}
	minutes := int64(elapsed / time.Minute)
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	if hours < 24 {
		return fmt.Sprintf("%dh", hours)
	}
	days := hours / 24
	if days < 14 {
		return fmt.Sprintf("%dd", days)
	}
	weeks := days / 7
	if weeks < 9 {
		return fmt.Sprintf("%dw", weeks)
	}
	return AgeDate(then)
}

// AgeAgo is the same as a phrase: "just now", "5m ago", "3d ago", and "on 2026-09-01" once it is a date.
func AgeAgo(then, now time.Time) string {
	text := AgeShort(then, now)
	if text == "0m" {
		return "just now"
	}
	if strings.Contains(text, "-") {
		return "on " + text
	}
	return text + " ago"
}

// AgeDate is the day of a moment in the local time zone (time.Local), as 2026-09-01.
func AgeDate(moment time.Time) string {
	return moment.In(time.Local).Format("2006-01-02")
}
