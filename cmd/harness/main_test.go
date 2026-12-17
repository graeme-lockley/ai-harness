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

func TestHealthURL(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"127.0.0.1:8741", "http://127.0.0.1:8741/health"},
		{" 127.0.0.1:9 ", "http://127.0.0.1:9/health"},
		{"http://127.0.0.1:8741", "http://127.0.0.1:8741/health"},
		{"http://127.0.0.1:8741/", "http://127.0.0.1:8741/health"},
		{"https://example.test", "https://example.test/health"},
	}
	for _, tc := range cases {
		if got := healthURL(tc.in); got != tc.want {
			t.Errorf("healthURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRun_NoArgs(t *testing.T) {
	var stderr bytes.Buffer
	code := run(nil, io.Discard, &stderr, getenvEmpty, http.DefaultClient)
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "Usage:") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRun_HelpVariants(t *testing.T) {
	for _, cmd := range []string{"help", "-h", "--help"} {
		var stderr bytes.Buffer
		code := run([]string{cmd}, io.Discard, &stderr, getenvEmpty, http.DefaultClient)
		if code != 0 {
			t.Fatalf("%s: code = %d", cmd, code)
		}
	}
}

func TestRun_UnknownCommand(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"nope"}, io.Discard, &stderr, getenvEmpty, http.DefaultClient)
	if code != 2 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(stderr.String(), "unknown command") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRun_HealthHelp(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		var stdout bytes.Buffer
		code := run([]string{"health", flag}, &stdout, io.Discard, getenvEmpty, http.DefaultClient)
		if code != 0 {
			t.Fatalf("%s: code = %d", flag, code)
		}
		if !strings.Contains(stdout.String(), "harness health") {
			t.Fatalf("stdout = %q", stdout.String())
		}
	}
}

func TestRun_HealthUnknownArg(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"health", "--weird"}, io.Discard, &stderr, getenvEmpty, http.DefaultClient)
	if code != 2 || !strings.Contains(stderr.String(), "unknown argument") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_HealthAddrMissingValue(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"health", "--addr"}, io.Discard, &stderr, getenvEmpty, http.DefaultClient)
	if code != 2 || !strings.Contains(stderr.String(), "--addr requires") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_HealthSuccess(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(api.Health{
			Status: "ok",
			Listen: "127.0.0.1:1",
			Agents: api.HealthAgents{Slots: 1, Held: 0, Running: []api.HealthAgentRun{}},
			Pi:     api.HealthPi{Available: false},
			Logs:   api.HealthLogs{},
		})
	}))
	defer ts.Close()

	var stdout bytes.Buffer
	code := run([]string{"health", "--addr", ts.URL}, &stdout, io.Discard, getenvEmpty, ts.Client())
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	var h api.Health
	if err := json.Unmarshal(stdout.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if h.Status != "ok" {
		t.Fatalf("status = %q", h.Status)
	}
}

func TestRun_HealthFromEnv(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.Health{
			Status: "ok",
			Listen: "env",
			Agents: api.HealthAgents{Running: []api.HealthAgentRun{}},
			Pi:     api.HealthPi{},
			Logs:   api.HealthLogs{},
		})
	}))
	defer ts.Close()

	getenv := func(k string) string {
		if k == "HARNESS_ADDR" {
			return ts.URL
		}
		return ""
	}
	code := run([]string{"health"}, io.Discard, io.Discard, getenv, ts.Client())
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
}

func TestRun_HealthRequestError(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"health", "--addr", "127.0.0.1:1"}, io.Discard, &stderr, getenvEmpty, &http.Client{Timeout: 50 * time.Millisecond})
	if code != 1 {
		t.Fatalf("code = %d stderr=%q", code, stderr.String())
	}
}

func TestCmdHealth_NonOK(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusServiceUnavailable)
	}))
	defer ts.Close()
	err := cmdHealth(io.Discard, ts.Client(), ts.URL)
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("err = %v", err)
	}
}

func TestCmdHealth_BadJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not-json"))
	}))
	defer ts.Close()
	err := cmdHealth(io.Discard, ts.Client(), ts.URL)
	if err == nil || !strings.Contains(err.Error(), "decode health") {
		t.Fatalf("err = %v", err)
	}
}

func TestCmdHealth_ReadBodyError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		w.WriteHeader(http.StatusOK)
		// incomplete body triggers read error for some clients; use custom transport instead
	}))
	defer ts.Close()

	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(errReader{}),
			Header:     make(http.Header),
		}, nil
	})}
	err := cmdHealth(io.Discard, client, "http://example.test")
	if err == nil || !strings.Contains(err.Error(), "read body") {
		t.Fatalf("err = %v", err)
	}
}

func TestCmdHealth_NilClientAndEncodeError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.Health{
			Status: "ok",
			Agents: api.HealthAgents{Running: []api.HealthAgentRun{}},
			Logs:   api.HealthLogs{},
		})
	}))
	defer ts.Close()

	// nil client path
	if err := cmdHealth(io.Discard, nil, ts.URL); err != nil {
		t.Fatalf("nil client: %v", err)
	}

	err := cmdHealth(errWriter{}, ts.Client(), ts.URL)
	if err == nil {
		t.Fatal("expected encode error")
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
