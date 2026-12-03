package mcp

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// The step after the port (IMPROVEMENTS-SPEC I2, I3): the lean session start, several records
// in one save, shorter replies and the nudges.

// MARK: Several records in one save

func TestImprovementsThreeLinkedRecordsInOneSave(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Batch")
	text := h.ok("troy_save", args{"project": project, "records": list{
		args{"kind": "task", "title": "Ship the export"},
		args{"kind": "decision", "title": "Markdown is the format", "body": "Readable everywhere.", "parent": "@1"},
		args{"kind": "note", "title": "Tables need escaping", "links": list{args{"to": list{"@1", "@2"}, "relation": "relates_to"}}},
	}})
	equal(t, text, strings.Join([]string{
		"Saved 3 records in project #1 Batch:",
		"#1 [task/open]",
		"#2 [decision/open]; linked: part of #1",
		"#3 [note/open]; linked: relates to #1, relates to #2",
	}, "\n"))
	two := must(h.store.Detail(2))(t)
	expect(t, len(two.Links) == 2, "#2 is part of #1 and related to #3: %d links", len(two.Links))
	// The relation names as keys work as in a single save.
	more := h.ok("troy_save", args{"project": project, "records": list{
		args{"kind": "task", "title": "Write the parser"},
		args{"kind": "task", "title": "Test the parser", "links": args{"depends_on": "@1"}},
	}})
	contains(t, more, "#5 [task/open]; linked: depends on #4")
}

func TestImprovementsABatchIsCheckedBeforeAnythingIsSaved(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Checked")
	for _, c := range []struct {
		records any
		want    string
	}{
		{list{args{"kind": "note", "title": "Fine"}, args{"kind": "nothing", "title": "x"}},
			`Record 2: "kind" must be one of: task, decision, note, result, prompt; got "nothing".`},
		{list{args{"kind": "note"}}, `Record 1: "title" is required, for example title: "Add the export command".`},
		{list{args{"kind": "note", "title": "x", "project": 1}}, `Record 1: troy_save does not take "project". Arguments: kind, title, body, tags, paths, status, parent, links.`},
		{list{args{"kind": "note", "title": "x", "parent": "@1"}}, `Record 1: "@1" names no earlier record: the first record cannot refer to another record of this call.`},
		{list{args{"kind": "note", "title": "x"}, args{"kind": "note", "title": "y", "parent": "@3"}}, `Record 2: "@3" names no earlier record of this call: use "@1".`},
		{list{args{"kind": "note", "title": "x"}, args{"kind": "note", "title": "y"}, args{"kind": "note", "title": "z", "links": list{args{"to": "@0", "relation": "relates_to"}}}}, `Record 3: "@0" names no earlier record of this call: use "@1" to "@2".`},
		{list{"text"}, `Record 1 of "records" must be an object such as {"kind": "note", "title": "…"}.`},
		{list{}, `"records" takes 1 to 10 records; got 0.`},
		{"x", `"records" must be a list of records such as [{"kind": "note", "title": "…"}].`},
	} {
		equal(t, h.fails("troy_save", args{"project": project, "records": c.records}), c.want)
	}
	equal(t, h.fails("troy_save", args{"project": project, "kind": "note", "records": list{args{"kind": "note", "title": "x"}}}),
		`Pass either one record or "records", not both: "kind" belong inside an item of "records".`)
	expect(t, len(must(h.store.List(core.RecordQuery{}))(t)) == 0, "nothing was saved")
}

func TestImprovementsAFailureKeepsWhatWasSavedBeforeIt(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Partial")
	text := h.ok("troy_save", args{"project": project, "records": list{
		args{"kind": "note", "title": "Saved first"},
		args{"kind": "note", "title": "Waits on a record that is not there", "parent": 999},
		args{"kind": "note", "title": "Never tried"},
		args{"kind": "note", "title": "Never tried either"},
	}})
	equal(t, text, strings.Join([]string{
		"Saved 1 record in project #1 Partial:",
		"#1 [note/open]",
		"Record 2 was not saved: No record #999.",
		"Records 3 to 4 were not tried. Fix record 2 and save the rest again.",
	}, "\n"))
	expect(t, len(must(h.store.List(core.RecordQuery{}))(t)) == 1, "the first record stays saved")
	// When the first one fails, nothing was saved and the call is an error.
	equal(t, h.fails("troy_save", args{"project": project, "records": list{args{"kind": "note", "title": "x", "parent": 999}}}),
		"Record 1: No record #999.")
}

func TestImprovementsTheFirstSaveCreatesTheProjectWithABatch(t *testing.T) {
	dir := newRepoDir(t)
	root := dir.folder("dev/shop", true)
	h := newHarness(t, harnessOptions{workingDirectory: root})
	text := h.ok("troy_save", args{"project": root, "records": list{
		args{"kind": "decision", "title": "Prices in cents"},
		args{"kind": "task", "title": "Convert the old prices", "links": list{args{"to": "@1", "relation": "derived_from"}}},
	}})
	equal(t, text, strings.Join([]string{
		`Created project #1 "shop", linked to ` + root + ".",
		"Saved 2 records in project #1 shop:",
		"#1 [decision/open]",
		"#2 [task/open]; linked: derived from #1",
	}, "\n"))
	expect(t, h.projectCount(false) == 1, "one project")
}

// MARK: Replies and nudges

func TestImprovementsSaveRepliesAreShortAndNudgeAboutSize(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Short")
	long := strings.Repeat("A long title word ", 5) + "end" // 93 characters
	text := h.ok("troy_save", args{"project": project, "kind": "note", "title": long, "body": strings.Repeat("b", 2_001)})
	equal(t, text, strings.Join([]string{
		"Saved #1 [note/open] in project #1 Short.",
		"Title is 93 characters. Keep titles under 70 so the project state stays short; details belong in the body.",
		"Body is 2001 characters. Later sessions pay for every character they read: keep the conclusion and the reason, drop the narration.",
	}, "\n"))
	// A prompt may be long; a title of 80 characters draws nothing.
	text = h.ok("troy_save", args{"project": project, "kind": "prompt", "title": strings.Repeat("p", 80), "body": strings.Repeat("b", 5_000)})
	equal(t, text, "Saved #2 [prompt/open] in project #1 Short.")
	// The update reply cuts the title.
	updated := h.ok("troy_update", args{"id": 1, "status": "done"})
	hasPrefix(t, updated, `Updated #1 [note/done] "`+core.Prefix(long, 49)+`…": status open → done.`)
}

func TestImprovementsSimilarRecordsAreFewAndShort(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Similar")
	title := "Export every record of the project as Markdown with links and tags included for review"
	for range 5 {
		h.save(project, "task", title+fmt.Sprint(len(must(h.store.List(core.RecordQuery{}))(t))), nil)
	}
	text := h.ok("troy_save", args{"project": project, "kind": "task", "title": title})
	listed := strings.Count(text, "\n- #")
	expect(t, listed == 3, "three similar records at most: %d in %s", listed, text)
	contains(t, text, "- #5 [task/open] "+core.Prefix(title, 59)+"… (")
}

// A record the agent wrote in the same call, or linked the new record to, is not one it has
// to be told about: only records it may have missed are listed as similar.
func TestImprovementsSimilarLeavesOutRecordsOfTheSameCallAndLinkedOnes(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Known")
	h.save(project, "task", "Checkout page redesign", nil)
	text := h.ok("troy_save", args{"project": project, "records": list{
		args{"kind": "task", "title": "Checkout page redesign: payment form"},
		args{"kind": "task", "title": "Checkout page redesign: payment form validation", "parent": "@1"},
		args{"kind": "decision", "title": "Checkout page redesign: use the hosted payment form", "links": list{args{"to": "@1", "relation": "relates_to"}}},
	}})
	equal(t, text, strings.Join([]string{
		"Saved 3 records in project #1 Known:",
		"#2 [task/open]",
		"#3 [task/open]; linked: part of #2",
		"#4 [decision/open]; linked: relates to #2",
		"About #2:",
		"Similar records already exist. Link them with troy_link, or reuse one instead of duplicating:",
		"- #1 [task/open] Checkout page redesign (81%)",
		"About #3:",
		"Similar records already exist. Link them with troy_link, or reuse one instead of duplicating:",
		"- #1 [task/open] Checkout page redesign (67%)",
		"About #4:",
		"Similar records already exist. Link them with troy_link, or reuse one instead of duplicating:",
		"- #1 [task/open] Checkout page redesign (69%)",
	}, "\n"))

	// A single save: the parent it names is left out, and the next best takes its place.
	single := h.ok("troy_save", args{"project": project, "kind": "task", "title": "Checkout page redesign: address form", "parent": 1})
	equal(t, single, strings.Join([]string{
		"Saved #5 [task/open] in project #1 Known. Linked: part of #1.",
		"Similar records already exist. Link them with troy_link, or reuse one instead of duplicating:",
		"- #2 [task/open] Checkout page redesign: payment form (82%)",
		"- #4 [decision/open] Checkout page redesign: use the hosted payment form (71%)",
		"- #3 [task/open] Checkout page redesign: payment form validation (69%)",
	}, "\n"))

	// Nothing is said when every similar record is one of the call.
	fresh := h.newProject("Fresh")
	alone := h.ok("troy_save", args{"project": fresh, "records": list{
		args{"kind": "task", "title": "Rotate the signing keys"},
		args{"kind": "task", "title": "Rotate the signing keys on staging"},
	}})
	equal(t, alone, strings.Join([]string{
		"Saved 2 records in project #2 Fresh:",
		"#6 [task/open]",
		"#7 [task/open]",
	}, "\n"))
}

// MARK: The lean session start

func TestImprovementsTheSessionStartIsLean(t *testing.T) {
	store := memoryStore(t, "codex/a1f")
	project := must(store.CreateProject("Lean", "A summary the session start leaves out.", []string{fixedPath("lean")}))(t)
	longTitle := strings.Repeat("word ", 30)
	for index := 1; index <= 12; index++ {
		must(store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: fmt.Sprintf("Claimed %d %s", index, longTitle), Status: core.StatusDoing}))(t)
	}
	overview := must(store.Overview(project.ID, false))(t)
	now := time.Now()
	ended := func(label string) bool { return label == "codex/a1f" }
	text, listed := ContextText(overview, Seen{Now: now, Ended: ended}, ContextOptions{SessionStart: true})
	lines := strings.Split(text, "\n")
	equal(t, lines[0], SessionStartLine)
	equal(t, lines[1], `Project #1 "Lean": 12 records, 0 open tasks, 12 in progress, last activity just now`)
	lacks(t, text, "summary the session start")
	lacks(t, text, "Folders:")
	contains(t, text, "\n+4 more\n")
	expect(t, len(listed) >= 8, "the listed records are noted: %v", listed)
	for _, line := range lines {
		if strings.HasPrefix(line, "#") {
			title := line[strings.Index(line, " ")+1 : strings.LastIndex(line, " (")]
			expect(t, characterCount(title) <= 90, "a title is cut to 90 characters: %d", characterCount(title))
			hasSuffix(t, line, "(codex/a1f, 0m, session ended)")
		}
	}
	expect(t, characterCount(text) <= SessionStartDefaultChars, "within 2,400 characters: %d", characterCount(text))
	hasSuffix(t, text, `More: troy_context for the full state, troy_read {"ids":[…]} for bodies. Save each decision, finding and finished piece of work as it happens: troy_save {"project":1,…}.`)
	for _, forbidden := range []string{"—", "·"} {
		lacks(t, text, forbidden)
	}
	// A session that resumed after the project changed hears so first.
	since := now.Add(-time.Hour)
	away, _ := ContextText(overview, Seen{Now: now}, ContextOptions{SessionStart: true, ResumedAfter: &since})
	hasPrefix(t, away, AwayLine+"\n"+SessionStartLine+"\n")
}
