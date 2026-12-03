// Package mcp is Troy's MCP server: the JSON-RPC protocol over stdio, the eight tools, the
// text agents read, and the rules that say which project a folder belongs to. The `troy`
// command line calls the same code, so both print the same words.
// It is the port of the Swift TroyMCP target, without the client registration (internal/clients).
package mcp

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// JSON is a JSON value. Reading and writing are done here, not by encoding/json: a number
// keeps the form it was written in (42 is an integer, 42.0 is not), and the output is always
// one line with the keys of every object sorted, so the same value is the same bytes.
//
// The zero value is null.
type JSON struct {
	kind    jsonKind
	boolean bool
	integer int64
	number  float64
	text    string
	items   []JSON
	members map[string]JSON
}

type jsonKind uint8

const (
	jsonNull jsonKind = iota
	jsonBool
	jsonInt
	jsonDouble
	jsonString
	jsonArray
	jsonObject
)

// MARK: Making values

// JSONNull is the JSON value null.
func JSONNull() JSON { return JSON{} }

// JSONBool is true or false.
func JSONBool(value bool) JSON { return JSON{kind: jsonBool, boolean: value} }

// JSONInt is a whole number.
func JSONInt(value int64) JSON { return JSON{kind: jsonInt, integer: value} }

// JSONDouble is a number that was written with a fraction or an exponent, or that is too
// large for a whole number.
func JSONDouble(value float64) JSON { return JSON{kind: jsonDouble, number: value} }

// JSONString is a string.
func JSONString(value string) JSON { return JSON{kind: jsonString, text: value} }

// JSONArray is a list of values.
func JSONArray(items []JSON) JSON {
	if items == nil {
		items = []JSON{}
	}
	return JSON{kind: jsonArray, items: items}
}

// JSONObject is a table from names to values.
func JSONObject(members map[string]JSON) JSON {
	if members == nil {
		members = map[string]JSON{}
	}
	return JSON{kind: jsonObject, members: members}
}

// JSONFrom makes a JSON value from a Go literal, so that tables and lists can be written down
// plainly: nil, bool, int, int64, float64, string, JSON, and lists and tables of these
// ([]any, []string, []int64, []JSON, map[string]any, map[string]JSON). Any other type panics:
// it is a mistake in the program, not in the input.
func JSONFrom(value any) JSON {
	switch value := value.(type) {
	case nil:
		return JSON{}
	case JSON:
		return value
	case bool:
		return JSONBool(value)
	case int:
		return JSONInt(int64(value))
	case int64:
		return JSONInt(value)
	case float64:
		return JSONDouble(value)
	case string:
		return JSONString(value)
	case []JSON:
		return JSONArray(value)
	case []any:
		items := make([]JSON, len(value))
		for index, item := range value {
			items[index] = JSONFrom(item)
		}
		return JSONArray(items)
	case []string:
		items := make([]JSON, len(value))
		for index, item := range value {
			items[index] = JSONString(item)
		}
		return JSONArray(items)
	case []int64:
		items := make([]JSON, len(value))
		for index, item := range value {
			items[index] = JSONInt(item)
		}
		return JSONArray(items)
	case map[string]JSON:
		return JSONObject(value)
	case map[string]any:
		members := make(map[string]JSON, len(value))
		for key, member := range value {
			members[key] = JSONFrom(member)
		}
		return JSONObject(members)
	}
	panic(fmt.Sprintf("mcp.JSONFrom: no JSON form for a %T", value))
}

// MARK: Reading

// IsNull reports whether the value is null.
func (j JSON) IsNull() bool { return j.kind == jsonNull }

// Member returns the member of an object with this name. ok is false when the value is no
// object or has no such member; a member that is null is there.
func (j JSON) Member(key string) (value JSON, ok bool) {
	if j.kind != jsonObject {
		return JSON{}, false
	}
	value, ok = j.members[key]
	return value, ok
}

// StringValue returns the string; ok is false for any other kind of value.
func (j JSON) StringValue() (value string, ok bool) { return j.text, j.kind == jsonString }

// BoolValue returns true or false; ok is false for any other kind of value.
func (j JSON) BoolValue() (value bool, ok bool) { return j.boolean, j.kind == jsonBool }

// IntValue returns the whole number; ok is false for any other kind of value, 42.0 included.
func (j JSON) IntValue() (value int64, ok bool) { return j.integer, j.kind == jsonInt }

// DoubleValue returns a number written with a fraction or an exponent; ok is false for any
// other kind of value, whole numbers included.
func (j JSON) DoubleValue() (value float64, ok bool) { return j.number, j.kind == jsonDouble }

// ArrayValue returns the items of a list; ok is false for any other kind of value.
func (j JSON) ArrayValue() (items []JSON, ok bool) { return j.items, j.kind == jsonArray }

// ObjectValue returns the members of an object; ok is false for any other kind of value.
func (j JSON) ObjectValue() (members map[string]JSON, ok bool) {
	return j.members, j.kind == jsonObject
}

// Equal reports whether two values are the same. A whole number and a number with a fraction
// are never equal, also when they stand for the same amount: 1 is not 1.0.
func (j JSON) Equal(other JSON) bool {
	if j.kind != other.kind {
		return false
	}
	switch j.kind {
	case jsonBool:
		return j.boolean == other.boolean
	case jsonInt:
		return j.integer == other.integer
	case jsonDouble:
		return j.number == other.number
	case jsonString:
		return j.text == other.text
	case jsonArray:
		if len(j.items) != len(other.items) {
			return false
		}
		for index, item := range j.items {
			if !item.Equal(other.items[index]) {
				return false
			}
		}
		return true
	case jsonObject:
		if len(j.members) != len(other.members) {
			return false
		}
		for key, member := range j.members {
			theirs, ok := other.members[key]
			if !ok || !member.Equal(theirs) {
				return false
			}
		}
		return true
	}
	return true
}

const (
	// What bytes that are not Unicode are read as.
	replacementCharacter = string(utf8.RuneError)
	// A mark some programs put in front of a text; it is not part of the JSON.
	byteOrderMark = "\xef\xbb\xbf"
	// U+2028 and U+2029.
	lineSeparator      = rune(0x2028)
	paragraphSeparator = rune(0x2029)
)

// repairUTF8 is text with one U+FFFD for each maximal part of an ill-formed sequence, the
// way the Swift standard library repairs what it reads (and Unicode recommends): `FF FE` is
// two replacement characters, `E2 82` followed by a letter one. Valid text comes back as it is.
func repairUTF8(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	var out strings.Builder
	out.Grow(len(text) + 8)
	for index := 0; index < len(text); {
		r, size := utf8.DecodeRuneInString(text[index:])
		if r != utf8.RuneError || size > 1 {
			out.WriteString(text[index : index+size])
			index += size
			continue
		}
		out.WriteString(replacementCharacter)
		index += illFormedLength(text[index:])
	}
	return out.String()
}

// illFormedLength is how many bytes at the start of text, which does not start with a valid
// sequence, make one maximal part of an ill-formed sequence: the longest start of a valid
// sequence, and at least one byte.
func illFormedLength(text string) int {
	lead := text[0]
	low, high, needed := byte(0x80), byte(0xBF), 0
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		needed = 2
	case lead == 0xE0:
		low, needed = 0xA0, 3
	case lead == 0xED:
		high, needed = 0x9F, 3
	case lead >= 0xE1 && lead <= 0xEF:
		needed = 3
	case lead == 0xF0:
		low, needed = 0x90, 4
	case lead == 0xF4:
		high, needed = 0x8F, 4
	case lead >= 0xF1 && lead <= 0xF3:
		needed = 4
	default:
		return 1
	}
	length := 1
	for length < needed && length < len(text) {
		next := text[length]
		if length == 1 && (next < low || next > high) || length > 1 && (next < 0x80 || next > 0xBF) {
			break
		}
		length++
	}
	return length
}

// How deep lists and objects may be nested in what is read. Deeper input is refused instead
// of being followed down: one line of nothing but `[` must not exhaust the stack.
const jsonMaxDepth = 512

// ParseJSON parses one JSON document: an object, a list or a single value. ok is false when
// the text is not valid JSON.
//
// A number written without a fraction and without an exponent that fits 64 bits is a whole
// number; every other number is a double. A byte order mark in front is skipped. When an
// object names a member twice, the last one counts.
func ParseJSON(text string) (value JSON, ok bool) {
	// Bytes that are not Unicode are replaced first, as they are in every text the Swift
	// version read.
	text = repairUTF8(text)
	parser := jsonParser{text: strings.TrimPrefix(text, byteOrderMark)}
	parser.skipSpace()
	value, ok = parser.value(0)
	if !ok {
		return JSON{}, false
	}
	parser.skipSpace()
	if parser.position != len(parser.text) {
		return JSON{}, false
	}
	return value, true
}

type jsonParser struct {
	text     string
	position int
}

func (p *jsonParser) skipSpace() {
	for p.position < len(p.text) {
		switch p.text[p.position] {
		case ' ', '\t', '\n', '\r':
			p.position++
		default:
			return
		}
	}
}

func (p *jsonParser) literal(word string) bool {
	if strings.HasPrefix(p.text[p.position:], word) {
		p.position += len(word)
		return true
	}
	return false
}

func (p *jsonParser) value(depth int) (JSON, bool) {
	if p.position >= len(p.text) {
		return JSON{}, false
	}
	switch character := p.text[p.position]; {
	case character == 'n':
		return JSON{}, p.literal("null")
	case character == 't':
		return JSONBool(true), p.literal("true")
	case character == 'f':
		return JSONBool(false), p.literal("false")
	case character == '"':
		text, ok := p.string()
		return JSONString(text), ok
	case character == '[':
		return p.array(depth + 1)
	case character == '{':
		return p.object(depth + 1)
	case character == '-' || (character >= '0' && character <= '9'):
		return p.numeral()
	}
	return JSON{}, false
}

func (p *jsonParser) array(depth int) (JSON, bool) {
	if depth > jsonMaxDepth {
		return JSON{}, false
	}
	p.position++ // [
	items := []JSON{}
	p.skipSpace()
	if p.position < len(p.text) && p.text[p.position] == ']' {
		p.position++
		return JSONArray(items), true
	}
	for {
		p.skipSpace()
		item, ok := p.value(depth)
		if !ok {
			return JSON{}, false
		}
		items = append(items, item)
		p.skipSpace()
		if p.position >= len(p.text) {
			return JSON{}, false
		}
		switch p.text[p.position] {
		case ',':
			p.position++
		case ']':
			p.position++
			return JSONArray(items), true
		default:
			return JSON{}, false
		}
	}
}

func (p *jsonParser) object(depth int) (JSON, bool) {
	if depth > jsonMaxDepth {
		return JSON{}, false
	}
	p.position++ // {
	members := map[string]JSON{}
	p.skipSpace()
	if p.position < len(p.text) && p.text[p.position] == '}' {
		p.position++
		return JSONObject(members), true
	}
	for {
		p.skipSpace()
		if p.position >= len(p.text) || p.text[p.position] != '"' {
			return JSON{}, false
		}
		key, ok := p.string()
		if !ok {
			return JSON{}, false
		}
		p.skipSpace()
		if p.position >= len(p.text) || p.text[p.position] != ':' {
			return JSON{}, false
		}
		p.position++
		p.skipSpace()
		member, ok := p.value(depth)
		if !ok {
			return JSON{}, false
		}
		members[key] = member
		p.skipSpace()
		if p.position >= len(p.text) {
			return JSON{}, false
		}
		switch p.text[p.position] {
		case ',':
			p.position++
		case '}':
			p.position++
			return JSONObject(members), true
		default:
			return JSON{}, false
		}
	}
}

// string reads a string that starts at the current position with its opening quote.
func (p *jsonParser) string() (string, bool) {
	p.position++ // "
	start := p.position
	// Most strings have no escapes and are a slice of the input.
	for p.position < len(p.text) {
		character := p.text[p.position]
		if character == '"' {
			text := p.text[start:p.position]
			p.position++
			return text, true
		}
		if character == '\\' {
			break
		}
		if character < 0x20 {
			return "", false
		}
		p.position++
	}
	var text strings.Builder
	text.WriteString(p.text[start:p.position])
	for p.position < len(p.text) {
		character := p.text[p.position]
		switch {
		case character == '"':
			p.position++
			return text.String(), true
		case character < 0x20:
			return "", false
		case character != '\\':
			text.WriteByte(character)
			p.position++
		default:
			p.position++
			if p.position >= len(p.text) {
				return "", false
			}
			escape := p.text[p.position]
			p.position++
			switch escape {
			case '"', '\\', '/':
				text.WriteByte(escape)
			case 'b':
				text.WriteByte('\b')
			case 'f':
				text.WriteByte('\f')
			case 'n':
				text.WriteByte('\n')
			case 'r':
				text.WriteByte('\r')
			case 't':
				text.WriteByte('\t')
			case 'u':
				scalar, ok := p.escapedScalar()
				if !ok {
					return "", false
				}
				text.WriteRune(scalar)
			default:
				return "", false
			}
		}
	}
	return "", false
}

// escapedScalar reads what follows `\u`: four hex digits, and for the first half of a
// surrogate pair the second half as well. Half a pair on its own is not a character.
func (p *jsonParser) escapedScalar() (rune, bool) {
	first, ok := p.hex4()
	if !ok {
		return 0, false
	}
	switch {
	case first >= 0xDC00 && first <= 0xDFFF:
		return 0, false
	case first >= 0xD800 && first <= 0xDBFF:
		if !strings.HasPrefix(p.text[p.position:], `\u`) {
			return 0, false
		}
		p.position += 2
		second, ok := p.hex4()
		if !ok || second < 0xDC00 || second > 0xDFFF {
			return 0, false
		}
		return 0x10000 + (first-0xD800)<<10 + (second - 0xDC00), true
	}
	return first, true
}

func (p *jsonParser) hex4() (rune, bool) {
	if p.position+4 > len(p.text) {
		return 0, false
	}
	var value rune
	for _, digit := range []byte(p.text[p.position : p.position+4]) {
		value <<= 4
		switch {
		case digit >= '0' && digit <= '9':
			value |= rune(digit - '0')
		case digit >= 'a' && digit <= 'f':
			value |= rune(digit-'a') + 10
		case digit >= 'A' && digit <= 'F':
			value |= rune(digit-'A') + 10
		default:
			return 0, false
		}
	}
	p.position += 4
	return value, true
}

// numeral reads a number: -? (0 | [1-9][0-9]*) (. [0-9]+)? ([eE] [+-]? [0-9]+)?
func (p *jsonParser) numeral() (JSON, bool) {
	start := p.position
	digits := func() bool {
		from := p.position
		for p.position < len(p.text) && p.text[p.position] >= '0' && p.text[p.position] <= '9' {
			p.position++
		}
		return p.position > from
	}
	if p.text[p.position] == '-' {
		p.position++
	}
	if p.position >= len(p.text) {
		return JSON{}, false
	}
	if p.text[p.position] == '0' {
		p.position++
	} else if !digits() {
		return JSON{}, false
	}
	whole := true
	if p.position < len(p.text) && p.text[p.position] == '.' {
		whole = false
		p.position++
		if !digits() {
			return JSON{}, false
		}
	}
	if p.position < len(p.text) && (p.text[p.position] == 'e' || p.text[p.position] == 'E') {
		whole = false
		p.position++
		if p.position < len(p.text) && (p.text[p.position] == '+' || p.text[p.position] == '-') {
			p.position++
		}
		if !digits() {
			return JSON{}, false
		}
	}
	literal := p.text[start:p.position]
	if whole {
		if integer, err := strconv.ParseInt(literal, 10, 64); err == nil {
			return JSONInt(integer), true
		}
		// A whole number that 64 bits cannot hold is kept as the nearest double.
	}
	// A number beyond what a double can hold reads as infinity, which no caller takes for a
	// number and the writer prints as null.
	number, _ := strconv.ParseFloat(literal, 64)
	return JSONDouble(number), true
}

// MARK: Writing

// Text is the value as compact JSON on a single line. Keys are sorted; control characters
// and U+2028/U+2029 are escaped.
func (j JSON) Text() string {
	var out strings.Builder
	j.write(&out)
	return out.String()
}

func (j JSON) write(out *strings.Builder) {
	switch j.kind {
	case jsonNull:
		out.WriteString("null")
	case jsonBool:
		if j.boolean {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case jsonInt:
		out.WriteString(strconv.FormatInt(j.integer, 10))
	case jsonDouble:
		switch {
		case math.IsInf(j.number, 0) || math.IsNaN(j.number):
			out.WriteString("null")
		case j.number == math.Trunc(j.number) && math.Abs(j.number) < 1e15:
			out.WriteString(strconv.FormatInt(int64(j.number), 10))
		default:
			out.WriteString(doubleText(j.number))
		}
	case jsonString:
		writeJSONString(j.text, out)
	case jsonArray:
		out.WriteByte('[')
		for index, item := range j.items {
			if index > 0 {
				out.WriteByte(',')
			}
			item.write(out)
		}
		out.WriteByte(']')
	case jsonObject:
		keys := make([]string, 0, len(j.members))
		for key := range j.members {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out.WriteByte('{')
		for index, key := range keys {
			if index > 0 {
				out.WriteByte(',')
			}
			writeJSONString(key, out)
			out.WriteByte(':')
			j.members[key].write(out)
		}
		out.WriteByte('}')
	}
}

func writeJSONString(value string, out *strings.Builder) {
	out.WriteByte('"')
	for _, scalar := range value {
		switch scalar {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			// Control characters, and the two line separators that are line ends to some readers.
			if scalar < 0x20 || scalar == 0x7F || scalar == lineSeparator || scalar == paragraphSeparator {
				fmt.Fprintf(out, `\u%04x`, scalar)
			} else {
				out.WriteRune(scalar)
			}
		}
	}
	out.WriteByte('"')
}

// doubleText writes a double the way the Swift version's `String(Double)` does, because that
// text reaches agents (a number passed where a title was expected) and the usage log's sizes:
// the shortest digits that read back as the same number, as `1.5` or `1000000000000000.0`,
// and with an exponent (`1e+30`, `1e-05`) below 0.0001 and above 2 to the power of 53.
func doubleText(value float64) string {
	switch {
	case math.IsNaN(value):
		return "nan"
	case math.IsInf(value, 1):
		return "inf"
	case math.IsInf(value, -1):
		return "-inf"
	case value == 0:
		if math.Signbit(value) {
			return "-0.0"
		}
		return "0.0"
	}
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	// The shortest digits, as d.ddde+xx or d.ddde-xx.
	mantissa, exponentText, _ := strings.Cut(strconv.FormatFloat(value, 'e', -1, 64), "e")
	exponent, _ := strconv.Atoi(exponentText)
	digits := strings.Replace(mantissa, ".", "", 1)
	if exponent < -4 || value > 1<<53 {
		text := digits[:1]
		if len(digits) > 1 {
			text += "." + digits[1:]
		}
		mark := "+"
		if exponent < 0 {
			mark = "-"
			exponent = -exponent
		}
		return fmt.Sprintf("%s%se%s%02d", sign, text, mark, exponent)
	}
	if exponent < 0 {
		return sign + "0." + strings.Repeat("0", -exponent-1) + digits
	}
	if len(digits) <= exponent+1 {
		return sign + digits + strings.Repeat("0", exponent+1-len(digits)) + ".0"
	}
	return sign + digits[:exponent+1] + "." + digits[exponent+1:]
}
