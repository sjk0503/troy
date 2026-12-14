package web

import (
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The address `troy ui` prints and opens signs a browser in once. What it carries is not the
// secret of the run (the one in the state file), and neither is the secret the browser gets:
// a browser's command line can be read by other accounts, so the address may not be worth
// more than one browser's session, once. The browser's secret comes back in the fragment of
// the redirect and is never a cookie: a browser sends the cookies of 127.0.0.1 to every
// server on that address, whatever its port.
func TestTheSignInAddressWorksOnceAndTheBrowserSecretIsNotTheRunSecret(t *testing.T) {
	r := startRun(t, nil)
	state, found := readState(StatePath(r.dbPath))
	if !found {
		t.Fatal("no state file")
	}
	client := &http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base := "http://127.0.0.1:" + strconv.Itoa(r.port)
	// signIn opens an address and returns the session secret it handed over, or "".
	signIn := func(address string) string {
		t.Helper()
		response, err := client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusFound {
			t.Fatalf("sign-in: status %d", response.StatusCode)
		}
		if cookies := response.Cookies(); len(cookies) != 0 {
			t.Errorf("sign-in set cookies: %v", cookies)
		}
		location := response.Header.Get("Location")
		if location == "/" {
			return ""
		}
		session, ok := sessionIn(location)
		if !ok {
			t.Fatalf("sign-in sent the browser to %q", location)
		}
		return session
	}
	status := func(edit func(*http.Request)) int {
		t.Helper()
		request, _ := http.NewRequest(http.MethodGet, base+"/api/meta", nil)
		edit(request)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	bearer := func(secret string) func(*http.Request) {
		return func(request *http.Request) { request.Header.Set("Authorization", "Bearer "+secret) }
	}
	cookie := func(secret string) func(*http.Request) {
		return func(request *http.Request) {
			request.AddCookie(&http.Cookie{Name: "troy_session_" + strconv.Itoa(r.port), Value: secret})
		}
	}

	first := signIn(r.address)
	if first == "" || first == state.Token || strings.Contains(r.address, state.Token) {
		t.Fatal("the sign-in address or the browser's secret is the secret of the run")
	}
	if got := status(bearer(first)); got != http.StatusOK {
		t.Errorf("the browser's secret as the header: status %d", got)
	}
	// The cookie of the old sign-in signs nothing in.
	if got := status(cookie(first)); got != http.StatusUnauthorized {
		t.Errorf("the browser's secret as a cookie: status %d, want 401", got)
	}
	if got := status(cookie(state.Token)); got != http.StatusUnauthorized {
		t.Errorf("the run's secret as a cookie: status %d, want 401", got)
	}
	// Used once: the same address signs nobody in again.
	if again := signIn(r.address); again != "" {
		t.Error("the address signed in a second time")
	}
	// The secret of the run does not sign a browser in.
	if got := signIn(base + "/?t=" + state.Token); got != "" {
		t.Error("the run's secret signed a browser in")
	}
	// A second `troy ui` gets an address of its own, which signs in another browser once.
	address, ok := Running(r.dbPath, "")
	if !ok || address == r.address {
		t.Fatalf("Running = %q, %v", address, ok)
	}
	second := signIn(address)
	if second == "" || second == first || second == state.Token {
		t.Fatal("the second address did not hand over a secret of its own")
	}
	if again := signIn(address); again != "" {
		t.Error("the second address signed in twice")
	}
	// Both browsers stay signed in.
	if status(bearer(first)) != http.StatusOK || status(bearer(second)) != http.StatusOK {
		t.Error("a browser lost its session")
	}

	// No browser's secret is written anywhere: not in the state file, not in what was printed.
	data, err := os.ReadFile(StatePath(r.dbPath))
	if err != nil {
		t.Fatal(err)
	}
	printed := strings.Join(r.out.lines(), "\n")
	for _, secret := range []string{first, second} {
		if strings.Contains(string(data), secret) {
			t.Error("the state file holds a browser's secret")
		}
		if strings.Contains(printed, secret) {
			t.Error("a printed line holds a browser's secret")
		}
	}
}

// The address can say where the app opens (`troy app` opens a record from its menu so): the
// route follows the browser's secret in the fragment, and comes alone when the code did not
// sign in. Anything that is not a route of the app is dropped. Ready hands out such addresses
// in the process, and RunningApp finds the server of `troy app` only.
func TestTheSignInAddressCanSayWhereTheAppOpens(t *testing.T) {
	var address func(route string) (string, error)
	r := startRun(t, func(options *Options, _ *settings) {
		options.App = true
		options.Ready = func(make func(string) (string, error)) { address = make }
	})
	if address == nil {
		t.Fatal("Ready was not called before the server was up")
	}
	client := &http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	location := func(address string) string {
		t.Helper()
		response, err := client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.Header.Get("Location")
	}

	route := "#/p/3/now?r=42"
	opened, err := address(route)
	if err != nil || !strings.Contains(opened, "&go=%23%2Fp%2F3%2Fnow%3Fr%3D42") {
		t.Fatalf("address(%q) = %q, %v", route, opened, err)
	}
	session, to, found := strings.Cut(location(opened), "&to=")
	if _, ok := sessionIn(session); !ok || !found || to != "%23%2Fp%2F3%2Fnow%3Fr%3D42" {
		t.Fatalf("sent to %q", location(opened))
	}
	// Used: the route alone, without a secret.
	if got := location(opened); got != "/"+route {
		t.Errorf("a used code sent the browser to %q", got)
	}
	plain, _ := address("")
	if _, ok := sessionIn(location(plain)); !ok || strings.Contains(plain, "go=") {
		t.Errorf("an address without a route: %q", plain)
	}
	for _, bad := range []string{"/p/3", "#/<b>", "#/p/3 now", "javascript:alert(1)", "#/" + strings.Repeat("a", maxRouteLength)} {
		if _, err := address(bad); err == nil {
			t.Errorf("address(%q) made an address", bad)
		}
		fresh, _ := address("")
		if got := location(fresh + "&go=" + url.QueryEscape(bad)); !strings.HasPrefix(got, "/#s=") || strings.Contains(got, "&to=") {
			t.Errorf("go=%q sent the browser to %q", bad, got)
		}
	}

	// A second `troy app` finds this one, and asks it for an address of its own.
	other, ok := RunningApp(r.dbPath, "", "#/settings")
	if !ok || !strings.HasSuffix(other, "&go=%23%2Fsettings") {
		t.Fatalf("RunningApp = %q, %v", other, ok)
	}
	if got := location(other); !strings.HasPrefix(got, "/#s=") || !strings.HasSuffix(got, "&to=%23%2Fsettings") {
		t.Errorf("sent to %q", got)
	}
	if found, ok := RunningApp(r.dbPath, "", "javascript:alert(1)"); !ok || strings.Contains(found, "go=") {
		t.Errorf("RunningApp with a bad route = %q, %v", found, ok)
	}
}

// A server of `troy ui` is not the app: RunningApp does not count it, Running does.
func TestRunningAppIgnoresTheServerOfTroyUI(t *testing.T) {
	r := startRun(t, nil)
	if address, ok := RunningApp(r.dbPath, "", ""); ok {
		t.Errorf("RunningApp = %q", address)
	}
	if _, ok := Running(r.dbPath, ""); !ok {
		t.Error("Running did not find it")
	}
	data, err := os.ReadFile(StatePath(r.dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"app"`) {
		t.Errorf("the state file of troy ui mentions the app: %s", data)
	}
}

func TestValidRoute(t *testing.T) {
	for route, want := range map[string]bool{
		"#/":             true,
		"#/all/now":      true,
		"#/p/3/now?r=42": true,
		"#/p/3/records?q=a%20b&kind=task,decision&sort=created": true,
		"#/settings/clients": true,
		"":                   false,
		"#":                  false,
		"/p/3":               false,
		"#p/3":               false,
		"#/p/3#/x":           false,
		"#/p/3 x":            false,
		"#/<script>":         false,
		"#/\"x\"":            false,
		"#/" + strings.Repeat("a", maxRouteLength-2): true,
		"#/" + strings.Repeat("a", maxRouteLength-1): false,
	} {
		if validRoute(route) != want {
			t.Errorf("validRoute(%q) != %v", route, want)
		}
	}
}
