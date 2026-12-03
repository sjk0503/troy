package sessions

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The test binary starts itself as a helper process that registers a label and holds it.
const helperEnv = "TROY_SESSIONS_TEST_HELPER"

func TestMain(m *testing.M) {
	if spec := os.Getenv(helperEnv); spec != "" {
		os.Exit(runHelper(spec))
	}
	os.Exit(m.Run())
}

// runHelper registers the label in the folder ("folder\nlabel"), prints "ready" (or "live" when
// the label is taken), then waits for standard input to close and closes the session.
func runHelper(spec string) int {
	folder, label, _ := strings.Cut(spec, "\n")
	label, mode, _ := strings.Cut(label, "\n")
	register := OpenFolder(folder).Register
	if mode == "join" {
		register = OpenFolder(folder).Join
	}
	session, err := register(label)
	if errors.Is(err, ErrLive) {
		fmt.Println("live")
		return 0
	}
	if err != nil || !session.Registered() {
		fmt.Println("failed")
		return 1
	}
	fmt.Println("ready")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	if session.Close() != nil {
		return 1
	}
	return 0
}

type helper struct {
	cmd   *exec.Cmd
	stdin interface{ Close() error }
	first string
}

// startHelper starts a process that registers label in folder and reports its first line.
func startHelper(t *testing.T, folder, label string) *helper {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Skipf("cannot find the test binary: %v", err)
	}
	cmd := exec.Command(executable, "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"="+folder+"\n"+label)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h := &helper{cmd: cmd, stdin: stdin}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lines := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		lines <- strings.TrimSpace(line)
	}()
	select {
	case h.first = <-lines:
	case <-time.After(60 * time.Second):
		t.Fatal("the helper process did not report in time")
	}
	return h
}

// The pure parts.

func TestFileNameIsSafeAndDistinct(t *testing.T) {
	cases := map[string]string{
		"claude-code/a3f": "s-claude-code_2fa3f.json",
		"Claude-Code/a3f": "s-_43laude-_43ode_2fa3f.json",
		"codex/1b2":       "s-codex_2f1b2.json",
		"con":             "s-con.json",
		"NUL":             "s-_4e_55_4c.json",
		"a.b ":            "s-a_2eb_20.json",
		"a_2f":            "s-a_5f2f.json",
		"":                "s-.json",
		"클":               "s-_ed_81_b4.json",
		`..\x:*?"<>|`:     "s-_2e_2e_5cx_3a_2a_3f_22_3c_3e_7c.json",
	}
	for label, want := range cases {
		if got := FileName(label); got != want {
			t.Errorf("FileName(%q) = %q, want %q", label, got, want)
		}
	}
	// No two labels share a name, also when case is ignored.
	labels := []string{"a/b", "a_2fb", "A/b", "a/B", "a.b", "a_b", "ab", "a-b", "a b", "a/b ", strings.Repeat("x", 300), strings.Repeat("x", 301), strings.Repeat("x", 160)}
	seen := map[string]string{}
	for _, label := range labels {
		name := strings.ToLower(FileName(label))
		if other, ok := seen[name]; ok {
			t.Errorf("%q and %q both map to %q", label, other, name)
		}
		seen[name] = label
	}
	for _, label := range append(labels, "CON", "aux", "com1", "LPT9", "x.", "x ") {
		name := FileName(label)
		if len(name) > 255 {
			t.Errorf("FileName(%q) is %d bytes long", label, len(name))
		}
		if !isSessionFile(name) {
			t.Errorf("FileName(%q) = %q is not recognized as a session file", label, name)
		}
		for _, r := range name {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-_~.", r)) {
				t.Errorf("FileName(%q) = %q contains %q", label, name, r)
			}
		}
	}
	if isSessionFile("notes.txt") || isSessionFile("s-A.json") || isSessionFile("s-a.json.tmp") {
		t.Error("files that FileName never makes count as session files")
	}
}

func TestStateDecision(t *testing.T) {
	cases := []struct {
		exists bool
		err    error
		want   State
	}{
		{false, nil, Unknown},
		{true, nil, Ended},
		{true, errBusy, Live},
		{true, fmt.Errorf("wrapped: %w", errBusy), Live},
		{true, errors.New("permission denied"), Unknown},
	}
	for _, c := range cases {
		if got := decide(c.exists, c.err); got != c.want {
			t.Errorf("decide(%v, %v) = %v, want %v", c.exists, c.err, got, c.want)
		}
	}
	for state, name := range map[State]string{Unknown: "unknown", Live: "live", Ended: "ended"} {
		if state.String() != name {
			t.Errorf("%d.String() = %q, want %q", state, state.String(), name)
		}
	}
}

func TestOpenPlacesTheFolderNextToTheDatabase(t *testing.T) {
	database := filepath.Join("data", "troy", "troy.db")
	if got, want := Open(database).Dir(), filepath.Join("data", "troy", "sessions"); got != want {
		t.Errorf("Open(%q).Dir() = %q, want %q", database, got, want)
	}
	for _, path := range []string{"", ":memory:"} {
		if Open(path).Enabled() {
			t.Errorf("Open(%q) should know nothing", path)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if got, want := Open("~/x/troy.db").Dir(), filepath.Join(home, "x", "sessions"); got != want {
			t.Errorf("Open(~/x/troy.db).Dir() = %q, want %q", got, want)
		}
	}
}

func TestARegistryThatKnowsNothing(t *testing.T) {
	for _, registry := range []*Registry{nil, Open(":memory:"), Open(""), OpenFolder("")} {
		session, err := registry.Register("claude-code/a3f")
		if err != nil || session == nil || session.Registered() {
			t.Fatalf("Register on an empty registry = %v, %v", session, err)
		}
		if session.Label() != "claude-code/a3f" {
			t.Errorf("label %q", session.Label())
		}
		if err := session.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		if state := registry.State("claude-code/a3f"); state != Unknown {
			t.Errorf("state %v", state)
		}
		if registry.Sweep(0) != 0 {
			t.Error("sweep removed something")
		}
	}
}

func TestAFolderThatCannotBeCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "troy.db")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The folder would live inside a regular file.
	registry := OpenFolder(filepath.Join(blocker, "sessions"))
	session, err := registry.Register("codex/1b2")
	if err != nil || session.Registered() {
		t.Fatalf("Register = %v, %v; want an unregistered session and no error", session.Registered(), err)
	}
	if registry.State("codex/1b2") != Unknown {
		t.Error("the state should be unknown")
	}
}

// The lock behaviour, within one process.

func TestRegisterHoldCloseInOneProcess(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	const label = "claude-code/a3f"
	if registry.State(label) != Unknown {
		t.Fatal("a label nobody registered is unknown")
	}
	session, err := registry.Register(label)
	if err != nil || !session.Registered() {
		t.Fatalf("Register: %v", err)
	}
	if got := registry.State(label); got != Live {
		t.Fatalf("state while held = %v", got)
	}
	// Asking does not disturb the holder.
	for range 20 {
		if got := registry.State(label); got != Live {
			t.Fatalf("state while held = %v", got)
		}
	}
	info, ok := registry.Read(label)
	if !ok || info.Label != label || info.PID != os.Getpid() || info.StartedAt <= 0 {
		t.Errorf("file content = %+v, %v", info, ok)
	}
	if _, err := registry.Register(label); !errors.Is(err, ErrLive) {
		t.Fatalf("registering a live label again = %v, want ErrLive", err)
	}
	if _, err := Open(filepath.Join(registry.Dir(), "..", "troy.db")).Register(label); !errors.Is(err, ErrLive) {
		t.Fatalf("registering through a second registry = %v, want ErrLive", err)
	}
	if registry.State("claude-code/b4e") != Unknown {
		t.Error("another tag is unknown")
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(); err != nil {
		t.Errorf("closing twice: %v", err)
	}
	if got := registry.State(label); got != Ended {
		t.Fatalf("state after close = %v", got)
	}
	if _, err := os.Stat(filepath.Join(registry.Dir(), FileName(label))); err != nil {
		t.Fatalf("the file should stay after a clean close: %v", err)
	}
	// An ended label is taken over.
	again, err := registry.Register(label)
	if err != nil || !again.Registered() {
		t.Fatalf("taking over an ended label: %v", err)
	}
	defer again.Close()
	if registry.State(label) != Live {
		t.Error("taken over label should be live")
	}
}

func TestProbingNeverMakesARegistrationFail(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	const label = "codex/1b2"
	var stop atomic.Bool
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				registry.State(label)
			}
		}()
	}
	defer func() {
		stop.Store(true)
		wg.Wait()
	}()
	for round := range 100 {
		session, err := registry.Register(label)
		if err != nil || !session.Registered() {
			t.Fatalf("round %d: Register = %v", round, err)
		}
		if err := session.Close(); err != nil {
			t.Fatalf("round %d: Close = %v", round, err)
		}
	}
}

func TestSweepRemovesOnlyOldUnheldSessionFiles(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	old := time.Now().Add(-31 * 24 * time.Hour)
	register := func(label string) *Session {
		session, err := registry.Register(label)
		if err != nil || !session.Registered() {
			t.Fatalf("Register(%q): %v", label, err)
		}
		return session
	}
	age := func(label string) {
		if err := os.Chtimes(filepath.Join(registry.Dir(), FileName(label)), old, old); err != nil {
			t.Fatal(err)
		}
	}
	live := register("claude-code/aaa")
	defer live.Close()
	age("claude-code/aaa")
	register("claude-code/bbb").Close()
	age("claude-code/bbb")
	register("claude-code/ccc").Close() // recent: stays
	foreign := filepath.Join(registry.Dir(), "notes.txt")
	if err := os.WriteFile(foreign, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(foreign, old, old); err != nil {
		t.Fatal(err)
	}

	if removed := registry.Sweep(DefaultMaxAge); removed != 1 {
		t.Errorf("removed %d files, want 1", removed)
	}
	for label, want := range map[string]State{"claude-code/aaa": Live, "claude-code/bbb": Unknown, "claude-code/ccc": Ended} {
		if got := registry.State(label); got != want {
			t.Errorf("State(%q) = %v, want %v", label, got, want)
		}
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Error("a file that is not a session file was removed")
	}
}

func TestCloseRenewsTheAge(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	session, err := registry.Register("codex/old")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-40 * 24 * time.Hour)
	path := filepath.Join(registry.Dir(), FileName("codex/old"))
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if registry.Sweep(DefaultMaxAge) != 0 {
		t.Error("a session that just ended was swept")
	}
}

// The lock behaviour across processes.

func TestAnotherProcessSeesLiveThenEnded(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	const label = "claude-code/x1y"
	h := startHelper(t, registry.Dir(), label)
	if h.first != "ready" {
		t.Fatalf("helper said %q", h.first)
	}
	if got := registry.State(label); got != Live {
		t.Fatalf("state of the helper's label = %v", got)
	}
	if _, err := registry.Register(label); !errors.Is(err, ErrLive) {
		t.Fatalf("registering the helper's label = %v, want ErrLive", err)
	}
	// A second helper is refused too.
	if other := startHelper(t, registry.Dir(), label); other.first != "live" {
		t.Fatalf("second helper said %q", other.first)
	}
	// A clean close: the file stays and the label has ended.
	_ = h.stdin.Close()
	if err := h.cmd.Wait(); err != nil {
		t.Fatalf("helper: %v", err)
	}
	if got := registry.State(label); got != Ended {
		t.Fatalf("state after the helper closed = %v", got)
	}
	if info, ok := registry.Read(label); !ok || info.PID != h.cmd.Process.Pid {
		t.Errorf("file content after close = %+v, %v", info, ok)
	}
	session, err := registry.Register(label)
	if err != nil || !session.Registered() {
		t.Fatalf("taking over: %v", err)
	}
	session.Close()
}

func TestAKilledProcessLeavesAnEndedLabel(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	const label = "codex/k1l"
	h := startHelper(t, registry.Dir(), label)
	if h.first != "ready" {
		t.Fatalf("helper said %q", h.first)
	}
	if got := registry.State(label); got != Live {
		t.Fatalf("state = %v", got)
	}
	if err := h.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = h.cmd.Wait()
	// The system releases the lock when the process is gone; allow it a moment.
	deadline := time.Now().Add(10 * time.Second)
	for registry.State(label) != Ended {
		if time.Now().After(deadline) {
			t.Fatalf("state after kill = %v", registry.State(label))
		}
		time.Sleep(20 * time.Millisecond)
	}
	session, err := registry.Register(label)
	if err != nil || !session.Registered() {
		t.Fatalf("taking over after a kill: %v", err)
	}
	if registry.State(label) != Live {
		t.Error("should be live again")
	}
	session.Close()
}

func TestTheFileStaysReadableWhileHeld(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	const label = "claude-code/r3d"
	h := startHelper(t, registry.Dir(), label)
	if h.first != "ready" {
		t.Fatalf("helper said %q", h.first)
	}
	info, ok := registry.Read(label)
	if !ok || info.Label != label || info.PID != h.cmd.Process.Pid {
		t.Fatalf("reading a held file = %+v, %v", info, ok)
	}
}

// Several processes may run under one fixed label (TROY_AGENT): the label is live while any
// of them runs, and ends with the last.
func TestJoinLetsSeveralProcessesHoldOneLabel(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	const label = "me/fixed"
	h := startHelper(t, registry.Dir(), label+"\njoin")
	if h.first != "ready" {
		t.Fatalf("helper said %q", h.first)
	}
	started := time.Now()
	session, err := registry.Join(label)
	if err != nil || !session.Registered() {
		t.Fatalf("Join while another process holds the label: %v", err)
	}
	if waited := time.Since(started); waited >= registerRetry {
		t.Errorf("Join waited %v for a label it may share", waited)
	}
	if got := registry.State(label); got != Live {
		t.Fatalf("state = %v", got)
	}
	// The first process ends: the label stays live for the second.
	_ = h.stdin.Close()
	if err := h.cmd.Wait(); err != nil {
		t.Fatalf("helper: %v", err)
	}
	if got := registry.State(label); got != Live {
		t.Fatalf("state after the first process ended = %v", got)
	}
	// Nor is the label's file swept while a process holds the label.
	old := time.Now().Add(-40 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(registry.Dir(), FileName(label)), old, old); err != nil {
		t.Fatal(err)
	}
	registry.Sweep(DefaultMaxAge)
	if got := registry.State(label); got != Live {
		t.Fatalf("state after a sweep = %v", got)
	}
	// Another join from this process, then both end.
	third, err := registry.Join(label)
	if err != nil || !third.Registered() {
		t.Fatalf("a third Join: %v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if got := registry.State(label); got != Live {
		t.Fatalf("state with one holder left = %v", got)
	}
	if err := third.Close(); err != nil {
		t.Fatal(err)
	}
	if got := registry.State(label); got != Ended {
		t.Fatalf("state after the last holder ended = %v", got)
	}
	// Register still refuses a label another process holds through Join.
	again, err := registry.Join(label)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if _, err := registry.Register(label); !errors.Is(err, ErrLive) {
		t.Errorf("Register over a joined label = %v, want ErrLive", err)
	}
}

// A probe leaves no lock behind: right after it, registering the label succeeds at once.
// (On Windows the probe's lock must be released explicitly: closing the handle releases it
// only eventually.)
func TestStateLeavesNoLockBehind(t *testing.T) {
	registry := Open(filepath.Join(t.TempDir(), "troy.db"))
	const label = "codex/p0b"
	session, err := registry.Register(label)
	if err != nil {
		t.Fatal(err)
	}
	session.Close()
	saved := registerRetry
	registerRetry = 0
	defer func() { registerRetry = saved }()
	for round := range 50 {
		if got := registry.State(label); got != Ended {
			t.Fatalf("round %d: state = %v", round, got)
		}
		again, err := registry.Register(label)
		if err != nil {
			t.Fatalf("round %d: Register right after a probe = %v", round, err)
		}
		again.Close()
	}
}
