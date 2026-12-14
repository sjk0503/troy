// Package serve is `troy serve`: Troy's MCP server over HTTP, on one database, behind one
// owner key. It is the server of Troy's remote mode; docs/REMOTE.md, "The server: `troy
// serve`", is its specification. It is meant to face the public internet and to be used by
// its owner alone, so every rule here errs on the side of refusing.
package serve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/web"
)

// Limits and timeouts of the server (docs/REMOTE.md, "Limits").
const (
	// MinKeyLength is the shortest owner key the server starts with.
	MinKeyLength = 32
	// MaxBodyBytes is the largest request body: a larger one answers 413.
	MaxBodyBytes = 4 << 20
	// DefaultMaxSessions is how many sessions are kept at most.
	DefaultMaxSessions = 64
	// DefaultIdleExpiry is how long an unused session lives.
	DefaultIdleExpiry = 12 * time.Hour
	// DefaultMaxInFlight is how many requests to /mcp and /api/ run at once; one more is
	// answered 503.
	DefaultMaxInFlight = 32
	// DefaultMaxStreams is how many event streams (GET /api/events) are open at once; one more
	// is answered 503.
	DefaultMaxStreams = 8
	// MaxAgentLength is the longest Troy-Agent value.
	MaxAgentLength = 64

	maxHeaderBytes    = 32 << 10
	readHeaderTimeout = 10 * time.Second
	writeTimeout      = 120 * time.Second
	idleTimeout       = 120 * time.Second
	shutdownGrace     = 10 * time.Second

	failureBudget = 20
	failureWindow = time.Minute
)

// readTimeout is how long reading a whole request may take; a variable so that a test can see
// the event stream outlive it.
var readTimeout = 60 * time.Second

// Config is what New takes.
type Config struct {
	// Database is the database file the sessions work on. Required.
	Database string
	// Key is the owner key: at least MinKeyLength characters, printable ASCII, no spaces.
	Key string
	// Listen is the address Run listens on, such as ":8080". Ignored when Listener is set.
	Listen string
	// Listener is an already open listener (tests); Run serves on it and closes it.
	Listener net.Listener
	// Log is where the start line, the import line and one line per request go; nil is silent.
	Log io.Writer
	// MaxSessions is how many sessions are kept; 0 means DefaultMaxSessions.
	MaxSessions int
	// IdleExpiry is how long an unused session lives; 0 means DefaultIdleExpiry.
	IdleExpiry time.Duration
	// JanitorInterval is how often idle sessions are looked for; 0 means one minute.
	JanitorInterval time.Duration
	// MaxInFlight is how many requests to /mcp and /api/ run at once across the server; 0
	// means DefaultMaxInFlight. The event streams are counted apart (MaxStreams).
	MaxInFlight int
	// MaxStreams is how many event streams are open at once; 0 means DefaultMaxStreams.
	MaxStreams int
	// Stats is the usage summary of the app's API (GET /api/stats), as `troy stats --json`
	// prints it; nil answers 501.
	Stats func(days int) (value any, exists bool, err error)
	// Now is the clock for session expiry and the failure window; nil means time.Now.
	Now func() time.Time
}

// Server is `troy serve`.
type Server struct {
	config  Config
	digest  [sha256.Size]byte
	now     func() time.Time
	log     *lockedWriter
	limiter *limiter
	pool    *pool
	// slots is a semaphore: one value per request to /mcp or /api/ in flight.
	slots chan struct{}
	// streams is a semaphore: one value per open event stream.
	streams chan struct{}

	// The app's API and its store, opened at the first request for it (openAPI).
	apiLock  sync.Mutex
	api      *web.API
	apiStore *core.Store
	apiGone  bool
}

// New checks the configuration and returns a server. It opens nothing.
func New(config Config) (*Server, error) {
	if config.Database == "" {
		return nil, errors.New("no database is named")
	}
	if err := checkKey(config.Key); err != nil {
		return nil, err
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.MaxSessions <= 0 {
		config.MaxSessions = DefaultMaxSessions
	}
	if config.IdleExpiry <= 0 {
		config.IdleExpiry = DefaultIdleExpiry
	}
	if config.MaxInFlight <= 0 {
		config.MaxInFlight = DefaultMaxInFlight
	}
	if config.MaxStreams <= 0 {
		config.MaxStreams = DefaultMaxStreams
	}
	if config.JanitorInterval <= 0 {
		config.JanitorInterval = time.Minute
	}
	server := &Server{
		config:  config,
		digest:  sha256.Sum256([]byte(config.Key)),
		now:     config.Now,
		log:     &lockedWriter{to: config.Log},
		limiter: &limiter{now: config.Now},
		slots:   make(chan struct{}, config.MaxInFlight),
		streams: make(chan struct{}, config.MaxStreams),
	}
	server.pool = newPool(config.MaxSessions, config.IdleExpiry, config.Now, func() *mcp.Server {
		return mcp.NewServer(mcp.ServerOptions{DBPath: config.Database, Remote: true})
	})
	return server, nil
}

// checkKey refuses a key that is too short or that no HTTP header could carry. The message
// never contains the key.
func checkKey(key string) error {
	if len(key) < MinKeyLength {
		return fmt.Errorf("TROY_OWNER_KEY must be at least %d characters", MinKeyLength)
	}
	for index := 0; index < len(key); index++ {
		if key[index] <= ' ' || key[index] >= 0x7f {
			return errors.New("TROY_OWNER_KEY may only hold printable ASCII characters, without spaces")
		}
	}
	return nil
}

// Close ends every session and the app's API. The server must not be used afterwards.
func (s *Server) Close() {
	s.pool.closeAll()
	s.closeAPI()
}

// Handler is the HTTP handler: routes, owner key, limits and sessions.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.simple("ok\n", "text/plain; charset=utf-8"))
	mux.HandleFunc("/robots.txt", s.simple("User-agent: *\nDisallow: /\n", "text/plain; charset=utf-8"))
	mux.HandleFunc("/mcp", s.bounded(s.mcp))
	// The mux would redirect and answer for paths it cleans; everything else is a plain 404.
	return s.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case path == "/healthz", path == "/robots.txt", path == "/mcp":
			mux.ServeHTTP(w, r)
		case strings.HasPrefix(path, "/api/"):
			s.serveAPI(w, r)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

// bounded runs next only while fewer than MaxInFlight requests are in it; one more is
// answered 503 with Retry-After at once, before anything is read.
func (s *Server) bounded(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		default:
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		next(w, r)
	}
}

// wrap sets the headers every answer carries and writes the request log line.
func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		header := w.Header()
		header.Set("Cache-Control", "no-store")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		// One short line: method, path, status, duration. No headers, bodies, keys or session ids.
		s.log.printf("%s %s %d %s\n", clip(r.Method, 16), clip(strconv.Quote(r.URL.Path), 120), recorder.status,
			time.Since(started).Round(time.Millisecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = status, true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(data)
}

// Unwrap lets http.ResponseController reach the connection (flushing an event stream, its
// deadlines).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func clip(text string, limit int) string {
	if len(text) > limit {
		return text[:limit]
	}
	return text
}

// simple answers GET and HEAD with fixed text, for the paths that need no key and touch no
// database.
func (s *Server) simple(body, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", contentType)
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, body)
		}
	}
}

// authorized reports whether the request carries the owner key. Both sides are hashed first,
// so the comparison takes the same time whatever the key's length.
func (s *Server) authorized(r *http.Request) bool {
	token := ""
	if scheme, rest, found := strings.Cut(r.Header.Get("Authorization"), " "); found && strings.EqualFold(scheme, "Bearer") {
		token = strings.TrimSpace(rest)
	}
	digest := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(digest[:], s.digest[:]) == 1
}

// signedIn reports whether the request carries the owner key. When it does not, it has
// answered: 401, or 429 once the failure budget is spent.
func (s *Server) signedIn(w http.ResponseWriter, r *http.Request) bool {
	if s.authorized(r) {
		return true
	}
	if s.limiter.fail() {
		w.Header().Set("Retry-After", strconv.Itoa(s.limiter.retryAfter()))
		w.WriteHeader(http.StatusTooManyRequests)
		return false
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="troy"`)
	w.WriteHeader(http.StatusUnauthorized)
	return false
}

// mcp is /mcp: Origin, key, method, then the session.
func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	// An Origin means a web page is calling: none is meant to. Checked before the key, so that a
	// page cannot use up the failure budget of the owner's real clients (and DNS rebinding fails).
	if _, present := r.Header["Origin"]; present {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !s.signedIn(w, r) {
		return
	}
	switch r.Method {
	case http.MethodPost:
		s.post(w, r)
	case http.MethodDelete:
		s.delete(w, r)
	default:
		// GET included: the server opens no stream of its own.
		w.Header().Set("Allow", "POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request) {
	key, status := sessionKey(r, nil)
	if status != 0 && status != http.StatusNotFound {
		w.WriteHeader(status)
		return
	}
	if key == "" || !s.pool.end(key) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// message is the little of a JSON-RPC message that choosing a session needs.
type message struct {
	Method string `json:"method"`
	Params struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	} `json:"params"`
}

const (
	protocolVersionKey = "io.modelcontextprotocol/protocolVersion"
	clientInfoKey      = "io.modelcontextprotocol/clientInfo"
	maxClientName      = 64
)

func (s *Server) post(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	var place *mcp.Place
	if encoded := r.Header.Get("Troy-Place"); encoded != "" {
		decoded, err := mcp.DecodePlace(encoded)
		if err != nil {
			http.Error(w, "Troy-Place: "+err.Error(), http.StatusBadRequest)
			return
		}
		place = &decoded
	}
	agent := r.Header.Get("Troy-Agent")
	if !validAgent(agent) {
		http.Error(w, "Troy-Agent must be at most 64 characters from A-Z a-z 0-9 . _ / -", http.StatusBadRequest)
		return
	}
	request := r.Header.Get("Troy-Request")
	if _, present := r.Header["Troy-Request"]; present && !validRequest(request) {
		http.Error(w, "Troy-Request must be 1 to 20 digits", http.StatusBadRequest)
		return
	}
	var parsed message
	if text := bytes.TrimSpace(body); len(text) == 0 {
		http.Error(w, "empty body", http.StatusBadRequest)
		return
	} else if text[0] == '{' {
		// A message that does not parse names nothing; the session it ends up in answers it
		// with a JSON-RPC parse error.
		if json.Unmarshal(text, &parsed) != nil {
			parsed = message{}
		}
	}
	key, status := sessionKey(r, &parsed)
	if status != 0 {
		switch status {
		case http.StatusBadRequest:
			http.Error(w, "Troy-Session must be 16 to 128 characters from A-Z a-z 0-9 _ -", status)
		default:
			w.WriteHeader(status)
		}
		return
	}
	minted := ""
	if key == "" {
		// No session is named, and the message is not of the stateless revision. Only
		// `initialize` may start one, and the server then hands out its id (MCP spec). Anything
		// else gets 400, which tells a client that does not know better to start over.
		if parsed.Method != "initialize" {
			http.Error(w, "start with initialize", http.StatusBadRequest)
			return
		}
		minted = newSessionID()
		key = "m:" + minted
	}
	// Only `initialize` and a request of the stateless revision may start a session; any
	// other message for a Troy-Session that is not known (the server restarted, or the session
	// expired) answers 404, so that the bridge starts the session over with its `initialize`
	// instead of silently working in a session that never saw one. An Mcp-Session-Id must
	// already exist.
	_, stateless := parsed.Params.Meta[protocolVersionKey]
	start := minted != "" || strings.HasPrefix(key, "s:") ||
		(strings.HasPrefix(key, "t:") && (parsed.Method == "initialize" || stateless))
	// A session that ends between the lookup and the call is looked up once more.
	for attempt := 0; attempt < 2; attempt++ {
		entry := s.pool.get(key, start)
		if entry == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		given, result := entry.handle(place, agent, request, string(body))
		switch result {
		case sessionEnded:
			continue
		case tooManyAgents:
			http.Error(w, "this session has used too many different Troy-Agent values", http.StatusBadRequest)
			return
		}
		if minted != "" {
			w.Header().Set("Mcp-Session-Id", minted)
		}
		if !given.answered {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, given.reply)
		return
	}
	w.WriteHeader(http.StatusServiceUnavailable)
}

// sessionKey names the session a request is for: "t:<Troy-Session>", "m:<Mcp-Session-Id>" or
// "s:<client name>" (stateless revision), in that order of preference; "" when none is named.
// status is non-zero when the request must be refused: 400 for a Troy-Session of the wrong
// shape, 404 for an Mcp-Session-Id that cannot be one of ours. parsed is nil for DELETE.
func sessionKey(r *http.Request, parsed *message) (key string, status int) {
	if value := r.Header.Get("Troy-Session"); value != "" {
		if !validTroySession(value) {
			return "", http.StatusBadRequest
		}
		return "t:" + value, 0
	}
	if value := r.Header.Get("Mcp-Session-Id"); value != "" {
		if !validSessionID(value) {
			return "", http.StatusNotFound
		}
		return "m:" + value, 0
	}
	if parsed != nil {
		if _, stateless := parsed.Params.Meta[protocolVersionKey]; stateless {
			var info struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(parsed.Params.Meta[clientInfoKey], &info)
			name := info.Name
			if len(name) > maxClientName {
				name = name[:maxClientName]
			}
			return "s:" + name, 0
		}
	}
	return "", 0
}

// validAgent: a Troy-Agent value is empty or at most MaxAgentLength characters from
// A-Z a-z 0-9 . _ / -.
func validAgent(value string) bool {
	if len(value) > MaxAgentLength {
		return false
	}
	for index := 0; index < len(value); index++ {
		c := value[index]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '/' || c == '-') {
			return false
		}
	}
	return true
}

// validRequest: a Troy-Request value is 1 to 20 digits.
func validRequest(value string) bool {
	if len(value) == 0 || len(value) > 20 {
		return false
	}
	for index := 0; index < len(value); index++ {
		if value[index] < '0' || value[index] > '9' {
			return false
		}
	}
	return true
}

func validTroySession(value string) bool {
	if len(value) < 16 || len(value) > 128 {
		return false
	}
	for index := 0; index < len(value); index++ {
		c := value[index]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// Run imports a database waiting at <database>.import, serves until ctx ends, then stops taking
// requests and ends every session. It returns nil after a clean shutdown.
func (s *Server) Run(ctx context.Context) error {
	if err := s.importDatabase(); err != nil {
		if s.config.Listener != nil {
			s.config.Listener.Close()
		}
		return err
	}
	listener := s.config.Listener
	if listener == nil {
		var err error
		if listener, err = net.Listen("tcp", s.config.Listen); err != nil {
			return err
		}
	}
	httpServer := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          nil,
	}
	s.log.printf("troy serve: listening on %s, database %s, troy %s\n", listener.Addr(), s.config.Database, mcp.Version)

	stopJanitor := make(chan struct{})
	janitorDone := make(chan struct{})
	go func() {
		defer close(janitorDone)
		ticker := time.NewTicker(s.config.JanitorInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.pool.expire()
			case <-stopJanitor:
				return
			}
		}
	}()

	failed := make(chan error, 1)
	go func() { failed <- httpServer.Serve(listener) }()
	var result error
	select {
	case <-ctx.Done():
		// The event streams never end by themselves; Shutdown would wait for them.
		s.endStreams()
		grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		if err := httpServer.Shutdown(grace); err != nil {
			_ = httpServer.Close()
		}
		cancel()
		<-failed
	case err := <-failed:
		if !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	}
	close(stopJanitor)
	<-janitorDone
	s.pool.closeAll()
	s.closeAPI()
	s.log.printf("troy serve: stopped\n")
	return result
}

// lockedWriter serializes the log lines of concurrent requests.
type lockedWriter struct {
	lock sync.Mutex
	to   io.Writer
}

func (w *lockedWriter) printf(format string, arguments ...any) {
	if w.to == nil {
		return
	}
	w.lock.Lock()
	defer w.lock.Unlock()
	_, _ = fmt.Fprintf(w.to, format, arguments...)
}

// limiter is the budget of failed key attempts. It is one budget for all callers (the
// platform's proxy hides the caller's address) and a fixed window: the first failure opens a
// minute, and once 20 failures are in it every request without the right key is refused with
// 429 until the minute is over, then the count starts again. A request with the right key never
// reaches it.
type limiter struct {
	lock     sync.Mutex
	now      func() time.Time
	opened   time.Time
	failures int
}

// fail counts one failed attempt, and reports whether the budget was already used up (the
// attempt is then refused without counting).
func (l *limiter) fail() (exhausted bool) {
	l.lock.Lock()
	defer l.lock.Unlock()
	now := l.now()
	if l.failures == 0 || now.Sub(l.opened) >= failureWindow || now.Before(l.opened) {
		l.opened, l.failures = now, 0
	}
	if l.failures >= failureBudget {
		return true
	}
	l.failures++
	return false
}

// retryAfter is the seconds left of the window, at least 1.
func (l *limiter) retryAfter() int {
	l.lock.Lock()
	defer l.lock.Unlock()
	left := failureWindow - l.now().Sub(l.opened)
	return max(1, int((left+time.Second-1)/time.Second))
}
