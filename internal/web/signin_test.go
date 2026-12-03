package web

import (
	"net/http"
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
	address, ok := Running(r.dbPath)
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
