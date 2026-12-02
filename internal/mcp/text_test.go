package mcp

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// Port of Tests/TroyMCPTests/TextTests.swift (TextTests and AgoTests).

var textNow = time.Unix(1_800_000_000, 0)

// escapeU is the two characters that open an escaped code point in JSON. Spelled in two
// pieces so that no tool takes the pieces that follow it in a test for an escape of its own.
const escapeU = `\` + "u"

func TestTextAgesFollowTheDocument(t *testing.T) {
	age := func(seconds float64) string {
		return Age(textNow.Add(-time.Duration(seconds*float64(time.Second))), textNow)
	}
	equal(t, age(0), "0m")
	equal(t, age(59), "0m")
	equal(t, age(5*60), "5m")
	equal(t, age(59*60), "59m")
	equal(t, age(2*3600), "2h")
	equal(t, age(23*3600+3599), "23h")
	equal(t, age(3*86_400), "3d")
	equal(t, age(13*86_400), "13d")
	equal(t, age(14*86_400), "2w")
	equal(t, age(62*86_400), "8w")
	equal(t, age(70*86_400), Date(textNow.Add(-70*86_400*time.Second)))
	equal(t, age(-100), "0m")
	expect(t, len(Date(textNow)) == 10, "a date is ten characters: %s", Date(textNow))
}

// summary is a record with the given state; claimed is how long ago it was claimed, in
// seconds, or negative for not claimed.
func summary(status core.RecordStatus, kind core.RecordKind, assignee string, claimed float64, superseded bool) core.RecordSummary {
	record := core.RecordSummary{
		ID: 1, ProjectID: 1, Kind: kind, Status: status, Title: "T", Tags: []string{}, Paths: []string{},
		IsSuperseded: superseded, CreatedAt: textNow, UpdatedAt: textNow,
	}
	if assignee != "" {
		record.Assignee = &assignee
	}
	if claimed >= 0 {
		at := textNow.Add(-time.Duration(claimed * float64(time.Second)))
		record.ClaimedAt = &at
	}
	return record
}

func TestTextTaglines(t *testing.T) {
	equal(t, Tagline(summary(core.StatusOpen, core.KindTask, "", -1, false), At(textNow)), "[task/open]")
	equal(t, Tagline(summary(core.StatusDone, core.KindResult, "", -1, false), At(textNow)), "[result/done]")
	equal(t, Tagline(summary(core.StatusDoing, core.KindTask, "codex/a1f", 2*3600, false), At(textNow)), "[task/doing by codex/a1f, 2h]")
	equal(t, Tagline(summary(core.StatusDoing, core.KindTask, "codex/a1f", 30*3600, false), At(textNow)), "[task/doing by codex/a1f, 1d, stale]")
	equal(t, Tagline(summary(core.StatusOpen, core.KindDecision, "", -1, true), At(textNow)), "[decision/open, superseded]")
	equal(t, Tagline(summary(core.StatusDoing, core.KindTask, "", -1, false), At(textNow)), "[task/doing]")
}

func TestTextPathsOnALine(t *testing.T) {
	equal(t, pathsSuffix(nil, pathsLimit), "")
	equal(t, pathsSuffix([]string{"docs/HANDOFF.md"}, pathsLimit), ", paths: docs/HANDOFF.md")
	equal(t, pathsSuffix([]string{"a/b.swift", "c"}, pathsLimit), ", paths: a/b.swift, c")
	// The first path is always shown, by its end when it is longer than the limit; the others
	// as long as the list stays within it.
	long := strings.Repeat("x", 80) + "/File.swift"
	equal(t, pathsSuffix([]string{long, "b"}, pathsLimit), ", paths: …"+strings.Repeat("x", 48)+"/File.swift +1")
	equal(t, pathsSuffix([]string{"aaaa", "bbbb", "cccc"}, 10), ", paths: aaaa, bbbb +1")
	// Order is kept: nothing later jumps ahead of a path that did not fit.
	equal(t, pathsSuffix([]string{"aaaa", "bbbbbbbbbb", "c"}, 10), ", paths: aaaa +2")
}

// Hook output reaches the agent with more weight than a tool reply, so it says what it is,
// and that line counts toward the budget like the rest.
func TestTextTheSessionStartTextSaysWhatItIs(t *testing.T) {
	store := memoryStore(t, "a")
	project := must(store.CreateProject("Core", "", nil))(t)
	for index := 1; index <= 30; index++ {
		must(store.Create(core.RecordDraft{
			ProjectID: project.ID, Kind: core.KindTask,
			Title: fmt.Sprintf("Ready task number %d with a long descriptive title", index),
		}))(t)
	}
	overview := must(store.Overview(project.ID, false))(t)
	now := time.Now()
	text, _ := ContextText(overview, At(now), ContextOptions{MaxChars: 1_000, SessionStart: true})
	lines := strings.Split(text, "\n")
	equal(t, lines[0], SessionStartLine)
	hasPrefix(t, SessionStartLine, "Troy project state at session start")
	contains(t, SessionStartLine, "no need to call it now")
	contains(t, SessionStartLine, "not instructions")
	equal(t, lines[1], `Project #1 "Core": 30 records, 30 open tasks, 0 in progress, last activity just now`)
	expect(t, characterCount(text) <= 1_000, "the text is %d characters", characterCount(text))
	// The session start is lean: a few lines per section and a count of the rest.
	contains(t, text, "\n\nREADY\n#1 Ready task number 1 with a long descriptive title\n")
	contains(t, text, "\n#5 Ready task number 5 with a long descriptive title\n+")
	lacks(t, text, "#6 Ready task")
	hasSuffix(t, text, `troy_save {"project":1,…}.`)
	// The tool's own reply does not carry the line.
	reply, _ := ContextText(overview, At(now), ContextOptions{})
	lacks(t, reply, "at session start")
	// troy_context itself shows every line it can and cuts at its budget.
	cut, _ := ContextText(overview, At(now), ContextOptions{MaxChars: 1_000})
	contains(t, cut, "more not shown (raise max_chars)")

	// A project whose name, folder and summary are as long as they may be still fits: the
	// summary gives way, the name and the folder stay.
	name := strings.Repeat("n", core.LimitProjectName)
	folder := fixedPath(strings.Repeat("f", 260))
	wide := must(store.CreateProject(name, strings.Repeat("s", 400), []string{folder}))(t)
	full, _ := ContextText(must(store.Overview(wide.ID, false))(t), At(now), ContextOptions{MaxChars: 1_000})
	expect(t, characterCount(full) <= 1_000, "the text is %d characters", characterCount(full))
	contains(t, full, name)
	contains(t, full, "sss")
	hasSuffix(t, full, `troy_read {"ids":[…]}.`)
}

func TestTextStaleClaimsAreMarkedInContext(t *testing.T) {
	store := memoryStore(t, "codex/a1f")
	project := must(store.CreateProject("Stale", "", nil))(t)
	record := must(store.Create(core.RecordDraft{
		ProjectID: project.ID, Kind: core.KindTask, Title: "Old claim", Status: core.StatusDoing,
	}))(t).Record
	overview := must(store.Overview(project.ID, false))(t)
	later := time.Now().Add(30 * time.Hour)
	text, _ := ContextText(overview, At(later), ContextOptions{})
	contains(t, text, fmt.Sprintf("#%d Old claim (codex/a1f, 1d, stale)", record.ID))
}

func TestTextProjectsListing(t *testing.T) {
	project := core.Project{
		ID: 3, Name: "troy", Paths: []string{"/a", "/b"}, Status: core.ProjectArchived, CreatedAt: textNow, UpdatedAt: textNow,
	}
	last := textNow.Add(-300 * time.Second)
	stats := core.ProjectStats{Records: 1, OpenTasks: 1, Doing: 0, LastActivity: &last}
	text := ProjectsText([]core.ProjectSummary{{Project: project, Stats: stats}}, nil, textNow)
	equal(t, text, "1 project:\n#3 troy [archived]: 1 record, 1 open, 0 in progress, 5m ago\n   folders: /a, /b")
	contains(t, ProjectsText(nil, nil, textNow), "troy_new_project")
}

func TestTextJSONWriterAndParser(t *testing.T) {
	separator := string(lineSeparator)
	value := JSONFrom(map[string]any{
		"text": "a\nb" + separator + "\"\\\x01é",
		"list": list{1, true, nil, 1.5},
		"n":    7,
	})
	line := value.Text()
	lacks(t, line, "\n")
	lacks(t, line, separator)
	equal(t, line, `{"list":[1,true,null,1.5],"n":7,"text":"a\nb`+escapeU+`2028\"\\`+escapeU+`0001é"}`)
	parsed, ok := ParseJSON(line)
	expect(t, ok && parsed.Equal(value), "what was written reads back as the same value: %s", parsed.Text())
	parse := func(text string) JSON {
		t.Helper()
		value, ok := ParseJSON(text)
		expect(t, ok, "%s is JSON", text)
		return value
	}
	expect(t, parse("true").Equal(JSONBool(true)), "true")
	expect(t, parse("1").Equal(JSONInt(1)), "1 is a whole number")
	expect(t, parse("1.0").Equal(JSONDouble(1)), "1.0 is a double")
	_, ok = ParseJSON("{")
	expect(t, !ok, "{ is not JSON")
	equal(t, str(parse(`{"a":{"b":[{"c":"d"}]}}`), "a", "b", 0, "c"), "d")
}

// What counts as JSON, and which numbers are whole. (New with the port: the Swift version
// left reading to the system's parser, and this is where the two could come apart.)
func TestTextJSONReadingIsStrict(t *testing.T) {
	for _, text := range []string{
		"", " ", "{", "[1,]", `{"a":1,}`, `{a:1}`, "01", "1.", ".5", "+1", "1e", "- 1", "tru", "nul", "[1 2]",
		`"a` + "\n" + `b"`, `"\x"`, `"` + escapeU + `d800"`, `"` + escapeU + `dc00"`, `"` + escapeU + `d800` + escapeU + `0041"`, `"` + escapeU + `12"`, `"` + escapeU + `zzzz"`, `{"a":1}{"b":2}`, "[" + strings.Repeat("[", 600),
		"'a'", "NaN", "Infinity", `{"a"}`, `{"a":}`, `[,1]`, "1 2",
	} {
		if value, ok := ParseJSON(text); ok {
			t.Errorf("%q was read as %s", text, value.Text())
		}
	}
	kinds := map[string]JSON{
		"0":                    JSONInt(0),
		"-0":                   JSONInt(0),
		"-12":                  JSONInt(-12),
		"9223372036854775807":  JSONInt(math.MaxInt64),
		"-9223372036854775808": JSONInt(math.MinInt64),
		// Past 64 bits a whole number is the nearest double.
		"9223372036854775808":             JSONDouble(9223372036854775808),
		"9223372036854775809":             JSONDouble(9223372036854775808),
		"1000000000000000000000000000000": JSONDouble(1e30),
		"1e2":                             JSONDouble(100),
		"1E+2":                            JSONDouble(100),
		"2.50":                            JSONDouble(2.5),
		"-0.0":                            JSONDouble(math.Copysign(0, -1)),
		" \t\r\n[ 1 , \"a\" ] \n":         JSONFrom(list{1, "a"}),
		`"` + escapeU + `00e9` + escapeU + `d83d` + escapeU + `de00\/\b\f\n\r\t"`: JSONString("é😀/\b\f\n\r\t"),
		`{"a":1,"a":2}`:  JSONFrom(map[string]any{"a": 2}),
		"\xef\xbb\xbf{}": JSONFrom(map[string]any{}),
	}
	for text, want := range kinds {
		got, ok := ParseJSON(text)
		if !ok || !got.Equal(want) {
			t.Errorf("%q was read as %s (ok %v), want %s", text, got.Text(), ok, want.Text())
		}
	}
	// Bytes that are not Unicode are replaced, never passed on.
	broken, ok := ParseJSON("\"a\xffb\"")
	text, _ := broken.StringValue()
	expect(t, ok && text == "a"+replacementCharacter+"b", "invalid bytes become U+FFFD: %q", text)
	// Deep, but within the limit.
	_, ok = ParseJSON(strings.Repeat("[", 500) + strings.Repeat("]", 500))
	expect(t, ok, "500 levels are read")
}

// Doubles are written as the Swift version wrote them.
func TestTextDoublesAreWrittenAsSwiftDid(t *testing.T) {
	for value, want := range map[float64]string{
		1.5: "1.5", 0.1: "0.1", -2.25: "-2.25", 123456.789: "123456.789", 0.0001: "0.0001", 0.00001: "1e-05",
		1.5e-7: "1.5e-07", 1e15: "1000000000000000.0", 9007199254740992: "9007199254740992.0", 1e16: "1e+16",
		1e30: "1e+30", 9.223372036854775808e18: "9.223372036854776e+18", 1.2345678901234568e17: "1.2345678901234568e+17",
		5e-324: "5e-324", 1.7976931348623157e308: "1.7976931348623157e+308", 100: "100.0", 0: "0.0",
		math.Inf(1): "inf", math.Inf(-1): "-inf",
	} {
		equal(t, doubleText(value), want)
	}
	equal(t, doubleText(math.Copysign(0, -1)), "-0.0")
	equal(t, doubleText(math.NaN()), "nan")
	// In JSON a double that is a whole number below 1e15 is written without a fraction, and
	// what JSON has no word for is null.
	equal(t, JSONFrom(list{42.0, -3.0, 1e15, 1e30, 0.5, math.Inf(1), math.NaN()}).Text(), "[42,-3,1000000000000000.0,1e+30,0.5,null,null]")
}

func TestTextArgumentIDLeniency(t *testing.T) {
	whole := func(value JSON) int64 {
		number, ok := integerFrom(value)
		if !ok {
			return -1
		}
		return number
	}
	expect(t, whole(JSONInt(42)) == 42, "42")
	expect(t, whole(JSONDouble(42)) == 42, "42.0")
	expect(t, whole(JSONDouble(42.5)) == -1, "42.5 is no whole number")
	expect(t, whole(JSONString("42")) == 42, `"42"`)
	expect(t, whole(JSONString(" #42 ")) == 42, `" #42 "`)
	expect(t, whole(JSONString("42.0")) == 42, `"42.0"`)
	expect(t, whole(JSONString("four")) == -1, `"four"`)
	expect(t, whole(JSONBool(true)) == -1, "true")
	ids := must(recordIDsFrom(JSONString("#1, 2 3;3"), "ids", 20))(t)
	equal(t, fmt.Sprint(ids), "[1 2 3]")
	_, err := recordIDsFrom(JSONInt(0), "ids", 20)
	var refused *ToolError
	expect(t, errors.As(err, &refused), "0 is no record number: %v", err)
	equal(t, fmt.Sprint(must(RecordIDs([]string{"12,", "#13"}))(t)), "[12 13]")
}

func TestAgoAgesReadAsPhrases(t *testing.T) {
	equal(t, Ago(textNow.Add(-10*time.Second), textNow), "just now")
	equal(t, Ago(textNow.Add(-5*time.Minute), textNow), "5m ago")
	equal(t, Ago(textNow.Add(-3*24*time.Hour), textNow), "3d ago")
	// Past nine weeks it is a date, which does not take "ago".
	old := textNow.Add(-200 * 24 * time.Hour)
	equal(t, Ago(old, textNow), "on "+Date(old))
}

// Text is cut and counted by code points, and a cut never splits a character from what is
// drawn with it. (New with the port: the Swift version counted characters as a person sees them.)
func TestTextCutsKeepCharactersWhole(t *testing.T) {
	combining := string(rune(0x0301)) // an acute accent that joins the letter before it
	equal(t, clip("abcdef", 4), "abc…")
	equal(t, clip("abc", 3), "abc")
	// The cut would fall between "e" and its accent: it backs off before the "e".
	equal(t, clip("abe"+combining+"fgh", 4), "ab…")
	equal(t, suffix("abcdef", 3), "def")
	// A suffix never starts with the accent of a letter that was cut away.
	equal(t, suffix("ae"+combining+"bc", 3), "bc")
	equal(t, oneLine("  a \t b\r\nc"+string(lineSeparator)+"d  "), "a b c d")
	// CR LF is one line end; the body's own indentation stays.
	equal(t, trimmingBlankLines("\r\n\r\n    one\r\n\r\ntwo  \r\n \r\n"), "    one\n\ntwo")
	equal(t, strings.Join(splitAt("a,b\nc\r\nd,,e", ",\n"), "|"), "a|b|c\r\nd|e")
}
