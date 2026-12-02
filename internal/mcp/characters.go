package mcp

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a character is. The Swift version counted and cut text by characters as a person sees
// them; this port counts Unicode code points, and never cuts a character apart from what is
// drawn with it. A line end written as CR LF is one line end, as it was there.

// characterCount is the length every limit and budget is measured in: Unicode code points.
func characterCount(text string) int { return utf8.RuneCountInString(text) }

// isBlank: a space or a tab, without the line ends (Swift: CharacterSet.whitespaces).
func isBlank(r rune) bool {
	switch r {
	case '\t', ' ', 0x00A0, 0x1680, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200B
}

// isBlankOrLineEnd: Swift's CharacterSet.whitespacesAndNewlines.
func isBlankOrLineEnd(r rune) bool {
	return isBlank(r) || (r >= 0x0A && r <= 0x0D) || r == 0x85 || r == 0x2028 || r == 0x2029
}

// trimmed is text without blanks and line ends at either end.
func trimmed(text string) string { return strings.TrimFunc(text, isBlankOrLineEnd) }

// trimmedBlanks is text without spaces and tabs at either end; line ends stay.
func trimmedBlanks(text string) string { return strings.TrimFunc(text, isBlank) }

// isLineEnd: a code point that ends a line (Swift: Character.isNewline).
func isLineEnd(r rune) bool {
	switch r {
	case '\n', '\v', '\f', '\r', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// splitLines splits text at every line end and keeps empty lines. CR LF is one line end.
func splitLines(text string) []string {
	lines := []string{}
	start := 0
	for index := 0; index < len(text); {
		r, size := utf8.DecodeRuneInString(text[index:])
		if !isLineEnd(r) {
			index += size
			continue
		}
		lines = append(lines, text[start:index])
		index += size
		if r == '\r' && index < len(text) && text[index] == '\n' {
			index++
		}
		start = index
	}
	return append(lines, text[start:])
}

// isAllSpace reports whether text holds nothing but white space (true for an empty text).
func isAllSpace(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return !unicode.IsSpace(r) }) < 0
}

// splitAt splits text at every code point that is one of separators and drops empty pieces.
// A line feed that follows a carriage return does not split: CR LF is one character, and it
// is not the line feed.
func splitAt(text string, separators string) []string {
	pieces := []string{}
	start := 0
	flush := func(end int) {
		if end > start {
			pieces = append(pieces, text[start:end])
		}
	}
	previous := rune(-1)
	for index, r := range text {
		if strings.ContainsRune(separators, r) && !(r == '\n' && previous == '\r') {
			flush(index)
			start = index + utf8.RuneLen(r)
		}
		previous = r
	}
	flush(len(text))
	return pieces
}

const zeroWidthJoiner = rune(0x200D)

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

// suffix returns the last count characters of text. It never starts with a code point that
// belongs to the character in front of it, nor right after a joiner: it starts at the next
// whole character instead.
func suffix(text string, count int) string {
	if count <= 0 {
		return ""
	}
	start := len(text)
	for taken := 0; taken < count && start > 0; taken++ {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	for start > 0 && start < len(text) {
		first, size := utf8.DecodeRuneInString(text[start:])
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		if !joinsBackward(first) && before != zeroWidthJoiner {
			break
		}
		start += size
	}
	return text[start:]
}
