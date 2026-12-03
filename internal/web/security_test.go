package web

import (
	"bufio"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// One test for every rule that keeps the person's data on their machine and in their hands.

func TestHostHeaderMustNameALoopbackHost(t *testing.T) {
	h := newHarness(t)
	port := strconv.Itoa(h.port)
	for _, host := range []string{
		"127.0.0.1:" + port, "localhost:" + port,
		// A forwarded port: the browser names the port it knows, not the one Troy listens on.
		"localhost:8080", "127.0.0.1:1", "[::1]:8080",
		// No port at all, as on a forward to port 80.
		"127.0.0.1", "localhost", "[::1]", "LOCALHOST:" + port,
	} {
		if got := h.get("/api/meta", withHost(host)); got.status != http.StatusOK {
			t.Errorf("Host %q: status %d, want 200: %s", host, got.status, got.body)
		}
		if got := h.get("/", withHost(host)); got.status != http.StatusOK {
			t.Errorf("Host %q: the app is not served: status %d", host, got.status)
		}
	}
	for _, host := range []string{
		// What DNS rebinding looks like: the attacker's name, pointed at this machine.
		"evil.example:" + port, "evil.example",
		"127.0.0.1.evil.example:" + port, "localhost.evil.example", "notlocalhost:" + port,
		// Other addresses of this machine, and other loopback addresses.
		"192.168.1.5:" + port, "0.0.0.0:" + port, "127.0.0.2:" + port, "[::]:" + port,
		"localhost.:" + port, "127.1:" + port,
	} {
		for _, path := range []string{"/api/meta", "/", "/js/main.js", "/?t=" + h.code()} {
			got := h.get(path, withHost(host))
			got.wantError(http.StatusForbidden, kindForbidden)
			if got.header.Get("Set-Cookie") != "" {
				t.Errorf("Host %q: %s set a cookie", host, path)
			}
		}
		h.post("/api/projects", map[string]any{"name": "Rebound"}, withHost(host)).wantError(http.StatusForbidden, kindForbidden)
	}
	if projects, _ := h.store.Projects(true); len(projects) != 0 {
		t.Errorf("a refused request created %d projects", len(projects))
	}
}

func TestRequestWithoutHostIsRefused(t *testing.T) {
	h := newHarness(t)
	connection, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(h.port))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	// HTTP/1.0 may leave Host out. (For HTTP/1.1 the standard library answers 400 itself.)
	if _, err := connection.Write([]byte("GET /api/meta HTTP/1.0\r\nAuthorization: " + h.authorization() + "\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Errorf("no Host header: status %d, want 403", response.StatusCode)
	}
}

func TestEveryAPIRequestNeedsTheBearerHeader(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	session := h.session
	signedOut := without("Authorization")
	bearer := func(value string) func(*http.Request) {
		return func(request *http.Request) { request.Header.Set("Authorization", "Bearer "+value) }
	}
	header := func(value string) func(*http.Request) {
		return func(request *http.Request) { request.Header.Set("Authorization", value) }
	}
	// A cookie signs nothing in any more, whatever it carries: a browser sends the cookies of
	// 127.0.0.1 to every server on that address, so another local server would receive it.
	cookie := func(name, value string) func(*http.Request) {
		return func(request *http.Request) {
			request.Header.Del("Authorization")
			request.AddCookie(&http.Cookie{Name: name, Value: value})
		}
	}
	unused := h.code()
	attempts := map[string]func(*http.Request){
		"no header":                   signedOut,
		"a wrong secret":              bearer(strings.Repeat("0", len(session))),
		"the secret cut short":        bearer(session[:len(session)-1]),
		"the secret with more":        bearer(session + "0"),
		"the secret in upper case":    bearer(strings.ToUpper(session)),
		"an empty bearer":             bearer(""),
		"another scheme":              header("Basic " + session),
		"the scheme in lower case":    header("bearer " + session),
		"the secret alone":            header(session),
		"a sign-in code as bearer":    bearer(unused),
		"the session as cookie":       cookie("troy_session_"+strconv.Itoa(h.port), session),
		"the session as plain cookie": cookie("troy_session", session),
		"the run's secret as cookie":  cookie("troy_session_"+strconv.Itoa(h.port), h.server.token),
		"the session in the query": func(request *http.Request) {
			request.Header.Del("Authorization")
			request.URL.RawQuery = "s=" + session
		},
		"the session as X-Troy-Session": func(request *http.Request) {
			request.Header.Del("Authorization")
			request.Header.Set("X-Troy-Session", session)
		},
	}
	for name, attempt := range attempts {
		for _, path := range []string{
			"/api/meta", "/api/now", "/api/events", "/api/projects", "/api/records", "/api/graph",
			"/api/backup", "/api/export", "/api/no-such-endpoint", "/api",
			idPath("/api/projects/", project.ID, "/overview"), idPath("/api/projects/", project.ID, "/export"),
		} {
			message := h.get(path, attempt).wantError(http.StatusUnauthorized, kindUnauthorized)
			if !strings.Contains(message, "troy ui") {
				t.Errorf("%s, %s: the message should say how to open Troy again, got %q", name, path, message)
			}
			if strings.Contains(message, session) || strings.Contains(message, h.server.token) {
				t.Errorf("%s, %s: the message carries a secret: %q", name, path, message)
			}
		}
		h.post("/api/projects", map[string]any{"name": "Sneaked in"}, attempt).wantError(http.StatusUnauthorized, kindUnauthorized)
		h.post("/api/demo", map[string]any{"language": "en"}, attempt).wantError(http.StatusUnauthorized, kindUnauthorized)
		h.delete(idPath("/api/projects/", project.ID), attempt).wantError(http.StatusUnauthorized, kindUnauthorized)
	}
	if projects, _ := h.store.Projects(true); len(projects) != 1 {
		t.Errorf("requests that were not signed in changed the projects: %d, want 1", len(projects))
	}
	// The browser's session and the command line's secret of the run, both as the header; the
	// header wins whatever cookies come along.
	h.get("/api/meta", bearer(session)).ok()
	h.get("/api/meta", bearer(h.server.token)).ok()
	h.get("/api/meta", func(request *http.Request) {
		request.Header.Set("Cookie", "theme=dark; troy_session_"+strconv.Itoa(h.port)+"=wrong; other=1")
	}).ok()
	// The app's files need nothing: they hold no data.
	for _, path := range []string{"/", "/index.html", "/js/main.js", "/css/app.css", "/favicon.svg"} {
		if got := h.get(path, signedOut); got.status != http.StatusOK {
			t.Errorf("%s without the header: status %d, want 200 (the files hold no data)", path, got.status)
		}
	}
}

func TestTokensAreComparedWhole(t *testing.T) {
	token := "0123456789abcdef"
	if !sameToken(token, token) {
		t.Error("a token equals itself")
	}
	for _, other := range []string{"", "0", "0123456789abcdeF", "0123456789abcde", "0123456789abcdef0", "x123456789abcdef"} {
		if sameToken(other, token) {
			t.Errorf("%q is not the token", other)
		}
	}
	if sameToken("", "") != true {
		t.Error("two empty texts are equal; the server never has an empty token")
	}
	first, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	second, _ := newToken()
	if len(first) != 64 || first == second || !isToken(first) {
		t.Errorf("a token is 32 random bytes as hex, got %q and %q", first, second)
	}
}

func TestSignInHandsTheBrowserASecretInTheFragment(t *testing.T) {
	h := newHarness(t)
	signIn := func(path string) reply {
		t.Helper()
		got := h.get(path, without("Authorization"))
		if got.status != http.StatusFound {
			t.Fatalf("GET %s: status %d, want 302", path, got.status)
		}
		if raw := got.header.Values("Set-Cookie"); len(raw) != 0 {
			t.Errorf("GET %s set a cookie: %q", path, raw)
		}
		if got.header.Get("Cache-Control") != "no-store" {
			t.Errorf("the redirect must not be stored, got Cache-Control %q", got.header.Get("Cache-Control"))
		}
		return got
	}
	code := h.code()
	got := signIn("/?t=" + code)
	// The secret is in the fragment, which a browser never sends to any server; it is one of
	// its own, neither the code nor the secret of the run.
	session, ok := sessionIn(got.header.Get("Location"))
	if !ok || len(session) != 64 || session == code || session == h.server.token || session == h.session {
		t.Fatalf("sign-in sent the browser to %q, want /#s=<a session secret of its own>", got.header.Get("Location"))
	}
	h.get("/api/meta", withHeader("Authorization", "Bearer "+session)).ok()
	// The code is used up.
	if again := signIn("/?t=" + code); again.header.Get("Location") != "/" {
		t.Errorf("a used code signed in again: %q", again.header.Get("Location"))
	}
	// A code that has waited too long signs nobody in, and one just in time does.
	late := h.code()
	onTime := h.code()
	h.clock.advance(signInCodeLife - time.Second)
	if _, ok := sessionIn(signIn("/?t=" + onTime).header.Get("Location")); !ok {
		t.Error("a code within its life did not sign in")
	}
	h.clock.advance(time.Second)
	if expired := signIn("/?t=" + late); expired.header.Get("Location") != "/" {
		t.Errorf("an expired code signed in: %q", expired.header.Get("Location"))
	}

	fresh := h.code()
	for name, path := range map[string]string{
		"a wrong code":          "/?t=" + strings.Repeat("f", 64),
		"an empty code":         "/?t=",
		"a code and more":       "/?t=" + fresh + "x",
		"the code cut short":    "/?t=" + fresh[:len(fresh)-1],
		"the secret of the run": "/?t=" + h.server.token,
		"a session secret":      "/?t=" + session,
	} {
		if got := signIn(path); got.header.Get("Location") != "/" {
			t.Errorf("%s: sent to %q, want / without a secret", name, got.header.Get("Location"))
		}
	}
	// Only GET signs in.
	if got := h.request(http.MethodHead, "/?t="+fresh, nil, without("Authorization")); got.status != http.StatusFound || got.header.Get("Location") != "/" {
		t.Errorf("HEAD: status %d to %q, want 302 to / without a secret", got.status, got.header.Get("Location"))
	}
	h.post("/?t="+fresh, nil, without("Authorization")).wantError(http.StatusNotFound, kindNotFound)
	// Neither used the code up.
	if _, ok := sessionIn(signIn("/?t=" + fresh).header.Get("Location")); !ok {
		t.Errorf("the code no longer signs in after a HEAD and a POST")
	}
	// Only the command line gets a fresh code, with the secret of the run: not a browser's
	// session, and not without a header.
	h.post("/api/sign-in-code", nil).wantError(http.StatusForbidden, kindForbidden)
	h.post("/api/sign-in-code", nil, without("Authorization")).wantError(http.StatusUnauthorized, kindUnauthorized)
	issued := h.post("/api/sign-in-code", nil, withHeader("Authorization", "Bearer "+h.server.token)).ok().object()
	if code, _ := issued["code"].(string); !isToken(code) {
		t.Errorf("sign-in code answer %v", issued)
	} else if _, ok := sessionIn(signIn("/?t=" + code).header.Get("Location")); !ok {
		t.Errorf("the issued code does not sign in")
	}
}

func TestBrowserSignsInOnceAndStaysSignedIn(t *testing.T) {
	h := newHarness(t)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar}

	// Before sign-in the app loads and the API says 401.
	response, err := browser.Get(h.base + "/api/now")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("before sign-in: status %d, want 401", response.StatusCode)
	}

	// The address `troy ui` opens: the redirect leads to the app, without the code, with the
	// browser's secret in the fragment and nothing in the cookie jar.
	response, err = browser.Get(signInAddress(h.port, h.code()))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	final := response.Request.URL
	if response.StatusCode != http.StatusOK || final.Path != "/" || final.RawQuery != "" || !strings.HasPrefix(final.Fragment, "s=") {
		t.Fatalf("after sign-in the browser is at %s with status %d, want the app at /#s=<session>", final, response.StatusCode)
	}
	if !strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") {
		t.Errorf("the app is HTML, got %q", response.Header.Get("Content-Type"))
	}
	if cookies := jar.Cookies(final); len(cookies) != 0 {
		t.Errorf("signing in left cookies: %v", cookies)
	}
	// What the app does with the fragment: every request carries it as the header.
	session := strings.TrimPrefix(final.Fragment, "s=")
	for range 2 {
		request, _ := http.NewRequest(http.MethodGet, h.base+"/api/now", nil)
		request.Header.Set("Authorization", "Bearer "+session)
		response, err = browser.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Errorf("after sign-in: status %d, want 200", response.StatusCode)
		}
	}
	// The same browser without the header (a page of another origin, which cannot read
	// the app's localStorage) is not signed in.
	response, err = browser.Get(h.base + "/api/now")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the header: status %d, want 401", response.StatusCode)
	}
}

func TestWritesNeedTheTroyHeader(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	record := h.save(h.store, core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Add the export"})

	type write struct {
		method, path string
		body         any
	}
	writes := []write{
		{http.MethodPost, "/api/projects", map[string]any{"name": "Second"}},
		{http.MethodPatch, idPath("/api/projects/", project.ID), map[string]any{"name": "Renamed"}},
		{http.MethodDelete, idPath("/api/projects/", project.ID), nil},
		{http.MethodPost, "/api/records", map[string]any{"projectId": project.ID, "kind": "note", "title": "A note"}},
		{http.MethodPatch, idPath("/api/records/", record.ID), map[string]any{"status": "done"}},
		{http.MethodDelete, idPath("/api/records/", record.ID), nil},
		{http.MethodPost, "/api/links", map[string]any{"from": record.ID, "to": record.ID, "relation": "relates_to"}},
		{http.MethodDelete, "/api/links/1", nil},
		{http.MethodPost, "/api/demo", map[string]any{"language": "en"}},
		{http.MethodPost, "/api/clients/claude-code/connect", nil},
		{http.MethodPost, "/api/clients/claude-code/disconnect", nil},
		{http.MethodPut, idPath("/api/records/", record.ID), map[string]any{"title": "Replaced"}},
	}
	for _, attempt := range []func(*http.Request){
		without("X-Troy"), withHeader("X-Troy", "0"), withHeader("X-Troy", "true"), withHeader("X-Troy", ""), withHeader("X-Troy", "11"),
	} {
		for _, write := range writes {
			message := h.request(write.method, write.path, write.body, attempt).wantError(http.StatusForbidden, kindForbidden)
			if !strings.Contains(message, "X-Troy") {
				t.Errorf("%s %s: the message should name the header, got %q", write.method, write.path, message)
			}
		}
	}
	projects, _ := h.store.Projects(true)
	after, err := h.store.Record(record.ID)
	if len(projects) != 1 || projects[0].Project.Name != "Shop" || err != nil || after.Status != core.StatusOpen {
		t.Errorf("a write without the header changed something: projects %v, record %v %v", projects, after.Status, err)
	}

	// Reads do not need it: an event stream or a download cannot send it.
	h.get("/api/now", without("X-Troy")).ok()
	// With it the same write goes through.
	h.patch(idPath("/api/records/", record.ID), map[string]any{"status": "done"}).ok()
}

func TestRequestsOfAnotherOriginAreRefused(t *testing.T) {
	h := newHarness(t)
	port := strconv.Itoa(h.port)
	own := "http://127.0.0.1:" + port
	body := map[string]any{"name": "From elsewhere"}

	for _, origin := range []string{
		"http://evil.example", "https://evil.example", "null",
		"http://127.0.0.1:" + strconv.Itoa(h.port+1), // another server on this machine
		"https://127.0.0.1:" + port,                  // another scheme
		"http://localhost:" + port,                   // another name than the one in Host
		"http://127.0.0.1",                           // no port
		own + "/", "HTTP://127.0.0.1:" + port, own + ".evil.example",
	} {
		h.post("/api/projects", body, withHeader("Origin", origin)).wantError(http.StatusForbidden, kindForbidden)
		// A read is refused too: it would not be readable there, but it need not be answered.
		h.get("/api/now", withHeader("Origin", origin)).wantError(http.StatusForbidden, kindForbidden)
		h.get("/api/backup", withHeader("Origin", origin)).wantError(http.StatusForbidden, kindForbidden)
	}
	// What a browser itself says about where a request comes from.
	for _, site := range []string{"cross-site", "same-site", "anything-else"} {
		h.post("/api/projects", body, withHeader("Sec-Fetch-Site", site)).wantError(http.StatusForbidden, kindForbidden)
		h.get("/api/now", withHeader("Sec-Fetch-Site", site)).wantError(http.StatusForbidden, kindForbidden)
		h.get("/api/events", withHeader("Sec-Fetch-Site", site)).wantError(http.StatusForbidden, kindForbidden)
	}
	if projects, _ := h.store.Projects(true); len(projects) != 0 {
		t.Fatalf("a request of another origin created %d projects", len(projects))
	}

	// The app's own requests: its origin is the address in Host, whichever name that is.
	h.post("/api/projects", map[string]any{"name": "One"}, withHeader("Origin", own)).ok()
	h.post("/api/projects", map[string]any{"name": "Two"}, withHost("localhost:"+port), withHeader("Origin", "http://localhost:"+port)).ok()
	h.post("/api/projects", map[string]any{"name": "Three"}, withHost("localhost:8080"), withHeader("Origin", "http://localhost:8080")).ok()
	h.post("/api/projects", map[string]any{"name": "Four"}, withHeader("Sec-Fetch-Site", "same-origin"), withHeader("Origin", own)).ok()
	// The person typing an address, and a client that is no browser.
	h.get("/api/now", withHeader("Sec-Fetch-Site", "none")).ok()
	h.get("/api/now").ok()
}

func TestPreflightIsRefusedWithoutCORSHeaders(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/api/records", "/api/projects/1", "/api/meta", "/", "/js/main.js", "/api/nothing"} {
		for _, signedIn := range []bool{true, false} {
			edits := []func(*http.Request){
				withHeader("Origin", "http://evil.example"),
				withHeader("Access-Control-Request-Method", "POST"),
				withHeader("Access-Control-Request-Headers", "x-troy, content-type"),
			}
			if !signedIn {
				edits = append(edits, without("Cookie"))
			}
			got := h.request(http.MethodOptions, path, nil, edits...)
			got.wantError(http.StatusForbidden, kindForbidden)
			for name := range got.header {
				if strings.HasPrefix(strings.ToLower(name), "access-control-") {
					t.Errorf("OPTIONS %s: the answer carries %s", path, name)
				}
			}
			if got.header.Get("Allow") != "" {
				t.Errorf("OPTIONS %s: the answer lists methods: %q", path, got.header.Get("Allow"))
			}
		}
	}
}

func TestNoAnswerCarriesACORSHeader(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	own := "http://127.0.0.1:" + strconv.Itoa(h.port)
	answers := []reply{
		h.get("/"), h.get("/js/main.js"), h.get("/missing.js"),
		h.get("/api/meta"), h.get("/api/now", withHeader("Origin", own)), h.get("/api/nothing"),
		h.get("/api/now", without("Cookie")), h.get("/api/now", withHeader("Origin", "http://evil.example")),
		h.post("/api/projects", map[string]any{"name": "Two"}, withHeader("Origin", own)),
		h.get(idPath("/api/projects/", project.ID, "/export")), h.get("/api/backup"),
		h.get("/?t=" + h.code()),
	}
	for index, got := range answers {
		for name := range got.header {
			lower := strings.ToLower(name)
			if strings.HasPrefix(lower, "access-control-") || lower == "timing-allow-origin" {
				t.Errorf("answer %d (status %d) carries %s", index, got.status, name)
			}
		}
	}
}

func TestEveryAnswerForbidsSniffingAndStoring(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	record := h.save(h.store, core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "A note"})
	answers := map[string]reply{
		"the app":               h.get("/"),
		"a script":              h.get("/js/main.js"),
		"a missing file":        h.get("/nothing.js"),
		"sign-in":               h.get("/?t=" + h.code()),
		"a failed sign-in":      h.get("/?t=wrong"),
		"an API answer":         h.get("/api/now"),
		"a record":              h.get(idPath("/api/records/", record.ID)),
		"an unknown endpoint":   h.get("/api/nothing"),
		"a missing record":      h.get("/api/records/999"),
		"not signed in":         h.get("/api/now", without("Cookie")),
		"a wrong host":          h.get("/api/now", withHost("evil.example")),
		"a preflight":           h.request(http.MethodOptions, "/api/records", nil),
		"a write":               h.post("/api/projects", map[string]any{"name": "Two"}),
		"a refused write":       h.post("/api/projects", map[string]any{"name": "Three"}, without("X-Troy")),
		"an invalid write":      h.post("/api/projects", map[string]any{"name": ""}),
		"an export":             h.get(idPath("/api/projects/", project.ID, "/export")),
		"a backup":              h.get("/api/backup"),
		"a deletion":            h.delete(idPath("/api/records/", record.ID)),
		"a write to a file":     h.post("/js/main.js", nil),
		"an unsupported method": h.request(http.MethodPut, "/api/records/1", map[string]any{}),
	}
	for name, got := range answers {
		if value := got.header.Get("X-Content-Type-Options"); value != "nosniff" {
			t.Errorf("%s (status %d): X-Content-Type-Options is %q, want nosniff", name, got.status, value)
		}
		if value := got.header.Get("Cache-Control"); value != "no-store" {
			t.Errorf("%s (status %d): Cache-Control is %q, want no-store", name, got.status, value)
		}
		if value := got.header.Get("Referrer-Policy"); value != "no-referrer" {
			t.Errorf("%s: Referrer-Policy is %q, want no-referrer (the sign-in address holds the token)", name, value)
		}
		if value := got.header.Get("Cross-Origin-Resource-Policy"); value != "same-origin" {
			t.Errorf("%s: Cross-Origin-Resource-Policy is %q, want same-origin", name, value)
		}
		if got.header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: no Content-Security-Policy", name)
		}
	}
}

// directives splits a Content-Security-Policy into its directives.
func directives(policy string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(policy, ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), " ")
		if name != "" {
			out[name] = strings.TrimSpace(value)
		}
	}
	return out
}

func TestTheAppMayLoadOnlyItsOwnFiles(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/", "/index.html", "/favicon.svg"} {
		policy := directives(h.get(path).ok().header.Get("Content-Security-Policy"))
		for name, want := range map[string]string{
			"default-src":     "'self'",
			"script-src":      "'self'", // no inline scripts, no eval
			"style-src":       "'self' 'unsafe-inline'",
			"img-src":         "'self'",
			"font-src":        "'self'",
			"connect-src":     "'self'",
			"object-src":      "'none'",
			"base-uri":        "'none'",
			"form-action":     "'self'",
			"frame-ancestors": "'none'",
		} {
			if policy[name] != want {
				t.Errorf("%s: %s is %q, want %q", path, name, policy[name], want)
			}
		}
		if len(policy) != 10 {
			t.Errorf("%s: the policy has directives this test does not know: %v", path, policy)
		}
	}
	// An API answer shown as a page may load nothing at all.
	for _, got := range []reply{h.get("/api/now"), h.get("/api/nothing"), h.get("/api/backup")} {
		policy := directives(got.header.Get("Content-Security-Policy"))
		if policy["default-src"] != "'none'" || policy["frame-ancestors"] != "'none'" || len(policy) != 2 {
			t.Errorf("an API answer's policy is %v, want default-src 'none' and frame-ancestors 'none'", policy)
		}
	}
	if got := h.get("/").header.Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options is %q, want DENY", got)
	}
}

func TestRequestBodiesAreLimited(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	// Two megabytes, written out here: the test must not move with the number it checks.
	const limit = 2 * 1024 * 1024
	if maxBodyBytes != limit {
		t.Fatalf("the limit is %d bytes, want %d", maxBodyBytes, limit)
	}

	// Over the limit: refused before anything is read into the store.
	huge := `{"name": "Big", "summary": "` + strings.Repeat("a", limit) + `"}`
	message := h.post("/api/projects", huge).wantError(http.StatusBadRequest, kindInvalid)
	if !strings.Contains(message, "too large") {
		t.Errorf("the message should say the request is too large, got %q", message)
	}
	padded := strings.Repeat(" ", limit) + `{"name": "Padded"}`
	h.post("/api/projects", padded).wantError(http.StatusBadRequest, kindInvalid)
	if projects, _ := h.store.Projects(true); len(projects) != 1 {
		t.Fatalf("a request that was too large created a project")
	}

	// Within it: the largest body a record may have, in Korean (three bytes a character).
	body := strings.Repeat("가", core.LimitBody)
	saved := h.post("/api/records", map[string]any{"projectId": project.ID, "kind": "note", "title": "Long", "body": body}).ok().object()
	if got := member(t, saved, "record")["body"]; got != body {
		t.Errorf("the body of %d characters did not arrive whole", core.LimitBody)
	}
	// And exactly at the limit.
	exact := `{"name": "Exact"}`
	exact = strings.Repeat(" ", limit-len(exact)) + exact
	h.post("/api/projects", exact).ok()
}

func TestBackupIsWrittenWhereTheServerChoosesAndRemoved(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	h.save(h.store, core.RecordDraft{ProjectID: project.ID, Kind: core.KindDecision, Title: "Keep prices in minor units"})

	// A temporary folder of this test's own, so what the server leaves there can be counted.
	temporary := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temporary)
	}
	elsewhere := filepath.Join(h.folder, "stolen.db")
	named := url.QueryEscape(elsewhere)
	query := "?path=" + named + "&file=" + named + "&to=" + named + "&name=..%2F..%2Fstolen.db"

	got := h.get("/api/backup" + query).ok()
	if !strings.HasPrefix(string(got.body), "SQLite format 3\x00") {
		t.Fatalf("the backup is not a SQLite database: it starts with %q", string(got.body[:min(len(got.body), 16)]))
	}
	if got.header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("Content-Type is %q", got.header.Get("Content-Type"))
	}
	wantName := "Troy " + core.AgeDate(h.clock.now()) + ".db"
	disposition := got.header.Get("Content-Disposition")
	if !strings.HasPrefix(disposition, `attachment; filename="`+wantName+`"`) || strings.Contains(disposition, "stolen") {
		t.Errorf("Content-Disposition is %q, want an attachment called %q", disposition, wantName)
	}
	if got.header.Get("Content-Length") != strconv.Itoa(len(got.body)) {
		t.Errorf("Content-Length %s for %d bytes", got.header.Get("Content-Length"), len(got.body))
	}

	// Nothing was written where the client pointed, and nothing is left where the server wrote.
	// (The server removes its copy right after the last byte is out, which the client may see
	// a moment before.)
	if _, err := os.Stat(elsewhere); !os.IsNotExist(err) {
		t.Errorf("the backup wrote to the path the client named (%v)", err)
	}
	leftovers := func() []string {
		var found []string
		for _, folder := range []string{temporary, h.folder} {
			entries, err := os.ReadDir(folder)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				name := entry.Name()
				if name != "troy.db" && name != "troy.db-wal" && name != "troy.db-shm" {
					found = append(found, filepath.Join(folder, name))
				}
			}
		}
		return found
	}
	if !eventually(func() bool { return len(leftovers()) == 0 }) {
		t.Errorf("the backup left files behind: %v", leftovers())
	}

	// The copy is a whole database: it opens, and holds what was saved.
	copyPath := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(copyPath, got.body, 0o600); err != nil {
		t.Fatal(err)
	}
	restored := openStore(t, copyPath, "tester", nil)
	records, err := restored.List(core.RecordQuery{})
	if err != nil || len(records) != 1 || records[0].Title != "Keep prices in minor units" {
		t.Errorf("the backup holds %v (%v), want the one decision", records, err)
	}

	// HEAD answers with the headers alone and leaves nothing behind either.
	head := h.request(http.MethodHead, "/api/backup", nil)
	if head.status != http.StatusOK || len(head.body) != 0 {
		t.Errorf("HEAD: status %d with %d bytes", head.status, len(head.body))
	}
	if !eventually(func() bool { return len(leftovers()) == 0 }) {
		t.Errorf("HEAD left files behind: %v", leftovers())
	}
}

func TestAPanicIsAnAnswerAndDoesNotJamTheServer(t *testing.T) {
	h := newHarness(t, withDeps(Deps{
		Brief: func(int64, bool) (string, error) { panic("the brief broke") },
	}))
	project := h.project("Shop")
	message := h.get(idPath("/api/projects/", project.ID, "/brief")).wantError(http.StatusInternalServerError, kindDatabase)
	if !strings.Contains(message, "the brief broke") {
		t.Errorf("the message should say what happened, got %q", message)
	}
	// The endpoint held the gate when it failed; the one that needs it alone must still run.
	h.post("/api/demo", map[string]any{"language": "en"}).ok()
	h.get("/api/now").ok()
}

func TestUnknownEndpointsAndMethodsAreNotFound(t *testing.T) {
	h := newHarness(t)
	for _, attempt := range []struct{ method, path string }{
		{http.MethodGet, "/api"}, {http.MethodGet, "/api/"}, {http.MethodGet, "/api/nothing"},
		{http.MethodGet, "/api/records/1/nothing"}, {http.MethodGet, "/api/records//versions"},
		{http.MethodGet, "/api/meta/"}, {http.MethodGet, "/api/Meta"},
		{http.MethodPut, "/api/records/1"}, {http.MethodPost, "/api/meta"}, {http.MethodDelete, "/api/now"},
		{http.MethodPatch, "/api/links/1"}, {http.MethodGet, "/api/links"}, {http.MethodGet, "/api/demo"},
		{http.MethodGet, "/api/clients/claude-code/connect"},
		{http.MethodPost, "/"}, {http.MethodDelete, "/js/main.js"},
	} {
		message := h.request(attempt.method, attempt.path, nil).wantError(http.StatusNotFound, kindNotFound)
		if !strings.Contains(message, attempt.method+" "+attempt.path) {
			t.Errorf("%s %s: the message should name the request, got %q", attempt.method, attempt.path, message)
		}
	}
	// HEAD is answered like GET, without a body.
	head := h.request(http.MethodHead, "/api/meta", nil)
	if head.status != http.StatusOK || len(head.body) != 0 {
		t.Errorf("HEAD /api/meta: status %d with %d bytes", head.status, len(head.body))
	}
}
