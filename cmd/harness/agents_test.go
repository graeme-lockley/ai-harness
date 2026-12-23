package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// apiServer answers every request with handle, recording the method, path and query.
func apiServer(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *[]string) {
	t.Helper()
	var got []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, strings.TrimSpace(r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(body)))
		handle(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts, &got
}

func reply(status int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, status, body) }
}

func plainText(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "nope") }

func harness(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(args, strings.NewReader(""), &stdout, &stderr, getenvEmpty, nil)
	return code, stdout.String(), stderr.String()
}

const twoSlots = `{"slots":2,"held":1,"running":[{"slot":0,"cardId":"c0","project":"acme/tools","piStatus":"running","logUrl":"/runs/c0/r1.log"}]}`

func TestRun_Agents(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, twoSlots))
	code, out, errOut := harness("agents", "--addr", ts.URL)
	want := "1 of 2 agent slots held\nSLOT  CARD  PROJECT     PI       LOG\n0     c0    acme/tools  running  /runs/c0/r1.log\n"
	if code != 0 || out != want || errOut != "" {
		t.Errorf("agents = %d %q %q", code, out, errOut)
	}
	if code, out, _ := harness("agents", "--json", "--addr", ts.URL); code != 0 || !strings.Contains(out, `"piStatus": "running"`) {
		t.Errorf("agents --json = %d %q", code, out)
	}
	if (*got)[0] != "GET /agents?" {
		t.Errorf("requests %v", *got)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, `{"slots":0,"held":0,"running":[]}`))
	if code, out, _ := harness("agents", "--addr", ts.URL); code != 0 || out != "0 of 0 agent slots held\n" {
		t.Errorf("no slots = %d %q", code, out)
	}
}

func TestRun_AgentsSet(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, `{"agents":`+twoSlots+`,"previous":1,"note":""}`))
	code, out, _ := harness("agents", "set", "2", "--addr", ts.URL)
	if code != 0 || !strings.HasPrefix(out, "agent slots: 2 (was 1)\n1 of 2 agent slots held\n") {
		t.Errorf("set = %d %q", code, out)
	}
	if (*got)[0] != `PUT /agents? {"agents":2}` {
		t.Errorf("requests %v", *got)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, `{"agents":{"slots":0,"held":1,"running":[]},"previous":2,"note":"started with --agents"}`))
	code, out, _ = harness("agents", "set", "0", "--addr", ts.URL)
	want := "agent slots: 0 (was 2)\nburning down: 1 of 0 slots held; nothing running is stopped, and no agent starts until a slot is free\n" +
		"note: started with --agents\n1 of 0 agent slots held\n"
	if code != 0 || out != want {
		t.Errorf("burn-down = %d %q", code, out)
	}
}

func TestRun_AgentsErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		handle  func(http.ResponseWriter, *http.Request)
		code    int
		message string
	}{
		{"extra", []string{"agents", "now"}, nil, 2, "Usage: harness agents"},
		{"set without N", []string{"agents", "set"}, nil, 2, "Usage: harness agents"},
		{"set not a number", []string{"agents", "set", "three"}, nil, 2, "Usage: harness agents"},
		{"set --json", []string{"agents", "set", "1", "--json"}, nil, 2, "Usage: harness agents"},
		{"get fails", []string{"agents"}, reply(http.StatusServiceUnavailable, `{"error":{"code":"store_unavailable","message":"closed"}}`), 1, "store_unavailable: closed"},
		{"get not JSON", []string{"agents"}, plainText, 1, "decode agents"},
		{"set fails", []string{"agents", "set", "1"}, reply(http.StatusInternalServerError, `{"error":{"code":"config_write_failed","message":"read-only"}}`), 1, "config_write_failed: read-only"},
		{"set not JSON", []string{"agents", "set", "1"}, plainText, 1, "decode agents"},
	} {
		addr := "127.0.0.1:1"
		if tc.handle != nil {
			ts, _ := apiServer(t, tc.handle)
			addr = ts.URL
		}
		code, _, errOut := harness(append(tc.args, "--addr", addr)...)
		if code != tc.code || !strings.Contains(errOut, tc.message) {
			t.Errorf("%s: %d %q", tc.name, code, errOut)
		}
	}
	for _, args := range [][]string{{"agents"}, {"agents", "set", "1"}} {
		if code, _, errOut := harness(append(args, "--addr", "127.0.0.1:1")...); code != 1 || !strings.Contains(errOut, "/agents: ") {
			t.Errorf("%v unreachable: %d %q", args, code, errOut)
		}
	}
}

const logRead = `{"card":"c1","run":"r1","step":"action","running":true,"size":%s,"truncated":%s,"content":"two\n"}`

func TestRun_Logs(t *testing.T) {
	ts, got := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("slot") == "1" {
			writeJSON(w, http.StatusOK, fmt.Sprintf(logRead, "9", "true"))
			return
		}
		writeJSON(w, http.StatusOK, fmt.Sprintf(logRead, "4", "false"))
	})
	if code, out, errOut := harness("logs", "c1", "--addr", ts.URL); code != 0 || out != "two\n" || errOut != "" {
		t.Errorf("by card = %d %q %q", code, out, errOut)
	}
	if code, out, errOut := harness("logs", "1", "--addr", ts.URL); code != 0 || out != "two\n" || errOut != "(the last 4 of 9 bytes)\n" {
		t.Errorf("by slot = %d %q %q", code, out, errOut)
	}
	harness("logs", "1", "--card", "--addr", ts.URL)
	want := []string{"GET /logs?card=c1", "GET /logs?slot=1", "GET /logs?card=1"}
	if strings.Join(*got, "|") != strings.Join(want, "|") {
		t.Errorf("requests %v", *got)
	}
}

func TestRun_LogsByRun(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, fmt.Sprintf(logRead, "4", "false")))
	if code, out, errOut := harness("logs", "--run", "r9", "--addr", ts.URL); code != 0 || out != "two\n" || errOut != "" {
		t.Errorf("by run = %d %q %q", code, out, errOut)
	}
	want := []string{"GET /logs?run=r9"}
	if strings.Join(*got, "|") != strings.Join(want, "|") {
		t.Errorf("requests %v", *got)
	}
	stream, asked := logStream(t, websocket.StatusNormalClosure,
		`{"type":"log","ts":"t","data":{"run":"r9","offset":0,"text":"one\n"}}`,
		`{"type":"end","ts":"t","data":{"run":"r9","outcome":"ok"}}`)
	code, out, errOut := harness("logs", "--run", "r9", "-f", "--addr", stream.URL)
	if code != 0 || out != "one\n" || errOut != "run r9 ended: ok\n" {
		t.Errorf("follow by run = %d %q %q", code, out, errOut)
	}
	if len(*asked) != 1 || !strings.HasPrefix((*asked)[0], "GET /ws/logs?run=r9") {
		t.Errorf("follow requests %v", *asked)
	}
}

func TestRun_LogsErrors(t *testing.T) {
	if code, _, errOut := harness("logs"); code != 2 || !strings.Contains(errOut, "Usage: harness logs") {
		t.Errorf("no target: %d %q", code, errOut)
	}
	for _, args := range [][]string{
		{"logs", "--run", "r9", "c1"},
		{"logs", "--run", "r9", "--card"},
	} {
		if code, _, errOut := harness(args...); code != 2 || !strings.Contains(errOut, "Usage: harness logs") {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
	}
	tsRun, _ := apiServer(t, reply(http.StatusNotFound, `{"error":{"code":"run_not_found","message":"no run r9"}}`))
	if code, _, errOut := harness("logs", "--run", "r9", "--addr", tsRun.URL); code != 1 || !strings.Contains(errOut, "run_not_found: no run r9") {
		t.Errorf("run not found: %d %q", code, errOut)
	}
	if code, _, errOut := harness("logs", "-1"); code != 2 || !strings.Contains(errOut, "unknown argument: -1") {
		t.Errorf("a negative slot: %d %q", code, errOut)
	}
	ts, _ := apiServer(t, reply(http.StatusNotFound, `{"error":{"code":"slot_free","message":"no card holds agent slot 3"}}`))
	if code, _, errOut := harness("logs", "3", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "slot_free: no card holds agent slot 3") {
		t.Errorf("slot free: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("logs", "3", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode log") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("logs", "3", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /logs: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, fmt.Sprintf(logRead, "4", "false")))
	var stderr bytes.Buffer
	if code := run([]string{"logs", "3", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
	if code := run([]string{"logs", "--run", "r9", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails by run: %d %q", code, stderr.String())
	}
}

// logStream serves /ws/logs: messages are sent in order, then the connection closes with
// status (none when zero, dropping the connection).
func logStream(t *testing.T, status websocket.StatusCode, messages ...string) (*httptest.Server, *[]string) {
	return apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ctx := r.Context()
		for _, m := range messages {
			if err := c.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
				return
			}
		}
		if status == 0 {
			c.CloseNow()
			return
		}
		c.Close(status, "server stopping")
	})
}

func TestRun_LogsFollow(t *testing.T) {
	ts, got := logStream(t, websocket.StatusNormalClosure,
		`{"type":"log","ts":"t","data":{"run":"r1","offset":0,"text":"one\n"}}`,
		`{"type":"log","ts":"t","data":{"run":"r1","offset":4,"text":"two\n"}}`,
		`{"type":"end","ts":"t","data":{"run":"r1","outcome":"ok"}}`)
	code, out, errOut := harness("logs", "0", "-f", "--addr", ts.URL)
	if code != 0 || out != "one\ntwo\n" || errOut != "run r1 ended: ok\n" {
		t.Errorf("follow = %d %q %q", code, out, errOut)
	}
	harness("logs", "c1", "--follow", "--addr", ts.URL)
	if len(*got) != 2 || !strings.HasPrefix((*got)[0], "GET /ws/logs?slot=0") || !strings.HasPrefix((*got)[1], "GET /ws/logs?card=c1") {
		t.Errorf("requests %v", *got)
	}
}

func TestRun_LogsFollowErrors(t *testing.T) {
	refused, _ := apiServer(t, reply(http.StatusNotFound, `{"error":{"code":"no_run_log","message":"card c1 has no run with a log"}}`))
	closed, _ := logStream(t, websocket.StatusGoingAway, `{"type":"log","ts":"t","data":{"run":"r1","offset":0,"text":"one\n"}}`)
	dropped, _ := logStream(t, 0)
	garbled, _ := logStream(t, websocket.StatusNormalClosure, `nope`)
	for _, tc := range []struct {
		name, addr, message string
	}{
		{"refused", refused.URL, "no_run_log: card c1 has no run with a log"},
		{"closed", closed.URL, "log stream closed: server stopping (1001)"},
		{"dropped", dropped.URL, "log stream: "},
		{"garbled", garbled.URL, "decode log message"},
		{"unreachable", "127.0.0.1:1", "GET /ws/logs: "},
	} {
		if code, _, errOut := harness("logs", "c1", "-f", "--addr", tc.addr); code != 1 || !strings.Contains(errOut, tc.message) {
			t.Errorf("%s: %d %q", tc.name, code, errOut)
		}
	}

	ts, _ := logStream(t, websocket.StatusNormalClosure, `{"type":"log","ts":"t","data":{"run":"r1","offset":0,"text":"one\n"}}`)
	var stderr bytes.Buffer
	if code := run([]string{"logs", "1", "-f", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
}

func TestRun_LogsFollowInterrupted(t *testing.T) {
	cancel, _ := stubWatch(t, 0)
	ts, _ := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"log","ts":"t","data":{"run":"r1","offset":0,"text":"one\n"}}`))
		<-r.Context().Done()
	})
	out := &syncBuffer{}
	done := make(chan int)
	go func() {
		done <- run([]string{"logs", "1", "-f", "--addr", ts.URL}, nil, out, io.Discard, getenvEmpty, nil)
	}()
	for deadline := time.Now().Add(5 * time.Second); out.String() != "one\n"; {
		if time.Now().After(deadline) {
			t.Fatal("nothing followed")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("Ctrl-C = %d", code)
	}
}

// syncBuffer is a buffer written and read from different goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
