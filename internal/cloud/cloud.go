// Package cloud reaches a hosted SourceAnt workspace through its MCP endpoint.
//
// The token is the one a person creates under Settings → MCP → Access tokens in
// the dashboard, so the CLI needs no credential of its own and can do no more than
// that token allows.
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var missingScope = regexp.MustCompile(`does not carry the (\S+) scope`)

var permissions = map[string]string{
	"read":               "Read",
	"write:requirements": "Requirements",
}

func refusedScope(scope string) error {
	name := permissions[scope]
	if name == "" {
		name = scope
	}
	return fmt.Errorf("the token lacks the %s permission. Create one with Read and Requirements under "+
		"Settings → MCP → Access tokens in the dashboard and run sourceant login again", name)
}

// DefaultURL is the hosted service.
const DefaultURL = "https://api.sourceant.ai"

// Client calls tools on one workspace's MCP endpoint.
type Client struct {
	endpoint string
	token    string
	http     *http.Client
}

// New checks the address and builds a client for it.
func New(base, token string, timeout time.Duration) (*Client, error) {
	if token == "" {
		return nil, errors.New("not signed in to the cloud. Run sourceant login --token <token>, with a token from Settings → MCP → Access tokens in the dashboard")
	}
	parsed, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" {
		return nil, fmt.Errorf("%s is not a server address", base)
	}
	loopback := parsed.Hostname() == "localhost"
	if ip := net.ParseIP(parsed.Hostname()); ip != nil {
		loopback = ip.IsLoopback()
	}
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !loopback) {
		return nil, errors.New("the cloud is reached over HTTPS")
	}
	parsed.Path = strings.TrimSuffix(strings.TrimSuffix(parsed.Path, "/"), "/mcp") + "/mcp/"
	return &Client{
		endpoint: parsed.String(),
		token:    token,
		http: &http.Client{
			Timeout: timeout,
			// A redirect would carry the token somewhere nobody named.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type response struct {
	Result *struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Call runs one tool and decodes what it answered into out.
func (c *Client) Call(ctx context.Context, tool string, arguments map[string]any, out any) error {
	body, err := json.Marshal(request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  map[string]any{"name": tool, "arguments": arguments},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("the cloud did not answer: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return errors.New("the cloud refused the token. Create a new one under Settings → MCP → Access tokens in the dashboard and run sourceant login again")
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("the cloud answered %d", resp.StatusCode)
	}
	var decoded response
	if err := json.Unmarshal(answer, &decoded); err != nil {
		return fmt.Errorf("the cloud answered %s with something other than JSON", tool)
	}
	if decoded.Error != nil {
		return errors.New(decoded.Error.Message)
	}
	if decoded.Result == nil {
		return fmt.Errorf("the cloud said nothing about %s", tool)
	}
	if decoded.Result.IsError {
		var said []string
		for _, one := range decoded.Result.Content {
			said = append(said, one.Text)
		}
		// The MCP server prefixes every refusal with which tool refused.
		message := strings.TrimPrefix(strings.Join(said, " "), "Error executing tool "+tool+": ")
		if found := missingScope.FindStringSubmatch(message); found != nil {
			return refusedScope(found[1])
		}
		return errors.New(message)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(decoded.Result.Structured, out)
}
