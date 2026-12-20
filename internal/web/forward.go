package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Remote mode: the data endpoints are answered by a Troy server (troy serve), and this server
// forwards them. The browser signs in here exactly as in local mode; the owner key of the
// Troy server is added by the Upstream to the request this server makes, and nothing of it
// goes back: no header of the server's answer is passed on but the few an endpoint's answer
// needs, and an answer that refuses the key is turned into an error of this server's own.
//
// Only a request that matched a route is forwarded, to the path of that route rebuilt from its
// parts, so nothing but the endpoints of docs/HTTP-API.md can be reached on the server.

const (
	// How long a request that only reads keeps trying a server that does not answer, or
	// answers that it is not ready (502, 503, 504): a server that was asleep takes a moment.
	forwardPatience = 20 * time.Second
	// How long one forwarded request may take, its answer included: a little more than the
	// server's own limit.
	forwardTimeout = 130 * time.Second
	// A forwarded event stream that brings nothing for this long (the server says something
	// every 15 seconds) is taken for dead and ended; the app opens it again.
	streamSilence = 45 * time.Second
	// The most of a server's error answer that is read.
	maxForwardedError = 64 << 10
)

// The headers of a browser's request that are passed on, and of the server's answer that are
// passed back. Nothing else crosses: not the browser's Authorization (its own secret, which
// the server does not know), not a cookie, not the server's own headers.
var (
	forwardedRequestHeaders = []string{"Accept", "Content-Type", "X-Troy"}
	forwardedAnswerHeaders  = []string{"Content-Type", "Content-Length", "Content-Disposition", "Retry-After"}
)

// forward answers a request for a data endpoint with the server's answer.
func (s *server) forward(w http.ResponseWriter, r *http.Request, endpoint *route, args []string) {
	path, ok := forwardPath(endpoint, args)
	if !ok {
		writeError(w, http.StatusNotFound, kindNotFound, "No such endpoint: "+r.Method+" "+r.URL.Path+".")
		return
	}
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	var body []byte
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		read, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeFailure(w, invalid("The request is too large: its body may hold at most %d bytes.", maxBodyBytes))
			} else {
				writeFailure(w, invalid("The request body could not be read: %s", err.Error()))
			}
			return
		}
		body = read
	}
	header := http.Header{}
	for _, name := range forwardedRequestHeaders {
		if value := r.Header.Get(name); value != "" {
			header.Set(name, value)
		}
	}

	if endpoint.stream != nil {
		s.forwardStream(w, r, path, header)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), forwardTimeout)
	defer cancel()
	response, err := s.ask(ctx, r.Method, path, header, body)
	if err != nil {
		writeFailure(w, err)
		return
	}
	defer response.Body.Close()
	copyAnswerHeaders(w.Header(), response.Header)
	w.WriteHeader(response.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, response.Body)
	}
}

// forwardPath is the path of the route on the server: its parts, with each value escaped. A
// value that a server or a proxy in front of it could read as a step up or across the path is
// not forwarded.
func forwardPath(endpoint *route, args []string) (string, bool) {
	parts := make([]string, 0, len(endpoint.parts))
	next := 0
	for _, part := range endpoint.parts {
		if part != "{}" {
			parts = append(parts, part)
			continue
		}
		if next >= len(args) {
			return "", false
		}
		value := args[next]
		next++
		if value == "" || value == "." || value == ".." || strings.ContainsAny(value, "/\\") {
			return "", false
		}
		parts = append(parts, url.PathEscape(value))
	}
	return "/api/" + strings.Join(parts, "/"), true
}

func copyAnswerHeaders(to, from http.Header) {
	for _, name := range forwardedAnswerHeaders {
		if value := from.Get(name); value != "" {
			to.Set(name, value)
		}
	}
}

// ask sends one request to the server and returns an answer the browser may be given as it is:
// a success, or an error answer of the server's own API (JSON, any status but those below).
// Every other outcome is an *apiError of this server: the server could not be reached, refused
// the owner key, limits failed sign-ins, does not serve the API, or redirected. A request that
// only reads is tried again for a while when the server is not reachable or not ready.
func (s *server) ask(ctx context.Context, method, path string, header http.Header, body []byte) (*http.Response, error) {
	readOnly := method == http.MethodGet || method == http.MethodHead
	deadline := time.Now().Add(s.patience)
	wait := 250 * time.Millisecond
	for {
		response, err := s.send(ctx, method, path, header, body)
		var retry bool
		if err != nil {
			// A failure of the upstream's own (no owner key) is the same the next time.
			var own *UpstreamError
			retry = !errors.As(err, &own)
		} else {
			retry = response.StatusCode == http.StatusBadGateway || response.StatusCode == http.StatusServiceUnavailable ||
				response.StatusCode == http.StatusGatewayTimeout
		}
		if !retry || !readOnly || ctx.Err() != nil || time.Now().Add(wait).After(deadline) {
			if err != nil {
				return nil, s.unreachable(ctx, err)
			}
			return s.checkAnswer(response)
		}
		if response != nil {
			drain(response)
		}
		select {
		case <-ctx.Done():
			return nil, s.unreachable(ctx, ctx.Err())
		case <-time.After(wait):
		}
		wait = min(wait*2, 4*time.Second)
	}
}

func (s *server) send(ctx context.Context, method, path string, header http.Header, body []byte) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, path, reader)
	if err != nil {
		return nil, err
	}
	request.Header = header.Clone()
	return s.upstream.Do(request)
}

// checkAnswer passes on an answer of the server's API and turns any other into an error.
func (s *server) checkAnswer(response *http.Response) (*http.Response, error) {
	status := response.StatusCode
	host := s.remoteHost()
	fail := func(status int, message string) (*http.Response, error) {
		drain(response)
		return nil, &apiError{status: status, kind: kindDatabase, message: message}
	}
	switch {
	case status >= 200 && status < 300:
		return response, nil
	case status >= 300 && status < 400:
		return fail(http.StatusBadGateway, "The Troy server "+host+" answered with a redirect ("+strconv.Itoa(status)+"), which Troy does not follow. Check the address with 'troy remote status'.")
	case status == http.StatusUnauthorized:
		// Never passed on as it is: the app would take it for its own sign-in and sign out.
		return fail(http.StatusBadGateway, "The Troy server "+host+" did not accept this machine's owner key. Run 'troy remote status' to check it, and 'troy remote set-key' to give the right one.")
	case status == http.StatusTooManyRequests:
		return fail(http.StatusServiceUnavailable, "The Troy server "+host+" refuses requests for a while after too many failed sign-ins. Try again in a minute.")
	}
	// An error of the server's API is JSON; anything else (an empty 404 from a server too old
	// to have the API, a proxy's page) is not passed on.
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]))
	if mediaType == "application/json" {
		return response, nil
	}
	if status == http.StatusNotFound {
		return fail(http.StatusBadGateway, "The Troy server "+host+" does not serve the app. Update it to this version of Troy ("+s.version+").")
	}
	return fail(http.StatusBadGateway, "The Troy server "+host+" answered with an error ("+strconv.Itoa(status)+").")
}

// unreachable is the error of a request that got no answer.
func (s *server) unreachable(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		// The browser went away: nobody reads the answer.
		return &apiError{status: http.StatusBadGateway, kind: kindDatabase, message: "The request was given up."}
	}
	var own *UpstreamError
	if errors.As(err, &own) {
		return &apiError{status: http.StatusBadGateway, kind: kindDatabase, message: own.Message}
	}
	reason := err.Error()
	var addressed *url.Error
	if errors.As(err, &addressed) {
		// Without the address, which the message names already.
		reason = addressed.Err.Error()
	}
	return &apiError{status: http.StatusBadGateway, kind: kindDatabase,
		message: "Troy cannot reach the Troy server " + s.remoteHost() + ": " + reason + ". Run 'troy remote status' to check it."}
}

func drain(response *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxForwardedError))
	response.Body.Close()
}

// remoteHost is the server's host, for messages.
func (s *server) remoteHost() string {
	address := s.remoteAddress()
	if parsed, err := url.Parse(address); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return address
}

// forwardStream answers GET /api/events with the server's event stream, passed on as it
// arrives. It ends when the browser goes away, this server stops, or the server's stream
// ends or falls silent; the app then opens it again.
func (s *server) forwardStream(w http.ResponseWriter, r *http.Request, path string, header http.Header) {
	stopping := s.stopping
	if stopping == nil {
		stopping = context.Background()
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(stopping, cancel)
	defer stop()

	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		return
	}
	response, err := s.send(ctx, http.MethodGet, path, header, nil)
	if err != nil {
		writeFailure(w, s.unreachable(ctx, err))
		return
	}
	response, err = s.checkAnswer(response)
	if err != nil {
		writeFailure(w, err)
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
		copyAnswerHeaders(w.Header(), response.Header)
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, io.LimitReader(response.Body, maxForwardedError))
		return
	}

	// Nothing heard for streamSilence ends the stream.
	silence := time.AfterFunc(streamSilence, cancel)
	defer silence.Stop()
	control := http.NewResponseController(w)
	defer func() { _ = control.SetWriteDeadline(time.Time{}) }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	_ = control.Flush()
	buffer := make([]byte, 4096)
	for {
		count, err := response.Body.Read(buffer)
		if count > 0 {
			silence.Reset(streamSilence)
			_ = control.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
			if _, failed := w.Write(buffer[:count]); failed != nil {
				return
			}
			if control.Flush() != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// GET /api/meta in remote mode: the server's answer (its database, usage log, search index and
// data version), with this machine's version and system, and the server's address and version.
func (c *call) remoteMeta() (answer, error) {
	s := c.server
	ctx, cancel := context.WithTimeout(c.request.Context(), forwardTimeout)
	defer cancel()
	response, err := s.ask(ctx, http.MethodGet, "/api/meta", http.Header{"Accept": {"application/json"}}, nil)
	if err != nil {
		return answer{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return answer{}, s.unreachable(ctx, err)
	}
	if response.StatusCode != http.StatusOK {
		status, kind, message := response.StatusCode, kindDatabase, ""
		var failed errorJSON
		if json.Unmarshal(data, &failed) == nil {
			kind, message = failed.Error.Kind, failed.Error.Message
		}
		if message == "" {
			message = "The Troy server " + s.remoteHost() + " answered with an error (" + strconv.Itoa(status) + ")."
		}
		return answer{}, &apiError{status: status, kind: kind, message: message}
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(data, &meta) != nil || meta == nil {
		return answer{}, &apiError{status: http.StatusBadGateway, kind: kindDatabase, message: "The Troy server " + s.remoteHost() + " sent an answer Troy cannot read."}
	}
	text := func(value string) json.RawMessage {
		encoded, _ := json.Marshal(value)
		return encoded
	}
	if version, found := meta["version"]; found {
		meta["remoteVersion"] = version
	}
	meta["version"] = text(s.version)
	meta["os"] = text(runtime.GOOS)
	meta["remote"] = text(s.remoteHost())
	return jsonAnswer(meta)
}
