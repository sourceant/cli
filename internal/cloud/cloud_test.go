package cloud

import (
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
