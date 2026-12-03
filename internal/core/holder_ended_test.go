package core

import (
	"strings"
	"testing"
)

// The claim rule with SetHolderEnded (improvements spec I4.3): a holder whose session ended no
// longer needs a takeover; a live or unknown one does, with the same text as before.

type holderStates map[string]bool

func (h holderStates) ended(label string) bool { return h[label] }

func TestHolderEnded_AClaimOverAnEndedHolderNeedsNoTakeover(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("claude-code/a3f")
	second := dir.store("codex/7c1")
	project := must(first.CreateProject("Claims", "", nil))(t)
	task := must(first.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Held", Status: StatusDoing}))(t).Record

	asked := []string{}
	second.SetHolderEnded(func(label string) bool {
		asked = append(asked, label)
		return label == "claude-code/a3f"
	})
	result := update(t, second, task.ID, RecordPatch{Status: Ptr(StatusDoing)})
	expect(t, result.Changed, "the claim wrote nothing")
	expect(t, len(asked) == 1 && asked[0] == "claude-code/a3f", "asked about %v", asked)
	record := must(second.Record(task.ID))(t)
	expect(t, record.Assignee != nil && *record.Assignee == "codex/7c1", "held by %v", record.Assignee)
	expect(t, record.ClaimedAt != nil, "no claim time")
	versions := must(second.Versions(task.ID, LimitVersionKeep))(t)
	expect(t, len(versions) == 1 && versions[0].Assignee != nil && *versions[0].Assignee == "claude-code/a3f",
		"the previous holder is not in the history: %+v", versions)
	expect(t, versions[0].Actor == "codex/7c1", "actor %q", versions[0].Actor)

	// Finishing a task whose holder ended goes through as well.
	other := must(first.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Also held", Status: StatusDoing}))(t).Record
	done := update(t, second, other.ID, RecordPatch{Status: Ptr(StatusDone)})
	expect(t, done.Record.Status == StatusDone && done.Record.Assignee == nil, "finished: %+v", done.Record)
}

func TestHolderEnded_ALiveOrUnknownHolderIsRefusedAsBefore(t *testing.T) {
	for name, ended := range map[string]func(string) bool{
		"nil":     nil,
		"live":    holderStates{}.ended,
		"unknown": holderStates{"someone/else": true}.ended,
	} {
		t.Run(name, func(t *testing.T) {
			dir := newTempDir(t)
			first := dir.store("claude-code/a3f")
			second := dir.store("codex/7c1")
			project := must(first.CreateProject("Claims", "", nil))(t)
			task := must(first.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Held", Status: StatusDoing}))(t).Record
			second.SetHolderEnded(ended)
			_, err := second.Update(task.ID, RecordPatch{Status: Ptr(StatusDoing)})
			message := wantKind(t, err, ErrorConflict)
			want := "#1 is in progress by claude-code/a3f, claimed "
			expect(t, strings.HasPrefix(message, want) && strings.HasSuffix(message, ". Pick other work, or take it over if that session is gone."),
				"the refusal: %s", message)
			// Other fields stay editable without asking.
			expect(t, update(t, second, task.ID, RecordPatch{Append: Ptr("Seen.")}).Changed, "the append")
			// The takeover still works.
			expect(t, update(t, second, task.ID, RecordPatch{Status: Ptr(StatusDoing), Takeover: true}).Changed, "the takeover")
		})
	}
}

func TestHolderEnded_MovingARecordFollowsTheSameRule(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("claude-code/a3f")
	second := dir.store("codex/7c1")
	from := must(first.CreateProject("From", "", nil))(t)
	to := must(first.CreateProject("To", "", nil))(t)
	task := must(first.Create(RecordDraft{ProjectID: from.ID, Kind: KindTask, Title: "Held", Status: StatusDoing}))(t).Record

	_, err := second.Update(task.ID, RecordPatch{ProjectID: &to.ID})
	message := wantKind(t, err, ErrorConflict)
	expect(t, strings.Contains(message, "so it stays in its project"), "the refusal: %s", message)

	second.SetHolderEnded(holderStates{"claude-code/a3f": false}.ended)
	_, err = second.Update(task.ID, RecordPatch{ProjectID: &to.ID})
	wantKind(t, err, ErrorConflict)

	calls := 0
	second.SetHolderEnded(func(label string) bool { calls++; return label == "claude-code/a3f" })
	moved := update(t, second, task.ID, RecordPatch{ProjectID: &to.ID, Status: Ptr(StatusDoing)})
	expect(t, calls == 1, "asked %d times in one write", calls)
	expect(t, moved.Record.ProjectID == to.ID, "not moved")
	expect(t, moved.Record.Assignee != nil && *moved.Record.Assignee == "codex/7c1", "held by %v", moved.Record.Assignee)

	// Not asked when nobody else holds the record.
	calls = 0
	update(t, second, task.ID, RecordPatch{ProjectID: &from.ID})
	expect(t, calls == 0, "asked %d times about its own claim", calls)
	second.SetHolderEnded(nil)
	update(t, second, task.ID, RecordPatch{Status: Ptr(StatusDone)})
}
