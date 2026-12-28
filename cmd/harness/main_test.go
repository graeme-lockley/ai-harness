package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

func TestBaseURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"127.0.0.1:8741", "http://127.0.0.1:8741"},
		{" 127.0.0.1:9 ", "http://127.0.0.1:9"},
		{"http://127.0.0.1:8741", "http://127.0.0.1:8741"},
		{"http://127.0.0.1:8741/", "http://127.0.0.1:8741"},
		{"https://example.test", "https://example.test"},
	}
	for _, tc := range cases {
		if got := baseURL(tc.in); got != tc.want {
			t.Errorf("baseURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRun_NoArgs(t *testing.T) {
	var stderr bytes.Buffer
	if code := run(nil, nil, io.Discard, &stderr, getenvEmpty, http.DefaultClient); code != 2 || !strings.Contains(stderr.String(), "Usage:") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_HelpVariants(t *testing.T) {
	for _, cmd := range []string{"help", "-h", "--help"} {
		if code := run([]string{cmd}, nil, io.Discard, io.Discard, getenvEmpty, http.DefaultClient); code != 0 {
			t.Fatalf("%s: code = %d", cmd, code)
		}
	}
}

func TestRun_HelpSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, nil, &stdout, &stderr, getenvEmpty, http.DefaultClient); code != 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "Usage: harness <command>") {
		t.Fatalf("bare help: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	for name, want := range commandUsage {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"help", name}, nil, &stdout, &stderr, getenvEmpty, http.DefaultClient); code != 0 || stderr.Len() != 0 || stdout.String() != want+"\n" {
			t.Errorf("help %s: code=%d stdout=%q stderr=%q", name, code, stdout.String(), stderr.String())
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"help", "nope"}, nil, &stdout, &stderr, getenvEmpty, http.DefaultClient); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "unknown command: nope") || !strings.Contains(stderr.String(), "Usage: harness <command>") {
		t.Errorf("help nope: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"help", "health", "extra"}, nil, &stdout, &stderr, getenvEmpty, http.DefaultClient); code != 2 || stdout.Len() != 0 || strings.TrimSpace(stderr.String()) != "usage: harness help [<command>]" {
		t.Errorf("help health extra: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	for _, flag := range []string{"--help", "-h"} {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"health", flag}, nil, &stdout, &stderr, getenvEmpty, http.DefaultClient); code != 0 || stderr.Len() != 0 || stdout.String() != commandUsage["health"]+"\n" {
			t.Errorf("health %s: code=%d stdout=%q stderr=%q", flag, code, stdout.String(), stderr.String())
		}
	}
}

func TestUsageDocumentsHarnessBoard(t *testing.T) {
	var stdout bytes.Buffer
	usage(&stdout)
	want := "HARNESS_BOARD         default --board for session commands (set by the harness in a board session)"
	if !strings.Contains(stdout.String(), want) {
		t.Errorf("root usage missing %q:\n%s", want, stdout.String())
	}
}

func TestRun_UnknownCommand(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"nope"}, nil, io.Discard, &stderr, getenvEmpty, http.DefaultClient); code != 2 || !strings.Contains(stderr.String(), "unknown command") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_CommandHelp(t *testing.T) {
	for _, args := range [][]string{{"health", "-h"}, {"project", "--help"}} {
		var stdout bytes.Buffer
		if code := run(args, nil, &stdout, io.Discard, getenvEmpty, http.DefaultClient); code != 0 || !strings.Contains(stdout.String(), "Usage: harness "+args[0]) {
			t.Fatalf("%v: code=%d stdout=%q", args, code, stdout.String())
		}
	}
	var stderr bytes.Buffer
	if code := run([]string{"help"}, nil, io.Discard, &stderr, getenvEmpty, http.DefaultClient); code != 0 ||
		!strings.Contains(stderr.String(), "replace a card's content (any column; refused while a command runs)") {
		t.Fatalf("help: code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_ArgumentErrors(t *testing.T) {
	cases := []struct {
		args []string
		msg  string
	}{
		{[]string{"health", "--weird"}, "unknown argument"},
		{[]string{"health", "--addr"}, "--addr requires"},
		{[]string{"health", "extra"}, "Usage: harness health"},
		{[]string{"project"}, "Usage: harness project"},
		{[]string{"project", "remove", "x"}, "Usage: harness project"},
	}
	for _, tc := range cases {
		var stderr bytes.Buffer
		if code := run(tc.args, nil, io.Discard, &stderr, getenvEmpty, http.DefaultClient); code != 2 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%v: code=%d stderr=%q", tc.args, code, stderr.String())
		}
	}
}

func healthServer(t *testing.T, status int) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(api.Health{Status: "ok", Listen: "127.0.0.1:1", Projects: []api.HealthProject{}})
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestRun_HealthSuccess(t *testing.T) {
	ts := healthServer(t, http.StatusOK)
	var stdout bytes.Buffer
	if code := run([]string{"health", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	var h api.Health
	if err := json.Unmarshal(stdout.Bytes(), &h); err != nil || h.Status != "ok" {
		t.Fatalf("stdout %q err %v", stdout.String(), err)
	}
}

func TestRun_HealthFromEnv(t *testing.T) {
	ts := healthServer(t, http.StatusOK)
	getenv := func(k string) string {
		if k == "HARNESS_ADDR" {
			return ts.URL
		}
		return ""
	}
	if code := run([]string{"health"}, nil, io.Discard, io.Discard, getenv, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
}

func TestRun_HealthUnavailablePrintsBodyAndExits1(t *testing.T) {
	ts := healthServer(t, http.StatusServiceUnavailable)
	var stdout, stderr bytes.Buffer
	code := run([]string{"health", "--addr", ts.URL}, nil, &stdout, &stderr, getenvEmpty, ts.Client())
	if code != 1 || !strings.Contains(stdout.String(), `"listen"`) || !strings.Contains(stderr.String(), "unavailable") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestRun_HealthRequestError(t *testing.T) {
	code := run([]string{"health", "--addr", "127.0.0.1:1"}, nil, io.Discard, io.Discard, getenvEmpty, &http.Client{Timeout: 50 * time.Millisecond})
	if code != 1 {
		t.Fatalf("code = %d", code)
	}
}

func TestCmdHealth_Errors(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer other.Close()
	if err := cmdHealth(io.Discard, other.Client(), other.URL); err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("non-OK: %v", err)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	}))
	defer bad.Close()
	if err := cmdHealth(io.Discard, bad.Client(), bad.URL); err == nil || !strings.Contains(err.Error(), "decode health") {
		t.Errorf("not json: %v", err)
	}

	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{"))
	}))
	defer badJSON.Close()
	if err := cmdHealth(io.Discard, badJSON.Client(), badJSON.URL); err == nil || !strings.Contains(err.Error(), "GET /health") {
		t.Errorf("bad json: %v", err)
	}

	ok := healthServer(t, http.StatusOK)
	if err := cmdHealth(errWriter{}, ok.Client(), ok.URL); err == nil {
		t.Error("expected print error")
	}
	if err := cmdHealth(io.Discard, nil, ok.URL); err != nil {
		t.Errorf("nil client: %v", err)
	}
}

func TestNewClient_Timeout(t *testing.T) {
	var got time.Duration
	seen := func(c *http.Client) *http.Client {
		c.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			dl, _ := r.Context().Deadline()
			got = time.Until(dl)
			return nil, errors.New("stop")
		})
		return c
	}
	_ = cmdHealth(io.Discard, seen(&http.Client{}), "example.test")
	if got <= 0 || got > 5*time.Second {
		t.Errorf("default timeout not applied: %v", got)
	}
}

func TestCmdHealth_ReadBodyError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(errReader{}), Header: make(http.Header)}, nil
	})}
	if err := cmdHealth(io.Discard, client, "example.test"); err == nil {
		t.Error("expected read body error")
	}
}

func projectServer(t *testing.T, status int, body string) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req api.ProjectAddRequest
		if r.Method != http.MethodPost || r.URL.Path != "/projects" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Url == "" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if strings.HasPrefix(body, "{") {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestRun_ProjectAdd(t *testing.T) {
	body := `{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools","url":"https://github.com/acme/tools","position":0,"state":"serving","boards":[]}`
	for _, status := range []int{http.StatusCreated, http.StatusOK} {
		ts := projectServer(t, status, body)
		var stdout bytes.Buffer
		code := run([]string{"project", "add", "https://github.com/acme/tools", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client())
		if code != 0 || !strings.Contains(stdout.String(), `"acme/tools"`) {
			t.Fatalf("%d: code=%d stdout=%q", status, code, stdout.String())
		}
	}
}

func TestRun_ProjectAddErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		msg    string
	}{
		{"api error", http.StatusUnprocessableEntity, `{"error":{"code":"not_a_harness_project","message":"no harness.yaml"}}`, "not_a_harness_project: no harness.yaml"},
		{"non-api error", http.StatusInternalServerError, `oops`, "500"},
		{"not json", http.StatusOK, `nope`, "decode project"},
		{"bad json", http.StatusOK, `{`, "POST /projects"},
	}
	for _, tc := range cases {
		ts := projectServer(t, tc.status, tc.body)
		var stderr bytes.Buffer
		code := run([]string{"project", "add", "https://github.com/acme/tools", "--addr", ts.URL}, nil, io.Discard, &stderr, getenvEmpty, ts.Client())
		if code != 1 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, stderr.String())
		}
	}

	code := run([]string{"project", "add", "https://github.com/acme/tools", "--addr", "127.0.0.1:1"}, nil, io.Discard, io.Discard, getenvEmpty, &http.Client{Timeout: 50 * time.Millisecond})
	if code != 1 {
		t.Errorf("unreachable: code = %d", code)
	}
}

func TestMain_CoversEntrypoint(t *testing.T) {
	oldExit := osExit
	oldArgs := os.Args
	t.Cleanup(func() {
		osExit = oldExit
		os.Args = oldArgs
	})
	var code int
	osExit = func(c int) { code = c }
	os.Args = []string{"harness", "help"}
	main()
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
}

func getenvEmpty(string) string { return "" }

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write fail") }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func boardsServer(t *testing.T, status int, body string) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/boards" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if strings.HasPrefix(body, "{") {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts
}

const boardsBody = `{"projects":[
 {"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools","boards":[
  {"id":"build","priority":2,"state":"valid","errors":[],"entry":"intake","draft":[{"id":"d1"},{"id":"d2"}],"closed":[],"stranded":[{"id":"c9"}],"columns":[
   {"id":"intake","wip":null,"action":"human","gates":[],"ready":[{"id":"c1"}],"doing":[],"done":[],"published":[]},
   {"id":"implement","wip":2,"action":"agent","gates":["unit"],"ready":[],"doing":[{"id":"c2","failed":true}],"done":[{"id":"c3","failed":true}],"published":[],"full":true}]},
  {"id":"ideas","priority":1,"state":"invalid","errors":["entry \"x\" is not a column of this board"],"entry":"","closed":[],"stranded":[],"columns":[]}]},
 {"id":"7e492a7c-bb12-46a1-bf88-c96427f02a33","name":"other/empty","boards":[]}]}`

func TestRun_Status(t *testing.T) {
	ts := boardsServer(t, http.StatusOK, boardsBody)
	var stdout bytes.Buffer
	if code := run([]string{"status", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	want := `acme/tools
  build (priority 2)
    intake            wip unlimited  ready 1  doing 0  done 0  published 0
    implement (full)  wip 2          ready 0  doing 1  done 1  published 0  failed 2
    draft 2           closed 0       stranded 1
  ideas (priority 1) invalid:
    - entry "x" is not a column of this board
other/empty
  no boards
`
	if stdout.String() != want {
		t.Errorf("status output:\n%s\nwant:\n%s", stdout.String(), want)
	}
}

func TestStatus_ShowsWaitingOn(t *testing.T) {
	body := `{"projects":[{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools","boards":[{"id":"build","priority":2,"state":"valid","errors":[],"entry":"deps",
 "columns":[{"id":"deps","wip":null,"action":"agent","gates":[],"ready":[{"id":"c1","waiting_on":["afca27dd","7a5bb174"]}],
 "doing":[],"done":[],"published":[]}],"draft":[],"closed":[],"stranded":[]}]}]}`
	ts := boardsServer(t, http.StatusOK, body)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"status", "--addr", ts.URL}, nil, &stdout, &stderr, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d stderr=%q", code, stderr.String())
	}
	want := "acme/tools\n  build (priority 2)\n    deps     wip unlimited  ready 1  doing 0  done 0  published 0\n    draft 0  closed 0       stranded 0\n    c1       waits on afca27dd, 7a5bb174\n"
	if stdout.String() != want {
		t.Errorf("status output:\n%s\nwant:\n%s", stdout.String(), want)
	}
}

func TestRun_StatusJSON(t *testing.T) {
	ts := boardsServer(t, http.StatusOK, boardsBody)
	var stdout bytes.Buffer
	if code := run([]string{"status", "--json", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(stdout.Bytes(), &snap); err != nil || len(snap.Projects) != 2 {
		t.Fatalf("stdout %q err %v", stdout.String(), err)
	}
}

func TestRun_StatusNoProjects(t *testing.T) {
	ts := boardsServer(t, http.StatusOK, `{"projects":[]}`)
	var stdout bytes.Buffer
	if code := run([]string{"status", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 || stdout.String() != "no projects registered\n" {
		t.Fatalf("code=%d stdout=%q", code, stdout.String())
	}
}

func TestRun_StatusErrors(t *testing.T) {
	cases := []struct {
		name, body string
		status     int
		msg        string
	}{
		{"store unavailable", `{"error":{"code":"store_unavailable","message":"the store is not open"}}`, http.StatusServiceUnavailable, "store_unavailable: the store is not open"},
		{"not json", "nope", http.StatusOK, "decode boards"},
		{"bad json", "{", http.StatusOK, "GET /boards"},
	}
	for _, tc := range cases {
		ts := boardsServer(t, tc.status, tc.body)
		var stderr bytes.Buffer
		if code := run([]string{"status", "--addr", ts.URL}, nil, io.Discard, &stderr, getenvEmpty, ts.Client()); code != 1 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, stderr.String())
		}
	}

	ok := boardsServer(t, http.StatusOK, boardsBody)
	if err := cmdStatus(errWriter{}, ok.Client(), ok.URL, api.GetBoardsParams{}, false); err == nil {
		t.Error("expected write error")
	}
	var stderr bytes.Buffer
	if code := run([]string{"status", "extra"}, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "Usage: harness status") {
		t.Errorf("extra arg: code=%d stderr=%q", code, stderr.String())
	}
	if code := run([]string{"health", "--json"}, nil, io.Discard, io.Discard, getenvEmpty, nil); code != 2 {
		t.Errorf("--json on health: code=%d", code)
	}
}

func TestRun_ProjectDefaultsFromEnv(t *testing.T) {
	var got []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Query().Get("project"))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"projects":[]}`)
	}))
	defer ts.Close()
	getenv := func(k string) string {
		if k == "HARNESS_PROJECT" {
			return "acme/tools"
		}
		return ""
	}
	for _, args := range [][]string{
		{"status", "--json", "--addr", ts.URL},
		{"status", "--json", "--project", "acme/other", "--addr", ts.URL},
	} {
		if code := run(args, nil, io.Discard, io.Discard, getenv, ts.Client()); code != 0 {
			t.Fatalf("%v: code = %d", args, code)
		}
	}
	if !slices.Equal(got, []string{"acme/tools", "acme/other"}) {
		t.Errorf("projects = %q; want the env default, then the flag over it", got)
	}
}
