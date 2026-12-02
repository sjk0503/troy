package usage

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"time"
)

// Growth is what the graph gained in the period: records, links and projects created at or after
// its start that still exist (Swift: GraphGrowth, which lives in the core). The command line
// fills it from the core.
type Growth struct {
	// RecordsByKind: records created in the period by kind ("task", "decision", ...); kinds with
	// none are left out.
	RecordsByKind map[string]int
	Links         int
	Projects      int
}

// Records is the number of records created in the period, of every kind.
func (g Growth) Records() int {
	total := 0
	for _, count := range g.RecordsByKind {
		total += count
	}
	return total
}

// Tokens is a rough token count from text size (Swift: UsageSummary.tokens). Troy cannot
// tokenize. About four ASCII characters per token, and about one and a half non-ASCII
// characters (Korean takes three UTF-8 bytes per character, so (bytes - chars) / 2 counts those
// characters).
func Tokens(chars, bytes int) float64 {
	nonASCII := max(0, float64(bytes-chars)/2)
	ascii := max(0, float64(chars)-nonASCII)
	return ascii/4 + nonASCII/1.5
}

// Handshake is the set of methods every session pays for before its first tool call.
var Handshake = map[string]bool{"initialize": true, "server/discover": true, "tools/list": true}

// Tool is what the summary says about one tool.
type Tool struct {
	Name           string
	Calls          int
	Errors         int
	ResultChars    int
	ResultTokens   float64
	ArgumentTokens float64
	MedianMicros   int
	P95Micros      int
}

// Busy is one of the busiest projects.
type Busy struct {
	ProjectID int64
	Name      string
	Calls     int
	Saves     int
	Tokens    float64
}

// Count is a name and how often it occurred.
type Count struct {
	Name  string
	Count int
}

// Day is one local day of the series.
type Day struct {
	// Date: "yyyy-MM-dd" in the summary's time zone.
	Date         string
	ServerStarts int
	ToolCalls    int
	Tokens       float64
}

// Summary holds the numbers `troy stats` prints, computed from the rows of the usage log and,
// when the database exists, from the database itself (Swift: UsageSummary).
type Summary struct {
	Days    int
	Since   time.Time
	Until   time.Time
	LogPath string
	Rows    int

	ServerStarts       int
	StartsByClient     []Count
	StartsWithToolCall int
	// RunningFromBefore: servers that were already running when the period began and made calls in it.
	RunningFromBefore int

	HookRuns                  int
	HookByState               []Count
	ClientProcesses           int
	HookProcesses             int
	HookProcessesWithToolCall int

	Tools []Tool
	// ProtocolErrors: tools/call requests that reached no tool: an unknown name, or arguments
	// that are not an object.
	ProtocolErrors int

	HandshakeTokens float64
	HookTokens      float64
	ResultTokens    float64
	ArgumentTokens  float64

	Claims                int
	RefusedClaims         int
	Takeovers             int
	Saves                 int
	Updates               int
	SavesWithAdvisories   int
	UpdatesWithAdvisories int
	AdvisoryKinds         []Count
	SavesWithSimilar      int
	DuplicateSaves        int

	ContextReads       int
	ContextWithRecords int
	ContextPending     int
	Searches           int
	SearchesWithHits   int
	RecordsRead        int
	ForeignRecordsRead int

	ProjectsCreatedOnSave int
	ProjectsCreatedByTool int
	Busiest               []Busy

	// Growth is nil when the database could not be read.
	Growth *Growth
	Series []Day
}

// ToolCalls is the number of tool calls of every tool.
func (s *Summary) ToolCalls() int {
	total := 0
	for _, tool := range s.Tools {
		total += tool.Calls
	}
	return total
}

// FixedTokensPerStart is the handshake cost of one server start.
func (s *Summary) FixedTokensPerStart() float64 {
	if s.ServerStarts == 0 {
		return 0
	}
	return s.HandshakeTokens / float64(s.ServerStarts)
}

// TotalTokens is everything Troy put into or took from the agents' context.
func (s *Summary) TotalTokens() float64 {
	return s.HandshakeTokens + s.HookTokens + s.ResultTokens + s.ArgumentTokens
}

// MARK: Computing

// NewSummary computes the summary of the rows read for a period of days from since to until.
// projectNames names the projects by id; growth may be nil; runningBefore holds the sessions
// that also have rows before since (SessionsRunningBefore). location is the time zone of the
// daily series; nil means time.Local (Swift: Calendar.current).
func NewSummary(
	logged []Logged, days int, since, until time.Time, logPath string,
	projectNames map[int64]string, growth *Growth, runningBefore map[string]bool, location *time.Location,
) Summary {
	if location == nil {
		location = time.Local
	}
	s := Summary{Days: days, Since: since, Until: until, LogPath: logPath, Rows: len(logged), Growth: growth}

	var mcp, hooks, calls []Logged
	for _, row := range logged {
		switch row.Event.Source {
		case "mcp":
			mcp = append(mcp, row)
			if !Handshake[row.Event.Event] && row.Event.Event != "tools/call" {
				calls = append(calls, row)
			}
			if row.Event.Event == "tools/call" {
				s.ProtocolErrors++
			}
		case "hook":
			hooks = append(hooks, row)
		}
	}

	// Server starts: one session id per server process. A client names itself in its first
	// message, so the last non-empty name of a session is the one to count it under.
	clientOf := map[string]string{}
	firstSeen := map[string]int64{}
	for _, row := range mcp {
		if _, known := clientOf[row.Event.Session]; row.Event.Client != "" || !known {
			clientOf[row.Event.Session] = row.Event.Client
		}
		if _, known := firstSeen[row.Event.Session]; !known {
			firstSeen[row.Event.Session] = row.At
		}
	}
	// A session with a row before the period started before it, whatever its first row in the period is.
	for session := range runningBefore {
		delete(clientOf, session)
		delete(firstSeen, session)
	}
	s.ServerStarts = len(clientOf)
	var clientNames []string
	for _, client := range clientOf {
		if client == "" {
			client = "(unnamed)"
		}
		clientNames = append(clientNames, client)
	}
	s.StartsByClient = counted(clientNames)
	callSessions := map[string]bool{}
	for _, row := range calls {
		callSessions[row.Event.Session] = true
	}
	for session := range callSessions {
		if _, started := clientOf[session]; started {
			s.StartsWithToolCall++
		}
		if runningBefore[session] {
			s.RunningFromBefore++
		}
	}

	s.HookRuns = len(hooks)
	var states []string
	for _, row := range hooks {
		state, ok := detail(row)["state"].(string)
		if !ok {
			state = "unknown"
		}
		states = append(states, state)
	}
	s.HookByState = counted(states)
	hosts := map[string]bool{}
	for _, row := range logged {
		if row.Event.Host != "" {
			hosts[row.Event.Host] = true
		}
	}
	s.ClientProcesses = len(hosts)
	hookHosts := map[string]bool{}
	for _, row := range hooks {
		if row.Event.Host != "" {
			hookHosts[row.Event.Host] = true
		}
	}
	callHosts := map[string]bool{}
	for _, row := range calls {
		callHosts[row.Event.Host] = true
	}
	s.HookProcesses = len(hookHosts)
	for hostName := range hookHosts {
		if callHosts[hostName] {
			s.HookProcessesWithToolCall++
		}
	}

	// Per tool.
	byTool := map[string][]Logged{}
	for _, row := range calls {
		byTool[row.Event.Event] = append(byTool[row.Event.Event], row)
	}
	s.Tools = []Tool{}
	for name, rows := range byTool {
		tool := Tool{Name: name, Calls: len(rows)}
		times := make([]int, 0, len(rows))
		for _, row := range rows {
			if !row.Event.OK {
				tool.Errors++
			}
			tool.ResultChars += row.Event.ResponseChars
			tool.ResultTokens += responseTokens(row)
			tool.ArgumentTokens += requestTokens(row)
			times = append(times, row.Event.Micros)
		}
		slices.Sort(times)
		tool.MedianMicros = percentile(times, 0.5)
		tool.P95Micros = percentile(times, 0.95)
		s.Tools = append(s.Tools, tool)
	}
	slices.SortFunc(s.Tools, func(a, b Tool) int {
		if c := cmp.Compare(b.Calls, a.Calls); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})

	// Context cost.
	for _, row := range mcp {
		if Handshake[row.Event.Event] {
			s.HandshakeTokens += responseTokens(row)
		}
	}
	for _, row := range hooks {
		s.HookTokens += responseTokens(row)
	}
	for _, row := range calls {
		s.ResultTokens += responseTokens(row)
	}
	for _, row := range calls {
		s.ArgumentTokens += requestTokens(row)
	}

	// Coordination and memory, from what each tool noted about itself. Every field may be
	// missing: a row written before the tool reported it simply counts as nothing.
	var kinds []string
	for _, row := range calls {
		d := detail(row)
		switch row.Event.Event {
		case "troy_save":
			s.Saves++
			count, adviceKinds := advisories(d["advisories"])
			if count > 0 {
				s.SavesWithAdvisories++
			}
			kinds = append(kinds, adviceKinds...)
			if detailInt(d["similar"]) > 0 {
				s.SavesWithSimilar++
			}
			if truthy(d["deduplicated"]) {
				s.DuplicateSaves++
			}
			if truthy(d["created_project"]) {
				s.ProjectsCreatedOnSave++
			}
		case "troy_update":
			s.Updates++
			count, adviceKinds := advisories(d["advisories"])
			if count > 0 {
				s.UpdatesWithAdvisories++
			}
			kinds = append(kinds, adviceKinds...)
		}
		// A save with status "doing" creates the task already held, so saves claim too.
		if row.Event.Event == "troy_save" || row.Event.Event == "troy_update" {
			claim, _ := d["claim"].(string)
			switch claim {
			case "claimed":
				s.Claims++
			case "takeover":
				s.Claims++
				s.Takeovers++
			case "refused":
				s.RefusedClaims++
			}
		}
		switch row.Event.Event {
		case "troy_context":
			s.ContextReads++
			state, _ := d["state"].(string)
			switch state {
			case "project":
				if detailInt(d["records"]) > 0 {
					s.ContextWithRecords++
				}
			case "pending":
				s.ContextPending++
			}
		case "troy_search":
			// A search that failed (an unknown project, bad arguments) found nothing because it
			// never ran; it shows among the tool's errors, not here.
			if !row.Event.OK {
				break
			}
			s.Searches++
			if detailInt(d["hits"]) > 0 {
				s.SearchesWithHits++
			}
		case "troy_read":
			s.RecordsRead += detailInt(d["found"])
			s.ForeignRecordsRead += detailInt(d["foreign"])
		case "troy_new_project":
			// Counted from the outcome until the tool notes it itself.
			created, noted := d["created_project"]
			if (!noted && row.Event.OK) || (noted && truthy(created)) {
				s.ProjectsCreatedByTool++
			}
		}
	}
	s.AdvisoryKinds = counted(kinds)

	// The busiest projects.
	busy := map[int64]*Busy{}
	for _, row := range calls {
		if row.Event.ProjectID == nil {
			continue
		}
		id := *row.Event.ProjectID
		entry := busy[id]
		if entry == nil {
			entry = &Busy{ProjectID: id, Name: projectNames[id]}
			busy[id] = entry
		}
		entry.Calls++
		if row.Event.Event == "troy_save" {
			entry.Saves++
		}
		entry.Tokens += responseTokens(row) + requestTokens(row)
	}
	s.Busiest = []Busy{}
	for _, entry := range busy {
		s.Busiest = append(s.Busiest, *entry)
	}
	slices.SortFunc(s.Busiest, func(a, b Busy) int {
		if c := cmp.Compare(b.Calls, a.Calls); c != 0 {
			return c
		}
		return cmp.Compare(a.ProjectID, b.ProjectID)
	})
	if len(s.Busiest) > 10 {
		s.Busiest = s.Busiest[:10]
	}

	// A series per local day, every day of the period included: the days from since's local
	// day through until's. The walk goes by calendar date, not by local midnight, because a
	// midnight can be skipped by a change to summer time (time.Date then answers 23:00 of the
	// day before), while the Swift calendar still gives a first moment inside that day. A day
	// starts at or before until exactly when it is not after until's own local day.
	dayKey := func(t time.Time) string { return t.In(location).Format("2006-01-02") }
	byDay := map[string]*Day{}
	start := since.In(location)
	lastKey := dayKey(until)
	for offset := 0; ; offset++ {
		key := time.Date(start.Year(), start.Month(), start.Day()+offset, 12, 0, 0, 0, time.UTC).Format("2006-01-02")
		if key > lastKey {
			break
		}
		byDay[key] = &Day{Date: key}
	}
	entryFor := func(key string) *Day {
		entry := byDay[key]
		if entry == nil {
			entry = &Day{Date: key}
			byDay[key] = entry
		}
		return entry
	}
	for _, row := range logged {
		entry := entryFor(dayKey(row.Time()))
		entry.Tokens += responseTokens(row) + requestTokens(row)
		if row.Event.Source == "mcp" && !Handshake[row.Event.Event] && row.Event.Event != "tools/call" {
			entry.ToolCalls++
		}
	}
	for _, at := range firstSeen {
		entryFor(dayKey(time.UnixMilli(at))).ServerStarts++
	}
	s.Series = make([]Day, 0, len(byDay))
	for _, entry := range byDay {
		s.Series = append(s.Series, *entry)
	}
	slices.SortFunc(s.Series, func(a, b Day) int { return cmp.Compare(a.Date, b.Date) })
	return s
}

func responseTokens(row Logged) float64 {
	return Tokens(row.Event.ResponseChars, row.Event.ResponseBytes)
}

func requestTokens(row Logged) float64 {
	return Tokens(row.Event.RequestChars, row.Event.RequestBytes)
}

// percentile is the nearest rank of sorted values; 0 for no values.
func percentile(sorted []int, fraction float64) int {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(fraction * float64(len(sorted))))
	return sorted[min(max(rank, 1), len(sorted))-1]
}

// counted counts the values: most frequent first, then by name.
func counted(values []string) []Count {
	counts := map[string]int{}
	for _, value := range values {
		counts[value]++
	}
	result := make([]Count, 0, len(counts))
	for name, count := range counts {
		result = append(result, Count{Name: name, Count: count})
	}
	slices.SortFunc(result, func(a, b Count) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return result
}

// detail is the row's detail as a JSON object; empty when it is not one.
func detail(row Logged) map[string]any {
	var object map[string]any
	if err := json.Unmarshal([]byte(row.Event.Detail), &object); err != nil || object == nil {
		return map[string]any{}
	}
	return object
}

// detailInt reads a count: an array counts its items, true is 1, a number is cut to an integer,
// anything else is 0.
func detailInt(value any) int {
	switch v := value.(type) {
	case []any:
		return len(v)
	case bool:
		if v {
			return 1
		}
		return 0
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		// Swift's Int(double) stops the process beyond the range of Int; here the value is clamped.
		if v >= math.MaxInt {
			return math.MaxInt
		}
		if v <= math.MinInt {
			return math.MinInt
		}
		return int(v)
	default:
		return 0
	}
}

// truthy: a number other than 0, true, or a non-empty string.
func truthy(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != ""
	default:
		return false
	}
}

// advisories reads what a tool noted about its advisories: saves note the kinds as an array;
// other tools may note only a count.
func advisories(value any) (count int, kinds []string) {
	if items, ok := value.([]any); ok {
		for _, item := range items {
			if kind, ok := item.(string); ok {
				kinds = append(kinds, kind)
			}
		}
		return len(items), kinds
	}
	return detailInt(value), nil
}
