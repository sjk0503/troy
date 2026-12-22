package mcp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/usage"
)

// AgentLabel is how the server names the client in `assignee` and `source`: `claude-code/a3f`.
//
// clientName is lowercased, spaces are turned into `-`, a trailing `-mcp-client` is removed,
// then come `/` and the tag. override (from `TROY_AGENT`) replaces everything. Without a
// client name the label is `agent/<tag>`.
func AgentLabel(clientName, tag, override string) string {
	if override = trimmed(override); override != "" {
		return override
	}
	name := strings.Map(func(r rune) rune {
		isLetterOrDigit := r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r))
		if isLetterOrDigit || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, trimmed(strings.ToLower(clientName)))
	for strings.Contains(name, "--") {
		name = strings.ReplaceAll(name, "--", "-")
	}
	name = strings.TrimSuffix(name, "-mcp-client")
	name = strings.Trim(name, "-")
	if name == "" {
		name = "agent"
	}
	return name + "/" + tag
}

// RandomTag is three random lowercase hex characters, chosen once per process.
func RandomTag() string { return fmt.Sprintf("%03x", rand.IntN(4096)) }

const (
	// ServerName is the name the server gives itself in the handshake.
	ServerName = "troy"
	// Version is Troy's version: what the server reports and `troy version` prints.
	// The repository's VERSION file holds the same text.
	Version = "0.5.0"
	// ModernVersion is the stateless protocol revision.
	ModernVersion = "2026-07-28"

	versionKey    = "io.modelcontextprotocol/protocolVersion"
	infoKey       = "io.modelcontextprotocol/clientInfo"
	serverInfoKey = "io.modelcontextprotocol/serverInfo"
)

// LegacyVersions are the handshake revisions, newest first.
var LegacyVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// SupportedVersions is every protocol revision the server answers, newest first.
func SupportedVersions() []string { return append([]string{ModernVersion}, LegacyVersions...) }

// Server is the MCP server as a function from one input line to zero or one output line.
// The stdin/stdout loop (Serve) is a thin shell around Handle.
type Server struct {
	lock             sync.Mutex
	openedStore      *core.Store
	dbPath           string
	environment      map[string]string
	workingDirectory string
	home             string
	tag              string
	clientName       string
	// Where this server notes what it was asked and what it cost; nil when off.
	usageLog     *usage.Log
	usageSession string
	usageHost    string
	// The label this process writes with. Changes once when the client names itself.
	agentLabel string
	// The session registry next to the database, and this process's entry in it once the
	// label is final (see settle).
	registry *sessions.Registry
	session  *sessions.Session
	// Sessions of labels this process wrote with before its label changed (a client that
	// named itself late). They stay held until Close: records claimed under those labels
	// belong to a process that still runs.
	earlier []*sessions.Session
	// settled is the label settle last ran for, whatever came of it, so that a label that
	// could not be registered is not tried again at every call.
	settled string
	swept   bool
	// remote: a server of `troy serve` (ServerOptions.Remote). place is the client's working
	// place for the requests that follow (SetPlace), agentOverride its TROY_AGENT (SetAgentOverride).
	remote        bool
	place         *Place
	agentOverride string
	// overrides are the distinct non-empty agentOverride values this session has used.
	overrides map[string]struct{}
}

// ServerOptions are what NewServer takes. The zero value is the server `troy mcp` runs.
type ServerOptions struct {
	// Store is an open store (tests). Otherwise one is opened on first use at DBPath or
	// core.DefaultPath().
	Store *core.Store
	// DBPath is the database file; empty means core.DefaultPath().
	DBPath string
	// Environment by name; nil means the environment of this process.
	Environment map[string]string
	// WorkingDirectory; empty means CurrentDirectory().
	WorkingDirectory string
	// Home is the home folder (tests); empty means the person's own.
	Home string
	// Tag is the per-process suffix of the agent label; random when empty.
	Tag string
	// UsageLog is the usage log (tests). Otherwise the one next to the database, which is a
	// file of its own: the handshake writes to it without opening or creating the database.
	UsageLog *usage.Log
	// Sessions is the session registry (tests). Otherwise the one next to the database; an
	// in-memory database has none.
	Sessions *sessions.Registry
	// Remote makes the server one session of `troy serve`: it never looks at the file system
	// or the environment of its own process for the client's, and takes the client's place
	// from SetPlace. See docs/REMOTE.md. WorkingDirectory and Home are then not used, a nil
	// Environment means none, and an Environment given serves the server's own settings
	// (TROY_USAGE, TROY_TRACE) only: TROY_AGENT comes from SetAgentOverride, and TROY_PROJECT
	// is never read.
	Remote bool
}

// NewServer makes a server. Nothing is opened until the first tool call.
func NewServer(options ServerOptions) *Server {
	server := &Server{
		openedStore: options.Store, dbPath: options.DBPath, environment: options.Environment,
		workingDirectory: options.WorkingDirectory, home: options.Home, tag: options.Tag,
		usageLog: options.UsageLog, usageSession: usage.NewSessionID(), remote: options.Remote,
	}
	if server.remote {
		// The client's folder is the place it names, and never this process's.
		server.workingDirectory, server.home = "", ""
		if server.environment == nil {
			server.environment = map[string]string{}
		}
	}
	if server.environment == nil {
		server.environment = processEnvironment()
	}
	if server.workingDirectory == "" && !server.remote {
		server.workingDirectory = CurrentDirectory()
	}
	if server.tag == "" {
		server.tag = RandomTag()
	}
	server.agentLabel = AgentLabel("", server.tag, server.agentVariable())
	if server.openedStore != nil {
		server.openedStore.SetAgent(server.agentLabel)
	}
	if server.usageLog == nil {
		path := server.dbPath
		if server.openedStore != nil {
			path = server.openedStore.Path()
		} else if path == "" {
			path = core.DefaultPath()
		}
		server.usageLog = usage.ForDatabase(path, func(name string) string { return environmentValue(server.environment, name) }, true)
	}
	if server.usageLog != nil {
		server.usageHost = usage.HostProcess()
	}
	server.registry = options.Sessions
	if server.registry == nil {
		path := server.dbPath
		if server.openedStore != nil {
			path = server.openedStore.Path()
		} else if path == "" {
			path = core.DefaultPath()
		}
		server.registry = sessions.Open(path)
	}
	if server.registry.Enabled() {
		// The client process, so that a hook of the same client finds this session's labels. A
		// server that serves another computer's client has no such process here.
		if !server.remote {
			host := server.usageHost
			if host == "" {
				host = usage.HostProcess()
			}
			server.registry.SetHost(host)
		}
	}
	if server.openedStore != nil {
		server.openedStore.SetHolderEnded(server.holderEnded)
	}
	// A label set from outside is final from the start.
	if trimmed(server.agentVariable()) != "" {
		server.settle()
	}
	return server
}

// agentVariable is what replaces the agent label: TROY_AGENT for a local server, the client's
// (SetAgentOverride) for a remote one, which never takes it from its own environment.
func (s *Server) agentVariable() string {
	if s.remote {
		return s.agentOverride
	}
	return environmentValue(s.environment, "TROY_AGENT")
}

// instructions are the server instructions this session is sent. A remote server that was
// told no place says that each call names its project.
func (s *Server) instructions() string {
	if s.remote && s.place == nil {
		return RemoteInstructions
	}
	return Instructions
}

// holderEnded reports whether the session registered under label has ended. A registry that
// knows nothing, a label nobody registered and a live one all answer false.
func (s *Server) holderEnded(label string) bool {
	return s.registry.State(label) == sessions.Ended
}

// settle registers this process in the session registry under its label, once the label is
// final: when the client has named itself, when TROY_AGENT sets it, or at the first tool call
// (a client that never names itself). A tag the registry knows (a live session holds it, or
// one that ended left its file) is replaced by another, so two servers never share a label
// and a new session never revives the claims of one that ended. A label set with TROY_AGENT
// is kept, and shared with other processes that run under it. When the label changes
// afterwards (a client that names itself late), the new label is registered too and the
// earlier one stays held until the process ends. Nothing here ever fails a call: without a
// registry, or when the folder cannot be written, the server runs unregistered.
func (s *Server) settle() {
	if s.settled == s.agentLabel {
		return
	}
	// Also when a tag is drawn below: the label it ends with is the one settled.
	defer func() { s.settled = s.agentLabel }()
	if !s.registry.Enabled() {
		return
	}
	if !s.swept {
		s.swept = true
		s.registry.Sweep(sessions.DefaultMaxAge)
	}
	if s.session != nil {
		s.earlier = append(s.earlier, s.session)
		s.session = nil
	}
	// A label this process already holds is taken up again, not opened a second time: a client
	// that changes its label back and forth must not pile up open files.
	for index, held := range s.earlier {
		if held.Label() == s.agentLabel {
			s.session = held
			s.earlier = append(s.earlier[:index], s.earlier[index+1:]...)
			return
		}
	}
	if trimmed(s.agentVariable()) != "" {
		if session, err := s.registry.Join(s.agentLabel); err == nil {
			s.session = session
		}
		return
	}
	const attempts = 8
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt == attempts-1 || s.registry.State(s.agentLabel) == sessions.Unknown {
			session, err := s.registry.Register(s.agentLabel)
			if err == nil || !errors.Is(err, sessions.ErrLive) || attempt == attempts-1 {
				s.session = session
				return
			}
		}
		// The registry knows this label: take another tag.
		s.tag = RandomTag()
		s.agentLabel = AgentLabel(s.clientName, s.tag, "")
		if s.openedStore != nil {
			s.openedStore.SetAgent(s.agentLabel)
		}
	}
}

// AgentLabel is the label this process writes with.
func (s *Server) AgentLabel() string {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.agentLabel
}

// MARK: Line in, line out

// Handle handles one line of input. ok is false when nothing is to be written (blank lines,
// notifications, responses from the client); otherwise reply is the line to write, without
// its line end.
func (s *Server) Handle(line string) (reply string, ok bool) {
	s.lock.Lock()
	defer s.lock.Unlock()
	text := trimmed(repairUTF8(line))
	if text == "" {
		return "", false
	}
	message, valid := ParseJSON(text)
	if !valid {
		return failure(JSON{}, -32700, "Parse error: the line is not valid JSON.", nil).Text(), true
	}
	if batch, isBatch := message.ArrayValue(); isBatch {
		if len(batch) == 0 {
			return failure(JSON{}, -32600, "Invalid request: empty batch.", nil).Text(), true
		}
		replies := []JSON{}
		for _, item := range batch {
			if answer, answered := s.process(item); answered {
				replies = append(replies, answer)
			}
		}
		if len(replies) == 0 {
			return "", false
		}
		return JSONArray(replies).Text(), true
	}
	answer, answered := s.process(message)
	if !answered {
		return "", false
	}
	return answer.Text(), true
}

// Close closes the store, if one was opened, and writes what the usage log still holds.
func (s *Server) Close() {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.openedStore != nil {
		s.openedStore.Close()
		s.openedStore = nil
	}
	if s.usageLog != nil {
		s.usageLog.Close()
	}
	if s.session != nil {
		_ = s.session.Close()
		s.session = nil
	}
	for _, earlier := range s.earlier {
		_ = earlier.Close()
	}
	s.earlier = nil
}

// Serve reads lines from input until it closes and writes the replies to output, one per
// line, then closes the server. A line may be of any length and may end in CR LF; every reply
// ends in a line feed alone.
func (s *Server) Serve(input io.Reader, output io.Writer) {
	// A client that goes away must end the loop with a failed write, not the process with a signal.
	signal.Ignore(syscall.SIGPIPE)
	reader := bufio.NewReaderSize(input, 64*1024)
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			if reply, ok := s.Handle(line); ok {
				if _, failed := io.WriteString(output, reply+"\n"); failed != nil {
					break
				}
			}
		}
		if err != nil {
			break
		}
	}
	s.Close()
}

// MARK: Tracing

// trace: with `TROY_TRACE=<file>`, appends one line per incoming message: the method, the
// tool name for a call, and the protocol version a stateless request carries. For finding
// out what a client actually sends; record contents are never written.
func (s *Server) trace(method string, params JSON) {
	path := environmentValue(s.environment, "TROY_TRACE")
	if path == "" {
		return
	}
	line := time.Now().UTC().Format("2006-01-02T15:04:05Z") + " " + method
	if method == "tools/call" {
		if tool, ok := stringAt(params, "name"); ok {
			line += " " + tool
		}
	}
	if version, ok := stringAt(params, "_meta", versionKey); ok {
		line += " [" + version + "]"
	}
	if method == "initialize" {
		if version, ok := stringAt(params, "protocolVersion"); ok {
			line += " [" + version + "]"
		}
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.WriteString(line + "\n")
}

// stringAt follows names through nested objects and returns the string found there.
func stringAt(value JSON, names ...string) (string, bool) {
	for _, name := range names {
		member, ok := value.Member(name)
		if !ok {
			return "", false
		}
		value = member
	}
	return value.StringValue()
}

// MARK: Messages

func failure(id JSON, code int64, message string, data *JSON) JSON {
	problem := map[string]JSON{"code": JSONInt(code), "message": JSONString(message)}
	if data != nil {
		problem["data"] = *data
	}
	return JSONObject(map[string]JSON{"jsonrpc": JSONString("2.0"), "id": id, "error": JSONObject(problem)})
}

// process answers one message. answered is false for what gets no reply.
func (s *Server) process(message JSON) (reply JSON, answered bool) {
	object, ok := message.ObjectValue()
	if !ok {
		return failure(JSON{}, -32600, "Invalid request: a JSON-RPC message must be an object.", nil), true
	}
	givenID, hasID := object["id"]
	id, validID := requestID(givenID, hasID)
	method, hasMethod := object["method"]
	if !hasMethod {
		// A response sent by the client: this server never sends requests, so there is nothing to match.
		_, hasResult := object["result"]
		_, hasError := object["error"]
		if hasResult || hasError {
			return JSON{}, false
		}
		return failure(id, -32600, "Invalid request: no \"method\".", nil), true
	}
	params, hasParams := object["params"]
	name, isString := method.StringValue()
	if !isString {
		s.trace("?", params)
		return failure(id, -32600, "Invalid request: \"method\" must be a string.", nil), true
	}
	s.trace(name, params)
	if !hasID {
		// notifications/initialized, notifications/cancelled and every other notification
		// need no action: requests run to completion before the next line is read.
		return JSON{}, false
	}
	if !validID {
		return failure(JSON{}, -32600, "Invalid request: \"id\" must be a string or an integer.", nil), true
	}
	members, isObject := params.ObjectValue()
	if hasParams && !isObject && !params.IsNull() {
		return failure(id, -32602, "Invalid params: \"params\" must be an object.", nil), true
	}
	started := StartStopwatch()
	result, err := s.respond(name, members)
	if err != nil {
		var refused *rpcError
		if errors.As(err, &refused) {
			return failure(id, refused.code, refused.message, refused.data), true
		}
		return failure(id, -32603, "Internal error: "+err.Error(), nil), true
	}
	if usage.Handshake[name] {
		s.logHandshake(name, result, started)
	}
	return JSONObject(map[string]JSON{"jsonrpc": JSONString("2.0"), "id": id, "result": result}), true
}

// requestID checks a request id: a string or an integer. `1.0` is accepted as `1`; a
// fraction, or a number too large to hold exactly, could not be echoed back unchanged and is
// refused. For anything that is no id, the id to answer with is null.
func requestID(value JSON, present bool) (id JSON, valid bool) {
	if !present {
		return JSON{}, false
	}
	switch value.kind {
	case jsonString, jsonInt:
		return value, true
	case jsonDouble:
		if integer, ok := exactInt64(value.number); ok {
			return JSONInt(integer), true
		}
	}
	return JSON{}, false
}

type rpcError struct {
	code    int64
	message string
	data    *JSON
}

func (e *rpcError) Error() string { return e.message }

// MARK: Requests

func (s *Server) respond(method string, params map[string]JSON) (JSON, error) {
	if method == "initialize" {
		return s.initialize(params)
	}

	modern := false
	meta := params["_meta"]
	if requested, ok := meta.Member(versionKey); ok {
		version, isString := requested.StringValue()
		if !isString {
			return JSON{}, &rpcError{code: -32602, message: "Invalid params: \"" + versionKey + "\" must be a string."}
		}
		if version == ModernVersion {
			modern = true
		} else if !containsString(LegacyVersions, version) {
			data := JSONFrom(map[string]any{"supported": SupportedVersions(), "requested": version})
			return JSON{}, &rpcError{code: -32022, message: "Unsupported protocol version", data: &data}
		}
	}
	if modern {
		if name, ok := stringAt(meta, infoKey, "name"); ok {
			s.learn(name)
			s.settle()
		}
	}

	switch method {
	case "server/discover":
		return finish(map[string]JSON{
			"supportedVersions": JSONFrom(SupportedVersions()),
			"capabilities":      capabilities(),
			"instructions":      JSONString(s.instructions()),
			"ttlMs":             JSONInt(3_600_000),
			"cacheScope":        JSONString("public"),
		}, true), nil
	case "ping", "logging/setLevel":
		return finish(map[string]JSON{}, modern), nil
	case "tools/list":
		return finish(cacheable(map[string]JSON{"tools": ToolListing()}, modern), modern), nil
	case "tools/call":
		result, err := s.callTool(params)
		if err != nil {
			return JSON{}, err
		}
		return finish(result, modern), nil
	case "resources/list":
		return finish(cacheable(map[string]JSON{"resources": JSONArray(nil)}, modern), modern), nil
	case "resources/templates/list":
		return finish(cacheable(map[string]JSON{"resourceTemplates": JSONArray(nil)}, modern), modern), nil
	case "prompts/list":
		return finish(cacheable(map[string]JSON{"prompts": JSONArray(nil)}, modern), modern), nil
	}
	return JSON{}, &rpcError{code: -32601, message: "Method not found: " + method}
}

func capabilities() JSON {
	return JSONObject(map[string]JSON{"tools": JSONObject(nil)})
}

// cacheable adds the freshness hints that the stateless revision requires on list results.
// The lists never change within a build.
func cacheable(result map[string]JSON, modern bool) map[string]JSON {
	if modern {
		result["ttlMs"] = JSONInt(3_600_000)
		result["cacheScope"] = JSONString("public")
	}
	return result
}

// finish adds `resultType` and the server identity to modern results. Handshake-era results
// stay as they were.
func finish(result map[string]JSON, modern bool) JSON {
	if !modern {
		return JSONObject(result)
	}
	result["resultType"] = JSONString("complete")
	meta, _ := result["_meta"].ObjectValue()
	if meta == nil {
		meta = map[string]JSON{}
	}
	meta[serverInfoKey] = JSONFrom(map[string]any{"name": ServerName, "version": Version})
	result["_meta"] = JSONObject(meta)
	return JSONObject(result)
}

func (s *Server) initialize(params map[string]JSON) (JSON, error) {
	requested, ok := params["protocolVersion"].StringValue()
	if !ok {
		return JSON{}, &rpcError{code: -32602, message: "Invalid params: \"protocolVersion\" is required, for example \"2025-11-25\"."}
	}
	if name, ok := stringAt(params["clientInfo"], "name"); ok {
		s.learn(name)
	}
	s.settle()
	version := LegacyVersions[0]
	if containsString(LegacyVersions, requested) {
		version = requested
	}
	return JSONFrom(map[string]any{
		"protocolVersion": version,
		"capabilities":    capabilities(),
		"serverInfo":      map[string]any{"name": ServerName, "version": Version},
		"instructions":    s.instructions(),
	}), nil
}

// learn takes the name the client gave itself.
func (s *Server) learn(clientName string) {
	s.clientName = clientName
	s.agentLabel = AgentLabel(clientName, s.tag, s.agentVariable())
	if s.openedStore != nil {
		s.openedStore.SetAgent(s.agentLabel)
	}
}

// MARK: Tools

func (s *Server) callTool(params map[string]JSON) (map[string]JSON, error) {
	started := StartStopwatch()
	name, ok := params["name"].StringValue()
	if !ok {
		return nil, s.refused(&rpcError{code: -32602, message: "Invalid params: \"name\" (the tool to call) is required."}, started)
	}
	tool, ok := FindTool(name)
	if !ok {
		all := Tools()
		toolNames := make([]string, len(all))
		for index, known := range all {
			toolNames[index] = known.Name
		}
		return nil, s.refused(&rpcError{code: -32602, message: fmt.Sprintf("Unknown tool \"%s\". Tools: %s.", name, strings.Join(toolNames, ", "))}, started)
	}
	arguments := map[string]JSON{}
	if given, ok := params["arguments"]; ok && !given.IsNull() {
		members, isObject := given.ObjectValue()
		if !isObject {
			return nil, s.refused(&rpcError{code: -32602, message: "Invalid params: \"arguments\" must be an object."}, started)
		}
		arguments = members
	}
	// A client that never named itself has its final label by now.
	s.settle()
	note := NewUsageNote()
	text, err := s.runTool(tool, arguments, note)
	isError := err != nil
	if isError {
		var refused *ToolError
		var failed *core.Error
		switch {
		case errors.As(err, &refused):
			text = refused.Message
			note.Set("error", JSONString("tool"))
		case errors.As(err, &failed):
			text = failed.Message
			note.Set("error", JSONString(usageName(failed.Kind)))
		default:
			text = name + " failed: " + err.Error()
			note.Set("error", JSONString("other"))
		}
	}
	if s.usageLog != nil {
		request := JSONObject(arguments).Text()
		s.usageLog.Record(s.usageEvent(name, note.ProjectID, !isError, request, text, started, note.Detail()))
	}
	return toolResult(text, isError), nil
}

func (s *Server) runTool(tool ToolSpec, arguments map[string]JSON, note *UsageNote) (string, error) {
	store, err := s.openStore()
	if err != nil {
		return "", err
	}
	options := RuntimeOptions{
		Environment: s.environment, WorkingDirectory: s.workingDirectory, Home: s.home, Usage: note,
		HolderEnded: s.holderEnded,
	}
	if s.remote {
		// No environment of this process: TROY_PROJECT is the client's to set, in its calls.
		options = RuntimeOptions{Remote: true, Place: s.place, Usage: note, HolderEnded: s.holderEnded}
	}
	runtime := NewRuntime(store, options)
	return tool.Run(runtime, NewArguments(tool.Name, arguments))
}

// MARK: Usage log

func usageName(kind core.ErrorKind) string {
	switch kind {
	case core.ErrorNotFound:
		return "not_found"
	case core.ErrorInvalid:
		return "invalid"
	case core.ErrorConflict:
		return "conflict"
	}
	return "database"
}

// refused logs a `tools/call` that reached no tool and hands the error back to be returned.
// The name the client sent is not logged: it is free text, and an unknown one is all this
// row is about.
func (s *Server) refused(problem *rpcError, started Stopwatch) *rpcError {
	if s.usageLog != nil {
		s.usageLog.Record(s.usageEvent("tools/call", nil, false, "", "", started, `{"error":"protocol"}`))
	}
	return problem
}

func (s *Server) logHandshake(method string, result JSON, started Stopwatch) {
	if s.usageLog == nil {
		return
	}
	s.usageLog.Record(s.usageEvent(method, nil, true, "", result.Text(), started, "{}"))
}

// usageEvent holds sizes only: the texts themselves never reach the log.
func (s *Server) usageEvent(event string, projectID *int64, ok bool, request, response string, started Stopwatch, detail string) usage.Event {
	row := usage.NewEvent(s.usageSession, s.usageHost, s.agentLabel, s.clientName, "mcp", event)
	row.ProjectID = projectID
	row.OK = ok
	row.RequestChars, row.RequestBytes = characterCount(request), len(request)
	row.ResponseChars, row.ResponseBytes = characterCount(response), len(response)
	row.Micros = started.Micros()
	row.Detail = detail
	return row
}

func toolResult(text string, isError bool) map[string]JSON {
	return map[string]JSON{
		"content": JSONFrom([]any{map[string]any{"type": "text", "text": text}}),
		"isError": JSONBool(isError),
	}
}

func (s *Server) openStore() (*core.Store, error) {
	if s.openedStore != nil {
		s.openedStore.SetAgent(s.agentLabel)
		return s.openedStore, nil
	}
	path := s.dbPath
	if path == "" {
		path = core.DefaultPath()
	}
	store, err := core.Open(path, core.Options{Agent: s.agentLabel})
	if err != nil {
		reason := err.Error()
		fmt.Fprintf(os.Stderr, "troy: cannot open %s: %s\n", path, reason)
		return nil, toolError("Troy cannot open its database (%s). Check that the file is writable, or set TROY_DB to another file.", reason)
	}
	store.SetHolderEnded(s.holderEnded)
	s.openedStore = store
	return store, nil
}
