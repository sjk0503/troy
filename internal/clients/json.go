package clients

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The JSON values this package reads are what encoding/json gives with UseNumber:
// map[string]any, []any, json.Number, string, bool and nil. Numbers keep their text, so a
// file that is written back keeps every number as it was spelled.

var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// parseJSON reads one JSON document. A UTF-8 byte order mark in front is allowed, as
// Foundation's JSONSerialization allows it; text that is not valid UTF-8 is refused, as there.
func parseJSON(data []byte) (any, error) {
	data = bytes.TrimPrefix(data, byteOrderMark)
	if !utf8.Valid(data) {
		return nil, errors.New("not UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("text after the JSON value")
	}
	return value, nil
}

// parseObject reads a JSON document that must be an object.
func parseObject(data []byte) (map[string]any, bool) {
	value, err := parseJSON(data)
	if err != nil {
		return nil, false
	}
	object, ok := value.(map[string]any)
	return object, ok
}

// jsonEqual compares two parsed values the way NSDictionary.isEqual does for what JSON holds:
// numbers by value, everything else by content.
func jsonEqual(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for key, value := range x {
			other, ok := y[key]
			if !ok || !jsonEqual(value, other) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !jsonEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case json.Number:
		y, ok := b.(json.Number)
		if !ok {
			return false
		}
		if x == y {
			return true
		}
		fx, ex := strconv.ParseFloat(string(x), 64)
		fy, ey := strconv.ParseFloat(string(y), 64)
		return ex == nil && ey == nil && fx == fy
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// numberValue is the value of a parsed JSON number, and whether it is one.
func numberValue(value any) (float64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(number), 64)
	return f, err == nil
}

// jsonString writes a string literal as the Swift `JSON.string(_).text` does: quotes,
// backslashes, control characters, DEL and U+2028/U+2029 escaped, everything else as it is.
func jsonString(value string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range value {
		switch r {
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
		case '\u2028':
			out.WriteString(`\u2028`)
		case '\u2029':
			out.WriteString(`\u2029`)
		default:
			if r < 0x20 || r == 0x7F {
				fmt.Fprintf(&out, `\u%04x`, r)
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
	return out.String()
}

// prettyJSON writes a value the way Foundation's JSONSerialization does with the options
// prettyPrinted, sortedKeys and withoutEscapingSlashes on macOS: two spaces per level,
// `"key" : value`, and an empty table or list as an empty line between its brackets.
// There is no newline at the end.
func prettyJSON(value any) string {
	var out strings.Builder
	writePretty(&out, value, "")
	return out.String()
}

func writePretty(out *strings.Builder, value any, indent string) {
	inner := indent + "  "
	switch v := value.(type) {
	case map[string]any:
		if len(v) == 0 {
			out.WriteString("{\n\n" + indent + "}")
			return
		}
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out.WriteString("{\n")
		for i, key := range keys {
			if i > 0 {
				out.WriteString(",\n")
			}
			out.WriteString(inner)
			out.WriteString(foundationString(key))
			out.WriteString(" : ")
			writePretty(out, v[key], inner)
		}
		out.WriteString("\n" + indent + "}")
	case []any:
		if len(v) == 0 {
			out.WriteString("[\n\n" + indent + "]")
			return
		}
		out.WriteString("[\n")
		for i, item := range v {
			if i > 0 {
				out.WriteString(",\n")
			}
			out.WriteString(inner)
			writePretty(out, item, inner)
		}
		out.WriteString("\n" + indent + "]")
	case json.Number:
		out.WriteString(string(v))
	case string:
		out.WriteString(foundationString(v))
	case bool:
		if v {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case []string:
		items := make([]any, len(v))
		for i, s := range v {
			items[i] = s
		}
		writePretty(out, items, indent)
	case nil:
		out.WriteString("null")
	default:
		// Values this package builds itself are strings, tables and lists only.
		data, _ := json.Marshal(v)
		out.Write(data)
	}
}

// foundationString is a string literal as JSONSerialization writes it without escaping slashes.
func foundationString(value string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range value {
		switch r {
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
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&out, `\u%04x`, r)
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
	return out.String()
}

// textStyle is how a text file marks its lines and whether it starts with a byte order mark,
// so that an edit can write what it adds the same way.
type textStyle struct {
	bom  bool
	crlf bool
}

func styleOf(data []byte) textStyle {
	return textStyle{bom: bytes.HasPrefix(data, byteOrderMark), crlf: bytes.Contains(data, []byte("\r\n"))}
}

// apply gives text written with "\n" the file's line endings and byte order mark. It never
// adds a byte order mark the file did not have.
func (s textStyle) apply(text string) []byte {
	if s.crlf {
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if s.bom && !strings.HasPrefix(text, string(byteOrderMark)) {
		text = string(byteOrderMark) + text
	}
	return []byte(text)
}
