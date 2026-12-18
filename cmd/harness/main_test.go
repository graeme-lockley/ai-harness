package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
	if code := run(nil, io.Discard, &stderr, getenvEmpty, http.DefaultClient); code != 2 || !strings.Contains(stderr.String(), "Usage:") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_HelpVariants(t *testing.T) {
	for _, cmd := range []string{"help", "-h", "--help"} {
		if code := run([]string{cmd}, io.Discard, io.Discard, getenvEmpty, http.DefaultClient); code != 0 {
			t.Fatalf("%s: code = %d", cmd, code)
		}
	}
}

func TestRun_UnknownCommand(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"nope"}, io.Discard, &stderr, getenvEmpty, http.DefaultClient); code != 2 || !strings.Contains(stderr.String(), "unknown command") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_CommandHelp(t *testing.T) {
	for _, args := range [][]string{{"health", "-h"}, {"project", "--help"}} {
		var stdout bytes.Buffer
		if code := run(args, &stdout, io.Discard, getenvEmpty, http.DefaultClient); code != 0 || !strings.Contains(stdout.String(), "Usage: harness "+args[0]) {
			t.Fatalf("%v: code=%d stdout=%q", args, code, stdout.String())
		}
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
		if code := run(tc.args, io.Discard, &stderr, getenvEmpty, http.DefaultClient); code != 2 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%v: code=%d stderr=%q", tc.args, code, stderr.String())
		}
	}
}

func healthServer(t *testing.T, status int) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(api.Health{Status: "ok", Listen: "127.0.0.1:1", Projects: []api.HealthProject{}})
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestRun_HealthSuccess(t *testing.T) {
	ts := healthServer(t, http.StatusOK)
	var stdout bytes.Buffer
	if code := run([]string{"health", "--addr", ts.URL}, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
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
	if code := run([]string{"health"}, io.Discard, io.Discard, getenv, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
}

func TestRun_HealthUnavailablePrintsBodyAndExits1(t *testing.T) {
	ts := healthServer(t, http.StatusServiceUnavailable)
	var stdout, stderr bytes.Buffer
	code := run([]string{"health", "--addr", ts.URL}, &stdout, &stderr, getenvEmpty, ts.Client())
	if code != 1 || !strings.Contains(stdout.String(), `"listen"`) || !strings.Contains(stderr.String(), "unavailable") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestRun_HealthRequestError(t *testing.T) {
	code := run([]string{"health", "--addr", "127.0.0.1:1"}, io.Discard, io.Discard, getenvEmpty, &http.Client{Timeout: 50 * time.Millisecond})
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

func TestSend_Errors(t *testing.T) {
	if _, _, err := send(nil, http.MethodGet, "http://a b/", nil); err == nil {
		t.Error("expected request build error")
	}
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(errReader{}), Header: make(http.Header)}, nil
	})}
	if _, _, err := send(client, http.MethodGet, "http://example.test", nil); err == nil || !strings.Contains(err.Error(), "read body") {
		t.Errorf("read body: %v", err)
	}
}

func projectServer(t *testing.T, status int, body string) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req api.ProjectAddRequest
		if r.Method != http.MethodPost || r.URL.Path != "/projects" || json.NewDecoder(r.Body).Decode(&req) != nil || req.URL == "" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestRun_ProjectAdd(t *testing.T) {
	ts := projectServer(t, http.StatusCreated, `{"id":"u1","name":"acme/tools","url":"https://github.com/acme/tools","position":0,"state":"serving","boards":[]}`)
	var stdout bytes.Buffer
	code := run([]string{"project", "add", "https://github.com/acme/tools", "--addr", ts.URL}, &stdout, io.Discard, getenvEmpty, ts.Client())
	if code != 0 || !strings.Contains(stdout.String(), `"acme/tools"`) {
		t.Fatalf("code=%d stdout=%q", code, stdout.String())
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
		{"bad json", http.StatusOK, `nope`, "decode project"},
	}
	for _, tc := range cases {
		ts := projectServer(t, tc.status, tc.body)
		var stderr bytes.Buffer
		code := run([]string{"project", "add", "https://github.com/acme/tools", "--addr", ts.URL}, io.Discard, &stderr, getenvEmpty, ts.Client())
		if code != 1 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, stderr.String())
		}
	}

	code := run([]string{"project", "add", "https://github.com/acme/tools", "--addr", "127.0.0.1:1"}, io.Discard, io.Discard, getenvEmpty, &http.Client{Timeout: 50 * time.Millisecond})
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
