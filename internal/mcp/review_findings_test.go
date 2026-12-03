package mcp

import (
	"fmt"
	"testing"

	"github.com/sjk0503/troy/internal/core"
)

// Port of MCPReviewFindingsTests in Tests/TroyMCPTests/ReviewFindingsTests.swift: one test per
// defect found in review of the server, each reproducing the reported input. (The other suite
// of that file, ClientSettingsFindingsTests, is about client settings files and lives with
// internal/clients.)

// MARK: Numbers

func TestReviewFindingsAWholeNumberTooLargeForAnIntegerDoesNotStopTheServer(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Numbers")
	// 1e30 is a whole number as a double and far outside 64 bits.
	text, _ := h.call("troy_save", args{"project": project, "kind": "note", "title": 1e30})
	expect(t, text != "", "the call is answered")
	hasPrefix(t, text, "Saved #1 ")
	equal(t, must(h.store.Record(1))(t).Title, "1e+30")
	// The server is still answering.
	expect(t, has(h.rpc("ping", nil), "result"), "the server still answers")
}

func TestReviewFindingsAnIdThatCannotBeEchoedExactlyIsRefused(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	huge, _ := h.raw(`{"jsonrpc":"2.0","id":9223372036854775809,"method":"ping"}`)
	expect(t, num(huge, "error", "code") == -32600, "an id beyond 64 bits is refused: %s", huge.Text())
	expect(t, is(huge, nil, "id"), "and answered with a null id: %s", huge.Text())
	fraction, _ := h.raw(`{"jsonrpc":"2.0","id":1.5,"method":"ping"}`)
	expect(t, num(fraction, "error", "code") == -32600, "a fraction is no id: %s", fraction.Text())
	// 7.0 is the integer 7 and comes back as 7.
	whole, _ := h.raw(`{"jsonrpc":"2.0","id":7.0,"method":"ping"}`)
	expect(t, is(whole, 7, "id") && has(whole, "result"), "7.0 comes back as 7: %s", whole.Text())
}

// MARK: Writing to the right project

func TestReviewFindingsAMissingIdNeverFallsBackToANameContainingTheDigits(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	release := h.newProject("release-42")
	for _, reference := range []any{"#42", "42", 42} {
		reply := h.fails("troy_save", args{"project": reference, "kind": "note", "title": "x"})
		contains(t, reply, "No project #42")
		contains(t, reply, fmt.Sprintf("#%d release-42", release))
	}
	expect(t, len(must(h.store.List(core.RecordQuery{}))(t)) == 0, "nothing was saved")
}

func TestReviewFindingsSavingNeedsTheIdOrTheExactName(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("release-42")
	partial := h.fails("troy_save", args{"project": "release", "kind": "note", "title": "x"})
	contains(t, partial, `No project is named "release"`)
	contains(t, partial, fmt.Sprintf("#%d release-42", project))
	expect(t, len(must(h.store.List(core.RecordQuery{}))(t)) == 0, "nothing was saved")

	// Reading may use a partial name when it is unambiguous; writing may not.
	hasPrefix(t, h.ok("troy_context", args{"project": "release"}), fmt.Sprintf(`Project #%d "release-42"`, project))
	hasPrefix(t, h.ok("troy_save", args{"project": "RELEASE-42", "kind": "note", "title": "x"}), "Saved #")
}

func TestReviewFindingsTheServersOwnConfigurationMayNameTheProject(t *testing.T) {
	// TROY_PROJECT is set by the person in the client's server settings, so it counts as explicit.
	store := memoryStore(t, "")
	beta := must(store.CreateProject("Beta", "", nil))(t)
	h := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_PROJECT": "Beta"}})
	contains(t, h.ok("troy_save", args{"kind": "note", "title": "x"}), fmt.Sprintf("in project #%d Beta", beta.ID))
	// And it is exact too.
	loose := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_PROJECT": "Bet"}})
	loose.fails("troy_save", args{"kind": "note", "title": "y"})
}

// MARK: What the agent reads

func TestReviewFindingsARepeatedSaveSaysWhichLinksItAdded(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Again")
	parent := h.save(project, "task", "Parent", nil)
	arguments := args{"project": project, "kind": "task", "title": "Child", "body": "same"}
	hasPrefix(t, h.ok("troy_save", arguments), "Saved #")
	arguments["parent"] = parent
	reply := h.ok("troy_save", arguments)
	hasPrefix(t, reply, "No second record was stored")
	contains(t, reply, fmt.Sprintf("Linked: part of #%d.", parent))
	lacks(t, reply, "Nothing new")
}

func TestReviewFindingsReadingKeepsTheIndentationOfTheFirstLine(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Code")
	body := "\n\n    let a = 1\n    let b = 2\n\n"
	id := h.save(project, "note", "Indented code", args{"body": body})
	contains(t, h.ok("troy_read", args{"ids": list{id}}), "\n\n    let a = 1\n    let b = 2")
	equal(t, trimmingBlankLines(body), "    let a = 1\n    let b = 2")
	equal(t, trimmingBlankLines("  \n\t\n"), "")
}
