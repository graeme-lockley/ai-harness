package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

const cardRuns = `{"runs":[
	{"id":"r2","column":"check","step":"unit","kind":"gate","attempt":2,"started_at":"2026-12-20T09:00:00Z",
	 "ended_at":"2026-12-20T09:00:05Z","outcome":"stuck","exit_code":1,"model":"","has_log":true},
	{"id":"r1","column":"check","step":"action","kind":"action","attempt":1,"started_at":"2026-12-20T08:00:00Z",
	 "ended_at":"","outcome":"","exit_code":null,"model":"p/m","has_log":false}
]}`

func TestRun_Runs(t *testing.T) {
	ts, got := apiServer(t, reply(http.StatusOK, cardRuns))
	code, out, errOut := harness("runs", "c1", "--addr", ts.URL)
	want := "RUN  COLUMN  STEP    KIND    ATTEMPT  STARTED               ENDED                 OUTCOME  EXIT  MODEL  LOG\n" +
		"r2   check   unit    gate    2        2026-12-20T09:00:00Z  2026-12-20T09:00:05Z  stuck    1            yes\n" +
		"r1   check   action  action  1        2026-12-20T08:00:00Z                                 -     p/m    -\n"
	if code != 0 || out != want || errOut != "" {
		t.Errorf("runs = %d %q %q\nwant %q", code, out, errOut, want)
	}
	if len(*got) != 1 || (*got)[0] != "GET /cards/c1/runs?" {
		t.Errorf("requests %v", *got)
	}
	ts, _ = apiServer(t, reply(http.StatusOK, `{"runs":[]}`))
	if code, out, _ := harness("runs", "c1", "--addr", ts.URL); code != 0 ||
		out != "RUN  COLUMN  STEP  KIND  ATTEMPT  STARTED  ENDED  OUTCOME  EXIT  MODEL  LOG\n" {
		t.Errorf("no runs = %d %q", code, out)
	}
}

func TestRun_RunsErrors(t *testing.T) {
	ts, _ := apiServer(t, reply(http.StatusNotFound, `{"error":{"code":"card_not_found","message":"no card zz"}}`))
	if code, _, errOut := harness("runs", "zz", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "card_not_found: no card zz") {
		t.Errorf("unknown card: %d %q", code, errOut)
	}
	ts, _ = apiServer(t, plainText)
	if code, _, errOut := harness("runs", "c1", "--addr", ts.URL); code != 1 || !strings.Contains(errOut, "decode runs") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
	if code, _, errOut := harness("runs", "c1", "--addr", "127.0.0.1:1"); code != 1 || !strings.Contains(errOut, "GET /cards/c1/runs: ") {
		t.Errorf("unreachable: %d %q", code, errOut)
	}
	for _, args := range [][]string{{"runs"}, {"runs", "a", "b"}} {
		if code, _, errOut := harness(args...); code != 2 || !strings.Contains(errOut, "Usage: harness runs") {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
	}
	ts, _ = apiServer(t, reply(http.StatusOK, cardRuns))
	var stderr bytes.Buffer
	if code := run([]string{"runs", "c1", "--addr", ts.URL}, nil, errWriter{}, &stderr, getenvEmpty, nil); code != 1 || !strings.Contains(stderr.String(), "write fail") {
		t.Errorf("stdout fails: %d %q", code, stderr.String())
	}
}
