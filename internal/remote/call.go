package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/mcp"
)

// meta is the `_meta` of a request of the stateless protocol revision.
func meta(clientName string) map[string]any {
	return map[string]any{
		"io.modelcontextprotocol/protocolVersion": mcp.ModernVersion,
		"io.modelcontextprotocol/clientInfo":      map[string]any{"name": clientName, "version": mcp.Version},
	}
}

// statelessCall posts one request of the stateless revision and returns its `result`.
func (c *Client) statelessCall(ctx context.Context, clientName, method string, params map[string]any) (json.RawMessage, error) {
	params["_meta"] = meta(clientName)
	message, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	answer, err := c.post(ctx, message)
	if err != nil {
		return nil, fmt.Errorf("%s", reasonOf(err))
	}
	if answer.status == http.StatusUnauthorized {
		return nil, errKeyRefused
	}
	if answer.status < 200 || answer.status >= 300 {
		return nil, fmt.Errorf("HTTP %d", answer.status)
	}
	for _, line := range answer.messages() {
		var response struct {
			ID     json.RawMessage `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(line, &response) != nil || string(response.ID) != "1" {
			continue
		}
		if response.Error != nil {
			return nil, errors.New(response.Error.Message)
		}
		return response.Result, nil
	}
	return nil, errors.New("no answer")
}

var errKeyRefused = errors.New("the owner key was refused")

// ToolText calls a tool in a session of its own, which it ends at once, and returns the text
// of the result. The whole call takes at most total; the session's end gets the last 2 s.
func ToolText(settings Settings, folder, home, clientName, tool string, arguments map[string]any, total time.Duration) (string, error) {
	client := NewClient(settings, folder, home, "")
	defer client.End(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), max(total-2*time.Second, time.Second))
	defer cancel()
	result, err := client.statelessCall(ctx, clientName, "tools/call", map[string]any{"name": tool, "arguments": arguments})
	if err != nil {
		return "", err
	}
	var parsed struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(result, &parsed); err != nil {
		return "", err
	}
	var texts []string
	for _, part := range parsed.Content {
		if part.Type == "text" || part.Type == "" {
			texts = append(texts, part.Text)
		}
	}
	text := strings.Join(texts, "\n")
	if parsed.IsError {
		return "", errors.New(text)
	}
	return text, nil
}

// Status is what `troy remote status` found out.
type Status struct {
	Reachable   bool
	KeyAccepted bool
	// Version is the server's version, when it said.
	Version string
	// Problem is what went wrong, for a person.
	Problem string
}

// Check asks the server's /healthz, and then, with the key, a stateless ping.
func Check(settings Settings) Status {
	var status Status
	client := NewClient(settings, "", "", "")
	httpClient := &http.Client{Timeout: 15 * time.Second}
	client.HTTP = httpClient
	health, err := httpClient.Get(settings.URL + "/healthz")
	if err != nil {
		status.Problem = "cannot reach " + settings.Host() + ": " + reasonOf(err)
		return status
	}
	health.Body.Close()
	if health.StatusCode != http.StatusOK {
		status.Problem = fmt.Sprintf("%s answered HTTP %d to /healthz", settings.Host(), health.StatusCode)
		return status
	}
	status.Reachable = true
	if settings.Key == "" {
		status.Problem = "no owner key is set; run 'troy remote new-key' or 'troy remote set-key'"
		return status
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	defer client.End(2 * time.Second)
	result, err := client.statelessCall(ctx, "troy-remote-status", "ping", map[string]any{})
	if errors.Is(err, errKeyRefused) {
		status.Problem = "the server refused the owner key"
		return status
	}
	if err != nil {
		status.Problem = "the server did not answer a ping: " + err.Error()
		return status
	}
	status.KeyAccepted = true
	var parsed struct {
		Meta map[string]struct {
			Version string `json:"version"`
		} `json:"_meta"`
	}
	if json.Unmarshal(result, &parsed) == nil {
		status.Version = parsed.Meta["io.modelcontextprotocol/serverInfo"].Version
	}
	return status
}
