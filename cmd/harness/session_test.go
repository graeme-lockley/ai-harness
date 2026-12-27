package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
)

const sessionFileJSON = `{"path":"dir/a.txt","size":6,"version":"v1","binary":false,"truncated":false,"content":"hello\n"}`

func TestSessionCat(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, sessionFileJSON))
	code, out, errOut := harness("session", "cat", "--project", "acme/tools", "--board", "build", "dir/a.txt", "--addr", ts.URL)
	if code != 0 || out != "hello\n" || errOut != "" {
		t.Fatalf("cat = %d %q %q", code, out, errOut)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/file?project=acme%2Ftools&board=build&path=dir%2Fa.txt" {
		t.Fatalf("requests %v", *got)
	}

	// Binary prints nothing.
	ts, _ = apiServer(t, reply(http.StatusOK, `{"path":"bin","size":5,"version":"v1","binary":true,"truncated":false,"content":"hidden"}`))
	if code, out, errOut := harness("session", "cat", "--project", "p", "--board", "build", "bin", "--addr", ts.URL); code != 0 || out != "" || errOut != "" {
		t.Fatalf("binary cat = %d %q %q", code, out, errOut)
	}

	// Truncated prints the content plus a stderr note.
	ts, _ = apiServer(t, reply(http.StatusOK, `{"path":"big","size":2000000,"version":"v1","binary":false,"truncated":true,"content":"abc"}`))
	if code, out, errOut := harness("session", "cat", "--project", "p", "--board", "build", "big", "--addr", ts.URL); code != 0 || out != "abc" || errOut != "(the first 3 of 2000000 bytes)\n" {
		t.Fatalf("truncated cat = %d %q %q", code, out, errOut)
	}
}

func TestSessionProjectResolution(t *testing.T) {
	// One served project and one served board: resolve the project from GET /health, then the
	// board from GET /boards?project=..., before the session file request.
	ts, got := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, http.StatusOK, `{"projects":[{"name":"acme/tools"}]}`)
		case "/boards":
			writeJSON(w, http.StatusOK, `{"projects":[{"name":"acme/tools","boards":[{"id":"build"}]}]}`)
		case "/session/file":
			writeJSON(w, http.StatusOK, sessionFileJSON)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	code, out, errOut := harness("session", "cat", "dir/a.txt", "--addr", ts.URL)
	if code != 0 || out != "hello\n" || errOut != "" {
		t.Fatalf("resolved cat = %d %q %q", code, out, errOut)
	}
	if len(*got) != 3 || !strings.HasPrefix((*got)[0], "GET /health?") ||
		!strings.HasPrefix((*got)[1], "GET /boards?project=acme%2Ftools") ||
		(*got)[2] != "GET /session/file?project=acme%2Ftools&board=build&path=dir%2Fa.txt" {
		t.Fatalf("requests %v", *got)
	}

	// The 503 health payload can still resolve the single project and board.
	ts, got = apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, http.StatusServiceUnavailable, `{"projects":[{"name":"acme/tools"}]}`)
		case "/boards":
			writeJSON(w, http.StatusOK, `{"projects":[{"name":"acme/tools","boards":[{"id":"build"}]}]}`)
		case "/session/file":
			writeJSON(w, http.StatusOK, sessionFileJSON)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if code, out, _ := harness("session", "cat", "dir/a.txt", "--addr", ts.URL); code != 0 || out != "hello\n" {
		t.Fatalf("503 resolved cat = %d %q", code, out)
	}
	if len(*got) != 3 || (*got)[2] != "GET /session/file?project=acme%2Ftools&board=build&path=dir%2Fa.txt" {
		t.Fatalf("503 requests %v", *got)
	}

	for _, tc := range []struct {
		name   string
		handle func(http.ResponseWriter, *http.Request)
		addr   string
		want   string
	}{
		{"none", reply(http.StatusOK, `{"projects":[]}`), "", "no served projects: pass --project owner/repo"},
		{"several", reply(http.StatusOK, `{"projects":[{"name":"a/b"},{"name":"c/d"}]}`), "", "several served projects (a/b, c/d): pass --project owner/repo"},
		{"not JSON", plainText, "", "GET /health:"},
		{"api error", reply(http.StatusInternalServerError, `{"error":{"code":"internal","message":"boom"}}`), "", "internal: boom"},
		{"unreachable", nil, "127.0.0.1:1", "GET /health:"},
	} {
		addr := tc.addr
		if tc.handle != nil {
			ts, _ := apiServer(t, tc.handle)
			addr = ts.URL
		}
		code, _, errOut := harness("session", "cat", "a", "--addr", addr)
		if code != 1 || !strings.Contains(errOut, tc.want) {
			t.Errorf("%s: %d %q", tc.name, code, errOut)
		}
	}
}

func TestSessionBoardResolution(t *testing.T) {
	// Explicit --board wins over HARNESS_BOARD and inference, skips GET /boards, and every
	// non-file and file path uses the same resolver.
	getenvBoard := func(k string) string {
		switch k {
		case "HARNESS_PROJECT":
			return "acme/tools"
		case "HARNESS_BOARD":
			return "ideation"
		}
		return ""
	}
	ts, got := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/session" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, sessionMinimalStatusJSON)
	})
	var stdout, stderr bytes.Buffer
	if code := run([]string{"session", "--board", "build", "--addr", ts.URL}, nil, &stdout, &stderr, getenvBoard, nil); code != 0 || stdout.String() != sessionMinimalRender || stderr.String() != "" {
		t.Fatalf("flag over env = %d %q %q", code, stdout.String(), stderr.String())
	}
	if len(*got) != 1 || (*got)[0] != "GET /session?project=acme%2Ftools&board=build" {
		t.Fatalf("flag over env requests %v", *got)
	}

	ts, got = apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/session/file" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, sessionFileJSON)
	})
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"session", "cat", "--project", "acme/tools", "--board", "build", "dir/a.txt", "--addr", ts.URL}, nil, &stdout, &stderr, getenvBoard, nil); code != 0 || stdout.String() != "hello\n" || stderr.String() != "" {
		t.Fatalf("flag file over env = %d %q %q", code, stdout.String(), stderr.String())
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/file?project=acme%2Ftools&board=build&path=dir%2Fa.txt" {
		t.Fatalf("flag file over env requests %v", *got)
	}

	// HARNESS_BOARD wins over inference and skips GET /boards.
	ts, got = apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/session" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, sessionMinimalStatusJSON)
	})
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"session", "--project", "acme/tools", "--addr", ts.URL}, nil, &stdout, &stderr, getenvBoard, nil); code != 0 || stdout.String() != sessionMinimalRender || stderr.String() != "" {
		t.Fatalf("env over inference = %d %q %q", code, stdout.String(), stderr.String())
	}
	if len(*got) != 1 || (*got)[0] != "GET /session?project=acme%2Ftools&board=ideation" {
		t.Fatalf("env over inference requests %v", *got)
	}

	// The single served board is inferred from GET /boards?project=..., across the snapshot's
	// projects in serving order.
	ts, got = apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/boards":
			writeJSON(w, http.StatusOK, `{"projects":[
				{"name":"other/empty","boards":[]},
				{"name":"acme/tools","boards":[{"id":"build"}]}
			]}`)
		case "/session":
			writeJSON(w, http.StatusOK, sessionMinimalStatusJSON)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"session", "--project", "acme/tools", "--addr", ts.URL}, nil, &stdout, &stderr, getenvEmpty, nil); code != 0 || stdout.String() != sessionMinimalRender || stderr.String() != "" {
		t.Fatalf("inferred board = %d %q %q", code, stdout.String(), stderr.String())
	}
	if len(*got) != 2 || !strings.HasPrefix((*got)[0], "GET /boards?project=acme%2Ftools") ||
		(*got)[1] != "GET /session?project=acme%2Ftools&board=build" {
		t.Fatalf("inferred board requests %v", *got)
	}

	// Several served boards without a flag or env is a usage error listing them, with no
	// session request.
	ts, got = apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/boards" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, `{"projects":[
			{"name":"other/empty","boards":[]},
			{"name":"acme/tools","boards":[{"id":"build"},{"id":"ideation"}]}
		]}`)
	})
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"session", "--project", "acme/tools", "--addr", ts.URL}, nil, &stdout, &stderr, getenvEmpty, nil); code != 2 ||
		!strings.Contains(stderr.String(), "several served boards for acme/tools (build, ideation): pass --board <board>") ||
		!strings.Contains(stderr.String(), "Usage: harness session") {
		t.Fatalf("several boards = %d %q %q", code, stdout.String(), stderr.String())
	}
	if len(*got) != 1 || !strings.HasPrefix((*got)[0], "GET /boards?project=acme%2Ftools") {
		t.Fatalf("several boards requests %v", *got)
	}

	// Zero served boards is a usage error with no session request.
	ts, got = apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/boards" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, `{"projects":[{"name":"acme/tools","boards":[]}]}`)
	})
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"session", "--project", "acme/tools", "--addr", ts.URL}, nil, &stdout, &stderr, getenvEmpty, nil); code != 2 ||
		!strings.Contains(stderr.String(), "no served boards for acme/tools: pass --board <board>") ||
		!strings.Contains(stderr.String(), "Usage: harness session") {
		t.Fatalf("zero boards = %d %q %q", code, stdout.String(), stderr.String())
	}
	if len(*got) != 1 || !strings.HasPrefix((*got)[0], "GET /boards?project=acme%2Ftools") {
		t.Fatalf("zero boards requests %v", *got)
	}

	// GET /boards failures stay ordinary errors (exit 1).
	for _, tc := range []struct {
		name, addr, want string
		handle           func(http.ResponseWriter, *http.Request)
	}{
		{"not JSON", "", "decode boards: not JSON", plainText},
		{"api error", "", "internal: boom", reply(http.StatusInternalServerError, `{"error":{"code":"internal","message":"boom"}}`)},
		{"unreachable", "127.0.0.1:1", "GET /boards:", nil},
	} {
		addr := tc.addr
		if tc.handle != nil {
			server, _ := apiServer(t, tc.handle)
			addr = server.URL
		}
		var errOut bytes.Buffer
		if code := run([]string{"session", "--project", "acme/tools", "--addr", addr}, nil, io.Discard, &errOut, getenvEmpty, nil); code != 1 || !strings.Contains(errOut.String(), tc.want) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, errOut.String())
		}
	}
}

func TestSessionCatErrors(t *testing.T) {
	ts, _ := apiServer(t, reply(http.StatusNotFound, `{"error":{"code":"not_found","message":"no file"}}`))
	if code, _, errOut := harness("session", "cat", "--project", "p", "--board", "build", "missing", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "not_found: no file") {
		t.Errorf("API error: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("session", "cat", "--project", "p", "--board", "build", "a", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode session file") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("session", "cat", "--project", "p", "--board", "build", "a", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /session/file: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, sessionFileJSON))
	var stderr bytes.Buffer
	if code := run([]string{"session", "cat", "--project", "p", "--board", "build", "a", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
}

const sessionTreeJSON = `{"entries":[
	{"name":"src","path":"src","kind":"dir","size":0,"git":"","ignored":false},
	{"name":"a.txt","path":"a.txt","kind":"file","size":12,"git":"??","ignored":true}
]}`

func TestSessionLs(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, sessionTreeJSON))
	code, out, errOut := harness("session", "ls", "--project", "p", "--board", "build", "--addr", ts.URL)
	want := "KIND  PATH   SIZE  GIT  IGNORED\n" +
		"dir   src    0     -    -\n" +
		"file  a.txt  12    ??   yes\n"
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("ls = %d %q %q\nwant %q", code, out, errOut, want)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/tree?project=p&board=build" {
		t.Fatalf("requests %v", *got)
	}

	ts, got = apiServer(t, reply(http.StatusOK, `{"entries":[]}`))
	code, out, _ = harness("session", "ls", "--project", "acme/tools", "--board", "build", "src/gen", "--addr", ts.URL)
	if code != 0 || out != "KIND  PATH  SIZE  GIT  IGNORED\n" {
		t.Fatalf("empty ls = %d %q", code, out)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/tree?project=acme%2Ftools&board=build&path=src%2Fgen" {
		t.Fatalf("requests %v", *got)
	}
}

func TestSessionLsErrors(t *testing.T) {
	ts, _ := apiServer(t, reply(http.StatusForbidden, `{"error":{"code":"forbidden_path","message":"escape"}}`))
	if code, _, errOut := harness("session", "ls", "--project", "p", "--board", "build", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "forbidden_path: escape") {
		t.Errorf("API error: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("session", "ls", "--project", "p", "--board", "build", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode session tree") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("session", "ls", "--project", "p", "--board", "build", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /session/tree: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, sessionTreeJSON))
	var stderr bytes.Buffer
	if code := run([]string{"session", "ls", "--project", "p", "--board", "build", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
}

func TestSessionDiff(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, `{"content":"diff --git a/a b/a\n","truncated":false}`))
	code, out, errOut := harness("session", "diff", "--project", "acme/tools", "--board", "build", "--addr", ts.URL)
	if code != 0 || out != "diff --git a/a b/a\n" || errOut != "" {
		t.Fatalf("diff = %d %q %q", code, out, errOut)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/diff?project=acme%2Ftools&board=build" {
		t.Fatalf("requests %v", *got)
	}

	ts, got = apiServer(t, reply(http.StatusOK, `{"content":"abc","truncated":true}`))
	code, out, errOut = harness("session", "diff", "--project", "p", "--board", "build", "dir/a.txt", "--addr", ts.URL)
	if code != 0 || out != "abc" || errOut != "(truncated at 3 bytes)\n" {
		t.Fatalf("truncated diff = %d %q %q", code, out, errOut)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/diff?project=p&board=build&path=dir%2Fa.txt" {
		t.Fatalf("requests %v", *got)
	}
}

func TestSessionDiffErrors(t *testing.T) {
	ts, _ := apiServer(t, reply(http.StatusInternalServerError, `{"error":{"code":"internal","message":"boom"}}`))
	if code, _, errOut := harness("session", "diff", "--project", "p", "--board", "build", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "internal: boom") {
		t.Errorf("API error: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("session", "diff", "--project", "p", "--board", "build", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode session diff") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("session", "diff", "--project", "p", "--board", "build", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /session/diff: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, `{"content":"x","truncated":false}`))
	var stderr bytes.Buffer
	if code := run([]string{"session", "diff", "--project", "p", "--board", "build", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
}

func TestSessionUsage(t *testing.T) {
	cases := [][]string{
		{"session"},
		{"session", "cat"},
		{"session", "cat", "a", "b"},
		{"session", "ls", "a", "b"},
		{"session", "diff", "a", "b"},
		{"session", "nope"},
		{"session", "nope", "a"},
		{"session", "write", "a"},
	}

	for _, args := range cases {
		if code, _, errOut := harness(args...); code != 2 || !strings.Contains(errOut, "Usage: harness session") {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
	}
	var stdout bytes.Buffer
	if code := run([]string{"session", "-h"}, nil, &stdout, &bytes.Buffer{}, getenvEmpty, nil); code != 0 || !strings.Contains(stdout.String(), "Usage: harness session") {
		t.Errorf("help: %d %q", code, stdout.String())
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"session", "--board"}, "--board requires a value"},
		{[]string{"session", "--nope"}, "unknown argument: --nope"},
	} {
		var stderr bytes.Buffer
		if code := run(tc.args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: %d %q", tc.args, code, stderr.String())
		}
	}
}

const sessionFullStatusJSON = `{"project":"acme/tools","live":true,"busy":true,"model":"reasoning","branch":"main","commit":"abc123","ahead":2,"behind":1,"dirty":2,"files":[{"path":"a.go","xy":"M."},{"path":"b.go","renamed_from":"old.go","xy":"R."}],"context":{"tokens":1200,"limit":200000,"percent":0.6},"started_at":"2026-12-23T10:00:00Z","last_activity":"2026-12-23T10:01:00Z"}`

const sessionMinimalStatusJSON = `{"project":"acme/tools","live":false,"busy":false,"model":"reasoning","branch":"","commit":"","ahead":0,"behind":0,"dirty":0,"files":[]}`

const sessionMinimalRender = "project: acme/tools\nlive: false\nbusy: false\nmodel: reasoning\nbranch: \ncommit: \nahead: 0\nbehind: 0\ndirty: 0\n"

const sessionFullRender = `project: acme/tools
live: true
busy: true
model: reasoning
branch: main
commit: abc123
ahead: 2
behind: 1
dirty: 2
started_at: 2026-12-23T10:00:00Z
last_activity: 2026-12-23T10:01:00Z
context: 1200/200000 (0.6%)
  M. a.go
  R. b.go <- old.go
`

// withSessionAddr appends --addr before any -- separator, since everything after -- is
// message text.
func withSessionAddr(args []string, addr string) []string {
	out := append([]string(nil), args...)
	for i, a := range out {
		if a == "--" {
			out = append(out[:i], append([]string{"--addr", addr}, out[i:]...)...)
			return out
		}
	}
	return append(out, "--addr", addr)
}

func TestRun_SessionStatus(t *testing.T) {
	bodies := []string{sessionFullStatusJSON, sessionMinimalStatusJSON}
	next := 0
	ts, got := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/session" || q.Get("project") != "acme/tools" || q.Get("board") != "build" {
			t.Errorf("unexpected request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		writeJSON(w, http.StatusOK, bodies[next])
		next++
	})
	getenv := func(k string) string {
		switch k {
		case "HARNESS_PROJECT":
			return "acme/tools"
		case "HARNESS_BOARD":
			return "build"
		}
		return ""
	}
	for i, want := range []string{sessionFullRender, sessionMinimalRender} {
		args := []string{"session", "--addr", ts.URL}
		env := getenv
		if i == 1 {
			args = []string{"session", "--project", "acme/tools", "--board", "build", "--addr", ts.URL}
			env = getenvEmpty
		}
		var stdout, stderr bytes.Buffer
		code := run(args, nil, &stdout, &stderr, env, nil)
		if code != 0 || stdout.String() != want || stderr.String() != "" {
			t.Errorf("status = %d %q %q, want %q", code, stdout.String(), stderr.String(), want)
		}
	}
	if len(*got) != 2 {
		t.Errorf("requests = %v", *got)
	}
}

func TestRun_SessionActions(t *testing.T) {
	ts, got := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("project") != "acme/tools" || r.URL.Query().Get("board") != "build" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/session/messages":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			w.WriteHeader(http.StatusAccepted)
		case "/session/abort", "/session/new", "/session/compact", "/session/reset":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			w.WriteHeader(http.StatusAccepted)
		case "/session/model":
			if r.Method != http.MethodPut {
				t.Errorf("method = %s", r.Method)
			}
			writeJSON(w, http.StatusOK, sessionMinimalStatusJSON)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	cases := []struct {
		name string
		args []string
		req  string
		out  string
	}{
		{"send plain", []string{"session", "send", "--project", "acme/tools", "--board", "build", "--", "plain", "text"},
			`POST /session/messages?project=acme%2Ftools&board=build {"text":"plain text"}`, ""},
		{"send steer", []string{"session", "send", "--project", "acme/tools", "--board", "build", "--steer", "--", "hello", "world"},
			`POST /session/messages?project=acme%2Ftools&board=build {"mode":"steer","text":"hello world"}`, ""},
		{"send follow up", []string{"session", "send", "--project", "acme/tools", "--board", "build", "--follow-up", "--", "later"},
			`POST /session/messages?project=acme%2Ftools&board=build {"mode":"follow_up","text":"later"}`, ""},
		{"abort", []string{"session", "abort", "--project", "acme/tools", "--board", "build"},
			`POST /session/abort?project=acme%2Ftools&board=build`, ""},
		{"new", []string{"session", "new", "--project", "acme/tools", "--board", "build"},
			`POST /session/new?project=acme%2Ftools&board=build`, ""},
		{"compact", []string{"session", "compact", "--project", "acme/tools", "--board", "build"},
			`POST /session/compact?project=acme%2Ftools&board=build`, ""},
		{"reset default", []string{"session", "reset", "--project", "acme/tools", "--board", "build"},
			`POST /session/reset?project=acme%2Ftools&board=build {}`, ""},
		{"reset branch", []string{"session", "reset", "--project", "acme/tools", "--board", "build", "--branch", "dev"},
			`POST /session/reset?project=acme%2Ftools&board=build {"branch":"dev"}`, ""},
		{"model", []string{"session", "model", "fast", "--project", "acme/tools", "--board", "build"},
			`PUT /session/model?project=acme%2Ftools&board=build {"model":"fast"}`, sessionMinimalRender},
	}
	for i, tc := range cases {
		code, out, errOut := harness(withSessionAddr(tc.args, ts.URL)...)
		if code != 0 || out != tc.out || errOut != "" {
			t.Errorf("%s: code=%d out=%q err=%q", tc.name, code, out, errOut)
		}
		if len(*got) != i+1 {
			t.Fatalf("%s: requests = %v", tc.name, *got)
		}
		if want := tc.req; (*got)[i] != want {
			t.Errorf("%s: request = %q, want %q", tc.name, (*got)[i], want)
		}
	}
}

func TestRun_SessionUsage(t *testing.T) {
	cases := [][]string{
		{"session"},
		{"session", "-f"},
		{"session", "--board", "build"},
		{"session", "--project", "acme/tools", "extra"},
		{"session", "send", "--", "hi"},
		{"session", "--project", "acme/tools", "--board", "build", "bogus"},
		{"session", "send", "--project", "acme/tools", "--board", "build"},
		{"session", "send", "--project", "acme/tools", "--board", "build", "--"},
		{"session", "send", "--project", "acme/tools", "--board", "build", "hi"},
		{"session", "send", "--project", "acme/tools", "--board", "build", "--steer", "--follow-up", "--", "hi"},
		{"session", "send", "--project", "acme/tools", "--board", "build", "-f", "--", "hi"},
		{"session", "send", "--project", "acme/tools", "--board", "build", "--branch", "x", "--", "hi"},
		{"session", "abort", "--project", "acme/tools", "--board", "build", "extra"},
		{"session", "abort", "--project", "acme/tools", "--board", "build", "--branch", "x"},
		{"session", "new", "--project", "acme/tools", "--board", "build", "-f"},
		{"session", "compact", "--project", "acme/tools", "--board", "build", "--branch", "x"},
		{"session", "reset", "--project", "acme/tools", "--board", "build", "--steer"},
		{"session", "reset", "--project", "acme/tools", "--board", "build", "extra"},
		{"session", "model", "--project", "acme/tools", "--board", "build"},
		{"session", "model", "--project", "acme/tools", "--board", "build", " "},
		{"session", "model", "--project", "acme/tools", "--board", "build", "fast", "extra"},
		{"session", "model", "--project", "acme/tools", "--board", "build", "fast", "--branch", "x"},
		{"session", "-f", "--project", "acme/tools", "--board", "build", "--branch", "x"},
		{"session", "--project", "acme/tools", "--board", "build", "--"},
	}
	for _, args := range cases {
		var stderr bytes.Buffer
		if code := run(args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "Usage: harness session") {
			t.Errorf("%v: code=%d stderr=%q", args, code, stderr.String())
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"session", "--board"}, "--board requires a value"},
		{[]string{"session", "--nope"}, "unknown argument: --nope"},
	} {
		var stderr bytes.Buffer
		if code := run(tc.args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: code=%d stderr=%q", tc.args, code, stderr.String())
		}
	}
	var stdout bytes.Buffer
	if code := run([]string{"session", "-h"}, nil, &stdout, io.Discard, getenvEmpty, nil); code != 0 || !strings.Contains(stdout.String(), "Usage: harness session") {
		t.Errorf("help: code=%d stdout=%q", code, stdout.String())
	}
	help := stdout.String()
	if got := strings.Count(help, "--board <id>"); got != 6 {
		t.Errorf("session help has %d --board <id> forms, want 6:\n%s", got, help)
	}
	for _, want := range []string{"$HARNESS_BOARD", "only served board", "usage error"} {
		if !strings.Contains(help, want) {
			t.Errorf("session help missing %q:\n%s", want, help)
		}
	}
	var stderr bytes.Buffer
	if code := run([]string{"health", "--"}, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "unknown argument: --") {
		t.Errorf("dash on health: code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_SessionErrors(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		status  int
		body    string
		message string
	}{
		{"status unknown project", []string{"session", "--project", "acme/tools", "--board", "build"}, http.StatusNotFound,
			`{"error":{"code":"unknown_project","message":"no project"}}`, "unknown_project: no project"},
		{"status not JSON", []string{"session", "--project", "acme/tools", "--board", "build"}, http.StatusOK, "nope", "decode session"},
		{"status bad JSON", []string{"session", "--project", "acme/tools", "--board", "build"}, http.StatusOK, `{"project":`, "GET /session: "},
		{"send invalid", []string{"session", "send", "--project", "acme/tools", "--board", "build", "--", "hi"}, http.StatusBadRequest,
			`{"error":{"code":"invalid_request","message":"text is empty"}}`, "invalid_request: text is empty"},
		{"abort unknown project", []string{"session", "abort", "--project", "acme/tools", "--board", "build"}, http.StatusNotFound,
			`{"error":{"code":"unknown_project","message":"no project"}}`, "unknown_project: no project"},
		{"new removed", []string{"session", "new", "--project", "acme/tools", "--board", "build"}, http.StatusConflict,
			`{"error":{"code":"project_removed","message":"removed"}}`, "project_removed: removed"},
		{"compact unavailable", []string{"session", "compact", "--project", "acme/tools", "--board", "build"}, http.StatusServiceUnavailable,
			`{"error":{"code":"store_unavailable","message":"closed"}}`, "store_unavailable: closed"},
		{"reset unknown branch", []string{"session", "reset", "--project", "acme/tools", "--board", "build", "--branch", "nope"}, http.StatusNotFound,
			`{"error":{"code":"unknown_branch","message":"no branch"}}`, "unknown_branch: no branch"},
		{"model unknown", []string{"session", "model", "nope", "--project", "acme/tools", "--board", "build"}, http.StatusBadRequest,
			`{"error":{"code":"unknown_model","message":"no model"}}`, "unknown_model: no model"},
		{"model not JSON", []string{"session", "model", "fast", "--project", "acme/tools", "--board", "build"}, http.StatusOK, "nope", "decode session"},
		{"model bad JSON", []string{"session", "model", "fast", "--project", "acme/tools", "--board", "build"}, http.StatusOK, `{"project":`, "PUT /session/model: "},
	}
	for _, tc := range cases {
		ts, _ := apiServer(t, func(w http.ResponseWriter, _ *http.Request) {
			if strings.HasPrefix(tc.body, "{") {
				w.Header().Set("Content-Type", "application/json")
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		})
		code, _, errOut := harness(withSessionAddr(tc.args, ts.URL)...)
		if code != 1 || !strings.Contains(errOut, tc.message) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, errOut)
		}
	}

	for _, tc := range []struct {
		name string
		args []string
		op   string
	}{
		{"status", []string{"session", "--project", "acme/tools", "--board", "build"}, "GET /session: "},
		{"send", []string{"session", "send", "--project", "acme/tools", "--board", "build", "--", "hi"}, "POST /session/messages: "},
		{"abort", []string{"session", "abort", "--project", "acme/tools", "--board", "build"}, "POST /session/abort: "},
		{"new", []string{"session", "new", "--project", "acme/tools", "--board", "build"}, "POST /session/new: "},
		{"compact", []string{"session", "compact", "--project", "acme/tools", "--board", "build"}, "POST /session/compact: "},
		{"reset", []string{"session", "reset", "--project", "acme/tools", "--board", "build"}, "POST /session/reset: "},
		{"model", []string{"session", "model", "fast", "--project", "acme/tools", "--board", "build"}, "PUT /session/model: "},
	} {
		code, _, errOut := harness(withSessionAddr(tc.args, "127.0.0.1:1")...)
		if code != 1 || !strings.Contains(errOut, tc.op) {
			t.Errorf("%s unreachable: code=%d stderr=%q", tc.name, code, errOut)
		}
	}

	ok, _ := apiServer(t, reply(http.StatusOK, sessionFullStatusJSON))
	var stderr bytes.Buffer
	if code := run([]string{"session", "--project", "acme/tools", "--board", "build", "--addr", ok.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("status write fail: code=%d stderr=%q", code, stderr.String())
	}
	ts, _ := apiServer(t, reply(http.StatusOK, sessionMinimalStatusJSON))
	if code := run([]string{"session", "model", "fast", "--project", "acme/tools", "--board", "build", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("model write fail: code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_SessionFollowInterrupted(t *testing.T) {
	cancel, _ := stubWatch(t, 0)
	ts, _ := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/session" || r.URL.Query().Get("project") != "acme/tools" || r.URL.Query().Get("board") != "build" {
			t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ctx := r.Context()
		for _, m := range []string{
			`{"type":"status","ts":"t","data":{}}`,
			`{"type":"entry","ts":"t","data":{"entry":{"at":"t","kind":"text","text":"one"}}}`,
			`{"type":"entry","ts":"t","data":{"entry":{"at":"t","kind":"user","text":"go","mode":"steer"}}}`,
			`{"type":"entry","ts":"t","data":{"entry":{"at":"t","kind":"tool","name":"bash"}}}`,
			`{"type":"entry","ts":"t","data":{"entry":{"at":"t","kind":"settled"}}}`,
		} {
			if c.Write(ctx, websocket.MessageText, []byte(m)) != nil {
				return
			}
		}
		<-ctx.Done()
	})
	out := &syncBuffer{}
	done := make(chan int)
	go func() {
		done <- run([]string{"session", "--project", "acme/tools", "--board", "build", "-f", "--addr", ts.URL}, nil, out, io.Discard, getenvEmpty, nil)
	}()
	want := "assistant: one\noperator (steer): go\ntool bash\npi: settled\n"
	deadline := time.Now().Add(5 * time.Second)
	for out.String() != want {
		if time.Now().After(deadline) {
			t.Fatalf("followed %q, want %q", out.String(), want)
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("Ctrl-C = %d", code)
	}
}

func TestRun_SessionFollowErrors(t *testing.T) {
	refused, refusedGot := apiServer(t, reply(http.StatusNotFound, `{"error":{"code":"unknown_project","message":"no project"}}`))
	closed, closedGot := logStream(t, websocket.StatusGoingAway,
		`{"type":"entry","ts":"t","data":{"entry":{"at":"t","kind":"text","text":"one"}}}`)
	dropped, _ := logStream(t, 0)
	garbled, _ := logStream(t, websocket.StatusNormalClosure, `nope`)
	for _, tc := range []struct {
		name, addr, message string
	}{
		{"refused", refused.URL, "unknown_project: no project"},
		{"closed", closed.URL, "session stream closed: server stopping (1001)"},
		{"dropped", dropped.URL, "session stream: "},
		{"garbled", garbled.URL, "decode session message"},
		{"unreachable", "127.0.0.1:1", "GET /ws/session: "},
	} {
		if code, _, errOut := harness("session", "--project", "acme/tools", "--board", "build", "-f", "--addr", tc.addr); code != 1 || !strings.Contains(errOut, tc.message) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, errOut)
		}
	}
	if len(*refusedGot) != 1 || !strings.Contains((*refusedGot)[0], "project=acme%2Ftools") || !strings.Contains((*refusedGot)[0], "board=build") {
		t.Errorf("refused request = %v", *refusedGot)
	}
	if len(*closedGot) != 1 || !strings.Contains((*closedGot)[0], "project=acme%2Ftools") || !strings.Contains((*closedGot)[0], "board=build") {
		t.Errorf("closed request = %v", *closedGot)
	}
	if code, _, errOut := harness("session", "--project", "acme/tools", "--board", "build", "--follow", "--addr", dropped.URL); code != 1 || !strings.Contains(errOut, "session stream: ") {
		t.Errorf("--follow alias: code=%d stderr=%q", code, errOut)
	}

	ts, _ := logStream(t, websocket.StatusNormalClosure,
		`{"type":"entry","ts":"t","data":{"entry":{"at":"t","kind":"text","text":"one"}}}`)
	var stderr bytes.Buffer
	if code := run([]string{"session", "--project", "acme/tools", "--board", "build", "-f", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: code=%d stderr=%q", code, stderr.String())
	}
}

func TestSessionEntryText(t *testing.T) {
	cases := []struct {
		entry api.TranscriptEntry
		want  string
	}{
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindText, Text: "hi"}, "assistant: hi\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindTool, Name: "bash"}, "tool bash\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindTool, Error: true, Result: "boom"}, "tool failed: boom\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindTool}, ""},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindSettled, Aborted: true}, "pi: settled (aborted)\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindSettled}, "pi: settled\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindUser, Text: "hi", Mode: api.TranscriptEntryModePrompt}, "operator (prompt): hi\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindUser, Text: "hi", Mode: api.TranscriptEntryModeSteer}, "operator (steer): hi\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindUser, Text: "hi", Mode: api.TranscriptEntryModeFollowUp}, "operator (follow_up): hi\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindUser, Text: "hi"}, "operator: hi\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindThinking, Text: "deep"}, "deep\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindError, Message: "boom"}, "boom\n"},
		{api.TranscriptEntry{Kind: api.TranscriptEntryKindNote}, ""},
	}
	for _, tc := range cases {
		if got := sessionEntryText(tc.entry); got != tc.want {
			t.Errorf("sessionEntryText(%+v) = %q, want %q", tc.entry, got, tc.want)
		}
	}
}
