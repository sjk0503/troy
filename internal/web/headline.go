package web

import (
	"strings"
	"unicode/utf8"

	"github.com/sjk0503/troy/internal/core"
)

// A record's title is written by an agent and is often a whole sentence. Where space is tight
// (graph nodes, live chips, link rows) the app shows the headline instead: the start of the
// title, cut where a reader would pause.

const (
	// The widest a headline may be, in display units, before the ellipsis.
	headlineUnits = 44
	// A clause break is used only when the head before it says something.
	headlineMinHead = 12
	ellipsis        = "…"
)

// The breaks a title is cut at, wherever one comes first.
var clauseBreaks = []string{": ", " - ", "; ", ". ", ", ", " ("}

// Headline is the short label of a record, made from its title:
//
//   - Whitespace is collapsed: runs of it become one space, none at either end.
//   - Width is measured in display units: an East Asian wide or fullwidth character counts 2,
//     every other character 1.
//   - A title of at most 44 units is its own headline.
//   - A longer one is cut at the first clause break (": ", " - ", "; ", ". ", ", ", " (") that
//     leaves a head of 12 to 44 units; without such a break at the last space within 43 units;
//     without a space after 43 units. An ellipsis follows the cut.
//
// A cut never lands inside a combining sequence: it backs off to the boundary before it.
func Headline(title string) string {
	text := strings.Join(strings.Fields(title), " ")
	if displayWidth(text) <= headlineUnits {
		return text
	}

	// The first clause break whose head is long enough to mean something and short enough to fit.
	// A space in front of the break is not part of the head.
	width := 0
	for index, character := range text {
		if width > headlineUnits+1 {
			break
		}
		if width >= headlineMinHead && startsWithBreak(text[index:]) {
			head := strings.TrimRight(text[:index], " ")
			if units := displayWidth(head); units >= headlineMinHead && units <= headlineUnits {
				return head + ellipsis
			}
		}
		width += runeWidth(character)
	}

	// The last space that leaves room for the ellipsis.
	const room = headlineUnits - 1
	width = 0
	lastSpace := -1
	fitting := 0 // how many characters fit in the room
	for index, character := range text {
		if width > room {
			break
		}
		if character == ' ' {
			lastSpace = index
		}
		width += runeWidth(character)
		if width <= room {
			fitting++
		}
	}
	if lastSpace > 0 {
		return text[:lastSpace] + ellipsis
	}

	// One unbroken run: cut it after the room, keeping every character whole.
	return core.Prefix(text, fitting) + ellipsis
}

func startsWithBreak(text string) bool {
	for _, mark := range clauseBreaks {
		if strings.HasPrefix(text, mark) {
			return true
		}
	}
	return false
}

// displayWidth is the width of a text in display units.
func displayWidth(text string) int {
	if len(text) == utf8.RuneCountInString(text) {
		return len(text) // ASCII only
	}
	width := 0
	for _, character := range text {
		width += runeWidth(character)
	}
	return width
}

func runeWidth(character rune) int {
	if isWide(character) {
		return 2
	}
	return 1
}

// isWide reports whether a character is drawn two columns wide: East Asian wide and fullwidth
// characters. The ranges are the ones the web app measures with (assets/js/graph/headline.js),
// so a headline made here and one made there agree.
func isWide(character rune) bool {
	switch {
	case character < 0x1100:
		return false
	case character <= 0x115F: // Hangul Jamo
		return true
	case character >= 0x2E80 && character <= 0x303E: // CJK radicals, punctuation
		return true
	case character >= 0x3041 && character <= 0x33FF: // Kana, compatibility Jamo, enclosed CJK
		return true
	case character >= 0x3400 && character <= 0x4DBF: // CJK extension A
		return true
	case character >= 0x4E00 && character <= 0x9FFF: // CJK unified ideographs
		return true
	case character >= 0xA000 && character <= 0xA4CF: // Yi
		return true
	case character >= 0xA960 && character <= 0xA97F: // Hangul Jamo extended A
		return true
	case character >= 0xAC00 && character <= 0xD7A3: // Hangul syllables
		return true
	case character >= 0xF900 && character <= 0xFAFF: // CJK compatibility ideographs
		return true
	case character >= 0xFE30 && character <= 0xFE4F: // CJK compatibility forms
		return true
	case character >= 0xFF00 && character <= 0xFF60: // Fullwidth forms
		return true
	case character >= 0xFFE0 && character <= 0xFFE6:
		return true
	case character >= 0x1F300 && character <= 0x1F64F: // Pictographs and emoticons
		return true
	case character >= 0x1F900 && character <= 0x1F9FF:
		return true
	case character >= 0x20000 && character <= 0x3FFFD: // CJK extensions B and later
		return true
	}
	return false
}
