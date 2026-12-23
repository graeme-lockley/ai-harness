package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

const sessionFileJSON = `{"path":"dir/a.txt","size":6,"version":"v1","binary":false,"truncated":false,"content":"hello\n"}`

func TestSessionCat(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, sessionFileJSON))
	code, out, errOut := harness("session", "cat", "--project", "acme/tools", "dir/a.txt", "--addr", ts.URL)
	if code != 0 || out != "hello\n" || errOut != "" {
		t.Fatalf("cat = %d %q %q", code, out, errOut)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/file?project=acme%2Ftools&path=dir%2Fa.txt" {
		t.Fatalf("requests %v", *got)
	}

	// Binary prints nothing.
	ts, _ = apiServer(t, reply(http.StatusOK, `{"path":"bin","size":5,"version":"v1","binary":true,"truncated":false,"content":"hidden"}`))
	if code, out, errOut := harness("session", "cat", "--project", "p", "bin", "--addr", ts.URL); code != 0 || out != "" || errOut != "" {
		t.Fatalf("binary cat = %d %q %q", code, out, errOut)
	}

	// Truncated prints the content plus a stderr note.
	ts, _ = apiServer(t, reply(http.StatusOK, `{"path":"big","size":2000000,"version":"v1","binary":false,"truncated":true,"content":"abc"}`))
	if code, out, errOut := harness("session", "cat", "--project", "p", "big", "--addr", ts.URL); code != 0 || out != "abc" || errOut != "(the first 3 of 2000000 bytes)\n" {
		t.Fatalf("truncated cat = %d %q %q", code, out, errOut)
	}
}

func TestSessionProjectResolution(t *testing.T) {
	// One served project: --project is resolved from GET /health.
	ts, got := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, http.StatusOK, `{"projects":[{"name":"acme/tools"}]}`)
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
	if len(*got) != 2 || !strings.HasPrefix((*got)[0], "GET /health?") ||
		!strings.Contains((*got)[1], "project=acme%2Ftools") {
		t.Fatalf("requests %v", *got)
	}

	// The 503 health payload can still resolve the single project.
	ts, _ = apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			writeJSON(w, http.StatusServiceUnavailable, `{"projects":[{"name":"acme/tools"}]}`)
			return
		}
		writeJSON(w, http.StatusOK, sessionFileJSON)
	})
	if code, out, _ := harness("session", "cat", "dir/a.txt", "--addr", ts.URL); code != 0 || out != "hello\n" {
		t.Fatalf("503 resolved cat = %d %q", code, out)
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

func TestSessionCatErrors(t *testing.T) {
	ts, _ := apiServer(t, reply(http.StatusNotFound, `{"error":{"code":"not_found","message":"no file"}}`))
	if code, _, errOut := harness("session", "cat", "--project", "p", "missing", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "not_found: no file") {
		t.Errorf("API error: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("session", "cat", "--project", "p", "a", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode session file") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("session", "cat", "--project", "p", "a", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /session/file: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, sessionFileJSON))
	var stderr bytes.Buffer
	if code := run([]string{"session", "cat", "--project", "p", "a", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
}

const sessionTreeJSON = `{"entries":[
	{"name":"src","path":"src","kind":"dir","size":0,"git":"","ignored":false},
	{"name":"a.txt","path":"a.txt","kind":"file","size":12,"git":"??","ignored":true}
]}`

func TestSessionLs(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, sessionTreeJSON))
	code, out, errOut := harness("session", "ls", "--project", "p", "--addr", ts.URL)
	want := "KIND  PATH   SIZE  GIT  IGNORED\n" +
		"dir   src    0     -    -\n" +
		"file  a.txt  12    ??   yes\n"
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("ls = %d %q %q\nwant %q", code, out, errOut, want)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/tree?project=p" {
		t.Fatalf("requests %v", *got)
	}

	ts, got = apiServer(t, reply(http.StatusOK, `{"entries":[]}`))
	code, out, _ = harness("session", "ls", "--project", "acme/tools", "src/gen", "--addr", ts.URL)
	if code != 0 || out != "KIND  PATH  SIZE  GIT  IGNORED\n" {
		t.Fatalf("empty ls = %d %q", code, out)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/tree?project=acme%2Ftools&path=src%2Fgen" {
		t.Fatalf("requests %v", *got)
	}
}

func TestSessionLsErrors(t *testing.T) {
	ts, _ := apiServer(t, reply(http.StatusForbidden, `{"error":{"code":"forbidden_path","message":"escape"}}`))
	if code, _, errOut := harness("session", "ls", "--project", "p", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "forbidden_path: escape") {
		t.Errorf("API error: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("session", "ls", "--project", "p", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode session tree") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("session", "ls", "--project", "p", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /session/tree: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, sessionTreeJSON))
	var stderr bytes.Buffer
	if code := run([]string{"session", "ls", "--project", "p", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
}

func TestSessionDiff(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, `{"content":"diff --git a/a b/a\n","truncated":false}`))
	code, out, errOut := harness("session", "diff", "--project", "acme/tools", "--addr", ts.URL)
	if code != 0 || out != "diff --git a/a b/a\n" || errOut != "" {
		t.Fatalf("diff = %d %q %q", code, out, errOut)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/diff?project=acme%2Ftools" {
		t.Fatalf("requests %v", *got)
	}

	ts, got = apiServer(t, reply(http.StatusOK, `{"content":"abc","truncated":true}`))
	code, out, errOut = harness("session", "diff", "--project", "p", "dir/a.txt", "--addr", ts.URL)
	if code != 0 || out != "abc" || errOut != "(truncated at 3 bytes)\n" {
		t.Fatalf("truncated diff = %d %q %q", code, out, errOut)
	}
	if len(*got) != 1 || (*got)[0] != "GET /session/diff?project=p&path=dir%2Fa.txt" {
		t.Fatalf("requests %v", *got)
	}
}

func TestSessionDiffErrors(t *testing.T) {
	ts, _ := apiServer(t, reply(http.StatusInternalServerError, `{"error":{"code":"internal","message":"boom"}}`))
	if code, _, errOut := harness("session", "diff", "--project", "p", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "internal: boom") {
		t.Errorf("API error: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("session", "diff", "--project", "p", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode session diff") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("session", "diff", "--project", "p", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /session/diff: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, `{"content":"x","truncated":false}`))
	var stderr bytes.Buffer
	if code := run([]string{"session", "diff", "--project", "p", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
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
}
