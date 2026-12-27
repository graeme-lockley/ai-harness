package main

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
	"time"
)

const readyCard = `{"id":"74b3edb2-0c70-4ef6-9dfa-c14573065038","title":"Card new","board":"build","template":"story",
 "priority":"normal","created_by":"human","created_at":"2026-12-20T09:00:00Z","fields":{},"facts":{},"body":"## Scope\n",
 "file":"---\nid: 74b3edb2-0c70-4ef6-9dfa-c14573065038\n---\n## Scope\n",
 "project":{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools"},
 "position":{"column":"intake","sub_column":"ready"},"revision":1,"notes":["id is set by the harness"]}`

const draftCard = `{"id":"74b3edb2-0c70-4ef6-9dfa-c14573065038","title":"Card new","board":"build","template":"story",
 "priority":"normal","created_by":"human","created_at":"2026-12-20T09:00:00Z","fields":{},"facts":{},"body":"",
 "file":"---\nid: 74b3edb2\n---\n","project":{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools"},
 "position":{"column":"draft","sub_column":null},"revision":2,"notes":[]}`

// cardServer answers every request with status and body, recording the request line and body.
type cardServer struct {
	*httptest.Server
	got []string
}

func newCardServer(t *testing.T, status int, body string) *cardServer {
	s := &cardServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.got = append(s.got, r.Method+" "+r.URL.Path+" "+string(b))
		if strings.HasPrefix(body, "{") {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func runCard(s *cardServer, stdin io.Reader, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append(args, "--addr", s.URL), stdin, &stdout, &stderr, getenvEmpty, s.Client())
	return code, stdout.String(), stderr.String()
}

func TestCardNew(t *testing.T) {
	file := filepath.Join(t.TempDir(), "card.md")
	if err := os.WriteFile(file, []byte("---\ntitle: Card new\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newCardServer(t, http.StatusCreated, readyCard)
	code, out, errOut := runCard(s, nil, "card", "new", "--board", "build", "--template", "story",
		"--project", "acme/tools", "--from", file, "--submit")
	if code != 0 {
		t.Fatalf("code = %d: %s", code, errOut)
	}
	want := "74b3edb2-0c70-4ef6-9dfa-c14573065038\nposition: intake/ready\nnote: id is set by the harness\n"
	if out != want {
		t.Errorf("stdout = %q", out)
	}
	var req map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(s.got[0], "POST /cards ")), &req); err != nil {
		t.Fatalf("request %q: %v", s.got[0], err)
	}
	if req["project"] != "acme/tools" || req["board"] != "build" || req["template"] != "story" ||
		req["content"] != "---\ntitle: Card new\n---\n" || req["submit"] != true {
		t.Errorf("request = %v", req)
	}

	s = newCardServer(t, http.StatusCreated, draftCard)
	if code, out, _ := runCard(s, nil, "card", "new", "--board", "build", "--template", "story"); code != 0 ||
		out != "74b3edb2-0c70-4ef6-9dfa-c14573065038\nposition: draft\n" || s.got[0] != `POST /cards {"board":"build","template":"story"}` {
		t.Errorf("draft: code=%d stdout=%q request=%q", code, out, s.got)
	}
}

func TestCardNew_RefusesMissingTitle(t *testing.T) {
	body := `{"error":{"code":"missing_title","message":"missing title: title is required"}}`
	s := newCardServer(t, http.StatusUnprocessableEntity, body)
	code, out, errOut := runCard(s, nil, "card", "new", "--board", "build", "--template", "story")
	if code != 1 || out != "" || errOut != "missing_title: missing title: title is required\n" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if len(s.got) != 1 || s.got[0] != `POST /cards {"board":"build","template":"story"}` {
		t.Errorf("requests = %q", s.got)
	}
}

func TestCardEdit_RefusesMissingTitle(t *testing.T) {
	body := `{"error":{"code":"missing_title","message":"missing title: title is required"}}`
	s := newCardServer(t, http.StatusUnprocessableEntity, body)
	code, out, errOut := runCard(s, strings.NewReader("---\ntitle: \"\"\n---\n"), "card", "edit", "74b3")
	if code != 1 || out != "" || errOut != "missing_title: missing title: title is required\n" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if len(s.got) != 1 || s.got[0] != `PUT /cards/74b3/content {"content":"---\ntitle: \"\"\n---\n"}` {
		t.Errorf("requests = %q", s.got)
	}
}

func TestCardSubmitEditShow(t *testing.T) {
	s := newCardServer(t, http.StatusOK, draftCard)
	if code, out, _ := runCard(s, nil, "card", "submit", "74b3"); code != 0 || !strings.HasPrefix(out, "74b3edb2-") {
		t.Errorf("submit: %d %q", code, out)
	}
	if code, _, _ := runCard(s, strings.NewReader("from stdin"), "card", "edit", "74b3"); code != 0 {
		t.Errorf("edit stdin: %d", code)
	}
	file := filepath.Join(t.TempDir(), "card.md")
	if err := os.WriteFile(file, []byte("from file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCard(s, nil, "card", "edit", "74b3", "--from", file); code != 0 {
		t.Errorf("edit file: %d", code)
	}
	if code, out, _ := runCard(s, nil, "card", "show", "74b3"); code != 0 || out != "---\nid: 74b3edb2\n---\nposition: draft\n" {
		t.Errorf("show: %d %q", code, out)
	}
	code, out, _ := runCard(s, nil, "card", "show", "74b3", "--json")
	if code != 0 || !strings.Contains(out, `"revision": 2`) {
		t.Errorf("show --json: %d %q", code, out)
	}
	want := []string{
		"POST /cards/74b3/submit ",
		`PUT /cards/74b3/content {"content":"from stdin"}`,
		`PUT /cards/74b3/content {"content":"from file"}`,
		"GET /cards/74b3 ",
		"GET /cards/74b3 ",
	}
	if strings.Join(s.got, "|") != strings.Join(want, "|") {
		t.Errorf("requests = %q", s.got)
	}
}

func TestCardDelete(t *testing.T) {
	s := newCardServer(t, http.StatusNoContent, "")
	if code, out, errOut := runCard(s, nil, "card", "delete", "74b3"); code != 0 || out != "74b3 deleted\n" {
		t.Errorf("delete: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if len(s.got) != 1 || s.got[0] != "DELETE /cards/74b3 " {
		t.Errorf("requests = %q", s.got)
	}
	for _, tc := range []struct{ code, message string }{
		{"depended_on", "card is depended on"},
		{"running", "card is running action"},
		{"landed", "card has land history"},
	} {
		s = newCardServer(t, http.StatusConflict, `{"error":{"code":"`+tc.code+`","message":"`+tc.message+`"}}`)
		if code, _, errOut := runCard(s, nil, "card", "delete", "74b3"); code != 1 || errOut != tc.code+": "+tc.message+"\n" {
			t.Errorf("refusal %s: %d %q", tc.code, code, errOut)
		}
	}
	var stderr bytes.Buffer
	down := &http.Client{Timeout: 50 * time.Millisecond}
	if code := run([]string{"card", "delete", "74b3", "--addr", "127.0.0.1:1"}, nil, io.Discard, &stderr, getenvEmpty, down); code != 1 || !strings.Contains(stderr.String(), "/cards") {
		t.Errorf("unreachable: %d %q", code, stderr.String())
	}
	s = newCardServer(t, http.StatusNoContent, "")
	stderr.Reset()
	if code := run([]string{"card", "delete", "74b3", "--addr", s.URL}, nil, errWriter{}, &stderr, getenvEmpty, s.Client()); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("write error: %d %q", code, stderr.String())
	}
}

func TestCard_Errors(t *testing.T) {
	commands := [][]string{
		{"card", "new", "--board", "build", "--template", "story"},
		{"card", "submit", "74b3"},
		{"card", "edit", "74b3", "--from", "-"},
		{"card", "show", "74b3"},
	}
	for _, args := range commands {
		s := newCardServer(t, http.StatusConflict, `{"error":{"code":"not_draft","message":"card is not a draft"}}`)
		if code, _, errOut := runCard(s, strings.NewReader("x"), args...); code != 1 || errOut != "not_draft: card is not a draft\n" {
			t.Errorf("%v error response: %d %q", args, code, errOut)
		}
		s = newCardServer(t, http.StatusOK, "plain")
		if args[1] == "new" {
			s = newCardServer(t, http.StatusCreated, "plain")
		}
		if code, _, errOut := runCard(s, strings.NewReader("x"), args...); code != 1 || !strings.Contains(errOut, "decode card: not JSON") {
			t.Errorf("%v not JSON: %d %q", args, code, errOut)
		}
		var stderr bytes.Buffer
		down := &http.Client{Timeout: 50 * time.Millisecond}
		if code := run(append(args, "--addr", "127.0.0.1:1"), strings.NewReader("x"), io.Discard, &stderr, getenvEmpty, down); code != 1 || !strings.Contains(stderr.String(), "/cards") {
			t.Errorf("%v unreachable: %d %q", args, code, stderr.String())
		}
	}
}

func TestCard_ContentAndWriteErrors(t *testing.T) {
	s := newCardServer(t, http.StatusOK, draftCard)
	missing := filepath.Join(t.TempDir(), "missing.md")
	for _, args := range [][]string{
		{"card", "new", "--board", "b", "--template", "t", "--from", missing},
		{"card", "edit", "74b3", "--from", missing},
		{"card", "edit", "74b3"},
	} {
		if code, _, errOut := runCard(s, errReader{}, args...); code != 1 || !strings.Contains(errOut, "read card content") {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
	}
	if len(s.got) != 0 {
		t.Errorf("no request should be sent when content cannot be read: %q", s.got)
	}
	for _, args := range [][]string{{"card", "submit", "74b3"}, {"card", "show", "74b3"}} {
		var stderr bytes.Buffer
		if code := run(append(args, "--addr", s.URL), nil, errWriter{}, &stderr, getenvEmpty, s.Client()); code != 1 || !strings.Contains(stderr.String(), "write fail") {
			t.Errorf("%v write error: %d %q", args, code, stderr.String())
		}
	}
}

func TestCard_Usage(t *testing.T) {
	cases := []struct {
		args []string
		msg  string
	}{
		{[]string{"card"}, "Usage: harness card new"},
		{[]string{"card", "bogus"}, "Usage: harness card new"},
		{[]string{"card", "new", "--board", "build"}, "Usage: harness card new"},
		{[]string{"card", "new", "extra", "--board", "b", "--template", "t"}, "Usage: harness card new"},
		{[]string{"card", "submit"}, "Usage: harness card new"},
		{[]string{"card", "delete"}, "Usage: harness card new"},
		{[]string{"card", "delete", "a", "--json"}, "unknown argument: --json"},
		{[]string{"card", "show", "a", "b"}, "Usage: harness card new"},
		{[]string{"card", "new", "--board"}, "--board requires a value"},
		{[]string{"card", "submit", "a", "--json"}, "unknown argument: --json"},
		{[]string{"card", "show", "a", "--submit"}, "unknown argument: --submit"},
	}
	for _, tc := range cases {
		var stderr bytes.Buffer
		if code := run(tc.args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%v: code=%d stderr=%q", tc.args, code, stderr.String())
		}
	}
	var stdout bytes.Buffer
	if code := run([]string{"card", "new", "-h"}, nil, &stdout, io.Discard, getenvEmpty, nil); code != 0 || !strings.Contains(stdout.String(), "harness card show <card>") {
		t.Errorf("card -h: %d %q", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"card", "--help"}, nil, &stdout, io.Discard, getenvEmpty, nil); code != 0 || !strings.Contains(stdout.String(), "harness card delete <card>") {
		t.Errorf("card --help: %d %q", code, stdout.String())
	}
	var help bytes.Buffer
	if code := run([]string{"help"}, nil, io.Discard, &help, getenvEmpty, nil); code != 0 || !strings.Contains(help.String(), "delete a card in any column and its events") {
		t.Errorf("help delete line: %d %q", code, help.String())
	}
}
