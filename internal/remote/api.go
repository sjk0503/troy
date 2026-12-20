package remote

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// API reaches the app's API of a Troy server (/api/, docs/HTTP-API.md) with the owner key: what
// `troy ui` and `troy app` forward the app's requests to in remote mode, and where the icon's
// menu reads what is in progress. It is the web package's Upstream.
type API struct {
	settings  Settings
	base      *url.URL
	transport http.RoundTripper
}

// NewAPI is the API of the server the settings name. The settings must have an address.
func NewAPI(settings Settings) (*API, error) {
	if !settings.Active() {
		return nil, errors.New("no Troy server is set")
	}
	if settings.Key == "" {
		return nil, errors.New("no owner key is set for " + settings.Host() + "; run 'troy remote set-key'")
	}
	base, err := url.Parse(settings.URL)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A server that does not answer at all is given up after this long; an answer that
	// streams (the event stream) is not limited once it has begun.
	transport.ResponseHeaderTimeout = 60 * time.Second
	return &API{settings: settings, base: base, transport: transport}, nil
}

// Address is the server's address.
func (a *API) Address() string { return a.settings.URL }

// Host is the server's host, for messages.
func (a *API) Host() string { return a.settings.Host() }

// Do sends request to the server with the owner key. The request's URL is a path under /api/
// and its query, taken as they are after the server's address. A transport sends it, not a
// client: no redirect is ever followed, so the key goes to the address that was set and to no
// other, and a 3xx answer is the caller's to report.
func (a *API) Do(request *http.Request) (*http.Response, error) {
	if !strings.HasPrefix(request.URL.Path, "/api/") || request.URL.Host != "" || request.URL.Scheme != "" {
		return nil, errors.New("not a path of the app's API: " + request.URL.Path)
	}
	target := *a.base
	target.Path = strings.TrimRight(a.base.Path, "/") + request.URL.Path
	target.RawPath = ""
	if request.URL.RawPath != "" {
		target.RawPath = strings.TrimRight(a.base.EscapedPath(), "/") + request.URL.RawPath
	}
	target.RawQuery = request.URL.RawQuery
	outgoing := request.Clone(request.Context())
	outgoing.URL = &target
	outgoing.Host = ""
	outgoing.RequestURI = ""
	outgoing.Header = request.Header.Clone()
	if outgoing.Header == nil {
		outgoing.Header = http.Header{}
	}
	// Only what the caller set, and the key: never a cookie, never the caller's own sign-in.
	outgoing.Header.Del("Cookie")
	outgoing.Header.Set("Authorization", "Bearer "+a.settings.Key)
	return a.transport.RoundTrip(outgoing)
}
