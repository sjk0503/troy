package core

import (
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// Findings of the review of the Go port that changed the code. Each test reproduces the
// reported scenario.

// "shop" in Korean as a keyboard or a model writes it (syllables), and the same word as macOS
// hands out the name of a folder made in Finder (conjoining jamo).
var (
	koreanComposed   = string([]rune{0xC1FC, 0xD551, 0xBAB0})
	koreanDecomposed = string([]rune{0x1109, 0x116D, 0x1111, 0x1175, 0x11BC, 0x1106, 0x1169, 0x11AF})
)

func TestPortReview_HangulJamoComposeIntoSyllables(t *testing.T) {
	expect(t, composeHangul(koreanDecomposed) == koreanComposed, "composed %+q", composeHangul(koreanDecomposed))
	expect(t, composeHangul(koreanComposed) == koreanComposed, "syllables changed: %+q", composeHangul(koreanComposed))
	for _, test := range []struct{ text, want, why string }{
		{"", "", "nothing"},
		{"shop", "shop", "no Hangul"},
		{"하", "하", "a leading and a vowel jamo"},
		{"한", "한", "a syllable without a final consonant and a final jamo"},
		{"한ᆨ", "한ᆨ", "a syllable that has a final consonant takes no second one"},
		{"ᄒᆫ", "ᄒᆫ", "a leading jamo and a final one without a vowel stay apart"},
		{"ᅡᄒ", "ᅡᄒ", "a vowel before a leading jamo stays apart"},
		{"하́", "하́", "a mark after the jamo stays"},
		{"dev/한/x", "dev/한/x", "inside other text"},
		{"ᅟᅡ", "ᅟᅡ", "the leading filler is not one of the 19 leading consonants"},
	} {
		got := composeHangul(test.text)
		expect(t, got == test.want, "%s: %+q became %+q, want %+q", test.why, test.text, got, test.want)
	}
}

func TestPortReview_AProjectIsFoundByItsNameInTheOtherSpelling(t *testing.T) {
	store := memoryStore(t, "")
	saved := must(store.SaveCreatingProject(RecordDraft{Kind: KindNote, Title: "x"}, nil, nil, nil, nil,
		osPath("/work/dev/"+koreanDecomposed)))(t)
	// A name made from a folder is stored as syllables, the way it is typed.
	expect(t, saved.Project.Name == koreanComposed, "the project is named %+q", saved.Project.Name)
	for _, typed := range []string{koreanComposed, koreanDecomposed, string([]rune{0xD551})} {
		found, err := store.ResolveProject(typed, "", false)
		expect(t, err == nil && found.ID == saved.Project.ID, "%+q: %v", typed, err)
	}

	// A project named as jamo by an earlier version is found by the name typed as syllables.
	older := must(store.CreateProject("한글", "", nil))(t)
	found, err := store.ResolveProject("한글", "", false)
	expect(t, err == nil && found.ID == older.ID, "the older project: %v", err)
	// With an exact name the bytes still decide, and the message names the closest match.
	_, err = store.ResolveProject("한글", "", true)
	message := wantKind(t, err, ErrorNotFound)
	expect(t, strings.Contains(message, "Closest: #2 "), "no closest match: %s", message)
}

func TestPortReview_AFolderNameIsTakenWhateverItsSpelling(t *testing.T) {
	store := memoryStore(t, "")
	// An earlier version stored the jamo the file system handed out.
	must(store.CreateProject(koreanDecomposed, "", nil))(t)
	saved := must(store.SaveCreatingProject(RecordDraft{Kind: KindNote, Title: "x"}, nil, nil, nil, nil,
		osPath("/work/dev/"+koreanDecomposed)))(t)
	expect(t, saved.Project.Name == koreanComposed+" (dev)", "a second project with the same looking name: %+q", saved.Project.Name)
}

// Close runs PRAGMA optimize, which may write; Release does not, so a process that only read
// is not held up by an agent that is writing.
func TestPortReview_ReleaseTakesNoWriteLock(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("tester/1")
	project := makeProject(t, store, "Shop")
	for index := range 30 {
		add(t, store, project, "record "+string(rune('a'+index%26)))
	}
	must(store.Search(SearchQuery{Text: "record"}))(t)
	must(store.List(RecordQuery{ProjectID: &project.ID}))(t)

	writer, err := sqlitedb.Open(dir.file(), false)
	check(t, err)
	defer writer.Close()
	check(t, writer.Execute("BEGIN IMMEDIATE"))
	defer writer.Execute("ROLLBACK")

	started := time.Now()
	check(t, store.Release())
	elapsed := time.Since(started)
	expect(t, elapsed < 2*time.Second, "Release waited %v for the write lock", elapsed)
	_, err = store.Record(1)
	message := wantKind(t, err, ErrorDatabase)
	expect(t, message == "The store is closed.", "after Release: %s", message)
	check(t, store.Release())
	check(t, store.Close())
}
