package remote

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The app's API is reached with the owner key, at the address that was set and nowhere else.
func TestAPISendsTheKeyToTheAddressOnly(t *testing.T) {
	var seen *http.Request
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the redirect was followed, with Authorization %q", r.Header.Get("Authorization"))
	}))
	defer elsewhere.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Clone(context.Background())
		if r.URL.Path == "/troy/api/moved" {
			http.Redirect(w, r, elsewhere.URL+"/api/now", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer server.Close()

	if _, err := NewAPI(Settings{}); err == nil {
		t.Error("an API without an address")
	}
	if _, err := NewAPI(Settings{URL: server.URL}); err == nil || !strings.Contains(err.Error(), "set-key") {
		t.Errorf("an API without a key: %v", err)
	}
	api, err := NewAPI(Settings{URL: server.URL + "/troy", Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	if api.Address() != server.URL+"/troy" {
		t.Errorf("Address %q", api.Address())
	}

	request, _ := http.NewRequest(http.MethodGet, "/api/records/a%2Fb?q=x+y", nil)
	request.Header.Set("Authorization", "Bearer the-browser-secret")
	request.Header.Set("Cookie", "session=1")
	request.Header.Set("Accept", "application/json")
	response, err := api.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if got := seen.Header.Get("Authorization"); got != "Bearer "+testKey {
		t.Errorf("Authorization %q", got)
	}
	if seen.Header.Get("Cookie") != "" || seen.Header.Get("Accept") != "application/json" {
		t.Errorf("headers %v", seen.Header)
	}
	if seen.URL.EscapedPath() != "/troy/api/records/a%2Fb" || seen.URL.RawQuery != "q=x+y" {
		t.Errorf("sent to %s ? %s", seen.URL.EscapedPath(), seen.URL.RawQuery)
	}

	moved, _ := http.NewRequest(http.MethodGet, "/api/moved", nil)
	response, err = api.Do(moved)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusFound {
		t.Errorf("status %d, want the redirect itself", response.StatusCode)
	}

	for _, target := range []string{"/mcp", "/healthz", "https://elsewhere.example/api/now", "/apinow"} {
		request, _ := http.NewRequest(http.MethodGet, target, nil)
		if _, err := api.Do(request); err == nil {
			t.Errorf("%s was sent", target)
		}
	}
}
