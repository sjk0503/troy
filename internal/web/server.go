package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// server holds what the handlers share. Everything a request must pass before it reaches an
// endpoint is in ServeHTTP and serveAPI, in the order it is checked.
type server struct {
	store   *core.Store
	version string
	deps    Deps
	// What the routes are for (see addRoutes).
	mode mode
	// The Troy server the data endpoints are forwarded to in remote mode; nil otherwise, and
	// store is nil when it is set.
	upstream Upstream
	// Ends the forwarded event streams when the server stops (begin, end).
	stopping context.Context
	stop     func()
	// The requests this server answers now (App).
	users sync.WaitGroup
	// How long a forwarded read keeps trying a server that is not ready.
	patience time.Duration
	// The app's files.
	assets fs.FS
	// The secret of this run. It is kept in the state file (readable by its owner only) and
	// proves a request comes from the command line of the same account (Authorization:
	// Bearer). It is never in an address or a command line.
	token string
	// Sign-in codes and the sessions of the browsers signed in. Shared with the server that
	// takes over when the app switches between the database and a Troy server, so that no
	// browser has to sign in again.
	signIns *signIns
	// The database file as an absolute path, or ":memory:".
	dbPath string
	// The clock `stale` is measured with.
	now func() time.Time

	hub       *hub
	keepAlive time.Duration
	activity  *activity
	routes    []route

	// Seeding the example project changes who the store writes as while it runs, so it runs
	// alone: every other endpoint that uses the store holds this for reading.
	gate sync.RWMutex
}

// MARK: The checks every request passes

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.activity.begin()
	defer s.activity.end()

	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("X-Frame-Options", "DENY")
	// Nothing here may be kept: the API answers hold the person's data, and the app's files
	// change with the binary.
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Security-Policy", lockedPolicy)

	defer func() {
		if failed := recover(); failed != nil {
			if failed == http.ErrAbortHandler {
				panic(failed)
			}
			// Nothing was sent yet in the usual case; if something was, this is ignored.
			writeError(w, http.StatusInternalServerError, kindDatabase, fmt.Sprintf("Troy ran into a problem it did not expect: %v", failed))
		}
	}()

	// Only this machine, under its own name. A page of another site that points its own name
	// at 127.0.0.1 (DNS rebinding) arrives with that name in Host and stops here.
	if !isLoopbackHost(r.Host) {
		writeError(w, http.StatusForbidden, kindForbidden, "Troy answers only under 127.0.0.1 or localhost.")
		return
	}
	// A preflight is a browser asking on behalf of a page of another origin. The answer is no,
	// and it carries no CORS header, so the browser never sends the request itself.
	if r.Method == http.MethodOptions {
		writeError(w, http.StatusForbidden, kindForbidden, "Troy does not take requests from other origins.")
		return
	}

	path := r.URL.Path
	if path == "/api" || strings.HasPrefix(path, "/api/") {
		s.serveAPI(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusNotFound, kindNotFound, "No such endpoint: "+r.Method+" "+path+".")
		return
	}
	if path == "/" && r.URL.Query().Has("t") {
		s.signIn(w, r)
		return
	}
	s.serveStatic(w, r)
}

// isLoopbackHost reports whether a Host header names this machine: 127.0.0.1, localhost or
// [::1], with any port or none. Any port, so a forwarded port still works.
func isLoopbackHost(hostport string) bool {
	host := hostport
	if name, _, err := net.SplitHostPort(hostport); err == nil {
		host = name
	} else if strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]") {
		host = hostport[1 : len(hostport)-1]
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func isWrite(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

// serveAPI is the way into every endpoint under /api/.
func (s *server) serveAPI(w http.ResponseWriter, r *http.Request) {
	// A browser says where a request comes from. One made by a page of another origin, be it
	// another site or another port of this machine, is refused whatever it asks for. A browser
	// that says nothing (and curl) is judged by its Authorization header alone.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		writeError(w, http.StatusForbidden, kindForbidden, "Troy takes requests from its own app only.")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		writeError(w, http.StatusForbidden, kindForbidden, "Troy takes requests from its own app only.")
		return
	}
	if !s.signedIn(r) {
		writeError(w, http.StatusUnauthorized, kindUnauthorized, `This page is not signed in. Run "troy ui" to open Troy again.`)
		return
	}
	// A header a plain form or link cannot set: a page of another origin would need a
	// preflight to send it, and preflights are refused.
	if isWrite(r.Method) && r.Header.Get("X-Troy") != "1" {
		writeError(w, http.StatusForbidden, kindForbidden, "Writes need the header X-Troy: 1.")
		return
	}

	endpoint, args := s.match(r.Method, r.URL.Path)
	if endpoint == nil {
		writeError(w, http.StatusNotFound, kindNotFound, "No such endpoint: "+r.Method+" "+r.URL.Path+".")
		return
	}
	if endpoint.forward {
		s.forward(w, r, endpoint, args)
		return
	}
	if endpoint.stream != nil {
		endpoint.stream(w, r)
		return
	}
	result, err := s.guarded(endpoint, &call{server: s, writer: w, request: r, args: args, shapes: shapes{now: s.now(), holder: s.deps.Holder}})
	if err != nil {
		writeFailure(w, err)
		return
	}
	result.write(w, r)
}

// guarded runs an endpoint with the gate its route asks for. The store is used with the gate
// held and the answer is written without it, so a browser that reads slowly keeps nobody waiting.
func (s *server) guarded(endpoint *route, c *call) (answer, error) {
	switch endpoint.gate {
	case gateShared:
		s.gate.RLock()
		defer s.gate.RUnlock()
	case gateAlone:
		s.gate.Lock()
		defer s.gate.Unlock()
	}
	return endpoint.handle(c)
}

// MARK: Sign-in

// signIns are the sign-in codes (each signs one browser in, once, before it expires) and the
// sessions of the browsers signed in, each a secret of its own. A session secret lives in
// memory only: it is never written to the state file, a log line or an error message.
type signIns struct {
	lock     sync.Mutex
	codes    map[string]time.Time
	sessions map[string]bool
}

// newToken makes the secret of one run: 32 random bytes as text.
func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// sameToken compares in constant time. Both sides are hashed first, so the comparison takes
// the same time whatever was sent, its length included.
func sameToken(given, token string) bool {
	a, b := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// signInCodeLife is how long a sign-in code may wait for its browser. A second `troy ui`
// asks the running server for a fresh one.
const signInCodeLife = 10 * time.Minute

// newSignInCode makes a code that signs one browser in, once, within signInCodeLife. It is
// what the address `troy ui` prints and opens carries: an address ends up in a browser's
// command line and history, so what it carries is worthless once used.
func (s *server) newSignInCode() (string, error) {
	code, err := newToken()
	if err != nil {
		return "", err
	}
	book := s.signIns
	book.lock.Lock()
	defer book.lock.Unlock()
	now := s.now()
	for old, expires := range book.codes {
		if !now.Before(expires) {
			delete(book.codes, old)
		}
	}
	if book.codes == nil {
		book.codes = map[string]time.Time{}
	}
	book.codes[code] = now.Add(signInCodeLife)
	return code, nil
}

// takeSignInCode reports whether code is a sign-in code that is still good, and uses it up.
func (s *server) takeSignInCode(code string) bool {
	book := s.signIns
	book.lock.Lock()
	defer book.lock.Unlock()
	now := s.now()
	found := ""
	for known, expires := range book.codes {
		// No early return: every code is compared.
		if sameToken(code, known) && now.Before(expires) {
			found = known
		}
	}
	if found == "" {
		return false
	}
	delete(book.codes, found)
	return true
}

// newSession makes the secret of one signed-in browser. The app keeps it in localStorage
// and sends it as Authorization: Bearer; it is never a cookie, because a browser sends the
// cookies of 127.0.0.1 to every server on that address, whatever its port.
func (s *server) newSession() (string, error) {
	session, err := newToken()
	if err != nil {
		return "", err
	}
	book := s.signIns
	book.lock.Lock()
	defer book.lock.Unlock()
	if book.sessions == nil {
		book.sessions = map[string]bool{}
	}
	book.sessions[session] = true
	return session, nil
}

// knownSession reports whether value is the secret of a signed-in browser.
func (s *server) knownSession(value string) bool {
	book := s.signIns
	book.lock.Lock()
	defer book.lock.Unlock()
	known := false
	for session := range book.sessions {
		// No early return: every session is compared.
		if sameToken(value, session) {
			known = true
		}
	}
	return known
}

// bearer is the secret an Authorization: Bearer header carries, or "".
func bearer(r *http.Request) string {
	value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// fromCommandLine reports whether the request carries the secret of the run: it comes from
// the command line of the account that started the server.
func (s *server) fromCommandLine(r *http.Request) bool {
	given := bearer(r)
	return given != "" && sameToken(given, s.token)
}

// signedIn reports whether the request comes from a signed-in browser (its session secret as
// Authorization: Bearer) or from the command line (the secret of the run as Authorization:
// Bearer). Nothing else signs a request in: a cookie is not looked at.
func (s *server) signedIn(r *http.Request) bool {
	given := bearer(r)
	if given == "" {
		return false
	}
	return sameToken(given, s.token) || s.knownSession(given)
}

// signIn answers GET /?t=<code>. A sign-in code that is still good is used up, and the
// browser is sent on to /#s=<session>: a secret of its own, in the fragment, which a browser
// never sends to any server. The app takes it out of the address before anything else reads
// the address, and keeps it in localStorage once a request made with it has been accepted.
// With a wrong, used or expired code (or with HEAD, which must not use a code up) the
// browser is sent on to / without a secret: the app loads, finds it is not signed in and
// says how to open Troy again. Either way the code does not stay in the address bar.
//
// The address may also say where the app opens: &go=<route>, a route of the app's router
// such as #/p/3/now?r=42 (the menu of `troy app` opens a record so). The route follows the
// secret as &to=<route, escaped>, or comes alone after a code that did not sign in. A route
// that is not one (see validRoute) is dropped, and the app opens at its start.
func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	route := r.URL.Query().Get("go")
	if !validRoute(route) {
		route = ""
	}
	location := "/" + route
	if r.Method == http.MethodGet && s.takeSignInCode(r.URL.Query().Get("t")) {
		if session, err := s.newSession(); err == nil {
			location = "/#s=" + session
			if route != "" {
				location += "&to=" + url.QueryEscape(route)
			}
		}
	}
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

// maxRouteLength is the longest route a sign-in address may carry.
const maxRouteLength = 300

// validRoute reports whether text is a route the app may open after a sign-in: #/ and then
// letters, digits and / ? = & , . _ - + %, as the routes of assets/js/router.js are written.
// session.js checks the same before it puts the route in the address bar.
func validRoute(text string) bool {
	if len(text) > maxRouteLength || !strings.HasPrefix(text, "#/") {
		return false
	}
	for index := 2; index < len(text); index++ {
		character := text[index]
		switch {
		case character >= '0' && character <= '9', character >= 'a' && character <= 'z',
			character >= 'A' && character <= 'Z', strings.IndexByte("/?=&,._-+%", character) >= 0:
		default:
			return false
		}
	}
	return true
}

// POST /api/sign-in-code: a fresh sign-in code, for a second `troy ui` that opens the app of
// the server that is running. Only the command line may ask (the secret of the run).
func (c *call) signInCode() (answer, error) {
	if !c.server.fromCommandLine(c.request) {
		return answer{}, &apiError{status: http.StatusForbidden, kind: kindForbidden, message: "Only the troy command line may ask for a sign-in code."}
	}
	code, err := c.server.newSignInCode()
	if err != nil {
		return answer{}, core.NewError(core.ErrorDatabase, "Cannot make a sign-in code: "+err.Error())
	}
	return jsonAnswer(map[string]string{"code": code})
}

// MARK: Routes

type gateMode int

const (
	// The endpoint does not use the store, or takes the gate itself.
	gateNone gateMode = iota
	gateShared
	gateAlone
)

type route struct {
	method string
	// The path after /api/, split at the slashes. "{}" stands for one value.
	parts  []string
	gate   gateMode
	handle func(c *call) (answer, error)
	// For the event stream, which writes for as long as it lives.
	stream func(w http.ResponseWriter, r *http.Request)
	// In remote mode: the endpoint is answered by the server, to which the request is
	// forwarded (forward.go). The endpoints about this machine (addMachine) never are.
	forward bool
}

// call is one request on its way through an endpoint.
type call struct {
	server *server
	// Only for limiting how much of the body is read: an endpoint never writes to it.
	writer  http.ResponseWriter
	request *http.Request
	// The values of the route's "{}" parts, in order.
	args   []string
	shapes shapes
}

// add is an endpoint of the data: answered from the store, forwarded to the server in remote
// mode, and one of troy serve's.
func (s *server) add(method, pattern string, gate gateMode, handle func(c *call) (answer, error)) {
	s.routes = append(s.routes, route{method: method, parts: strings.Split(pattern, "/"), gate: gate, handle: handle, forward: s.mode == modeForward})
}

// addMachine is an endpoint about this machine (its AI clients, the sign-in of its browsers):
// answered here in every mode, remote mode too, and not one of troy serve's.
func (s *server) addMachine(method, pattern string, gate gateMode, handle func(c *call) (answer, error)) {
	if s.mode == modeServer {
		return
	}
	s.routes = append(s.routes, route{method: method, parts: strings.Split(pattern, "/"), gate: gate, handle: handle})
}

// match finds the route of a request. HEAD is answered by the GET route.
func (s *server) match(method, path string) (*route, []string) {
	if method == http.MethodHead {
		method = http.MethodGet
	}
	rest, ok := strings.CutPrefix(path, "/api/")
	if !ok {
		return nil, nil
	}
	parts := strings.Split(rest, "/")
	for index := range s.routes {
		candidate := &s.routes[index]
		if candidate.method != method || len(candidate.parts) != len(parts) {
			continue
		}
		var args []string
		matched := true
		for position, part := range candidate.parts {
			switch {
			case part == "{}" && parts[position] != "":
				args = append(args, parts[position])
			case part != parts[position]:
				matched = false
			}
			if !matched {
				break
			}
		}
		if matched {
			return candidate, args
		}
	}
	return nil, nil
}

// id reads the route value at index as the number of a project, record or link. One that is
// not a number names nothing that exists.
func (c *call) id(index int, what string) (int64, error) {
	value, ok := parseNumber(c.args[index])
	if !ok {
		return 0, notFound("No %s %q.", what, c.args[index])
	}
	return value, nil
}

// MARK: Answers

// answer is what an endpoint gives back once the store has been used.
type answer struct {
	status int
	// Written as JSON, unless send is set.
	value any
	// Writes the whole answer itself (a download).
	send func(w http.ResponseWriter, r *http.Request)
}

// jsonAnswer is the usual answer: the value as JSON.
func jsonAnswer(value any) (answer, error) { return answer{status: http.StatusOK, value: value}, nil }

func noContent() (answer, error) { return answer{status: http.StatusNoContent}, nil }

func (a answer) write(w http.ResponseWriter, r *http.Request) {
	switch {
	case a.send != nil:
		a.send(w, r)
	case a.status == http.StatusNoContent:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, a.status, a.value)
	}
}

// MARK: Idle time

// activity knows whether anything is using the server: a request being answered, which
// includes every open event stream, and when the last one ended.
type activity struct {
	lock     sync.Mutex
	inFlight int
	served   int
	last     time.Time
}

func newActivity() *activity { return &activity{last: time.Now()} }

func (a *activity) begin() {
	a.lock.Lock()
	a.inFlight++
	a.lock.Unlock()
}

func (a *activity) end() {
	a.lock.Lock()
	a.inFlight--
	a.served++
	a.last = time.Now()
	a.lock.Unlock()
}

// idleFor is how long nothing has used the server; 0 while something does. served is how many
// requests have been answered so far.
func (a *activity) idleFor() (idle time.Duration, served int) {
	a.lock.Lock()
	defer a.lock.Unlock()
	if a.inFlight > 0 {
		return 0, a.served
	}
	return time.Since(a.last), a.served
}
