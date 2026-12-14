package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// MaxLine is the longest line the bridge takes from the client.
const MaxLine = 4 << 20

// Bridge connects stdio to a Troy server: each line the client writes is one POST, and each
// reply is one line back. One request at a time, in order.
type Bridge struct {
	Client *Client
	// Patience is how long a request that cannot reach the server is retried (default 30 s),
	// and Backoff the first wait between tries (default 250 ms; it doubles up to 2 s).
	Patience time.Duration
	Backoff  time.Duration
	// Log, when set, gets one line about each failure (the standard error).
	Log io.Writer
}

// Run serves lines from in until it ends, and then ends the session on the server.
func (b *Bridge) Run(in io.Reader, out io.Writer) {
	defer b.Client.End(3 * time.Second)
	reader := bufio.NewReaderSize(in, 64<<10)
	for {
		line, tooLong, err := readLine(reader)
		if tooLong {
			b.logf("troy: a message over 4 MiB was dropped.")
		} else if len(bytes.TrimSpace(line)) > 0 {
			b.handle(bytes.TrimSpace(line), out)
		}
		if err != nil {
			return
		}
	}
}

// readLine reads one line of at most MaxLine bytes; a longer one is skipped to its end.
func readLine(reader *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		part, readErr := reader.ReadSlice('\n')
		if !tooLong {
			line = append(line, part...)
			if len(line) > MaxLine {
				tooLong, line = true, nil
			}
		}
		if errors.Is(readErr, bufio.ErrBufferFull) {
			continue
		}
		return line, tooLong, readErr
	}
}

func (b *Bridge) logf(format string, values ...any) {
	if b.Log != nil {
		fmt.Fprintf(b.Log, format+"\n", values...)
	}
}

// handle sends one message and writes what comes back.
func (b *Bridge) handle(message []byte, out io.Writer) {
	id := requestID(message)
	answer, fail := b.send(message)
	if fail != nil {
		b.logf("troy: %s", b.describe(fail))
		if id != nil {
			writeLine(out, rpcError(id, b.describe(fail)))
		}
		return
	}
	for _, line := range answer.messages() {
		writeLine(out, line)
	}
}

// describe is the sentence that names the server and the problem.
func (b *Bridge) describe(fail *failure) string {
	host := b.Client.Settings.Host()
	if fail.refused {
		return "Troy server " + host + " refused the owner key; check it with 'troy remote status'."
	}
	return "Troy server " + host + " is not reachable: " + fail.reason
}

// send posts the message, retrying what could not reach the server for Patience. A reply
// that carries a JSON-RPC message is returned whatever its status.
func (b *Bridge) send(message []byte) (reply, *failure) {
	patience, backoff := b.Patience, b.Backoff
	if patience <= 0 {
		patience = 30 * time.Second
	}
	if backoff <= 0 {
		backoff = 250 * time.Millisecond
	}
	deadline := time.Now().Add(patience)
	for {
		answer, err := b.Client.post(context.Background(), message)
		var fail *failure
		switch {
		case err != nil:
			fail = &failure{reason: reasonOf(err)}
		case retryable(answer.status):
			fail = &failure{reason: "the server answered HTTP " + strconv.Itoa(answer.status)}
		case answer.status == http.StatusUnauthorized:
			return reply{}, &failure{reason: "HTTP 401", refused: true}
		case answer.status == http.StatusAccepted || answer.status == http.StatusNoContent:
			return reply{}, nil
		case answer.status >= 200 && answer.status < 300:
			return answer, nil
		case carriesMessage(answer):
			return answer, nil
		default:
			return reply{}, &failure{reason: "the server answered HTTP " + strconv.Itoa(answer.status) + " " + http.StatusText(answer.status)}
		}
		if !time.Now().Add(backoff).Before(deadline) {
			return reply{}, fail
		}
		time.Sleep(backoff)
		backoff = min(backoff*2, 2*time.Second)
	}
}

// carriesMessage reports whether an error reply holds a JSON-RPC message the client should see.
func carriesMessage(answer reply) bool {
	var object struct {
		JSONRPC string `json:"jsonrpc"`
	}
	return json.Unmarshal(bytes.TrimSpace(answer.body), &object) == nil && object.JSONRPC != ""
}

// requestID is the id of a JSON-RPC request, nil for a notification, a response or anything
// that is not an object.
func requestID(message []byte) json.RawMessage {
	var object struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if json.Unmarshal(message, &object) != nil || object.Method == "" {
		return nil
	}
	if len(object.ID) == 0 || string(object.ID) == "null" {
		return nil
	}
	return object.ID
}

// rpcError is a JSON-RPC error reply for a request, on one line.
func rpcError(id json.RawMessage, message string) []byte {
	line, _ := json.Marshal(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{JSONRPC: "2.0", ID: id, Error: struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}{Code: -32000, Message: message}})
	return line
}

func writeLine(out io.Writer, line []byte) {
	out.Write(append(append([]byte(nil), line...), '\n'))
}
