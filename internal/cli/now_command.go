package cli

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
)

// `troy now`: what is being worked on right now, for a person in a terminal.

var nowCommand = Command{
	Name: "now", Summary: "Show what is in progress and what can start, in every active project.",
	Run: func(_ Parsed, console *Console, context Context) (int, error) {
		store, err := openStore(context)
		if err != nil {
			return 0, err
		}
		defer store.Release()
		seen := mcp.Seen{Now: time.Now(), Ended: holderEnded(store.Path())}
		text, err := nowText(store, seen, colorful(console.Stdout))
		if err != nil {
			return 0, err
		}
		console.Out(text)
		return 0, nil
	},
}

// colorful reports whether out is a terminal that may show colour: not when NO_COLOR is set
// (no-color.org), and not when the output goes to a file or a pipe.
func colorful(out io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	file, ok := out.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb"
}

// The marker of a record in progress, and its colours: green while its session runs (or
// nobody can tell), yellow when the session ended or the claim is stale.
const (
	inProgressMarker = "*"
	colorLive        = "\x1b[32m"
	colorGone        = "\x1b[33m"
	colorReset       = "\x1b[0m"
)

// nowText lists every active project with work in progress or ready, most recently active
// first: a line with its numbers, its records in progress with their holders, and how many
// tasks can start and how many wait.
func nowText(store *core.Store, seen mcp.Seen, color bool) (string, error) {
	summaries, err := store.Projects(false)
	if err != nil {
		return "", err
	}
	sort.SliceStable(summaries, func(a, b int) bool {
		first, second := summaries[a].Stats.LastActivity, summaries[b].Stats.LastActivity
		if first == nil || second == nil {
			return first != nil
		}
		return first.After(*second)
	})
	var blocks []string
	for _, summary := range summaries {
		overview, err := store.Overview(summary.Project.ID, false)
		if err != nil {
			return "", err
		}
		if len(overview.Doing) == 0 && len(overview.Ready) == 0 {
			continue
		}
		stats := overview.Stats
		facts := []string{fmt.Sprintf("%d in progress", stats.Doing), fmt.Sprintf("%d open tasks", stats.OpenTasks)}
		if stats.LastActivity != nil {
			facts = append(facts, "last activity "+mcp.Ago(*stats.LastActivity, seen.Now))
		}
		lines := []string{fmt.Sprintf("Project #%d \"%s\": %s", summary.Project.ID, summary.Project.Name, strings.Join(facts, ", "))}
		for _, record := range overview.Doing {
			marker := inProgressMarker
			if color {
				shade := colorLive
				holder := mcp.HolderFacts(record, seen)
				if strings.HasSuffix(holder, "session ended") || strings.Contains(holder, ", stale") {
					shade = colorGone
				}
				marker = shade + marker + colorReset
			}
			line := fmt.Sprintf("  %s #%d %s", marker, record.ID, record.Title)
			if holder := mcp.HolderFacts(record, seen); holder != "" {
				line += " (" + holder + ")"
			}
			lines = append(lines, line)
		}
		if more := stats.Doing - len(overview.Doing); more > 0 {
			lines = append(lines, fmt.Sprintf("  +%d more in progress", more))
		}
		lines = append(lines, fmt.Sprintf("  %s can start, %s wait", atLeast(len(overview.Ready), core.LimitOverviewReady),
			atLeast(len(overview.Blocked), core.LimitOverviewBlocked)))
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	if len(blocks) == 0 {
		return "Nothing is in progress or ready in any active project.", nil
	}
	return strings.Join(blocks, "\n\n"), nil
}

// atLeast is a count of a list the overview cuts at limit: `15+` when it may have been cut.
func atLeast(count, limit int) string {
	if count >= limit {
		return fmt.Sprintf("%d+", count)
	}
	return fmt.Sprint(count)
}
