package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/usage"
)

// `troy stats`: what the usage log says about how Troy was used.

// thisComputer is what the help text calls the machine: a Mac where it is one.
func thisComputer(system string) string {
	if system == "darwin" {
		return "Mac"
	}
	return "computer"
}

func statsSummary(system string) string {
	return "Summarize how agents used Troy and what it cost, from the usage log on this " + thisComputer(system) + "."
}

var statsCommand = Command{
	Name: "stats", Synopsis: "[--days N] [--json]",
	Summary: statsSummary(runtime.GOOS),
	Flags:   []string{"json"}, Options: []string{"days"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		days := 7
		if given, err := parsed.Int("days"); err != nil {
			return 0, err
		} else if given != nil {
			days = *given
		}
		if err := checkDays(days); err != nil {
			return 0, &UsageError{Message: err.Error()}
		}
		database := core.ExpandTilde(databasePath(context))
		if absolute, err := filepath.Abs(database); err == nil {
			database = absolute
		}
		summary, logPath, err := loadSummary(database, days)
		if err != nil {
			return 0, err
		}
		surface := measureSurface(database, "", "")
		if summary == nil {
			if parsed.Flags["json"] {
				console.Out(noLogJSON(logPath, days, surface).Text())
			} else {
				console.Out("No usage log yet at " + logPath + ".\nTroy starts one the first time an AI client starts its MCP server (TROY_USAGE=off turns it off).\n\n" + surfaceText(surface))
			}
			return 0, nil
		}
		if parsed.Flags["json"] {
			console.Out(statsJSON(summary, surface).Text())
		} else {
			console.Out(statsText(summary, surface))
		}
		return 0, nil
	},
}

// checkDays refuses a period the usage log cannot answer for.
func checkDays(days int) error {
	if days < 1 || days > usage.KeepDays {
		return core.NewError(core.ErrorInvalid, fmt.Sprintf("--days must be between 1 and %d (the log keeps %d days), got %d.", usage.KeepDays, usage.KeepDays, days))
	}
	return nil
}

// loadSummary computes the usage summary of the last days for the database at an absolute
// path: from its usage log and, when the database exists, from the database itself. summary
// is nil when there is no log yet. Looking leaves nothing behind: neither the log nor the
// database is created, and the database is only read. `troy stats` and the app's
// /api/stats both use it.
func loadSummary(database string, days int) (summary *usage.Summary, logPath string, err error) {
	if err := checkDays(days); err != nil {
		return nil, "", err
	}
	logPath = usage.PathForDatabase(database)
	if !usage.Exists(logPath) {
		return nil, logPath, nil
	}
	until := time.Now()
	since := until.Add(-time.Duration(days) * 24 * time.Hour)
	rows, err := usage.Read(logPath, since)
	if err != nil {
		return nil, logPath, err
	}
	runningBefore, err := usage.SessionsRunningBefore(since, logPath)
	if err != nil {
		return nil, logPath, err
	}
	names := map[int64]string{}
	var growth *usage.Growth
	if fileExists(database) {
		if store, err := core.Open(database, core.Options{Agent: cliAgent}); err == nil {
			if projects, err := store.Projects(true); err == nil {
				for _, project := range projects {
					names[project.Project.ID] = project.Project.Name
				}
			}
			if grown, err := store.Growth(since); err == nil {
				growth = &usage.Growth{RecordsByKind: map[string]int{}, Links: grown.Links, Projects: grown.Projects}
				for kind, count := range grown.RecordsByKind {
					growth.RecordsByKind[string(kind)] = count
				}
			}
			store.Release()
		}
	}
	computed := usage.NewSummary(rows, days, since, until, logPath, names, growth, runningBefore, nil)
	return &computed, logPath, nil
}

// noLogJSON is what `troy stats --json` prints when there is no usage log yet.
func noLogJSON(logPath string, days int, surface surfaceReport) mcp.JSON {
	return mcp.JSONFrom(map[string]any{"log": logPath, "exists": false, "days": days, "surface": surfaceJSON(surface)})
}

// statsValue is what /api/stats answers: the object `troy stats --json` prints (without a
// usage log, the short one with exists false, the log path and the surface), and whether a
// usage log exists. The value is raw JSON, so the web server's encoding/json writes it as it
// is. The surface has no session start: the app has no current folder.
func statsValue(database string, days int) (any, bool, error) {
	summary, logPath, err := loadSummary(database, days)
	if err != nil {
		return nil, false, err
	}
	surface := measureSurface("", "", "")
	if summary == nil {
		return json.RawMessage(noLogJSON(logPath, days, surface).Text()), false, nil
	}
	return json.RawMessage(statsJSON(summary, surface).Text()), true, nil
}

// MARK: Surface

// surfaceReport is what this build adds to a session (mcp.MeasureSurface), and the session
// start the hook prints in the current folder when it has a project.
type surfaceReport struct {
	mcp.Surface
	// SessionStart is nil when the folder has no project or the database cannot be read.
	SessionStart *mcp.TextSize
	// Project names the folder's project: `#3 troy`.
	Project string
}

// measureSurface measures the surface of this build and, with a database, the session start
// in the folder (empty: the working folder) with home as the home folder (empty: the
// person's own).
func measureSurface(database, folder, home string) surfaceReport {
	report := surfaceReport{Surface: mcp.MeasureSurface()}
	if database == "" {
		return report
	}
	output := hookText(database, "", nil, nil, folder, home, hookPayload{Source: "startup"})
	if output.state != "project" || output.text == "" || output.projectID == nil {
		return report
	}
	size := mcp.SizeOf(output.text + "\n")
	report.SessionStart = &size
	report.Project = "#" + strconv.FormatInt(*output.projectID, 10)
	if store, err := core.Open(database, core.Options{Agent: cliAgent}); err == nil {
		if project, err := store.Project(*output.projectID); err == nil {
			report.Project += " " + project.Name
		}
		store.Release()
	}
	return report
}

func surfaceText(surface surfaceReport) string {
	size := func(text mcp.TextSize) string {
		return n(text.Chars) + " characters, ~" + t(text.Tokens) + " tokens"
	}
	lines := []string{
		"SURFACE (what this build adds to a session, measured from the build; estimated tokens)",
		"Instructions: " + size(surface.Instructions),
		"Tool definitions loaded up front (" + strings.Join(surface.AlwaysLoadedTools, ", ") + "): " + size(surface.AlwaysLoaded),
		"All " + n(surface.ToolCount) + " tool definitions, for clients that load every tool: " + size(surface.AllTools),
	}
	if surface.SessionStart != nil {
		lines = append(lines, "Session start in this folder (project "+surface.Project+"): "+size(*surface.SessionStart))
	}
	return strings.Join(lines, "\n")
}

func surfaceJSON(surface surfaceReport) map[string]any {
	r := func(value float64) int64 { return int64(math.Round(value)) }
	tools := surface.AlwaysLoadedTools
	if tools == nil {
		tools = []string{}
	}
	result := map[string]any{
		"instructions":  map[string]any{"chars": surface.Instructions.Chars, "tokens": r(surface.Instructions.Tokens)},
		"always_loaded": map[string]any{"chars": surface.AlwaysLoaded.Chars, "tokens": r(surface.AlwaysLoaded.Tokens), "tools": tools},
		"all_tools":     map[string]any{"chars": surface.AllTools.Chars, "tokens": r(surface.AllTools.Tokens), "tools": surface.ToolCount},
	}
	if start := surface.SessionStart; start != nil {
		result["session_start"] = map[string]any{"chars": start.Chars, "tokens": r(start.Tokens), "project": surface.Project}
	}
	return result
}

// MARK: Text

func statsText(s *usage.Summary, surface surfaceReport) string {
	var lines []string
	add := func(line string) { lines = append(lines, line) }
	counts := func(list []usage.Count) string {
		parts := make([]string, len(list))
		for index, item := range list {
			parts[index] = item.Name + " " + n(item.Count)
		}
		return strings.Join(parts, ", ")
	}
	const minute = "2006-01-02 15:04"
	add(fmt.Sprintf("Troy usage, last %d day%s (%s to %s)", s.Days, plural(s.Days), s.Since.Local().Format(minute), s.Until.Local().Format(minute)))
	add(fmt.Sprintf("Log: %s (%s row%s in the period)", s.LogPath, n(s.Rows), plural(s.Rows)))
	add("")
	add(surfaceText(surface))
	if s.Rows == 0 {
		add("")
		add("Nothing was logged in this period.")
		return strings.Join(lines, "\n")
	}

	add("")
	add("SESSIONS")
	starts := "Server starts: " + n(s.ServerStarts)
	if len(s.StartsByClient) > 0 {
		starts += " (" + counts(s.StartsByClient) + ")"
	}
	add(starts + ", " + n(s.StartsWithToolCall) + " made at least one tool call")
	if s.RunningFromBefore > 0 {
		add("Servers started before the period that made calls in it: " + n(s.RunningFromBefore))
	}
	if s.HookRuns > 0 {
		hook := "Session-start hook runs: " + n(s.HookRuns) + " (" + counts(s.HookByState) + ")"
		if len(s.HookBySource) > 0 {
			hook += "; by source: " + counts(s.HookBySource)
		}
		add(hook + "; printed nothing: " + n(s.HookSilent))
	}
	if s.ClientProcesses > 0 {
		line := "Client processes seen: " + n(s.ClientProcesses)
		if s.HookProcesses > 0 {
			line += "; of the " + n(s.HookProcesses) + " that ran the hook, " + n(s.HookProcessesWithToolCall) + " also made a tool call"
		}
		add(line)
		if s.HookProcesses > 0 {
			add("  (matched by process: only when the client starts the hook and the server directly, as `troy guide --hook` sets it up; a wrapped hook is not matched)")
		}
	}

	add("")
	add("TOOLS (text returned in estimated tokens)")
	if len(s.Tools) == 0 {
		add("No tool calls.")
	} else {
		width := 4
		for _, tool := range s.Tools {
			width = max(width, len([]rune(tool.Name)))
		}
		add("  " + padded("tool", width) + "  calls  errors     chars   ~tokens   median      p95")
		for _, tool := range s.Tools {
			add("  " + padded(tool.Name, width) +
				pad(n(tool.Calls), 7) + pad(n(tool.Errors), 8) + pad(n(tool.ResultChars), 10) +
				pad(t(tool.ResultTokens), 10) + pad(ms(tool.MedianMicros), 9) + pad(ms(tool.P95Micros), 9))
		}
	}

	if s.ProtocolErrors > 0 {
		add("Protocol errors (tools/call that reached no tool: unknown name or bad arguments): " + n(s.ProtocolErrors))
	}

	add("")
	add("CONTEXT COST (estimated tokens)")
	add(usage.TokensNote)
	// The handshake replies as they were sent: the tool listing with the titles and
	// annotations a client keeps to itself, so more than SURFACE, which counts what a model
	// is given. Named for what it is, so that the two numbers do not read as one thing
	// counted twice.
	add("Instructions and tool listing, as sent: ~" + t(s.HandshakeTokens) + " (~" + t(s.FixedTokensPerStart()) + " per server start; what a model is given of it is under SURFACE)")
	if s.HookRuns > 0 {
		add("Session-start hook output: ~" + t(s.HookTokens))
	}
	add("Tool results: ~" + t(s.ResultTokens))
	add("Tool arguments: ~" + t(s.ArgumentTokens))
	add("Total: ~" + t(s.TotalTokens()))

	coordination := s.Claims + s.RefusedClaims + s.SavesWithAdvisories + s.UpdatesWithAdvisories + s.SavesWithSimilar + s.DuplicateSaves
	add("")
	add("COORDINATION")
	if coordination == 0 {
		add("No claims, advisories, similar records or duplicates.")
	} else {
		add(fmt.Sprintf("Claims: %s (%s takeover%s), refused claims: %s", n(s.Claims), n(s.Takeovers), plural(s.Takeovers), n(s.RefusedClaims)))
		advisories := fmt.Sprintf("Advisories: %s of %s saves, %s of %s updates", n(s.SavesWithAdvisories), n(s.Saves), n(s.UpdatesWithAdvisories), n(s.Updates))
		if len(s.AdvisoryKinds) > 0 {
			advisories += " (" + counts(s.AdvisoryKinds) + ")"
		}
		add(advisories)
		add("Saves that showed similar records: " + n(s.SavesWithSimilar) + "; saves returned as duplicates: " + n(s.DuplicateSaves))
	}

	add("")
	add("MEMORY")
	add(fmt.Sprintf("Context reads: %s, %s found a project with records, %s found a folder without a project", n(s.ContextReads), n(s.ContextWithRecords), n(s.ContextPending)))
	add(fmt.Sprintf("Searches that ran: %s, %s with hits, %s without", n(s.Searches), n(s.SearchesWithHits), n(s.Searches-s.SearchesWithHits)))
	add(fmt.Sprintf("Records read: %s, %s last written by another agent", n(s.RecordsRead), n(s.ForeignRecordsRead)))

	add("")
	add("USE (whether what Troy shows and stores is used again)")
	add("Records shown to agents (session start, troy_context, troy_search): " + n(s.Shown) +
		"; read, updated or linked afterwards by the same session: " + n(s.FollowedUp) + percent(s.FollowedUp, s.Shown))
	add("Records saved: " + n(s.Saved) + "; shown to, read, updated or linked by a later session: " + n(s.Reused) + percent(s.Reused, s.Saved))

	add("")
	add("PROJECTS")
	add("Created on first save: " + n(s.ProjectsCreatedOnSave) + "; with troy_new_project: " + n(s.ProjectsCreatedByTool))
	if len(s.Busiest) > 0 {
		add("Busiest:")
		for _, busy := range s.Busiest {
			name := "#" + strconv.FormatInt(busy.ProjectID, 10)
			if busy.Name != "" {
				name += " " + busy.Name
			}
			add("  " + name + ": " + n(busy.Calls) + " call" + plural(busy.Calls) + ", " + n(busy.Saves) + " save" + plural(busy.Saves) + ", ~" + t(busy.Tokens) + " tokens")
		}
	}

	add("")
	add("GRAPH GROWTH (from the database)")
	if growth := s.Growth; growth != nil {
		records := "Records created: " + n(growth.Records())
		var kinds []string
		for _, kind := range core.RecordKinds() {
			if count, ok := growth.RecordsByKind[string(kind)]; ok {
				kinds = append(kinds, string(kind)+" "+n(count))
			}
		}
		if len(kinds) > 0 {
			records += " (" + strings.Join(kinds, ", ") + ")"
		}
		add(records)
		add("Links created: " + n(growth.Links) + "; projects created: " + n(growth.Projects))
	} else {
		add("The database is not there or cannot be read.")
	}
	return strings.Join(lines, "\n")
}

// MARK: JSON

func statsJSON(s *usage.Summary, surface surfaceReport) mcp.JSON {
	type object = map[string]any
	r := func(value float64) int64 { return int64(math.Round(value)) }
	counts := func(list []usage.Count) object {
		result := object{}
		for _, item := range list {
			if _, taken := result[item.Name]; !taken {
				result[item.Name] = item.Count
			}
		}
		return result
	}
	const second = "2006-01-02T15:04:05Z"
	var growth any
	if g := s.Growth; g != nil {
		byKind := object{}
		for kind, count := range g.RecordsByKind {
			byKind[kind] = count
		}
		growth = object{"records": g.Records(), "records_by_kind": byKind, "links": g.Links, "projects": g.Projects}
	}
	tools := []any{}
	for _, tool := range s.Tools {
		tools = append(tools, object{
			"name": tool.Name, "calls": tool.Calls, "errors": tool.Errors,
			"result_chars": tool.ResultChars, "result_tokens": r(tool.ResultTokens),
			"argument_tokens": r(tool.ArgumentTokens),
			"median_micros":   tool.MedianMicros, "p95_micros": tool.P95Micros,
		})
	}
	busiest := []any{}
	for _, busy := range s.Busiest {
		busiest = append(busiest, object{"id": busy.ProjectID, "name": busy.Name, "calls": busy.Calls, "saves": busy.Saves, "tokens": r(busy.Tokens)})
	}
	daily := []any{}
	for _, day := range s.Series {
		daily = append(daily, object{"date": day.Date, "server_starts": day.ServerStarts, "tool_calls": day.ToolCalls, "tokens": r(day.Tokens)})
	}
	return mcp.JSONFrom(object{
		"log": s.LogPath, "exists": true, "days": s.Days,
		"since": s.Since.UTC().Format(second), "until": s.Until.UTC().Format(second), "rows": s.Rows,
		"tokens_note": usage.TokensNote,
		"surface":     surfaceJSON(surface),
		"sessions": object{
			"server_starts": s.ServerStarts, "by_client": counts(s.StartsByClient),
			"with_tool_call": s.StartsWithToolCall, "running_from_before": s.RunningFromBefore,
			"hook_runs": s.HookRuns, "hook_by_state": counts(s.HookByState),
			"hook_by_source": counts(s.HookBySource), "hook_silent": s.HookSilent,
			"client_processes": s.ClientProcesses, "hook_processes": s.HookProcesses,
			"hook_processes_with_tool_call": s.HookProcessesWithToolCall,
		},
		"tools":           tools,
		"protocol_errors": s.ProtocolErrors,
		"tokens": object{
			"instructions_and_tools": r(s.HandshakeTokens), "hook": r(s.HookTokens),
			"tool_results": r(s.ResultTokens), "tool_arguments": r(s.ArgumentTokens),
			"total": r(s.TotalTokens()), "fixed_per_server_start": r(s.FixedTokensPerStart()),
		},
		"use": object{
			"shown": s.Shown, "followed_up": s.FollowedUp, "saved": s.Saved, "reused": s.Reused,
		},
		"coordination": object{
			"claims": s.Claims, "refused_claims": s.RefusedClaims, "takeovers": s.Takeovers,
			"saves": s.Saves, "updates": s.Updates,
			"saves_with_advisories": s.SavesWithAdvisories, "updates_with_advisories": s.UpdatesWithAdvisories,
			"advisories_by_kind": counts(s.AdvisoryKinds),
			"saves_with_similar": s.SavesWithSimilar, "duplicate_saves": s.DuplicateSaves,
		},
		"memory": object{
			"context_reads": s.ContextReads, "context_with_records": s.ContextWithRecords,
			"context_pending": s.ContextPending,
			"searches":        s.Searches, "searches_with_hits": s.SearchesWithHits,
			"searches_without_hits": s.Searches - s.SearchesWithHits,
			"records_read":          s.RecordsRead, "records_read_foreign": s.ForeignRecordsRead,
		},
		"projects": object{
			"created_on_save": s.ProjectsCreatedOnSave, "created_with_tool": s.ProjectsCreatedByTool,
			"busiest": busiest,
		},
		"growth": growth,
		"daily":  daily,
	})
}

// MARK: Formatting

// n is a whole number with thousands separators.
func n(value int) string {
	digits := strconv.Itoa(value)
	sign := ""
	if value < 0 {
		sign, digits = "-", digits[1:]
	}
	var out strings.Builder
	for index, digit := range digits {
		if index > 0 && (len(digits)-index)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteRune(digit)
	}
	return sign + out.String()
}

// percent is ` (12%)`: part of whole, or nothing when whole is 0.
func percent(part, whole int) string {
	if whole == 0 {
		return ""
	}
	return " (" + strconv.Itoa(int(math.Round(float64(part)*100/float64(whole)))) + "%)"
}

// t is a number of tokens, rounded.
func t(tokens float64) string { return n(int(math.Round(tokens))) }

// ms is a time in milliseconds: with one decimal below ten of them.
func ms(micros int) string {
	if micros < 10_000 {
		return fmt.Sprintf("%.1f ms", float64(micros)/1000)
	}
	return n(micros/1000) + " ms"
}

// pad puts text at the right end of a column of width characters, with at least one space
// before it.
func pad(text string, width int) string {
	count := len([]rune(text))
	if count >= width {
		return " " + text
	}
	return strings.Repeat(" ", width-count) + text
}
