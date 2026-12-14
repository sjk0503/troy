package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/mcp"
)

// maxReply is the most of a server's reply that is read.
const maxReply = 32 << 20

// Client talks to one Troy server as one session: every request carries the owner key, the
// session's name, the place and the agent label.
type Client struct {
	Settings Settings
	// Session is this client's Troy-Session: 16 to 128 characters of A-Z a-z 0-9 _ -.
	Session string
	// Place is the Troy-Place value (EncodePlace); empty sends none.
	Place string
	// Agent is the Troy-Agent value; empty sends none.
	Agent string
	HTTP  *http.Client
}

// NewClient is a client with a session of its own, in the place of folder (empty: none).
func NewClient(settings Settings, folder, home, agent string) *Client {
	return &Client{
		Settings: settings, Session: RandomSession(), Place: EncodedPlace(folder, home), Agent: agent,
		HTTP: newHTTPClient(RequestTimeout),
	}
}

// newHTTPClient is an HTTP client that never follows a redirect: the owner key goes to the
// address that was set and to no other, and a 3xx is an answer the caller reports as an error.
func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// RequestTimeout is how long one request may take, a little more than the server's own limit.
const RequestTimeout = 130 * time.Second

// RandomSession is a new session name: 32 random hexadecimal characters.
func RandomSession() string {
	random := make([]byte, 16)
	rand.Read(random)
	return hex.EncodeToString(random)
}

// EncodedPlace is the Troy-Place value for a working folder, worked out on this machine. Empty
// when there is no folder.
func EncodedPlace(folder, home string) string {
	if folder == "" {
		return ""
	}
	text, err := mcp.EncodePlace(mcp.ExaminePlace(folder, home))
	if err != nil {
		return ""
	}
	return text
}

func (c *Client) endpoint() string { return c.Settings.URL + "/mcp" }

func (c *Client) request(ctx context.Context, method string, body []byte) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.endpoint(), reader)
	if err != nil {
		return nil, err
	}
	if c.Settings.Key != "" {
		request.Header.Set("Authorization", "Bearer "+c.Settings.Key)
	}
	request.Header.Set("Troy-Session", c.Session)
	if c.Place != "" {
		request.Header.Set("Troy-Place", c.Place)
	}
	if c.Agent != "" {
		request.Header.Set("Troy-Agent", c.Agent)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	return request, nil
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return newHTTPClient(RequestTimeout)
}

// reply is what one POST got.
type reply struct {
	status      int
	contentType string
	body        []byte
}

// post sends one JSON-RPC message. A transport failure is the error; any HTTP answer is a reply.
// number, when not empty, is sent as Troy-Request: the same value on every try of one message,
// so that the server answers a try it already ran from its stored answer instead of running it
// again.
func (c *Client) post(ctx context.Context, message []byte, number string) (reply, error) {
	request, err := c.request(ctx, http.MethodPost, message)
	if err != nil {
		return reply{}, err
	}
	if number != "" {
		request.Header.Set("Troy-Request", number)
	}
	response, err := c.httpClient().Do(request)
	if err != nil {
		return reply{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxReply))
	if err != nil {
		return reply{}, err
	}
	return reply{status: response.StatusCode, contentType: response.Header.Get("Content-Type"), body: body}, nil
}

// End sends DELETE /mcp for the session, within timeout, and ignores the answer.
func (c *Client) End(timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := c.request(ctx, http.MethodDelete, nil)
	if err != nil {
		return
	}
	response, err := c.httpClient().Do(request)
	if err != nil {
		return
	}
	io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	response.Body.Close()
}

// messages are the JSON-RPC messages in a reply, one per element: the body itself, or each
// event of a text/event-stream body.
func (r reply) messages() [][]byte {
	body := bytes.TrimSpace(r.body)
	if len(body) == 0 {
		return nil
	}
	if !strings.HasPrefix(strings.ToLower(r.contentType), "text/event-stream") {
		return [][]byte{oneLine(body)}
	}
	var events [][]byte
	var data []string
	flush := func() {
		if len(data) > 0 {
			if event := bytes.TrimSpace([]byte(strings.Join(data, "\n"))); len(event) > 0 {
				events = append(events, oneLine(event))
			}
		}
		data = nil
	}
	for _, line := range strings.Split(string(r.body), "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	flush()
	return events
}

// oneLine puts a JSON text on one line.
func oneLine(text []byte) []byte {
	if !bytes.ContainsAny(text, "\r\n") {
		return text
	}
	var compact bytes.Buffer
	if json.Compact(&compact, text) == nil {
		return compact.Bytes()
	}
	return []byte(strings.NewReplacer("\r", " ", "\n", " ").Replace(string(text))) // not JSON: still one line
}

// failure is a request that got no usable answer.
type failure struct {
	// reason is for a person: "connection refused", "HTTP 503".
	reason string
	// refused is a 401: the key was not accepted.
	refused bool
	// lost is a 404 with no body: the server does not know the session (it restarted, or the
	// session expired).
	lost bool
}

func (f *failure) Error() string { return f.reason }

// retryable reports whether a status is one a waking server answers.
func retryable(status int) bool {
	return status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

// reason is a short sentence for a transport error, without the address.
func reasonOf(err error) string {
	var unwrapped interface{ Unwrap() error }
	for err != nil {
		if errors.As(err, &unwrapped) && unwrapped.Unwrap() != nil {
			err = unwrapped.Unwrap()
			continue
		}
		break
	}
	text := err.Error()
	if text == "" {
		return "no answer"
	}
	return text
}
