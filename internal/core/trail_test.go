package core

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The session trail (trail.go): one line per holder label at the end of a task's body, written
// only when it says something new.

var trailTime1 = time.Date(2026, 12, 21, 14, 5, 0, 0, time.UTC)

func TestTrail_TheLineSaysTheEventTheTimeAndTheFiles(t *testing.T) {
	line := TrailLine("claude-code/a3f", TrailMark{Event: TrailEnded, At: trailTime1, Files: []string{"src/a.go", "docs/b.md"}})
	expect(t, line == "Session trail: claude-code/a3f ended 2026-12-21 14:05 UTC; left changed: src/a.go, docs/b.md", "%q", line)
	clean := TrailLine("codex/7c1", TrailMark{Event: TrailCompacted, At: trailTime1.In(time.FixedZone("KST", 9*3600))})
	expect(t, clean == "Session trail: codex/7c1 compacted 2026-12-21 14:05 UTC; nothing left uncommitted", "%q", clean)
}

func TestTrail_AtMostTwelveFilesThenTheRestCounted(t *testing.T) {
	var files []string
	for index := 1; index <= 30; index++ {
		files = append(files, fmt.Sprintf("src/f%02d.go", index))
	}
	// A path that would break the line is left out.
	files = append(files, "bad\nname.go")
	body, changed := WithTrail("", "claude-code/a3f", TrailMark{Event: TrailEnded, At: trailTime1, Files: files})
	expect(t, changed, "nothing written")
	expect(t, !strings.Contains(body, "\n"), "more than one line: %q", body)
	expect(t, strings.HasSuffix(body, "src/f11.go, src/f12.go +18"), "%q", body)
	trail, ok := ReadTrail(body, "claude-code/a3f")
	expect(t, ok && len(trail.Files) == TrailFiles && trail.More == 18 && trail.Files[0] == "src/f01.go", "%+v", trail)
	expect(t, trail.Event == TrailEnded && trail.At.Equal(trailTime1), "%+v", trail)
}

func TestTrail_TheSameMarkAgainWritesNothing(t *testing.T) {
	mark := TrailMark{Event: TrailCompacted, At: trailTime1, Files: []string{"a.go"}}
	body, changed := WithTrail("Do the thing.", "claude-code/a3f", mark)
	expect(t, changed && body == "Do the thing.\n\nSession trail: claude-code/a3f compacted 2026-12-21 14:05 UTC; left changed: a.go", "%q", body)

	// Later, nothing new: the time alone is no change.
	later := mark
	later.At = trailTime1.Add(time.Hour)
	again, changed := WithTrail(body, "claude-code/a3f", later)
	expect(t, !changed && again == body, "rewritten: %q", again)

	// Another file, or the end of the session, is new: the line is replaced, not added.
	ended := later
	ended.Event = TrailEnded
	next, changed := WithTrail(body, "claude-code/a3f", ended)
	expect(t, changed && next == "Do the thing.\n\nSession trail: claude-code/a3f ended 2026-12-21 15:05 UTC; left changed: a.go", "%q", next)
	clean := ended
	clean.Files = nil
	last, changed := WithTrail(next, "claude-code/a3f", clean)
	expect(t, changed && strings.HasSuffix(last, "ended 2026-12-21 15:05 UTC; nothing left uncommitted") && strings.Count(last, TrailPrefix) == 1, "%q", last)
}

func TestTrail_OneLinePerLabelTheNewestLastAtMostThree(t *testing.T) {
	body := "Plan:\n- one\n- two\n"
	for index, label := range []string{"a/1", "b/2", "c/3", "d/4"} {
		var changed bool
		body, changed = WithTrail(body, label, TrailMark{Event: TrailEnded, At: trailTime1.Add(time.Duration(index) * time.Minute)})
		expect(t, changed, "%s wrote nothing", label)
	}
	lines := strings.Split(body, "\n")
	expect(t, len(lines) == 7 && lines[3] == "" && strings.HasPrefix(lines[4], TrailPrefix+"b/2 "), "%q", body)
	expect(t, strings.HasPrefix(lines[6], TrailPrefix+"d/4 "), "%q", body)
	_, kept := ReadTrail(body, "a/1")
	expect(t, !kept, "the oldest line stayed: %q", body)

	// A label that comes back moves to the end.
	body, _ = WithTrail(body, "b/2", TrailMark{Event: TrailCompacted, At: trailTime1, Files: []string{"x"}})
	lines = strings.Split(body, "\n")
	expect(t, strings.HasPrefix(lines[len(lines)-1], TrailPrefix+"b/2 compacted"), "%q", body)
	expect(t, strings.Count(body, TrailPrefix) == 3, "%q", body)
}

func TestTrail_ALabelThatCannotStandOnALineChangesNothing(t *testing.T) {
	for _, label := range []string{"", "two words", "line\nbreak"} {
		body, changed := WithTrail("x", label, TrailMark{Event: TrailEnded, At: trailTime1})
		expect(t, !changed && body == "x", "%q: %q", label, body)
	}
	body, changed := WithTrail("x", "a/1", TrailMark{Event: "stopped", At: trailTime1})
	expect(t, !changed && body == "x", "an unknown event wrote %q", body)
}

func TestTrail_RecordTrailWritesOnlyTheTasksTheseLabelsHold(t *testing.T) {
	dir := newTempDir(t)
	mine := dir.store("claude-code/a3f")
	other := dir.store("codex/7c1")
	project := must(mine.CreateProject("Shop", "", nil))(t)
	elsewhere := must(mine.CreateProject("Other", "", nil))(t)
	held := must(mine.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Held here", Body: "Steps.", Status: StatusDoing}))(t).Record
	open := must(mine.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Not started"}))(t).Record
	theirs := must(other.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Theirs", Status: StatusDoing}))(t).Record
	away := must(mine.Create(RecordDraft{ProjectID: elsewhere.ID, Kind: KindTask, Title: "Other project", Status: StatusDoing}))(t).Record
	before := must(mine.Record(held.ID))(t)

	mark := TrailMark{Event: TrailEnded, At: trailTime1, Files: []string{"src/cart.go"}}
	written := must(mine.RecordTrail(project.ID, []string{"claude-code/a3f", "claude-code/old"}, mark))(t)
	expect(t, len(written) == 1 && written[0] == held.ID, "written %v", written)
	after := must(mine.Record(held.ID))(t)
	expect(t, after.Body == "Steps.\n\nSession trail: claude-code/a3f ended 2026-12-21 14:05 UTC; left changed: src/cart.go", "%q", after.Body)
	// The claim stays, and the write is the holder's own.
	expect(t, after.Status == StatusDoing && after.Assignee != nil && *after.Assignee == "claude-code/a3f", "%+v", after.RecordSummary)
	expect(t, after.ClaimedAt != nil && after.ClaimedAt.Equal(*before.ClaimedAt), "claim time moved")
	versions := must(mine.Versions(held.ID, 10))(t)
	expect(t, len(versions) == 1 && versions[0].Actor == "claude-code/a3f" && versions[0].Body != nil && *versions[0].Body == "Steps.", "%+v", versions)
	for _, id := range []int64{open.ID, theirs.ID, away.ID} {
		expect(t, !strings.Contains(must(mine.Record(id))(t).Body, TrailPrefix), "#%d got a trail", id)
	}

	// The same mark again: nothing written, no version, the database's version unchanged.
	version := must(mine.DataVersion())(t)
	mark.At = mark.At.Add(time.Hour)
	again := must(mine.RecordTrail(project.ID, []string{"claude-code/a3f"}, mark))(t)
	expect(t, len(again) == 0, "written again %v", again)
	expect(t, len(must(mine.Versions(held.ID, 10))(t)) == 1, "a second version")
	expect(t, must(mine.DataVersion())(t) == version, "the data version moved")

	expect(t, must(mine.HoldsInProgress(project.ID, []string{"claude-code/a3f"}))(t), "holds nothing")
	expect(t, !must(mine.HoldsInProgress(project.ID, []string{"claude-code/zzz"}))(t), "holds for a stranger")
}

func TestTrail_TheOverviewReadsTheHoldersLine(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("claude-code/a3f")
	project := must(store.CreateProject("Shop", "", nil))(t)
	task := must(store.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Held", Status: StatusDoing}))(t).Record
	// A line another label left is not this holder's trail.
	foreign := "Session trail: codex/7c1 ended 2026-12-20 10:00 UTC; left changed: old.go"
	update(t, store, task.ID, RecordPatch{Body: Ptr(foreign)})
	overview := must(store.Overview(project.ID, true))(t)
	_, has := overview.Trails[task.ID]
	expect(t, !has, "a foreign line was read as the trail")

	must(store.RecordTrail(project.ID, []string{"claude-code/a3f"}, TrailMark{Event: TrailEnded, At: trailTime1, Files: []string{"a.go", "b.go"}}))(t)
	overview = must(store.Overview(project.ID, true))(t)
	trail, has := overview.Trails[task.ID]
	expect(t, has && trail.Label == "claude-code/a3f" && strings.Join(trail.Files, ",") == "a.go,b.go", "%+v", trail)
}
