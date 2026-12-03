package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/sessions"
)

// The step after the port (IMPROVEMENTS-SPEC I2, I4, I6) on the command line.

// MARK: The session start reads its payload

func TestImprovementsTheHookReadsWhyTheSessionStarted(t *testing.T) {
	folder := workFolder(t)
	repo := repository(t, filepath.Join(folder, "shop"))
	database := filepath.Join(folder, "troy.db")
	store, err := core.Open(database, core.Options{Agent: "codex/a1f"})
	check(t, err)
	project, err := store.CreateProject("Shop", "", []string{repo})
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Price in cents"})
	check(t, err)
	check(t, store.Close())
	t.Chdir(repo)
	hook := func(payload string) string {
		return succeeded(t, troyWith(t, payload, "--db", database, "context", "--quiet"))
	}

	startup := hook(`{"source":"startup","cwd":"/x","session_id":"s1"}`)
	expect(t, strings.HasPrefix(startup, mcp.SessionStartLine+"\n"), "a start prints the lean state: %s", startup)
	// A payload that is no JSON object, or none at all, changes nothing.
	equal(t, hook("not json"), startup)
	equal(t, hook("[1,2]"), startup)
	equal(t, hook(""), startup)
	for _, source := range []string{"clear", "compact", "fork", "something new"} {
		equal(t, hook(`{"source":"`+source+`"}`), startup)
	}
	// The project changed in the hour the session was away: the state again, saying so first.
	away := hook(`{"source":"resume","seconds_since_last_response":3600}`)
	equal(t, away, mcp.AwayLine+"\n"+startup)
	// A session that resumes right after its last response already has the state. The hook
	// looks back a little further than it is told (resumeMargin), so the last write has to
	// be older than that; the margins are cut short here so that the test need not wait.
	resumeMargins(t, 20*time.Millisecond, 20*time.Millisecond)
	time.Sleep(60 * time.Millisecond)
	equal(t, hook(`{"source":"resume","seconds_since_last_response":0}`), "")
	// Without the number the hook cannot tell, and prints the state as for a start.
	equal(t, hook(`{"source":"resume"}`), startup)

	// The usage log notes why each run happened, whether it printed, and what it listed.
	rows := hookRows(t, database)
	expect(t, len(rows) == 11, "one row per run: %d", len(rows))
	equal(t, rows[0].Event.Detail, `{"state":"project","source":"startup","printed":true,"ids":[1]}`)
	equal(t, rows[1].Event.Detail, `{"state":"project","printed":true,"ids":[1]}`)
	equal(t, rows[8].Event.Detail, `{"state":"project","source":"resume","printed":true,"ids":[1]}`)
	equal(t, rows[9].Event.Detail, `{"state":"project","source":"resume","printed":false}`)
}

// resumeMargins sets how far back a resumed session looks beyond what it is told, for one test.
func resumeMargins(t *testing.T, margin, wholeSecond time.Duration) {
	t.Helper()
	before, beforeWhole := resumeMargin, resumeWholeSecond
	resumeMargin, resumeWholeSecond = margin, wholeSecond
	t.Cleanup(func() { resumeMargin, resumeWholeSecond = before, beforeWhole })
}

// The client measures the time away before it starts the hook, and may cut it to whole
// seconds. Taken as it is, the last response would seem later than it was, and a record that
// another session saved just after it would be missed (seen in the review of 0.3: saved 0.3 s
// after the last response, resumed 2.7 s after it with the payload saying 2).
func TestImprovementsAResumeLooksBackALittleFurtherThanItIsTold(t *testing.T) {
	folder := workFolder(t)
	repo := repository(t, filepath.Join(folder, "shop"))
	database := filepath.Join(folder, "troy.db")
	store, err := core.Open(database, core.Options{Agent: "codex/a1f"})
	check(t, err)
	project, err := store.CreateProject("Shop", "", []string{repo})
	check(t, err)
	t.Chdir(repo)
	// Saved by another session a moment ago, which the client reports as "0 seconds ago".
	_, err = store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Price in cents"})
	check(t, err)
	check(t, store.Close())
	text := succeeded(t, troyWith(t, `{"source":"resume","seconds_since_last_response":0}`, "--db", database, "context", "--quiet"))
	expect(t, strings.HasPrefix(text, mcp.AwayLine+"\n"), "a write just before the reported moment is seen: %q", text)
	contains(t, text, "Price in cents")

	now := time.UnixMilli(1_800_000_000_000)
	back := func(payload string) time.Duration {
		t.Helper()
		after, ok := parseHookPayload([]byte(payload)).resumedAfter(now)
		expect(t, ok, "%s names a moment", payload)
		return now.Sub(after)
	}
	// A number with a fraction is taken as measured; a whole number may have lost a second.
	expect(t, resumeMargin == time.Second && resumeWholeSecond == time.Second, "the margins: %v, %v", resumeMargin, resumeWholeSecond)
	for payload, want := range map[string]time.Duration{
		`{"source":"resume","seconds_since_last_response":2.7}`: 2700*time.Millisecond + time.Second,
		`{"source":"resume","seconds_since_last_response":2}`:   2*time.Second + 2*time.Second,
		`{"source":"resume","seconds_since_last_response":0.0}`: time.Second,
		`{"source":"resume","seconds_since_last_response":0}`:   2 * time.Second,
	} {
		expect(t, back(payload) == want, "%s looks back %v, not %v", payload, back(payload), want)
	}
	// No moment: another source, no number, a negative one, and one that is no time away.
	for _, payload := range []string{
		`{"source":"startup","seconds_since_last_response":5}`,
		`{"source":"resume"}`,
		`{"source":"resume","seconds_since_last_response":-1}`,
		`{"source":"resume","seconds_since_last_response":1e30}`,
		`{"source":"resume","seconds_since_last_response":"5"}`,
	} {
		_, ok := parseHookPayload([]byte(payload)).resumedAfter(now)
		expect(t, !ok, "%s names no moment", payload)
	}
}

// A client that keeps standard input open does not hold the session up.
func TestImprovementsTheHookNeverWaitsLongForItsPayload(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	started := time.Now()
	payload := readHookPayload(reader)
	expect(t, payload.Source == "" && time.Since(started) < 2*time.Second, "nothing arrived: %+v after %v", payload, time.Since(started))
	// A whole object is taken as soon as it is there, also when the pipe stays open.
	second, writer2 := io.Pipe()
	defer writer2.Close()
	go func() { _, _ = io.WriteString(writer2, `{"source":"compact","seconds_since_last_response":12.5}`) }()
	payload = readHookPayload(second)
	expect(t, payload.Source == "compact" && payload.SecondsAway != nil && *payload.SecondsAway == 12.5, "the payload: %+v", payload)
	// A reader that fails gives no payload.
	payload = readHookPayload(io.MultiReader(strings.NewReader(`{"source":"st`), errorReader{}))
	expect(t, payload.Source == "", "a broken payload is no payload: %+v", payload)
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("broken") }

// MARK: troy now

func TestImprovementsNowShowsWhatIsBeingWorkedOn(t *testing.T) {
	folder := workFolder(t)
	database := filepath.Join(folder, "troy.db")
	empty := succeeded(t, troy(t, "--db", database, "now"))
	equal(t, empty, "Nothing is in progress or ready in any active project.\n")

	store, err := core.Open(database, core.Options{Agent: "codex/a1f"})
	check(t, err)
	quiet, err := store.CreateProject("Quiet", "", nil)
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: quiet.ID, Kind: core.KindNote, Title: "Only a note"})
	check(t, err)
	shop, err := store.CreateProject("Shop", "", nil)
	check(t, err)
	claimed, err := store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Price in cents", Status: core.StatusDoing})
	check(t, err)
	first, err := store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Convert old prices"})
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Show prices",
		Links: []core.LinkDraft{{To: first.Record.ID, Relation: core.DependsOn}}})
	check(t, err)
	check(t, store.Close())

	// The session that claimed it ran and ended.
	registry := sessions.Open(database)
	session, err := registry.Register("codex/a1f")
	check(t, err)
	check(t, session.Close())

	text := succeeded(t, troy(t, "--db", database, "now"))
	equal(t, text, strings.Join([]string{
		fmt.Sprintf(`Project #%d "Shop": 1 in progress, 2 open tasks, last activity just now`, shop.ID),
		fmt.Sprintf("  * #%d Price in cents (codex/a1f, 0m, session ended)", claimed.Record.ID),
		"  1 can start, 1 wait",
	}, "\n")+"\n")
	expect(t, !strings.Contains(text, "\x1b["), "no colour codes when the output is not a terminal")
	// With colour the marker alone is coloured.
	db, err := core.Open(database, core.Options{Agent: "troy-cli"})
	check(t, err)
	defer db.Release()
	colored, err := nowText(db, mcp.Seen{Now: time.Now(), Ended: func(string) bool { return true }}, true)
	check(t, err)
	contains(t, colored, "  "+colorGone+"*"+colorReset+" #")
	colored, err = nowText(db, mcp.Seen{Now: time.Now()}, true)
	check(t, err)
	contains(t, colored, "  "+colorLive+"*"+colorReset+" #")
}

// MARK: Stats for the app

func TestImprovementsTheAppAndTheCommandLineShareTheStats(t *testing.T) {
	folder := workFolder(t)
	database := filepath.Join(folder, "troy.db")
	value, exists, err := statsValue(database, 7)
	expect(t, !exists && err == nil, "no log: %v %v", exists, err)
	// Without a log: the short object `troy stats --json` prints then.
	short := string(value.(json.RawMessage))
	contains(t, short, `"exists":false`)
	contains(t, short, `"surface":{`)
	for _, days := range []int{0, 91, -3} {
		_, _, err := statsValue(database, days)
		expect(t, core.KindOf(err) == core.ErrorInvalid, "%d days are refused as invalid: %v", days, err)
	}
	succeeded(t, troyWith(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"x"}}}`+"\n", "--db", database, "mcp"))
	value, exists, err = statsValue(database, 90)
	check(t, err)
	expect(t, exists, "the log exists now")
	text := string(value.(json.RawMessage))
	for _, key := range []string{`"surface":{`, `"use":{`, `"hook_silent":`, `"hook_by_source":`, `"tokens_note":`} {
		contains(t, text, key)
	}
}
