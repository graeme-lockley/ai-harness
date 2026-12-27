package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
)

// freezeServer stands in for the freeze/resume endpoints and records what was posted.
func freezeServer(t *testing.T, status int, body string, got *[]map[string]any, gotPath *[]string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if gotPath != nil {
			*gotPath = append(*gotPath, r.URL.Path)
		}
		if got != nil {
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode body: %v", err)
			}
			*got = append(*got, req)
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

func TestRun_BoardFreeze(t *testing.T) {
	var got []map[string]any
	var paths []string
	body := `{"boards":[{"project":"acme/tools","board":"build","frozen":true,"in_flight":2}]}`
	ts := freezeServer(t, http.StatusOK, body, &got, &paths)

	var stdout bytes.Buffer
	if code := run([]string{"board", "freeze", "build", "--project", "acme/tools", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if want := "froze acme/tools/build: 2 agents in flight\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}

	resumeBody := `{"boards":[{"project":"acme/tools","board":"build","frozen":false,"in_flight":1}]}`
	resumeTS := freezeServer(t, http.StatusOK, resumeBody, &got, &paths)
	stdout.Reset()
	if code := run([]string{"board", "resume", "build", "--project", "acme/tools", "--addr", resumeTS.URL}, nil, &stdout, io.Discard, getenvEmpty, resumeTS.Client()); code != 0 {
		t.Fatalf("resume code = %d", code)
	}
	if want := "resumed acme/tools/build: 1 agent in flight\n"; stdout.String() != want {
		t.Errorf("resume stdout = %q, want %q", stdout.String(), want)
	}

	// HARNESS_PROJECT fills --project for the single-board form.
	getenv := func(k string) string {
		if k == "HARNESS_PROJECT" {
			return "acme/tools"
		}
		return ""
	}
	stdout.Reset()
	if code := run([]string{"board", "freeze", "build", "--addr", ts.URL}, nil, &stdout, io.Discard, getenv, ts.Client()); code != 0 {
		t.Fatalf("env project code = %d", code)
	}
	if len(got) != 3 {
		t.Fatalf("requests = %d, want 3", len(got))
	}
	for i, req := range got {
		if req["project"] != "acme/tools" || req["board"] != "build" {
			t.Errorf("request %d = %v", i, req)
		}
	}
	if len(paths) != 3 || paths[0] != "/boards/freeze" || paths[1] != "/boards/resume" || paths[2] != "/boards/freeze" {
		t.Errorf("paths = %v", paths)
	}
}

func TestRun_BoardFreezeAll(t *testing.T) {
	var got []map[string]any
	body := `{"boards":[
		{"project":"acme/tools","board":"build","frozen":true,"in_flight":2},
		{"project":"acme/other","board":"ideas","frozen":true,"in_flight":0}]}`
	ts := freezeServer(t, http.StatusOK, body, &got, nil)
	getenv := func(k string) string {
		if k == "HARNESS_PROJECT" {
			return "acme/tools"
		}
		return ""
	}
	var stdout bytes.Buffer
	if code := run([]string{"board", "freeze", "--all", "--addr", ts.URL}, nil, &stdout, io.Discard, getenv, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	want := "froze acme/tools/build: 2 agents in flight\nfroze acme/other/ideas: 0 agents in flight\n"
	if stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	if len(got) != 1 || len(got[0]) != 0 {
		t.Errorf("body = %v, want empty object", got)
	}

	empty := freezeServer(t, http.StatusOK, `{"boards":[]}`, nil, nil)
	stdout.Reset()
	if code := run([]string{"board", "resume", "--all", "--addr", empty.URL}, nil, &stdout, io.Discard, getenvEmpty, empty.Client()); code != 0 {
		t.Fatalf("empty code = %d", code)
	}
	if stdout.String() != "no served boards\n" {
		t.Errorf("empty stdout = %q", stdout.String())
	}
}

func TestRun_BoardFreezeBareResolvesProject(t *testing.T) {
	var got []map[string]any
	var paths []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/boards":
			io.WriteString(w, `{"projects":[{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools","boards":[{"id":"build","priority":1,"state":"valid"}]},{"id":"7e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/other","boards":[{"id":"ideas","priority":1,"state":"valid"}]}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/boards/freeze":
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode: %v", err)
			}
			got = append(got, req)
			io.WriteString(w, `{"boards":[{"project":"acme/tools","board":"build","frozen":true,"in_flight":1}]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	var stdout bytes.Buffer
	if code := run([]string{"board", "freeze", "build", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if len(got) != 1 || got[0]["project"] != "acme/tools" || got[0]["board"] != "build" {
		t.Errorf("posted = %v", got)
	}
	if len(paths) != 2 || paths[0] != "GET /boards" || paths[1] != "POST /boards/freeze" {
		t.Errorf("paths = %v", paths)
	}
}

func TestRun_BoardFreezeAmbiguousAndUnknown(t *testing.T) {
	var posts int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			posts++
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{"boards":[]}`)
			return
		}
		io.WriteString(w, `{"projects":[
			{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/one","boards":[{"id":"build","priority":1,"state":"valid"},{"id":"shared","priority":1,"state":"valid"}]},
			{"id":"7e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/two","boards":[{"id":"shared","priority":1,"state":"valid"}]}]}`)
	}))
	defer ts.Close()

	cases := []struct {
		args []string
		msg  string
	}{
		{[]string{"board", "freeze", "shared", "--addr", ts.URL}, "ambiguous_board"},
		{[]string{"board", "freeze", "missing", "--addr", ts.URL}, "unknown_board"},
	}
	for _, tc := range cases {
		var stderr bytes.Buffer
		code := run(tc.args, nil, io.Discard, &stderr, getenvEmpty, ts.Client())
		if code != 1 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%v: code=%d stderr=%q", tc.args, code, stderr.String())
		}
	}
	var stderr bytes.Buffer
	code := run([]string{"board", "freeze", "shared", "--addr", ts.URL}, nil, io.Discard, &stderr, getenvEmpty, ts.Client())
	if code != 1 || !strings.Contains(stderr.String(), "acme/one, acme/two") || !strings.Contains(stderr.String(), "pass --project owner/repo") {
		t.Errorf("ambiguous: code=%d stderr=%q", code, stderr.String())
	}
	stderr.Reset()
	code = run([]string{"board", "freeze", "missing", "--addr", ts.URL}, nil, io.Discard, &stderr, getenvEmpty, ts.Client())
	if code != 1 || !strings.Contains(stderr.String(), `"missing" is not served`) {
		t.Errorf("unknown: code=%d stderr=%q", code, stderr.String())
	}
	if posts != 0 {
		t.Errorf("posted %d times, want 0", posts)
	}
}

func TestRun_BoardFreezeUsage(t *testing.T) {
	cases := [][]string{
		{"board"},
		{"board", "move", "build"},
		{"board", "freeze"},
		{"board", "freeze", "   "},
		{"board", "freeze", "build", "extra"},
		{"board", "freeze", "--all", "build"},
		{"board", "freeze", "--all", "--project", "acme/tools"},
		{"board", "freeze", "--all", "--project", ""},
		{"board", "freeze", "--project", "acme/tools"},
		{"board", "resume"},
	}
	for _, args := range cases {
		var stderr bytes.Buffer
		if code := run(args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "Usage: harness board") {
			t.Errorf("%v: code=%d stderr=%q", args, code, stderr.String())
		}
	}
	for _, args := range [][]string{{"board", "--help"}, {"board", "freeze", "-h"}} {
		var stdout bytes.Buffer
		if code := run(args, nil, &stdout, io.Discard, getenvEmpty, nil); code != 0 || !strings.Contains(stdout.String(), "Usage: harness board") {
			t.Errorf("%v: code=%d stdout=%q", args, code, stdout.String())
		}
	}
}

func TestRun_BoardFreezeErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		msg    string
	}{
		{"invalid request", http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"bad"}}`, "invalid_request: bad"},
		{"unknown project", http.StatusNotFound, `{"error":{"code":"unknown_project","message":"no project"}}`, "unknown_project: no project"},
		{"unknown board", http.StatusNotFound, `{"error":{"code":"unknown_board","message":"no board"}}`, "unknown_board: no board"},
		{"store unavailable", http.StatusServiceUnavailable, `{"error":{"code":"store_unavailable","message":"closed"}}`, "store_unavailable: closed"},
		{"non json success", http.StatusOK, "nope", "decode boards: not JSON"},
		{"non api error", http.StatusInternalServerError, "oops", "500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := freezeServer(t, tc.status, tc.body, nil, nil)
			var stderr bytes.Buffer
			code := run([]string{"board", "freeze", "build", "--project", "acme/tools", "--addr", ts.URL}, nil, io.Discard, &stderr, getenvEmpty, ts.Client())
			if code != 1 || !strings.Contains(stderr.String(), tc.msg) {
				t.Errorf("code=%d stderr=%q, want %q", code, stderr.String(), tc.msg)
			}
		})
	}

	// Transport failures hit both the freeze and resume paths.
	for _, verb := range []string{"freeze", "resume"} {
		var stderr bytes.Buffer
		code := run([]string{"board", verb, "build", "--project", "acme/tools", "--addr", "127.0.0.1:1"}, nil, io.Discard, &stderr, getenvEmpty, &http.Client{Timeout: 50 * time.Millisecond})
		if code != 1 || !strings.Contains(stderr.String(), "POST /boards/"+verb) {
			t.Errorf("%s transport: code=%d stderr=%q", verb, code, stderr.String())
		}
	}

	// A bare board lookup that fails on GET /boards surfaces the error.
	badBoards := boardsServer(t, http.StatusServiceUnavailable, `{"error":{"code":"store_unavailable","message":"closed"}}`)
	var stderr bytes.Buffer
	code := run([]string{"board", "freeze", "build", "--addr", badBoards.URL}, nil, io.Discard, &stderr, getenvEmpty, badBoards.Client())
	if code != 1 || !strings.Contains(stderr.String(), "store_unavailable: closed") {
		t.Errorf("get boards failure: code=%d stderr=%q", code, stderr.String())
	}

	ok := freezeServer(t, http.StatusOK, `{"boards":[{"project":"acme/tools","board":"build","frozen":true,"in_flight":0}]}`, nil, nil)
	c := newClient(ok.Client(), ok.URL)
	if err := cmdBoardFreeze(errWriter{}, c, false, "build", "acme/tools", false); err == nil {
		t.Error("expected freeze write error")
	}
	if err := cmdBoardFreeze(errWriter{}, c, true, "build", "acme/tools", false); err == nil {
		t.Error("expected resume write error")
	}
	if err := cmdBoardFreeze(io.Discard, newClient(ok.Client(), "127.0.0.1:1"), false, "build", "acme/tools", false); err == nil {
		t.Error("expected freeze transport error")
	}
	if err := cmdBoardFreeze(io.Discard, newClient(ok.Client(), "127.0.0.1:1"), true, "build", "acme/tools", false); err == nil {
		t.Error("expected resume transport error")
	}
}

func TestRenderBoardFreeze(t *testing.T) {
	if got := renderBoardFreeze(false, api.BoardFreezeResponse{}); got != "no served boards\n" {
		t.Errorf("empty = %q", got)
	}
	got := renderBoardFreeze(true, api.BoardFreezeResponse{Boards: []api.BoardFreezeState{
		{Project: "acme/tools", Board: "build", InFlight: 0},
		{Project: "acme/tools", Board: "ideas", InFlight: 1},
		{Project: "acme/other", Board: "build", InFlight: 3},
	}})
	want := "resumed acme/tools/build: 0 agents in flight\nresumed acme/tools/ideas: 1 agent in flight\nresumed acme/other/build: 3 agents in flight\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStatus_MarksFrozenBoards(t *testing.T) {
	body := `{"projects":[{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools","boards":[
		{"id":"build","priority":2,"state":"valid","frozen":true,"errors":[],"entry":"intake","draft":[],"closed":[],"stranded":[],"columns":[]},
		{"id":"ideas","priority":1,"state":"invalid","frozen":true,"errors":["bad"],"entry":"","draft":[],"closed":[],"stranded":[],"columns":[]}]}]}`
	ts := boardsServer(t, http.StatusOK, body)
	var stdout bytes.Buffer
	if code := run([]string{"status", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	want := `acme/tools
  build (priority 2) (frozen)
    draft 0  closed 0  stranded 0
  ideas (priority 1) (frozen) invalid:
    - bad
`
	if stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestRun_StatusJSONFrozen(t *testing.T) {
	ts := boardsServer(t, http.StatusOK, `{"projects":[{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools","boards":[
		{"id":"build","priority":1,"state":"valid","frozen":true,"errors":[],"entry":"intake","draft":[],"closed":[],"stranded":[],"columns":[]},
		{"id":"ideas","priority":1,"state":"valid","frozen":false,"errors":[],"entry":"intake","draft":[],"closed":[],"stranded":[],"columns":[]}]}]}`)
	var stdout bytes.Buffer
	if code := run([]string{"status", "--json", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(stdout.Bytes(), &snap); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(snap.Projects) != 1 || len(snap.Projects[0].Boards) != 2 ||
		!snap.Projects[0].Boards[0].Frozen || snap.Projects[0].Boards[1].Frozen {
		t.Errorf("frozen values = %+v", snap)
	}
	if !strings.Contains(stdout.String(), `"frozen": true`) || !strings.Contains(stdout.String(), `"frozen": false`) {
		t.Errorf("json missing frozen: %s", stdout.String())
	}
}

func TestRun_StatusWatchFrozen(t *testing.T) {
	_, _ = stubWatch(t, 1)
	frozenBoard := `{"id":"build","priority":1,"state":"valid","frozen":true,"errors":[],"entry":"intake","draft":[],"closed":[],"stranded":[],"columns":[
	 {"id":"intake","wip":null,"action":"human","gates":[],"ready":[],"doing":[],"done":[],"published":[],"full":false}]}`
	srv := &watchServer{}
	srv.boards = func(round int, w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, watchSnapshot(round, "[]"))
	}
	srv.stream = func(round int, w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		ctx := r.Context()
		msg := fmt.Sprintf(`{"type":"board","ts":"2026-12-20T00:00:00Z","seq":8,"data":{"project":{"id":"p","name":"acme/tools"},"board":%s}}`, frozenBoard)
		_ = c.Write(ctx, websocket.MessageText, []byte(msg))
		_ = c.Close(websocket.StatusNormalClosure, "done")
	}
	ts := srv.start(t)
	var stdout, stderr bytes.Buffer
	if code := run(append(watchArgs, "--addr", ts.URL), nil, &stdout, &stderr, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d stderr = %s", code, stderr.String())
	}
	frames := strings.Split(stdout.String(), "\033[H\033[2J")
	if len(frames) != 3 {
		t.Fatalf("frames = %q", frames)
	}
	if strings.Contains(frames[1], "build (priority 1) (frozen)") {
		t.Errorf("initial active frame marked frozen: %q", frames[1])
	}
	if !strings.Contains(frames[2], "build (priority 1) (frozen)") {
		t.Errorf("streamed frozen frame missing marker: %q", frames[2])
	}
}
