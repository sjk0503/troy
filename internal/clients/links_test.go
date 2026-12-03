package clients

import (
	"os"
	"path/filepath"
	"testing"
)

// Review of file replacement, 5: a settings file that is a relative link to a file not there
// yet, in a folder reached through a link, is written where the link points.
func TestReplaceARelativeLinkInALinkedFolder(t *testing.T) {
	s := testSystem(t)
	base := t.TempDir()
	config := filepath.Join(base, "dotfiles", "cursor", "config")
	home := filepath.Join(base, "home")
	for _, folder := range []string{config, home, filepath.Join(base, "dotfiles", "cursor", "shared")} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(config, filepath.Join(home, ".cursor")); err != nil {
		t.Skip("this system makes no symbolic links here:", err)
	}
	if err := os.Symlink(filepath.Join("..", "shared", "mcp.json"), filepath.Join(config, "mcp.json")); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(home, ".cursor", "mcp.json")
	if _, err := s.Connect(jsonGuide(settings, "mcpServers"), testBinary("bin")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(settings); err != nil {
		t.Errorf("the client finds no settings at %s: %v", settings, err)
	}
	if !fileExists(filepath.Join(base, "dotfiles", "cursor", "shared", "mcp.json")) || fileExists(filepath.Join(home, "shared")) {
		t.Error("written to the wrong place")
	}
}
