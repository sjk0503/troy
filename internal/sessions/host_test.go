package sessions

import (
	"os"
	"path/filepath"
	"testing"
)

// The session trail finds the labels of its own session by the client process that started
// the server (Info.Host): the hook and the server have that in common and nothing else.
func TestLabelsOfHostFindsLiveAndEndedFilesOfThatProcess(t *testing.T) {
	if !lockSupported {
		t.Skip("no locks on this system")
	}
	registry := OpenFolder(t.TempDir())
	registry.SetHost("4242@1000")
	first, err := registry.Register("claude-code/a3f")
	if err != nil || !first.Registered() {
		t.Fatalf("register: %v", err)
	}
	// A client that named itself late: its first label stays held, and is found too.
	second, err := registry.Register("claude-code/b7e")
	if err != nil || !second.Registered() {
		t.Fatalf("register: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	other := OpenFolder(registry.Dir())
	other.SetHost("5151@1000")
	third, err := other.Register("codex/7c1")
	if err != nil || !third.Registered() {
		t.Fatalf("register: %v", err)
	}
	defer third.Close()
	defer first.Close()
	// A file written before the field existed, and one that is no session file.
	if err := os.WriteFile(filepath.Join(registry.Dir(), FileName("old/1")), []byte(`{"label":"old/1","pid":1,"startedAt":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(registry.Dir(), "notes.txt"), []byte(`{"label":"x","host":"4242@1000"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	got := registry.LabelsOfHost("4242@1000")
	if len(got) != 2 || got[0] != "claude-code/a3f" || got[1] != "claude-code/b7e" {
		t.Errorf("labels %v", got)
	}
	if got := registry.LabelsOfHost("5151@1000"); len(got) != 1 || got[0] != "codex/7c1" {
		t.Errorf("other host %v", got)
	}
	if got := registry.LabelsOfHost(""); got != nil {
		t.Errorf("an empty host found %v", got)
	}
	if got := (&Registry{}).LabelsOfHost("4242@1000"); got != nil {
		t.Errorf("a registry that knows nothing found %v", got)
	}
	info, ok := registry.Read("claude-code/a3f")
	if !ok || info.Host != "4242@1000" {
		t.Errorf("info %+v", info)
	}
}
