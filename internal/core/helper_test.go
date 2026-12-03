package core

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Tests/TroyCoreTests/HelperTests.swift

func TestHelper_TagsAreTrimmedDeduplicatedWithoutCaseAndKeepOrder(t *testing.T) {
	tags, err := normalizeTags([]string{"  Swift ", "swift", "", "Core", "CORE", "x"})
	check(t, err)
	expect(t, sameStrings(tags, []string{"Swift", "Core", "x"}), "%v", tags)

	_, err = normalizeTags([]string{strings.Repeat("t", 61)})
	expect(t, wantKind(t, err, ErrorInvalid) == "Tag \""+strings.Repeat("t", 20)+"…\" is 61 characters long; the limit is 60.", "%v", err)
	_, err = normalizeTags([]string{strings.Repeat("t", 60)})
	check(t, err)

	var many []string
	for index := 0; index < 21; index++ {
		many = append(many, fmt.Sprintf("t%d", index))
	}
	_, err = normalizeTags(many)
	expect(t, wantKind(t, err, ErrorInvalid) == "A record can have at most 20 tags; got 21.", "%v", err)

	_, err = normalizeTags([]string{"a\x00b"})
	expect(t, wantKind(t, err, ErrorInvalid) == "A tag must not contain the character U+0000.", "%v", err)

	_, err = normalizeTags([]string{`say "hi"`})
	expect(t, wantKind(t, err, ErrorInvalid) == `Tag "say "hi"" contains a quote, a backslash or a control character. Use plain words.`, "%v", err)

	// Nothing at all is an empty list, not nil: it is stored as [].
	none, err := normalizeTags(nil)
	check(t, err)
	expect(t, none != nil && len(none) == 0, "%#v", none)
	// Lengths are counted in characters, not bytes: sixty Korean syllables are fine.
	_, err = normalizeTags([]string{strings.Repeat("가", 60)})
	check(t, err)
}

func TestHelper_RecordPathsAreNormalized(t *testing.T) {
	cases := map[string]string{
		"./src/":                   "src",
		"  src//core///a.swift ":   "src/core/a.swift",
		"src/**/*.ts":              "src",
		"src/app/ab*":              "src/app",
		"lib/[ab]/x":               "lib",
		"*.md":                     "",
		"**/foo":                   "",
		"./":                       "",
		"/abs/dir/":                "/abs/dir",
		"/*.md":                    "",
		"\n/*.md":                  "",
		"a/./b/../c":               "a/./b/../c",
		"././x":                    "x",
		"what?/x":                  "",
		"dir/what?/x":              "dir",
		".":                        "",
		"":                         "",
		"   ":                      "",
		"docs/한글 문서.md":            "docs/한글 문서.md",
		`back\slash/name with [`:   `back\slash`,
		`just\a\backslash\name.go`: `just\a\backslash\name.go`,
	}
	for raw, want := range cases {
		if got := posixPaths.recordPath(raw); got != want {
			t.Errorf("recordPath(%q) = %q, want %q", raw, got, want)
		}
	}
	paths, err := recordPaths([]string{"./src/", "src/**/*.ts", "a.swift", "", "a.swift"})
	check(t, err)
	expect(t, sameStrings(paths, []string{"src", "a.swift"}), "%v", paths)

	_, err = recordPaths([]string{strings.Repeat("p", 301)})
	expect(t, wantKind(t, err, ErrorInvalid) == "Path \""+strings.Repeat("p", 40)+"…\" is 301 characters long; the limit is 300.", "%v", err)
	var many []string
	for index := 0; index < 51; index++ {
		many = append(many, fmt.Sprintf("p%d", index))
	}
	_, err = recordPaths(many)
	expect(t, wantKind(t, err, ErrorInvalid) == "A record can touch at most 50 paths; got 51.", "%v", err)
	_, err = recordPaths([]string{"a\x00"})
	expect(t, wantKind(t, err, ErrorInvalid) == "A path must not contain the character U+0000.", "%v", err)
}

func TestHelper_PathOverlapUsesComponentBoundaries(t *testing.T) {
	expect(t, pathsOverlap("src", "src"), "equal paths")
	expect(t, pathsOverlap("src", "src/a/b.swift"), "a folder and a file in it")
	expect(t, pathsOverlap("src/a/b.swift", "src"), "the other way round")
	expect(t, !pathsOverlap("src/a", "src/ab"), "src/a and src/ab")
	expect(t, !pathsOverlap("src", "srcs"), "src and srcs")
	shared := sharedPaths([]string{"src"}, []string{"src/a.swift", "docs"})
	expect(t, sameStrings(shared, []string{"src/a.swift"}), "%v", shared)
	shared = sharedPaths([]string{"src", "src/a.swift", "lib"}, []string{"src/a.swift", "lib"})
	expect(t, sameStrings(shared, []string{"src/a.swift", "lib"}), "%v", shared)
}

func TestHelper_ProjectPathsAreAbsoluteAndStandardized(t *testing.T) {
	// The Swift rules, on every system.
	for raw, want := range map[string]string{"/a/b/": "/a/b", "/a/./b/../c": "/a/c", "/": "/", "//a///b": "/a/b", "/../..": "/", "/a/b/../../../c": "/c"} {
		got, ok := posixPaths.normalize(raw)
		expect(t, ok && got == want, "normalize(%q) = %q, %v; want %q", raw, got, ok, want)
	}
	_, ok := posixPaths.normalize("relative/dir")
	expect(t, !ok, "a relative path is not absolute")
	expect(t, posixPaths.contains("/a/b", "/a/b/c"), "/a/b contains /a/b/c")
	expect(t, !posixPaths.contains("/a/b", "/a/bc"), "/a/b does not contain /a/bc")
	expect(t, posixPaths.contains("/", "/a"), "the root contains everything")
	expect(t, posixPaths.contains("/a/b", "/a/b"), "a folder contains itself")
	expect(t, !posixPaths.contains("/a/b", "/a"), "a folder does not contain its parent")

	// And for the system the tests run on.
	path, err := ProjectPath(osPath("/a/b/"))
	check(t, err)
	expect(t, path == osPath("/a/b"), "%q", path)
	path, err = ProjectPath(osPath("/a/./b/../c"))
	check(t, err)
	expect(t, path == osPath("/a/c"), "%q", path)
	path, err = ProjectPath("  " + osPath("/a/b") + "\n")
	check(t, err)
	expect(t, path == osPath("/a/b"), "%q", path)
	home := HomeDir()
	if home == "" {
		t.Fatal("no home folder")
	}
	path, err = ProjectPath("~/dev/x")
	check(t, err)
	expect(t, path == must(NormalizeFolder(home))(t)+string(hostPaths.separator())+"dev"+string(hostPaths.separator())+"x", "%q", path)

	_, err = ProjectPath("relative/dir")
	expect(t, wantKind(t, err, ErrorInvalid) == "\"relative/dir\" is not an absolute path. Use a full path such as "+hostPaths.example()+".", "%v", err)
	_, err = ProjectPath("   ")
	expect(t, wantKind(t, err, ErrorInvalid) == "A project path must not be empty.", "%v", err)
	_, err = ProjectPath("/a\x00b")
	expect(t, wantKind(t, err, ErrorInvalid) == "A path must not contain the character U+0000.", "%v", err)
	_, err = ProjectPath(osPath("/" + strings.Repeat("x", 1100)))
	expect(t, strings.HasSuffix(wantKind(t, err, ErrorInvalid), "characters long; the limit is 1024."), "%v", err)
	var many []string
	for index := 0; index < 21; index++ {
		many = append(many, osPath(fmt.Sprintf("/work/p%d", index)))
	}
	_, err = projectPaths(many)
	expect(t, wantKind(t, err, ErrorInvalid) == "A project can link at most 20 folders; got 21.", "%v", err)
	expect(t, PathContains(osPath("/a/b"), osPath("/a/b/c")) && !PathContains(osPath("/a/b"), osPath("/a/bc")), "PathContains")
}

func TestHelper_SearchTermsSplitAndEscape(t *testing.T) {
	terms := splitSearchTerms("  alpha \t beta\ngamma ")
	expect(t, sameStrings(terms, []string{"alpha", "beta", "gamma"}), "%v", terms)
	expect(t, len(splitSearchTerms("a b c d e f g h i j k")) == LimitSearchTerms, "at most eight terms")
	expect(t, likePattern(`100%_a\`) == `%100\%\_a\\%`, "%s", likePattern(`100%_a\`))
	expect(t, ftsPhrase(`say "hi"`) == `"say ""hi"""`, "%s", ftsPhrase(`say "hi"`))
	expect(t, usesIndex("abc"), "abc")
	expect(t, !usesIndex("제한"), "two Korean characters")
	expect(t, usesIndex("토큰별"), "three Korean characters")
}

func TestHelper_BigramSimilarity(t *testing.T) {
	expect(t, similarityScore("Add export command", "add export command") == 1, "case is ignored")
	expect(t, similarityScore("", "x") == 0, "nothing to compare")
	a, b := bigrams("a"), bigrams("A")
	expect(t, len(a) == 1 && len(b) == 1, "a single character counts as itself")
	for key := range a {
		if _, ok := b[key]; !ok {
			t.Error("a and A differ")
		}
	}
	expect(t, len(bigrams("ab")) == 1, "ab")
	expect(t, len(bigrams("ab cd, x")) == 3, "ab cd, x")
	expect(t, similarityScore("토큰별 호출 제한", "토큰을 호출할 때 제한") >= LimitSimilarThreshold, "Korean particles: %v", similarityScore("토큰별 호출 제한", "토큰을 호출할 때 제한"))
	expect(t, similarityScore("Database migration plan", "토큰별 호출 제한") == 0, "unrelated")
}

func TestHelper_AgeReadsShort(t *testing.T) {
	now := time.Unix(10_000_000, 0)
	ago := func(seconds int) time.Time { return now.Add(-time.Duration(seconds) * time.Second) }
	expect(t, AgeShort(ago(5*60), now) == "5m", "5m")
	expect(t, AgeShort(ago(2*3600), now) == "2h", "2h")
	expect(t, AgeShort(ago(3*86400), now) == "3d", "3d")
	expect(t, AgeShort(ago(15*86400), now) == "2w", "2w")
	expect(t, strings.Contains(AgeShort(ago(200*86400), now), "-"), "a date")
	// The steps in between, and the phrases.
	cases := []struct {
		seconds int
		short   string
		phrase  string
	}{
		{0, "0m", "just now"}, {59, "0m", "just now"}, {60, "1m", "1m ago"}, {3599, "59m", "59m ago"},
		{3600, "1h", "1h ago"}, {86399, "23h", "23h ago"}, {86400, "1d", "1d ago"}, {14*86400 - 1, "13d", "13d ago"},
		{14 * 86400, "2w", "2w ago"}, {63*86400 - 1, "8w", "8w ago"}, {-500, "0m", "just now"},
	}
	for _, c := range cases {
		expect(t, AgeShort(ago(c.seconds), now) == c.short, "%d seconds: %s", c.seconds, AgeShort(ago(c.seconds), now))
		expect(t, AgeAgo(ago(c.seconds), now) == c.phrase, "%d seconds: %s", c.seconds, AgeAgo(ago(c.seconds), now))
	}
	// From nine weeks on it is the day in the local time zone.
	local := time.Local
	t.Cleanup(func() { time.Local = local })
	moment := time.Date(2026, time.September, 1, 23, 30, 0, 0, time.UTC)
	later := moment.Add(63 * 24 * time.Hour)
	time.Local = time.UTC
	expect(t, AgeShort(moment, later) == "2026-09-01" && AgeAgo(moment, later) == "on 2026-09-01", "%s", AgeAgo(moment, later))
	time.Local = time.FixedZone("KST", 9*3600)
	expect(t, AgeDate(moment) == "2026-09-02" && AgeAgo(moment, later) == "on 2026-09-02", "in Seoul it is the next day: %s", AgeDate(moment))
	time.Local = time.FixedZone("PST", -8*3600)
	expect(t, AgeDate(moment) == "2026-09-01", "in Los Angeles: %s", AgeDate(moment))
}

func TestHelper_PrefixNeverCutsACharacterApart(t *testing.T) {
	cases := []struct {
		text  string
		count int
		want  string
	}{
		{"hello", 3, "hel"},
		{"hello", 5, "hello"},
		{"hello", 9, "hello"},
		{"hello", 0, ""},
		{"한국어 문서", 2, "한국"},
		{"cafe\u0301 au lait", 5, "cafe\u0301"}, // the accent stays with its letter
		{"cafe\u0301 au lait", 4, "caf"},        // and the letter does not go without it: back off, never run over
		{"cafe\u0301 au lait", 3, "caf"},        // and the letter does not go without it
		{"e\u0301\u0302x", 3, "e\u0301\u0302"},  // several marks
		{"e\u0301\u0302x", 2, ""},
		{"e\u0301\u0302x", 1, ""},
		{"a\u200Db", 1, ""},                           // joined: all or nothing
		{"a\u200Db", 2, ""},                           // not right after the joiner either
		{"ok \U0001F468\u200D\U0001F469 x", 4, "ok "}, // an emoji sequence is not cut in two
		{"ok \U0001F468\u200D\U0001F469 x", 6, "ok \U0001F468\u200D\U0001F469"},
		{"❤\uFE0F!", 2, "❤\uFE0F"}, // variation selector
		{"❤\uFE0F!", 1, ""},
		{"\u1112\u1161\u11AB\u1100\u1173\u11AF", 4, "\u1112\u1161\u11AB"}, // Hangul written as separate jamo
		{"\u0301abc", 2, "\u0301a"},
	}
	for _, c := range cases {
		if got := Prefix(c.text, c.count); got != c.want {
			t.Errorf("Prefix(%q, %d) = %q, want %q", c.text, c.count, got, c.want)
		}
	}
}

func TestHelper_StringListsAreStoredAsTheSwiftVersionWroteThem(t *testing.T) {
	cases := []struct {
		values []string
		want   string
	}{
		{nil, "[]"},
		{[]string{}, "[]"},
		{[]string{"a"}, `["a"]`},
		{[]string{"src/x", "docs/a b.md"}, `["src/x","docs/a b.md"]`},
		{[]string{"R&D", "<tag>", "고객 인터뷰", "it's"}, `["R&D","<tag>","고객 인터뷰","it's"]`},
		{[]string{`a"b`, `c\d`, "tab\there", "line\nbreak", "\r\b\f", "\x01\x1f\x7f"}, `["a\"b","c\\d","tab\there","line\nbreak","\r\b\f","\u0001\u001f` + "\x7f" + `"]`},
		{[]string{"\u2028\u2029"}, "[\"\u2028\u2029\"]"},
	}
	for _, c := range cases {
		got := encodeStrings(c.values)
		expect(t, got == c.want, "encodeStrings(%q) = %s, want %s", c.values, got, c.want)
		back := decodeStrings(got)
		expect(t, back != nil && sameStrings(back, c.values), "decodeStrings(%s) = %q", got, back)
	}
	for _, broken := range []string{"", "[]", "not json", `{"a":1}`, `[1,2]`, "null"} {
		back := decodeStrings(broken)
		expect(t, back != nil && len(back) == 0, "decodeStrings(%q) = %#v", broken, back)
	}
}

func TestHelper_TextRules(t *testing.T) {
	got, err := requiredText("  Title\n", "Title", 240)
	check(t, err)
	expect(t, got == "Title", "%q", got)
	_, err = requiredText(" \t\n", "Title", 240)
	expect(t, wantKind(t, err, ErrorInvalid) == "Title must not be empty.", "%v", err)
	_, err = requiredText("a\x00b", "Project name", 240)
	expect(t, wantKind(t, err, ErrorInvalid) == "Project name must not contain the character U+0000.", "%v", err)
	_, err = requiredText(strings.Repeat("x", 241), "Title", 240)
	expect(t, wantKind(t, err, ErrorInvalid) == "Title is 241 characters long; the limit is 240.", "%v", err)
	// Characters, not bytes: 240 Korean syllables are 720 bytes and within the limit.
	_, err = requiredText(strings.Repeat("가", 240), "Title", 240)
	check(t, err)
	_, err = requiredText(strings.Repeat("가", 241), "Title", 240)
	wantKind(t, err, ErrorInvalid)

	got, err = verbatimText("  kept as typed \n", "Body", 100)
	check(t, err)
	expect(t, got == "  kept as typed \n", "%q", got)
	got, err = optionalText("  \n", "Link note", 240)
	check(t, err)
	expect(t, got == "", "%q", got)
	// What is not Unicode is repaired on the way in, as a Swift String would have it.
	got, err = requiredText("caf\xff", "Title", 240)
	check(t, err)
	expect(t, got == "caf\uFFFD", "%q", got)
	// Every kind of white space Swift trims is trimmed.
	got, err = requiredText("\u00A0\u2003\u3000x\u2028\u0085", "Title", 240)
	check(t, err)
	expect(t, got == "x", "%q", got)
	// Foundation's set, which the Swift version trimmed with, still counts the zero-width space
	// (U+200B) as a space: at the ends it goes, inside the text it stays.
	got, err = requiredText("\u200B a\u200Bb \u200B", "Title", 240)
	check(t, err)
	expect(t, got == "a\u200Bb", "%q", got)
	_, err = requiredText("\u200B", "Title", 240)
	expect(t, wantKind(t, err, ErrorInvalid) == "Title must not be empty.", "%v", err)
	// A zero-width joiner or a byte order mark is not white space to either.
	got, err = requiredText("\u200Dx\uFEFF", "Title", 240)
	check(t, err)
	expect(t, got == "\u200Dx\uFEFF", "%q", got)

	expect(t, cleanLabel("  claude-code/a3f\x00 \n") == "claude-code/a3f", "%q", cleanLabel("  claude-code/a3f\x00 \n"))
	expect(t, characterCount(cleanLabel(strings.Repeat("가", 200))) == LimitAgentLabel, "the label is cut to the limit")
}

// The fragment search of ResolveProject: without case, and without the accents of Roman, Greek
// and Cyrillic letters, as Foundation compared for the Swift version.
func TestHelper_AFragmentIsFoundWithoutCaseAndAccents(t *testing.T) {
	for _, test := range []struct {
		name, fragment string
		found          bool
		why            string
	}{
		{"Troy", "TRO", true, "case does not count"},
		{"Caf\u00e9 Se\u00f1or", "cafe", true, "an accent in the name"},
		{"Caf\u00e9 Se\u00f1or", "SENOR", true, "an accent in the name, another case"},
		{"Cafe", "caf\u00e9", true, "an accent in the fragment"},
		{"Cafe\u0301", "caf\u00e9", true, "the accent as a code point of its own on one side"},
		{"Cafe\u0301 au lait", "cafe au", true, "a combining accent in the middle"},
		{"D\u1ef1 \u00e1n", "du an", true, "Vietnamese: a letter with two marks"},
		{"\u0388\u03c1\u03b3\u03bf", "\u03b5\u03c1\u03b3\u03bf", true, "Greek: a tonos"},
		{"\u039f\u0394\u039f\u03a3", "\u03bf\u03b4\u03bf\u03c2", true, "Greek: capital sigma and the small one at the end of a word"},
		{"\u0401\u043b\u043a\u0430", "\u0435\u043b\u043a\u0430", true, "Cyrillic: io and ie"},
		{"\u0421\u0430\u0440\u0430\u0439", "\u0441\u0430\u0440\u0430\u0438", true, "Cyrillic: short i and i"},
		{"Stra\u00dfe", "STRASSE", true, "a sharp s is ss"},
		{"Strasse", "stra\u00dfe", true, "and ss is a sharp s"},
		{"\u212a9", "k9", true, "the Kelvin sign is a K"},
		{"\u0130stanbul", "istanbul", true, "a capital I with a dot is an I with a mark"},
		{"D\u0131\u015f", "dis", false, "a dotless i is a letter of its own"},
		{"\u0141\u00f3d\u017a", "lodz", false, "an l with a stroke is a letter of its own"},
		{"\u0141\u00f3d\u017a", "\u0142odz", true, "the other letters of that name lose their marks"},
		{"K\u00f8kken", "kokken", false, "an o with a stroke is a letter of its own"},
		{"\u304c\u304f", "\u304b\u304f", false, "Japanese: the voicing mark makes another syllable"},
		{"\u0e01\u0e48\u0e32", "\u0e01\u0e32", false, "Thai: a tone mark stays"},
		{"\u0e01\u0e48\u0e32", "\u0e01\u0e48\u0e32", true, "Thai: with its tone mark"},
		{"\ud55c\uae00 \ud504\ub85c\uc81d\ud2b8", "\uae00 \ud504", true, "Hangul syllables as they are"},
		{"\ud55c\uae00", "\ud558", false, "a Hangul syllable is not found by the one without its final consonant"},
		{"\u1112\u1161\u11ab\u1100\u1173\u11af", "\ud55c\uae00", true, "Hangul: the name as separate jamo, the fragment as syllables"},
		{"\ud55c\uae00 \ud504\ub85c\uc81d\ud2b8", "\u1100\u1173\u11af", true, "Hangul: the name as syllables, the fragment as separate jamo"},
		{"\ud558\u11ab\uae00", "\ud55c", true, "Hangul: a syllable followed by its final consonant as a jamo of its own"},
		{"\u1112\u1161\u11ab\u1100\u1173\u11af", "\u1112\u1161", false, "Hangul as jamo: still not found by the syllable without its final consonant"},
	} {
		got := strings.Contains(foldForMatching(test.name), foldForMatching(test.fragment))
		expect(t, got == test.found, "%s: %q in %q is %v, folded %q in %q", test.why, test.fragment, test.name, got,
			foldForMatching(test.fragment), foldForMatching(test.name))
	}
	// Every code point that the table gives a base letter is that letter with marks, and the base
	// lies where Roman, Greek and Cyrillic letters lie.
	count := 0
	for _, group := range accentedForms {
		expect(t, group.base < accentLimit, "the base U+%04X is outside the three scripts", group.base)
		for _, form := range group.forms {
			count++
			expect(t, form >= 0x80 && form != group.base, "U+%04X cannot stand for U+%04X", form, group.base)
			expect(t, foldForMatching(string(form)) == foldForMatching(string(group.base)), "U+%04X is not found as U+%04X", form, group.base)
		}
	}
	expect(t, count == len(accentBase), "a code point is in two groups: %d forms, %d of them distinct", count, len(accentBase))
	// Folding twice changes nothing more.
	for r := rune(0); r < 0x3000; r++ {
		once := foldForMatching(string(r))
		expect(t, foldForMatching(once) == once, "U+%04X folds to %q, and that to %q", r, once, foldForMatching(once))
	}
}
