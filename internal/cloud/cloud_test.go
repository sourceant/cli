package cloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTheAddressTheDashboardShowsIsUsedAsIs(t *testing.T) {
	for base, want := range map[string]string{
		"https://api.sourceant.ai":      "https://api.sourceant.ai/mcp/",
		"https://api.sourceant.ai/mcp":  "https://api.sourceant.ai/mcp/",
		"https://api.sourceant.ai/mcp/": "https://api.sourceant.ai/mcp/",
		"http://localhost:8091/mcp":     "http://localhost:8091/mcp/",
	} {
		client, err := New(base, "token", time.Second)
		if err != nil {
			t.Fatalf("%s: %v", base, err)
		}
		if client.endpoint != want {
			t.Errorf("%s reached %s, want %s", base, client.endpoint, want)
		}
	}
}

func TestATokenWithoutAPermissionSaysWhichOneAndWhereToGetIt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text",` +
			`"text":"Error executing tool put_spec: This token does not carry the write:requirements scope"}],"isError":true}}`))
	}))
	defer server.Close()
	client, err := New(server.URL, "token", time.Second)
	if err != nil {
		t.Fatal(err)
	}

	err = client.Call(context.Background(), "put_spec", map[string]any{}, nil)

	if err == nil || !strings.Contains(err.Error(), "lacks the Requirements permission") ||
		!strings.Contains(err.Error(), "Settings → MCP → Access tokens") {
		t.Errorf("got %v", err)
	}
}
