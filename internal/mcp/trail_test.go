package mcp

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// The session trail's view of the disk, and its place in the session start.

func TestTrailPorcelainPathsReadsGitsListing(t *testing.T) {
	output := " M src/cart.go\x00M  README.md\x00?? notes/\x00 D old.go\x00 M src/cart.go\x00AM a name with spaces.go\x00"
	got := porcelainPaths(output)
	equal(t, strings.Join(got, "|"), "src/cart.go|README.md|notes/|old.go|a name with spaces.go")
	expect(t, len(porcelainPaths("")) == 0, "an empty listing")
}

func TestTrailChangedFilesInARepositoryAndOutside(t *testing.T) {
	if _, ok := gitExecutable(); !ok {
		t.Skip("git is not installed")
	}
	dir := newRepoDir(t)
	repository := dir.repository("dev/shop")
	dir.write(filepath.Join(repository, "tracked.go"), "package shop\n")
	dir.git(repository, "add", "tracked.go")
	dir.git(repository, "commit", "-q", "-m", "add")
	clean, ok := ChangedFiles(repository, 5*time.Second)
	expect(t, ok && len(clean) == 0, "clean tree: %v %v", clean, ok)

	dir.write(filepath.Join(repository, "tracked.go"), "package shop // changed\n")
	dir.folder("dev/shop/cmd/new")
	dir.write(filepath.Join(repository, "cmd", "new", "main.go"), "package main\n")
	// From a folder below the root the paths are still the root's.
	changed, ok := ChangedFiles(filepath.Join(repository, "cmd"), 5*time.Second)
	expect(t, ok, "git did not answer")
	equal(t, strings.Join(changed, "|"), "tracked.go|cmd/")

	outside := dir.folder("dev/notes")
	if files, ok := ChangedFiles(outside, 5*time.Second); ok {
		t.Errorf("a folder in no repository listed %v", files)
	}
}

func TestTrailTheSessionStartShowsWhatAnEndedHolderLeft(t *testing.T) {
	store := memoryStore(t, "claude-code/a3f")
	project := must(store.CreateProject("Shop", "", []string{fixedPath("shop")}))(t)
	task := must(store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Checkout page", Status: core.StatusDoing, Paths: []string{"web/checkout"}}))(t).Record
	files := []string{"web/checkout/page.tsx", "web/checkout/cart.ts", "api/orders.go", "api/orders_test.go"}
	must(store.RecordTrail(project.ID, []string{"claude-code/a3f"}, core.TrailMark{Event: core.TrailEnded, At: time.Now(), Files: files}))(t)
	overview := must(store.Overview(project.ID, true))(t)
	now := time.Now()

	ended := func(label string) bool { return label == "claude-code/a3f" }
	text, _ := ContextText(overview, Seen{Now: now, Ended: ended}, ContextOptions{SessionStart: true})
	contains(t, text, "#1 Checkout page (claude-code/a3f, 0m, session ended; paths: web/checkout; left changed: web/checkout/page.tsx, web/checkout/cart.ts, api/orders.go +1)\n")
	expect(t, characterCount(text) <= SessionStartDefaultChars, "over the budget: %d", characterCount(text))
	for _, forbidden := range []string{"\u2014", "\u00b7", "\u2013"} {
		lacks(t, text, forbidden)
	}

	// A holder still at work: its trail is not news.
	live, _ := ContextText(overview, Seen{Now: now}, ContextOptions{SessionStart: true})
	contains(t, live, "#1 Checkout page (claude-code/a3f, 0m; paths: web/checkout)\n")
	lacks(t, live, "left changed")

	// A clean tree is not shown either.
	must(store.RecordTrail(project.ID, []string{"claude-code/a3f"}, core.TrailMark{Event: core.TrailEnded, At: now}))(t)
	clean, _ := ContextText(must(store.Overview(project.ID, true))(t), Seen{Now: now, Ended: ended}, ContextOptions{SessionStart: true})
	contains(t, clean, "#1 Checkout page (claude-code/a3f, 0m, session ended; paths: web/checkout)\n")
	_ = task
}
