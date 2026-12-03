package web

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sjk0503/troy/internal/usage"
)

// The Insights page shows the note about token estimates in the reader's language when the
// note is the one it knows, and as the server sent it otherwise. The copies in the app and in
// the development server have to be the server's sentence, or a Korean reader gets it in
// English.
func TestTheAppKnowsTheNoteAboutTokenEstimates(t *testing.T) {
	want := strconv.Quote(usage.TokensNote)
	app, err := fs.ReadFile(embeddedFiles, "assets/js/views/insights.js")
	if err != nil {
		t.Fatal(err)
	}
	mock, err := os.ReadFile(filepath.Join("dev", "mock-stats.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string][]byte{"assets/js/views/insights.js": app, "dev/mock-stats.mjs": mock} {
		if !strings.Contains(string(text), want) {
			t.Errorf("%s does not hold the note the server sends: %s", name, want)
		}
	}
}
