package core

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// The session trail: what a session left behind on the tasks it holds, written by the hooks a
// client runs when a session ends or its context is compacted (`troy trail`), so that nothing
// depends on the agent saving it.
//
// A trail is one line at the end of the task's body, one line per holder label:
//
//	Session trail: claude-code/a3f ended 2026-12-21 14:05 UTC; left changed: src/a.go, src/b.go +3
//	Session trail: codex/7c1 compacted 2026-12-21 09:12 UTC; nothing left uncommitted
//
// The line belongs to the task because the task is what the next session picks up: a linked
// note would stand in RECENT and in the graph next to real work, one more after every
// compaction. A body line costs nothing where the task is not read, and the record's history
// keeps every earlier line. The line holds facts the hook can see (the event, the time, the
// paths `git status` reports) and nothing of the conversation.
//
// Rules (WithTrail):
//   - One line per label. A new mark for a label replaces its line, and the line moves to the
//     end of the trail lines, so they stand oldest first.
//   - Nothing new, nothing written: a mark with the same event and the same files as the
//     label's line leaves the body as it is, whatever the time.
//   - At most TrailKeep lines; the oldest go first.
//   - At most TrailFiles paths on a line, then `+N`. A path with a control character is left
//     out, so a line stays one line.

// TrailPrefix opens every trail line.
const TrailPrefix = "Session trail: "

// TrailKeep is how many trail lines a body keeps.
const TrailKeep = 3

// TrailFiles is how many paths a trail line names before `+N`.
const TrailFiles = 12

// The events a trail line records.
const (
	// TrailEnded: the session ended (Claude Code and Codex `SessionEnd`).
	TrailEnded = "ended"
	// TrailCompacted: the session's context was about to be compacted (`PreCompact`).
	TrailCompacted = "compacted"
)

const (
	trailChanged = "left changed: "
	trailClean   = "nothing left uncommitted"
	trailTime    = "2006-01-02 15:04 UTC"
)

// TrailMark is what one hook run saw.
type TrailMark struct {
	// Event is TrailEnded or TrailCompacted.
	Event string
	At    time.Time
	// Files changed in the working tree, relative to the repository root, in git's order.
	Files []string
}

// Trail is a trail line read back.
type Trail struct {
	Label string
	Event string
	At    time.Time
	// Files named on the line, and how many more there were.
	Files []string
	More  int
}

// trailLabelUsable reports whether a label can stand on a trail line: one line, and no
// space, which ends the label when the line is read back.
func trailLabelUsable(label string) bool {
	return label != "" && strings.IndexFunc(label, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }) < 0
}

// trailState is the part of a line after the time: `left changed: a, b +2` or
// `nothing left uncommitted`.
func trailState(files []string) string {
	var kept []string
	for _, file := range files {
		if file == "" || strings.IndexFunc(file, unicode.IsControl) >= 0 {
			continue
		}
		kept = append(kept, file)
	}
	if len(kept) == 0 {
		return trailClean
	}
	shown := kept[:min(len(kept), TrailFiles)]
	text := trailChanged + strings.Join(shown, ", ")
	if left := len(kept) - len(shown); left > 0 {
		text += " +" + strconv.Itoa(left)
	}
	return text
}

// TrailLine is the line for label and mark.
func TrailLine(label string, mark TrailMark) string {
	return TrailPrefix + label + " " + mark.Event + " " + mark.At.UTC().Format(trailTime) + "; " + trailState(mark.Files)
}

// parseTrailLine reads a trail line: its label, its event, its time and the state after it.
func parseTrailLine(line string) (label, event string, at time.Time, state string, ok bool) {
	rest, found := strings.CutPrefix(line, TrailPrefix)
	if !found {
		return "", "", time.Time{}, "", false
	}
	label, rest, found = strings.Cut(rest, " ")
	if !found || label == "" {
		return "", "", time.Time{}, "", false
	}
	event, rest, found = strings.Cut(rest, " ")
	if !found || (event != TrailEnded && event != TrailCompacted) {
		return "", "", time.Time{}, "", false
	}
	if len(rest) < len(trailTime)+2 || rest[len(trailTime):len(trailTime)+2] != "; " {
		return "", "", time.Time{}, "", false
	}
	at, err := time.Parse(trailTime, rest[:len(trailTime)])
	if err != nil {
		return "", "", time.Time{}, "", false
	}
	return label, event, at, rest[len(trailTime)+2:], true
}

// ReadTrail is the trail line body holds for label, if there is one.
func ReadTrail(body, label string) (Trail, bool) {
	var found Trail
	ok := false
	for _, line := range strings.Split(body, "\n") {
		lineLabel, event, at, state, parsed := parseTrailLine(strings.TrimRight(line, "\r"))
		if !parsed || lineLabel != label {
			continue
		}
		found, ok = Trail{Label: label, Event: event, At: at}, true
		if listed, has := strings.CutPrefix(state, trailChanged); has {
			if index := strings.LastIndex(listed, " +"); index >= 0 {
				if more, err := strconv.Atoi(listed[index+2:]); err == nil && more > 0 {
					found.More = more
					listed = listed[:index]
				}
			}
			found.Files = strings.Split(listed, ", ")
		}
	}
	return found, ok
}

// WithTrail is body with the trail line of label for mark, and whether that changed it.
// See the rules above. A label that cannot stand on a line changes nothing.
func WithTrail(body, label string, mark TrailMark) (string, bool) {
	if !trailLabelUsable(label) || (mark.Event != TrailEnded && mark.Event != TrailCompacted) {
		return body, false
	}
	lines := strings.Split(body, "\n")
	state := trailState(mark.Files)
	var kept []string
	for _, line := range lines {
		lineLabel, event, _, lineState, parsed := parseTrailLine(strings.TrimRight(line, "\r"))
		if parsed && lineLabel == label {
			if event == mark.Event && lineState == state {
				return body, false
			}
			continue
		}
		kept = append(kept, line)
	}
	// Without the label's old line: drop the blank lines it leaves at the end.
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	line := TrailLine(label, mark)
	switch {
	case len(kept) == 0:
		kept = []string{line}
	case isTrailLine(kept[len(kept)-1]):
		kept = append(kept, line)
	default:
		kept = append(kept, "", line)
	}
	// The oldest trail lines go first.
	count := 0
	for _, line := range kept {
		if isTrailLine(line) {
			count++
		}
	}
	if count > TrailKeep {
		extra := count - TrailKeep
		var trimmed []string
		for _, line := range kept {
			if extra > 0 && isTrailLine(line) {
				extra--
				continue
			}
			trimmed = append(trimmed, line)
		}
		kept = trimmed
	}
	updated := strings.Join(kept, "\n")
	if updated == body || characterCount(updated) > LimitBody {
		return body, false
	}
	return updated, true
}

func isTrailLine(line string) bool {
	_, _, _, _, ok := parseTrailLine(strings.TrimRight(line, "\r"))
	return ok
}

// RecordTrail writes mark on every record of the project that is in progress under one of
// labels, as that label (the claim stays as it is), in one transaction. It returns the ids it
// changed; a record whose line already says the same is not written, so the same session
// firing again with nothing new writes nothing.
func (s *Store) RecordTrail(projectID int64, labels []string, mark TrailMark) ([]int64, error) {
	var usable []string
	for _, label := range labels {
		if trailLabelUsable(label) {
			usable = append(usable, label)
		}
	}
	if len(usable) == 0 {
		return nil, nil
	}
	return writeValue(s, func(db *sqlitedb.DB) ([]int64, bool, error) {
		args := []any{projectID}
		for _, label := range usable {
			args = append(args, label)
		}
		type held struct {
			id     int64
			holder string
			body   string
		}
		records, err := sqlitedb.Collect(db,
			"SELECT id, assignee, body FROM records WHERE project_id = ? AND status = 'doing' AND assignee IN ("+placeholders(len(usable))+") ORDER BY id",
			args, func(row *sqlitedb.Row) held {
				return held{id: row.Int(), holder: row.Text(), body: row.Text()}
			})
		if err != nil {
			return nil, false, err
		}
		var written []int64
		for _, record := range records {
			body, changed := WithTrail(record.body, record.holder, mark)
			if !changed {
				continue
			}
			outcome, err := s.applyPatch(db, record.id, checkedPatch{body: &body}, record.holder)
			if err != nil {
				return nil, false, err
			}
			if outcome.changed {
				written = append(written, record.id)
			}
		}
		return written, len(written) > 0, nil
	})
}

// HoldsInProgress reports whether a record of the project is in progress under one of labels.
// The trail asks it before it runs git.
func (s *Store) HoldsInProgress(projectID int64, labels []string) (bool, error) {
	if len(labels) == 0 {
		return false, nil
	}
	args := []any{projectID}
	for _, label := range labels {
		args = append(args, label)
	}
	return readValue(s, func(db *sqlitedb.DB) (bool, error) {
		_, found, err := sqlitedb.First(db,
			"SELECT 1 FROM records WHERE project_id = ? AND status = 'doing' AND assignee IN ("+placeholders(len(labels))+") LIMIT 1",
			args, func(row *sqlitedb.Row) int64 { return row.Int() })
		return found, err
	})
}

// heldTrails is the trail line of each record in progress, read for its holder.
func heldTrails(db *sqlitedb.DB, doing []RecordSummary) (map[int64]Trail, error) {
	var ids []int64
	holders := map[int64]string{}
	for _, record := range doing {
		if record.Assignee != nil {
			ids = append(ids, record.ID)
			holders[record.ID] = *record.Assignee
		}
	}
	trails := map[int64]Trail{}
	if len(ids) == 0 {
		return trails, nil
	}
	// Only bodies that hold a trail line are read whole.
	err := db.Query("SELECT id, body FROM records WHERE id IN ("+placeholders(len(ids))+") AND instr(body, ?) > 0",
		append(int64Values(ids), TrailPrefix),
		func(row *sqlitedb.Row) error {
			id := row.Int()
			if trail, ok := ReadTrail(row.Text(), holders[id]); ok {
				trails[id] = trail
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return trails, nil
}
