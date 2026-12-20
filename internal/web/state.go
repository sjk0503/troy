package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// The state file: how a second `troy ui` finds the server that is already up for a database,
// so it opens that one in the browser instead of starting another.
//
// It lies next to the database as `ui.json` and holds the port and the sign-in token, so it is
// readable by its owner only. The server writes it once it listens and removes it when it stops
// cleanly. A file left by a server that was killed proves nothing: Running always asks the
// server itself.

// stateFileName is the state file's name in the database's folder.
const stateFileName = "ui.json"

// uiState is what the state file holds.
type uiState struct {
	PID   int    `json:"pid"`
	Port  int    `json:"port"`
	Token string `json:"token"`
	// When the server started, in milliseconds since 1970.
	StartedAt int64 `json:"startedAt"`
	// The database file the server serves, as an absolute path. In remote mode, the local
	// database whose folder holds this file.
	Database string `json:"database"`
	// In remote mode, the address of the Troy server the app shows. Absent otherwise.
	Remote  string `json:"remote,omitempty"`
	Version string `json:"version"`
	// Started by `troy app`, which runs until it is quit. Absent from the file otherwise.
	App bool `json:"app,omitempty"`
}

// absolutePath is a database path as the server reports it: `~` expanded, absolute, clean.
// An in-memory database stays ":memory:".
func absolutePath(dbPath string) string {
	if dbPath == "" || dbPath == ":memory:" {
		return dbPath
	}
	expanded := core.ExpandTilde(dbPath)
	if absolute, err := filepath.Abs(expanded); err == nil {
		return absolute
	}
	return filepath.Clean(expanded)
}

// StatePath is where the server of the database at dbPath keeps its state file: `ui.json` in
// the database's folder. Empty for an in-memory database, which has no folder.
func StatePath(dbPath string) string {
	if dbPath == "" || dbPath == ":memory:" {
		return ""
	}
	return filepath.Join(filepath.Dir(absolutePath(dbPath)), stateFileName)
}

// signInAddress is the address that opens the app and signs the browser in with a sign-in
// code (one use).
func signInAddress(port int, code string) string {
	return "http://127.0.0.1:" + strconv.Itoa(port) + "/?t=" + code
}

// routeAddress is signInAddress that also says where the app opens (see server.signIn).
func routeAddress(port int, code, route string) string {
	address := signInAddress(port, code)
	if route != "" {
		address += "&go=" + url.QueryEscape(route)
	}
	return address
}

// Running reports whether a Troy server is up for the database at dbPath and, when one is, an
// address that opens it, with a fresh sign-in code. It reads the state file and then asks the
// server it names, with the secret of the run from the file: only the server that wrote the
// file accepts it, and its answer says which database it serves. remote is the address of the
// Troy server the app should show (remote mode), or "" for the local database: a server that
// shows another does not count.
func Running(dbPath, remote string) (url string, ok bool) {
	state, ok := runningServer(dbPath, remote)
	if !ok {
		return "", false
	}
	return askAddress(state, "")
}

// RunningApp is Running for the server of `troy app` only: it reports whether `troy app` runs
// for the database and, when it does, an address that opens the app at route ("" for its
// start). A server that `troy ui` started does not count.
func RunningApp(dbPath, remote, route string) (url string, ok bool) {
	if route != "" && !validRoute(route) {
		route = ""
	}
	state, ok := runningServer(dbPath, remote)
	if !ok || !state.App {
		return "", false
	}
	return askAddress(state, route)
}

// runningServer is the state of the server that is up for the database at dbPath and shows
// remote ("" for the database itself), if one is.
func runningServer(dbPath, remote string) (uiState, bool) {
	wanted := absolutePath(dbPath)
	state, found := readState(StatePath(dbPath))
	if !found || !sameDatabase(state.Database, wanted) || state.Remote != remote {
		return uiState{}, false
	}
	served, alive := askRun(state.Port, state.Token, 2*time.Second)
	if !alive || !sameDatabase(served.Database, wanted) || served.Remote != remote {
		return uiState{}, false
	}
	return state, true
}

// askAddress asks the server of state for a sign-in code and makes the address with it.
func askAddress(state uiState, route string) (string, bool) {
	code, given := askSignInCode(state.Port, state.Token, 2*time.Second)
	if !given {
		return "", false
	}
	return routeAddress(state.Port, code, route), true
}

// sameDatabase reports whether two paths name one database file: the same text for this
// system, or the same file on disk under two spellings.
func sameDatabase(a, b string) bool {
	if a == "" || b == "" || a == ":memory:" || b == ":memory:" {
		return false
	}
	if core.SamePath(filepath.Clean(a), filepath.Clean(b)) {
		return true
	}
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(first, second)
}

// readState reads a state file. found is false when there is none or it does not hold what a
// server writes.
func readState(path string) (state uiState, found bool) {
	if path == "" {
		return uiState{}, false
	}
	file, err := os.Open(path)
	if err != nil {
		return uiState{}, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil || json.Unmarshal(data, &state) != nil {
		return uiState{}, false
	}
	if state.Port < 1 || state.Port > 65535 || !isToken(state.Token) {
		return uiState{}, false
	}
	return state, true
}

// isToken reports whether text looks like a sign-in token: it goes into a header and an
// address as it is, so nothing else is let through.
func isToken(text string) bool {
	if len(text) < 16 || len(text) > 200 {
		return false
	}
	for index := 0; index < len(text); index++ {
		character := text[index]
		switch {
		case character >= '0' && character <= '9', character >= 'a' && character <= 'z',
			character >= 'A' && character <= 'Z', character == '-', character == '_':
		default:
			return false
		}
	}
	return true
}

// writeState puts the state file in place, readable by its owner only. It is written under
// another name first and renamed, so a reader never finds half a file and the access is set
// before the token is in it.
func writeState(path string, state uiState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	// An empty file first (CreateTemp makes it with mode 0600), then its access, then the token.
	file, err := os.CreateTemp(filepath.Dir(path), stateFileName+".*.tmp")
	if err != nil {
		return err
	}
	partial := file.Name()
	placed := false
	defer func() {
		if !placed {
			os.Remove(partial)
		}
	}()
	if err := file.Close(); err != nil {
		return err
	}
	if err := restrictToOwner(partial); err != nil {
		return err
	}
	// The file exists, so this keeps its access and only fills it.
	if err := os.WriteFile(partial, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(partial, path); err != nil {
		return err
	}
	placed = true
	return nil
}

// removeState removes the state file when it is still this server's: another server whose
// database lies in the same folder may have written its own since.
func removeState(path, token string) {
	if state, found := readState(path); found && sameToken(state.Token, token) {
		os.Remove(path)
	}
}

// askRun asks the server on port which database it keeps its state file for and which Troy
// server it shows (GET /api/run), signed in with token. alive is false when nothing answers
// there or the answer is not a Troy server's that knows the token. A server of a release before
// remote mode has no /api/run: it serves its database, which its /api/meta names.
func askRun(port int, token string, timeout time.Duration) (served runJSON, alive bool) {
	status, data := askLocal(port, token, "/api/run", timeout)
	if status == http.StatusNotFound {
		var meta struct {
			DBPath string `json:"dbPath"`
		}
		status, data = askLocal(port, token, "/api/meta", timeout)
		if status != http.StatusOK || json.Unmarshal(data, &meta) != nil || meta.DBPath == "" {
			return runJSON{}, false
		}
		return runJSON{Database: meta.DBPath}, true
	}
	if status != http.StatusOK || json.Unmarshal(data, &served) != nil || served.Database == "" {
		return runJSON{}, false
	}
	return served, true
}

// askLocal sends GET path to the server on port, signed in with token, and returns the status
// and the body of its answer; status 0 when nothing answered.
func askLocal(port int, token, path string, timeout time.Duration) (status int, body []byte) {
	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+path, nil)
	if err != nil {
		return 0, nil
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := localClient(timeout).Do(request)
	if err != nil {
		return 0, nil
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return 0, nil
	}
	return response.StatusCode, data
}

// askSignInCode asks the server on port for a fresh sign-in code, with the secret of the run.
func askSignInCode(port int, token string, timeout time.Duration) (code string, given bool) {
	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/api/sign-in-code", nil)
	if err != nil {
		return "", false
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Troy", "1")
	response, err := localClient(timeout).Do(request)
	if err != nil {
		return "", false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", false
	}
	var answer struct {
		Code string `json:"code"`
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil || json.Unmarshal(data, &answer) != nil || !isToken(answer.Code) {
		return "", false
	}
	return answer.Code, true
}

// localClient is a client that goes straight to this machine: never through a proxy, and
// nowhere else on a redirect.
func localClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
