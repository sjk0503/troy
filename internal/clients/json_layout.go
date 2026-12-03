package clients

import (
	"bytes"
	"encoding/json"
)

// jsonLayout is where things are in a JSON text, so that one member or element can be added
// or taken out while every other character stays exactly as it was.
//
// A settings file that is parsed and written back loses its layout and the order of its keys,
// and other tools keep their own entries next to Troy's. An edit made here changes only the
// characters it adds or removes.
//
// It reads valid JSON only: callers parse the text first, and parse the result again to see
// that it says what they meant. It works on UTF-8 bytes, because every character that
// structures JSON is ASCII and no byte of a longer character looks like one.
//
// What it adds on a line of its own ends that line the way the text does: with "\r\n" when
// the text uses it, otherwise with "\n".
type jsonLayout struct {
	bytes   []byte
	newline string
}

func newJSONLayout(text string) jsonLayout {
	newline := "\n"
	if bytes.Contains([]byte(text), []byte("\r\n")) {
		newline = "\r\n"
	}
	return jsonLayout{bytes: []byte(text), newline: newline}
}

// span is a half-open range of byte offsets, like a Swift Range<Int>.
type span struct{ lower, upper int }

type layoutMember struct {
	key string
	// From the opening quote of the key to the end of the value.
	whole span
	value span
}

type objectSpan struct {
	open, close int
	members     []layoutMember
}

func (o objectSpan) value(key string) (span, bool) {
	for _, member := range o.members {
		if member.key == key {
			return member.value, true
		}
	}
	return span{}, false
}

type arraySpan struct {
	open, close int
	elements    []span
}

func isJSONSpace(b byte) bool { return b == 0x20 || b == 0x09 || b == 0x0A || b == 0x0D }

func (l jsonLayout) skipSpace(index int) int {
	i := index
	for i < len(l.bytes) && isJSONSpace(l.bytes[i]) {
		i++
	}
	return i
}

// root is where the document's value starts: after white space and a byte order mark.
func (l jsonLayout) root() int {
	start := 0
	if bytes.HasPrefix(l.bytes, byteOrderMark) {
		start = 3
	}
	return l.skipSpace(start)
}

// endOfString is the index after the string that starts at index.
func (l jsonLayout) endOfString(index int) (int, bool) {
	if index >= len(l.bytes) || l.bytes[index] != '"' {
		return 0, false
	}
	i := index + 1
	for i < len(l.bytes) {
		switch l.bytes[i] {
		case '\\':
			i += 2
		case '"':
			return i + 1, true
		default:
			i++
		}
	}
	return 0, false
}

// endOfValue is the index after the value that starts at index.
func (l jsonLayout) endOfValue(index int) (int, bool) {
	if index >= len(l.bytes) {
		return 0, false
	}
	switch l.bytes[index] {
	case '"':
		return l.endOfString(index)
	case '{':
		object, ok := l.object(index)
		return object.close + 1, ok
	case '[':
		array, ok := l.array(index)
		return array.close + 1, ok
	default:
		// A number, true, false or null runs up to the next comma, bracket or white space.
		i := index
		for i < len(l.bytes) && !isJSONSpace(l.bytes[i]) && l.bytes[i] != ',' && l.bytes[i] != ']' && l.bytes[i] != '}' {
			i++
		}
		return i, i > index
	}
}

// literal is the key a string literal spells, with its escapes resolved.
func (l jsonLayout) literal(s span) (string, bool) {
	var value string
	if err := json.Unmarshal(l.bytes[s.lower:s.upper], &value); err != nil {
		return "", false
	}
	return value, true
}

func (l jsonLayout) object(index int) (objectSpan, bool) {
	if index >= len(l.bytes) || l.bytes[index] != '{' {
		return objectSpan{}, false
	}
	var members []layoutMember
	i := l.skipSpace(index + 1)
	if i < len(l.bytes) && l.bytes[i] == '}' {
		return objectSpan{open: index, close: i}, true
	}
	for {
		keyEnd, ok := l.endOfString(i)
		if !ok {
			return objectSpan{}, false
		}
		key, ok := l.literal(span{i, keyEnd})
		if !ok {
			return objectSpan{}, false
		}
		colon := l.skipSpace(keyEnd)
		if colon >= len(l.bytes) || l.bytes[colon] != ':' {
			return objectSpan{}, false
		}
		valueStart := l.skipSpace(colon + 1)
		valueEnd, ok := l.endOfValue(valueStart)
		if !ok {
			return objectSpan{}, false
		}
		members = append(members, layoutMember{key: key, whole: span{i, valueEnd}, value: span{valueStart, valueEnd}})
		next := l.skipSpace(valueEnd)
		if next >= len(l.bytes) {
			return objectSpan{}, false
		}
		if l.bytes[next] == '}' {
			return objectSpan{open: index, close: next, members: members}, true
		}
		if l.bytes[next] != ',' {
			return objectSpan{}, false
		}
		i = l.skipSpace(next + 1)
	}
}

func (l jsonLayout) array(index int) (arraySpan, bool) {
	if index >= len(l.bytes) || l.bytes[index] != '[' {
		return arraySpan{}, false
	}
	var elements []span
	i := l.skipSpace(index + 1)
	if i < len(l.bytes) && l.bytes[i] == ']' {
		return arraySpan{open: index, close: i}, true
	}
	for {
		end, ok := l.endOfValue(i)
		if !ok {
			return arraySpan{}, false
		}
		elements = append(elements, span{i, end})
		next := l.skipSpace(end)
		if next >= len(l.bytes) {
			return arraySpan{}, false
		}
		if l.bytes[next] == ']' {
			return arraySpan{open: index, close: next, elements: elements}, true
		}
		if l.bytes[next] != ',' {
			return arraySpan{}, false
		}
		i = l.skipSpace(next + 1)
	}
}

// repeatsAKey reports whether a table anywhere in the document writes a key twice, or a part
// of it cannot be read. Parsers do not agree on which of two equal keys counts, so such a
// text cannot be edited by what one parser says it means: the client may read something else.
func (l jsonLayout) repeatsAKey() bool { return l.repeats(l.root()) }

func (l jsonLayout) repeats(index int) bool {
	if index >= len(l.bytes) {
		return true
	}
	switch l.bytes[index] {
	case '{':
		object, ok := l.object(index)
		if !ok {
			return true
		}
		seen := map[string]bool{}
		for _, member := range object.members {
			if seen[member.key] {
				return true
			}
			seen[member.key] = true
		}
		for _, member := range object.members {
			if l.repeats(member.value.lower) {
				return true
			}
		}
	case '[':
		array, ok := l.array(index)
		if !ok {
			return true
		}
		for _, element := range array.elements {
			if l.repeats(element.lower) {
				return true
			}
		}
	}
	return false
}

// Edits

// replacing is the text with the characters in s replaced, for a value whose place is known.
func (l jsonLayout) replacing(s span, text string) string {
	out := make([]byte, 0, len(l.bytes)+len(text))
	out = append(out, l.bytes[:s.lower]...)
	out = append(out, text...)
	out = append(out, l.bytes[s.upper:]...)
	return string(out)
}

// lead is the white space a line starts with, when nothing else comes before index on that line.
func (l jsonLayout) lead(index int) (string, bool) {
	start := index
	for start > 0 && l.bytes[start-1] != 0x0A {
		start--
	}
	run := l.bytes[start:index]
	for _, b := range run {
		if b != 0x20 && b != 0x09 {
			return "", false
		}
	}
	return string(run), true
}

// firstOnLine is the first character that is not white space on the line of index.
func (l jsonLayout) firstOnLine(index int) int {
	start := index
	for start > 0 && l.bytes[start-1] != 0x0A {
		start--
	}
	for start < index && (l.bytes[start] == 0x20 || l.bytes[start] == 0x09) {
		start++
	}
	return start
}

// appendingItem is item after the last thing in a list or a table, laid out like that last
// thing: on a line of its own with the same indentation, or on the same line.
func (l jsonLayout) appendingItem(item string, last *span, open, close int) string {
	if last == nil {
		// Empty: on a line of its own when the text has lines at all, one step in from the
		// line the bracket is on.
		outer, ok := l.lead(l.firstOnLine(open))
		if !bytes.Contains(l.bytes, []byte{0x0A}) || !ok {
			return l.replacing(span{open + 1, close}, item)
		}
		return l.replacing(span{open + 1, close}, l.newline+outer+"  "+item+l.newline+outer)
	}
	if indent, ok := l.lead(last.lower); ok {
		return l.replacing(span{last.upper, last.upper}, ","+l.newline+indent+item)
	}
	return l.replacing(span{last.upper, last.upper}, ", "+item)
}

// appendingElement is the text with element as the new last element of array.
func (l jsonLayout) appendingElement(element string, array arraySpan) string {
	var last *span
	if n := len(array.elements); n > 0 {
		last = &array.elements[n-1]
	}
	return l.appendingItem(element, last, array.open, array.close)
}

// appendingMember is the text with `"key": value` as the new last member of object.
func (l jsonLayout) appendingMember(key, value string, object objectSpan) string {
	var last *span
	if n := len(object.members); n > 0 {
		last = &object.members[n-1].whole
	}
	return l.appendingItem(jsonString(key)+": "+value, last, object.open, object.close)
}

// removingElement is the text without the element at position of array, and without the
// comma that went with it.
func (l jsonLayout) removingElement(position int, array arraySpan) string {
	elements := array.elements
	if len(elements) == 1 {
		return l.replacing(span{array.open + 1, array.close}, "")
	}
	if position > 0 {
		return l.replacing(span{elements[position-1].upper, elements[position].upper}, "")
	}
	return l.replacing(span{elements[0].lower, elements[1].lower}, "")
}
