package web

import (
	"net/http"
	"strconv"
	"testing"
)

// The address `troy ui` prints and opens signs a browser in once. What it carries is not the
// secret of the run (the one in the state file), and neither is the cookie: a browser sends a
// cookie of 127.0.0.1 to every port of the machine, and a browser's command line can be read
// by other accounts, so neither may be worth more than one browser's session.
func TestTheSignInAddressWorksOnceAndTheCookieIsNotTheRunSecret(t *testing.T) {
	r := startRun(t, nil)
	state, found := readState(StatePath(r.dbPath))
	if !found {
		t.Fatal("no state file")
	}
	client := &http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base := "http://127.0.0.1:" + strconv.Itoa(r.port)
	signIn := func(address string) []*http.Cookie {
		t.Helper()
		response, err := client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusFound || response.Header.Get("Location") != "/" {
			t.Fatalf("sign-in: status %d to %q", response.StatusCode, response.Header.Get("Location"))
		}
		return response.Cookies()
	}
	status := func(cookie *http.Cookie) int {
		t.Helper()
		request, _ := http.NewRequest(http.MethodGet, base+"/api/meta", nil)
		request.AddCookie(cookie)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}

	cookies := signIn(r.address)
	if len(cookies) != 1 || cookies[0].Name != cookieName(r.port) {
		t.Fatalf("the printed address set %v", cookies)
	}
	if cookies[0].Value == state.Token || "/?t="+state.Token == r.address[len(base):] {
		t.Error("the sign-in address or the cookie carries the secret of the run")
	}
	if got := status(cookies[0]); got != http.StatusOK {
		t.Errorf("the session cookie: status %d", got)
	}
	// Used once: the same address signs nobody in again.
	if again := signIn(r.address); len(again) != 0 {
		t.Errorf("the address signed in a second time: %v", again)
	}
	// The secret of the run neither signs in nor works as a cookie.
	if cookies := signIn(base + "/?t=" + state.Token); len(cookies) != 0 {
		t.Errorf("the run's secret signed a browser in: %v", cookies)
	}
	if got := status(&http.Cookie{Name: cookieName(r.port), Value: state.Token}); got != http.StatusUnauthorized {
		t.Errorf("the run's secret as a cookie: status %d, want 401", got)
	}
	// A second `troy ui` gets an address of its own, which signs in another browser once.
	address, ok := Running(r.dbPath)
	if !ok || address == r.address {
		t.Fatalf("Running = %q, %v", address, ok)
	}
	second := signIn(address)
	if len(second) != 1 || second[0].Value == cookies[0].Value || second[0].Value == state.Token {
		t.Fatalf("the second address set %v", second)
	}
	if again := signIn(address); len(again) != 0 {
		t.Errorf("the second address signed in twice: %v", again)
	}
	// Both browsers stay signed in.
	if status(cookies[0]) != http.StatusOK || status(second[0]) != http.StatusOK {
		t.Error("a browser lost its session")
	}
}
