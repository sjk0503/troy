package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/tray"
)

// The icon's menu: the records in progress, one item each, the count beside the icon, and the
// app's places. In English, and in Korean where the system's language is Korean.
func TestMenuState(t *testing.T) {
	english, korean := language{}, language{korean: true}
	on, off := true, false

	empty := menuState(english, nil, &off, menuPlace{offer: "choose"})
	if empty.Badge != "" || empty.Tooltip != "Troy" {
		t.Errorf("badge %q, tooltip %q", empty.Badge, empty.Tooltip)
	}
	equalItems(t, empty.Menu, []tray.Item{
		{ID: menuOpen, Title: "Open Troy", Default: true},
		{Separator: true},
		{Title: "Nothing in progress", Disabled: true},
		{Separator: true},
		{Title: "Records: this computer", Disabled: true},
		{ID: menuSwitch, Title: "Use a Troy Server…"},
		{ID: menuSettings, Title: "Settings…"},
		{ID: menuLogin, Title: "Open at Login", Checkable: true},
		{Separator: true},
		{ID: menuQuit, Title: "Quit Troy"},
	})

	one := []inProgress{{ID: 42, ProjectID: 3, Title: "Price in cents", Project: "Shop"}}
	state := menuState(korean, one, &on, menuPlace{host: "troy.example.com", offer: "local"})
	if state.Badge != "1" || state.Tooltip != "Troy: 진행 중 1개" {
		t.Errorf("badge %q, tooltip %q", state.Badge, state.Tooltip)
	}
	equalItems(t, state.Menu, []tray.Item{
		{ID: menuOpen, Title: "Troy 열기", Default: true},
		{Separator: true},
		{Title: "진행 중 1개", Disabled: true},
		{ID: menuRecord + 42, Title: "#42 Price in cents"},
		{Separator: true},
		{Title: "기록 위치: Troy 서버 troy.example.com", Disabled: true},
		{ID: menuSwitch, Title: "이 컴퓨터의 데이터베이스 사용"},
		{ID: menuSettings, Title: "설정…"},
		{ID: menuLogin, Title: "로그인 시 열기", Checkable: true, Checked: true},
		{Separator: true},
		{ID: menuQuit, Title: "Troy 종료"},
	})

	// Records of two projects name their project; an ended session says so; a long title is
	// cut; past eight records the rest are one item away. Without a place for login items
	// there is no toggle.
	var many []inProgress
	for index := range 11 {
		many = append(many, inProgress{ID: int64(100 + index), ProjectID: int64(1 + index%2), Title: fmt.Sprintf("Task %d", index), Project: fmt.Sprintf("P%d", 1+index%2)})
	}
	many[0].Title = strings.Repeat("long title ", 10)
	many[1].Ended = true
	state = menuState(english, many, nil, menuPlace{})
	if state.Badge != "11" || state.Tooltip != "Troy: 11 in progress" {
		t.Errorf("badge %q, tooltip %q", state.Badge, state.Tooltip)
	}
	titles := []string{}
	for _, item := range state.Menu {
		if item.ID > menuRecord {
			titles = append(titles, item.Title)
		}
		if item.ID == menuLogin {
			t.Error("a login toggle without a place for it")
		}
	}
	if len(titles) != menuRecords {
		t.Fatalf("%d records listed: %v", len(titles), titles)
	}
	if want := "#100 " + strings.TrimSpace(strings.Repeat("long title ", 10))[:59] + "… (P1)"; titles[0] != want {
		t.Errorf("got %q, want %q", titles[0], want)
	}
	if titles[1] != "#101 Task 1 (P2), session ended" {
		t.Errorf("got %q", titles[1])
	}
	more := false
	for _, item := range state.Menu {
		if item.ID == menuAllInProgress && item.Title == "3 more…" {
			more = true
		}
	}
	if !more {
		t.Error("no item for the records not listed")
	}
	if menuState(korean, many, nil, menuPlace{}).Menu[11].Title != "3개 더 보기…" {
		t.Errorf("Korean: %+v", menuState(korean, many, nil, menuPlace{}).Menu[11])
	}

	// A number too large for a menu item's ID is left out of the list, not of the count.
	huge := []inProgress{{ID: menuLastID, ProjectID: 1, Title: "Far"}}
	if state := menuState(english, huge, nil, menuPlace{}); state.Badge != "1" || len(state.Menu) != 9 || state.Menu[3].ID != menuAllInProgress {
		t.Errorf("menu %+v", state.Menu)
	}
}

func equalItems(t *testing.T, got, want []tray.Item) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d items, want %d:\n%+v", len(got), len(want), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Errorf("item %d: got %+v, want %+v", index, got[index], want[index])
		}
	}
}

func TestMenuRoute(t *testing.T) {
	records := []inProgress{{ID: 42, ProjectID: 3}}
	for id, want := range map[int]string{
		menuOpen:          "",
		menuSettings:      "#/settings",
		menuAllInProgress: "#/all/now",
		menuRecord + 42:   "#/p/3/now?r=42",
		menuRecord + 7:    "#/all/now?r=7",
		menuLastID:        fmt.Sprintf("#/all/now?r=%d", menuLastID-menuRecord),
	} {
		if route, ok := menuRoute(id, records); !ok || route != want {
			t.Errorf("menuRoute(%d) = %q, %v; want %q", id, route, ok, want)
		}
	}
	for _, id := range []int{0, menuLogin, menuQuit, menuRecord, menuLastID + 1} {
		if route, ok := menuRoute(id, records); ok {
			t.Errorf("menuRoute(%d) = %q", id, route)
		}
	}
}

func TestShorten(t *testing.T) {
	for text, want := range map[string]string{
		"Short":       "Short",
		"abcdefghij":  "abcdefghij",
		"abcdefghijk": "abcdefghi…",
		"abcd fghijk": "abcd fghi…",
		"abcdefgh jk": "abcdefgh…",
		"가나다라마바사아자차카": "가나다라마바사아자…",
	} {
		if got := shorten(text, 10); got != want {
			t.Errorf("shorten(%q) = %q, want %q", text, got, want)
		}
	}
	if got := shorten(" Line\nend\tand  space ", 40); got != "Line end and space" {
		t.Errorf("got %q", got)
	}
}

// The menu lists the records in progress of the active projects, and knows whose session
// has ended.
func TestTheMenuReadsTheRecordsInProgress(t *testing.T) {
	database := filepath.Join(t.TempDir(), "troy.db")
	store, err := core.Open(database, core.Options{Agent: "codex/a1f"})
	check(t, err)
	shop, err := store.CreateProject("Shop", "", nil)
	check(t, err)
	old, err := store.CreateProject("Old", "", nil)
	check(t, err)
	claimed, err := store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Price in cents", Status: core.StatusDoing})
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Not started"})
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: old.ID, Kind: core.KindTask, Title: "Archived work", Status: core.StatusDoing})
	check(t, err)
	archived := core.ProjectArchived
	_, err = store.UpdateProject(old.ID, core.ProjectPatch{Status: &archived})
	check(t, err)
	check(t, store.Close())

	session, err := sessions.Open(database).Register("codex/a1f")
	check(t, err)

	app := openTestApp(t, database)
	records, err := app.inProgress()
	check(t, err)
	if len(records) != 1 || records[0].ID != claimed.Record.ID || records[0].Project != "Shop" || records[0].Ended {
		t.Fatalf("records %+v", records)
	}
	check(t, session.Close())
	records, err = app.inProgress()
	check(t, err)
	if len(records) != 1 || !records[0].Ended {
		t.Fatalf("after the session ended: %+v", records)
	}
	state := app.state()
	if state.Badge != "1" {
		t.Errorf("badge %q", state.Badge)
	}
}

func openTestApp(t *testing.T, database string) *residentApp {
	t.Helper()
	store, err := core.Open(database, core.Options{Agent: appAgent})
	check(t, err)
	t.Cleanup(func() { store.Release() })
	return newResidentApp(&appData{database: database, store: store}, &Console{Stdout: &strings.Builder{}, stderr: &strings.Builder{}})
}

func TestAppLoginOption(t *testing.T) {
	database := filepath.Join(t.TempDir(), "troy.db")
	result := troy(t, "--db", database, "app", "--login", "maybe")
	if result.status != 2 || !strings.Contains(result.stderr, "--login is on or off, got 'maybe'.") {
		t.Errorf("status %d, stderr %q", result.status, result.stderr)
	}
}

// The entry that starts Troy at login runs `troy app` on the database it was set up for,
// without opening the app.
func TestLoginCommand(t *testing.T) {
	got := loginCommand("/Users/me/.local/bin/troy", "/Users/me/dev/troy.db")
	want := []string{"/Users/me/.local/bin/troy", "--db", "/Users/me/dev/troy.db", "app", "--no-open"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q", got)
	}
}

// A file the system reads at login is written whole, and only a file Troy wrote is replaced
// or removed.
func TestSetLoginFile(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "autostart")
	path := filepath.Join(folder, "troy.desktop")
	const mark = "X-Troy-Login-Item=1"
	check(t, setLoginFile(path, false, mark, nil))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("turning off made a file")
	}
	check(t, setLoginFile(path, true, mark, []byte("first\n"+mark+"\n")))
	check(t, setLoginFile(path, true, mark, []byte("second\n"+mark+"\n")))
	data, err := os.ReadFile(path)
	check(t, err)
	if string(data) != "second\n"+mark+"\n" {
		t.Errorf("content %q", data)
	}
	entries, err := os.ReadDir(folder)
	check(t, err)
	if len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
	check(t, setLoginFile(path, false, mark, nil))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}

	check(t, os.WriteFile(path, []byte("someone else's\n"), 0o644))
	for _, enabled := range []bool{true, false} {
		if err := setLoginFile(path, enabled, mark, []byte(mark)); err == nil || !strings.Contains(err.Error(), "was not written by Troy") {
			t.Errorf("enabled %v: %v", enabled, err)
		}
	}
	data, err = os.ReadFile(path)
	check(t, err)
	if string(data) != "someone else's\n" {
		t.Errorf("someone else's file was changed: %q", data)
	}
}
