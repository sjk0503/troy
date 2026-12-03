package mcp

import (
	"math"
	"strings"
	"testing"
)

// Whatever a client sends, reading it must not stop the server, and what was read must be
// written as one line that reads back as the same value. (New with the port: the Swift
// version left reading to the system's parser.)
func FuzzJSON(f *testing.F) {
	for _, seed := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"troy_save","arguments":{"project":1,"kind":"note","title":"x"}}}`,
		`[1, 2.5, -3e10, "a\nb", true, false, null, {"k": []}]`,
		`"` + escapeU + `d83d` + escapeU + `de00 ` + escapeU + `00e9 \" \\ \/"`, `{"a":{"a":{"a":[[[[]]]]}}}`, `1e400`, `-0`, `9223372036854775808`, "\xef\xbb\xbf[]",
		`{"a":1,"a":2}`, "[", `{"a"`, `"` + escapeU + `12`, "nul", "\xff\xfe", "", "  ",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		value, ok := ParseJSON(text)
		if !ok {
			return
		}
		line := value.Text()
		if strings.ContainsAny(line, "\n\r") || strings.Contains(line, string(lineSeparator)) || strings.Contains(line, string(paragraphSeparator)) {
			t.Fatalf("%q was written on more than one line: %q", text, line)
		}
		again, ok := ParseJSON(line)
		if !ok {
			t.Fatalf("%q was written as %q, which is not JSON", text, line)
		}
		if !sameWritten(value, again) {
			t.Fatalf("%q was written as %q, which reads back as %q", text, line, again.Text())
		}
	})
}

// sameWritten reports whether b is what a reads back as after it was written: the same
// value, where a double that is a whole number may come back as that whole number (42.0 is
// written 42), and one that JSON has no word for as null.
func sameWritten(a, b JSON) bool {
	switch a.kind {
	case jsonDouble:
		switch {
		case math.IsInf(a.number, 0) || math.IsNaN(a.number):
			return b.kind == jsonNull
		case b.kind == jsonInt:
			return a.number == float64(b.integer)
		}
		return b.kind == jsonDouble && a.number == b.number
	case jsonArray:
		if b.kind != jsonArray || len(a.items) != len(b.items) {
			return false
		}
		for index := range a.items {
			if !sameWritten(a.items[index], b.items[index]) {
				return false
			}
		}
		return true
	case jsonObject:
		if b.kind != jsonObject || len(a.members) != len(b.members) {
			return false
		}
		for key, member := range a.members {
			other, ok := b.members[key]
			if !ok || !sameWritten(member, other) {
				return false
			}
		}
		return true
	}
	return a.Equal(b)
}
