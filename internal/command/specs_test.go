package command

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sourceant/cli/internal/install"
)

type called struct {
	token     string
	tool      string
	arguments map[string]any
}

// hosted stands in for the cloud's MCP endpoint, answering each tool with what
// the core's MCP server answered when it was captured.
func hosted(t *testing.T, answers map[string]string) (*httptest.Server, *[]called) {
	t.Helper()
	calls := &[]called{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp/" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var request struct {
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		*calls = append(*calls, called{token, request.Params.Name, request.Params.Arguments})
		if token != "mcp-test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture(t, answers[request.Params.Name]))
	}))
	t.Cleanup(server.Close)
	return server, calls
}

func signedIn(t *testing.T, host string) {
	t.Helper()
	t.Setenv("SOURCEANT_INSTALL_HOME", t.TempDir())
	t.Setenv(EnvCloudToken, "")
	if err := install.SaveCloud(install.Cloud{URL: host, Token: "mcp-test-token"}); err != nil {
		t.Fatal(err)
	}
}

func TestSpecsSaysWhatEachSpecNeedsAndWhereToReadIt(t *testing.T) {
	run := running(t, map[string]answer{
		"/api/specs": {body: fixture(t, "agent-approved-list.json")},
	})

	stdout, stderr, code := run("specs")

	if code != 0 {
		t.Fatalf("exited %d: %s", code, stderr)
	}
	for _, want := range []string{"shoplite-checkout", "4 failing", "ShopLite Checkout", "/requirements\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%q is missing from:\n%s", want, stdout)
		}
	}
}

func TestNoSpecsSaysHowOneArrives(t *testing.T) {
	run := running(t, map[string]answer{
		"/api/specs": {body: fixture(t, "agent-empty-list.json")},
	})

	stdout, _, code := run("specs")

	if code != 0 || !strings.Contains(stdout, "Ask your coding agent to draft one") {
		t.Errorf("exited %d with:\n%s", code, stdout)
	}
}

func TestASpecListsItsRequirementsQuestionsAndLink(t *testing.T) {
	run := running(t, map[string]answer{
		"/api/specs/shoplite-checkout": {body: fixture(t, "agent-approved.json")},
	})

	stdout, stderr, code := run("spec", "shoplite-checkout")

	if code != 0 {
		t.Fatalf("exited %d: %s", code, stderr)
	}
	for _, want := range []string{
		"ShopLite Checkout (approved)",
		"Failing",
		"FR-PlaceOrder.submit",
		"2 questions open",
		"Do we keep the cart when an order is cancelled?",
		"/requirements/shoplite-checkout",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%q is missing from:\n%s", want, stdout)
		}
	}
}

func TestVerifyRecordsWhatTheTestsNamedAndFailsWhenOneFailed(t *testing.T) {
	var posted map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/api/requirements/results", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &posted)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture(t, "agent-results.json"))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.Setenv("GITHUB_RUN_ID", "")

	var stdout, stderr bytes.Buffer
	code := Run([]string{"--agent", server.URL, "verify", "--junit", "testdata/pytest-junit.xml", "--revision", "4f1c2a9"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("exited %d, want 1 for a failed requirement: %s%s", code, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("a failed requirement is reported, not an error: %q", stderr.String())
	}
	for _, want := range []string{"failed  FR-PlaceOrder.decline", "3 recorded, 1 failing", server.URL + "/requirements"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("%q is missing from:\n%s", want, stdout.String())
		}
	}
	results, _ := posted["results"].([]any)
	if len(results) != 3 || posted["revision"] != "4f1c2a9" || posted["source_ref"] != "sourceant verify testdata/pytest-junit.xml" {
		t.Errorf("posted %v", posted)
	}
}

func TestLoginChecksTheTokenAndKeepsItForTheOwnerOnly(t *testing.T) {
	server, calls := hosted(t, map[string]string{"list_specs": "mcp-list-specs.json"})
	home := t.TempDir()
	t.Setenv("SOURCEANT_INSTALL_HOME", home)

	var stdout, stderr bytes.Buffer
	code := Run([]string{"login", "--token", "mcp-test-token", "--host", server.URL}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exited %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "1 spec there") {
		t.Errorf("said %q", stdout.String())
	}
	if len(*calls) != 1 || (*calls)[0].tool != "list_specs" {
		t.Errorf("called %+v", *calls)
	}
	info, err := os.Stat(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("config is %v, want 0600 since it holds a token", info.Mode().Perm())
	}
	saved, _ := install.Load(filepath.Join(home, "config.json"))
	if saved.Cloud.Token != "mcp-test-token" || saved.Cloud.URL != server.URL {
		t.Errorf("saved %+v", saved.Cloud)
	}
}

func TestARefusedTokenIsNotSaved(t *testing.T) {
	server, _ := hosted(t, map[string]string{})
	home := t.TempDir()
	t.Setenv("SOURCEANT_INSTALL_HOME", home)

	var stdout, stderr bytes.Buffer
	code := Run([]string{"login", "--token", "revoked", "--host", server.URL}, &stdout, &stderr)

	if code != 1 || !strings.Contains(stderr.String(), "the cloud refused the token") {
		t.Errorf("exited %d: %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, "config.json")); !os.IsNotExist(err) {
		t.Errorf("a refused token was saved")
	}
}

func TestCloudSpecsComeFromTheHostedWorkspace(t *testing.T) {
	server, calls := hosted(t, map[string]string{"list_specs": "mcp-list-specs.json"})
	signedIn(t, server.URL)

	var stdout, stderr bytes.Buffer
	code := Run([]string{"specs", "--cloud"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exited %d: %s", code, stderr.String())
	}
	for _, want := range []string{"waiting for approval", "https://app.sourceant.ai/requirements"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("%q is missing from:\n%s", want, stdout.String())
		}
	}
	if (*calls)[0].token != "mcp-test-token" {
		t.Errorf("sent token %q", (*calls)[0].token)
	}
}

func TestACloudRefusalReadsAsOneSentence(t *testing.T) {
	server, _ := hosted(t, map[string]string{"get_spec": "mcp-get-missing.json"})
	signedIn(t, server.URL)

	var stdout, stderr bytes.Buffer
	code := Run([]string{"spec", "nothing-here", "--cloud"}, &stdout, &stderr)

	if code != 1 || stderr.String() != "sourceant: No spec called nothing-here\n" {
		t.Errorf("exited %d: %q", code, stderr.String())
	}
}

func TestPushSendsThisMachinesSourceAndPrintsTheCloudLink(t *testing.T) {
	server, calls := hosted(t, map[string]string{"put_spec": "mcp-put-spec.json"})
	signedIn(t, server.URL)
	run := running(t, map[string]answer{
		"/api/specs/shoplite-checkout": {body: fixture(t, "agent-approved.json")},
	})

	stdout, stderr, code := run("spec", "push", "shoplite-checkout")

	if code != 0 {
		t.Fatalf("exited %d: %s", code, stderr)
	}
	var local struct {
		Data struct {
			Source string `json:"source"`
		} `json:"data"`
	}
	_ = json.Unmarshal(fixture(t, "agent-approved.json"), &local)
	sent := (*calls)[0]
	if sent.tool != "put_spec" || sent.arguments["id"] != "shoplite-checkout" || sent.arguments["source"] != local.Data.Source {
		t.Errorf("sent %s %v", sent.tool, sent.arguments["id"])
	}
	if !strings.Contains(stdout, "as a draft") || !strings.Contains(stdout, "https://app.sourceant.ai/requirements/shoplite-checkout") {
		t.Errorf("said:\n%s", stdout)
	}
}

func TestPushingAnUnchangedSpecSaysItIsStillApproved(t *testing.T) {
	server, _ := hosted(t, map[string]string{"put_spec": "mcp-put-spec-approved.json"})
	signedIn(t, server.URL)
	run := running(t, map[string]answer{
		"/api/specs/shoplite-checkout": {body: fixture(t, "agent-approved.json")},
	})

	stdout, stderr, code := run("spec", "push", "shoplite-checkout")

	if code != 0 {
		t.Fatalf("exited %d: %s", code, stderr)
	}
	if strings.Contains(stdout, "as a draft") || !strings.Contains(stdout, "still approved") {
		t.Errorf("said:\n%s", stdout)
	}
}

func TestVerifyInTheCloudSaysWhichRequirementsItDoesNotKnow(t *testing.T) {
	server, calls := hosted(t, map[string]string{"record_test_results": "mcp-record-unapproved.json"})
	signedIn(t, server.URL)

	var stdout, stderr bytes.Buffer
	code := Run([]string{"verify", "--cloud", "--junit", "testdata/pytest-junit.xml", "--source", "ci/41"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("exited %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "no approved requirement by this name") || !strings.Contains(stdout.String(), "0 recorded, 1 failing, 3 unknown") {
		t.Errorf("said:\n%s", stdout.String())
	}
	if (*calls)[0].arguments["source_ref"] != "ci/41" {
		t.Errorf("sent %v", (*calls)[0].arguments)
	}
}

func TestTheCloudNeedsASignInFirst(t *testing.T) {
	t.Setenv("SOURCEANT_INSTALL_HOME", t.TempDir())
	t.Setenv(EnvCloudToken, "")

	var stdout, stderr bytes.Buffer
	code := Run([]string{"specs", "--cloud"}, &stdout, &stderr)

	if code != 1 || !strings.Contains(stderr.String(), "Run sourceant login --token") {
		t.Errorf("exited %d: %s", code, stderr.String())
	}
}
