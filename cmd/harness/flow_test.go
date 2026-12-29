package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const awaitingCard = `{"id":"74b3edb2-0c70-4ef6-9dfa-c14573065038","title":"Card new","board":"build","template":"story",
 "priority":"normal","created_by":"human","created_at":"2026-12-20T09:00:00Z","fields":{},"facts":{"pr":"42"},"body":"",
 "file":"---\nid: 74b3edb2\n---\n","project":{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools"},
 "position":{"column":"intake","sub_column":"doing"},"awaiting":"review","revision":1,"notes":[]}`

func TestAnswer(t *testing.T) {
	s := newCardServer(t, http.StatusOK, awaitingCard)
	code, out, errOut := runCard(s, nil, "answer", "74b3", "--pass", "--note", "specific enough", "--fact", "pr=42", "--fact", "url=a=b")
	if code != 0 {
		t.Fatalf("code = %d: %s", code, errOut)
	}
	if out != "74b3edb2-0c70-4ef6-9dfa-c14573065038\nposition: intake/doing (awaiting review)\n" {
		t.Errorf("stdout = %q", out)
	}
	want := `POST /cards/74b3/answer {"facts":{"pr":"42","url":"a=b"},"note":"specific enough","outcome":"pass"}`
	if len(s.got) != 1 || s.got[0] != want {
		t.Errorf("request = %q", s.got)
	}

	s = newCardServer(t, http.StatusOK, failedCard)
	if code, out, errOut := runCard(s, nil, "answer", "74b3", "--fail", "--note", "no"); code != 0 || !strings.Contains(out, "position: check/doing (failed, attempt 2)\n") {
		t.Errorf("fail: %d %q %q", code, out, errOut)
	}
	if !strings.Contains(s.got[0], `"outcome":"fail"`) || strings.Contains(s.got[0], "facts") {
		t.Errorf("fail request = %q", s.got)
	}

	s = newCardServer(t, http.StatusOK, "plain")
	if code, _, errOut := runCard(s, nil, "answer", "74b3", "--pass", "--note", "x"); code != 1 || !strings.Contains(errOut, "decode card") {
		t.Errorf("not JSON: %d %q", code, errOut)
	}
}

const failedCard = `{"id":"74b3edb2-0c70-4ef6-9dfa-c14573065038","title":"Card new","board":"build","template":"story",
 "priority":"normal","created_by":"human","created_at":"2026-12-20T09:00:00Z","fields":{},"facts":{},"body":"",
 "file":"---\nid: 74b3edb2\n---\n","project":{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools"},
 "position":{"column":"check","sub_column":"doing"},"awaiting":"","failed":true,"attempts":2,"running":"","revision":1,"notes":[],
 "last_run":{"id":"r1","column":"check","step":"unit","kind":"gate","attempt":2,"started_at":"s","ended_at":"e",
  "outcome":"stuck","exit_code":1,"summary":"3 tests failed","log":"/runs/r1.log"}}`

func TestCardShow_WaitingOn(t *testing.T) {
	waiting := strings.NewReplacer(`"awaiting":"review"`, `"awaiting":"","waiting_on":["afca27dd","7a5bb174"]`).Replace(awaitingCard)
	s := newCardServer(t, http.StatusOK, waiting)
	code, out, errOut := runCard(s, nil, "card", "show", "74b3")
	want := "---\nid: 74b3edb2\n---\nposition: intake/doing\nwaiting on afca27dd, 7a5bb174\n"
	if code != 0 || out != want {
		t.Errorf("show = %d %q %q", code, out, errOut)
	}
	for _, tc := range []struct {
		name   string
		fields string
		want   string
	}{
		{
			name:   "plain reason is not repeated",
			fields: `"waiting_on":["afca27dd"],"waiting_reason":"waiting on afca27dd"`,
			want:   "waiting on afca27dd\n",
		},
		{
			name:   "cycle reason adds a line",
			fields: `"waiting_on":["afca27dd","7a5bb174"],"waiting_reason":"dependency cycle: a → b → a; waiting on b"`,
			want:   "waiting on afca27dd, 7a5bb174\nwaiting reason: dependency cycle: a → b → a; waiting on b\n",
		},
		{
			name:   "reason without ids still prints",
			fields: `"waiting_reason":"failed dependency afca27dd"`,
			want:   "waiting reason: failed dependency afca27dd\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.NewReplacer(`"awaiting":"review"`, `"awaiting":"",`+tc.fields).Replace(awaitingCard)
			s := newCardServer(t, http.StatusOK, body)
			code, out, errOut := runCard(s, nil, "card", "show", "74b3")
			if !strings.HasSuffix(out, "position: intake/doing\n"+tc.want) {
				t.Errorf("show = %d %q %q", code, out, errOut)
			}
		})
	}
}

func TestCardShow_Runs(t *testing.T) {
	s := newCardServer(t, http.StatusOK, failedCard)
	code, out, _ := runCard(s, nil, "card", "show", "74b3")
	want := "---\nid: 74b3edb2\n---\nposition: check/doing (failed, attempt 2)\nlast run: unit stuck (exit 1)\nrun log: /runs/r1.log\nrun summary: 3 tests failed\n"
	if code != 0 || out != want {
		t.Errorf("show = %d %q", code, out)
	}
	running := strings.NewReplacer(`"failed":true`, `"failed":false`, `"running":""`, `"running":"unit"`,
		`"ended_at":"e"`, `"ended_at":""`, `"outcome":"stuck"`, `"outcome":""`, `"exit_code":1`, `"exit_code":null`,
		`"summary":"3 tests failed"`, `"summary":""`).Replace(failedCard)
	s = newCardServer(t, http.StatusOK, running)
	code, out, _ = runCard(s, nil, "card", "show", "74b3")
	if want := "position: check/doing (running unit)\nlast run: unit running\nrun log: /runs/r1.log\n"; code != 0 || !strings.HasSuffix(out, want) {
		t.Errorf("running show = %d %q", code, out)
	}
}

func TestCardShow_AgentRun(t *testing.T) {
	agent := strings.NewReplacer(`"exit_code":1`, `"exit_code":null`, `"step":"unit"`, `"step":"action"`, `"kind":"gate"`, `"kind":"action"`,
		`"log":"/runs/r1.log"}`, `"log":"/runs/r1.log","model":"litellm/smart"}`).Replace(failedCard)
	s := newCardServer(t, http.StatusOK, agent)
	code, out, _ := runCard(s, nil, "card", "show", "74b3")
	if want := "last run: action stuck (model litellm/smart)\nrun log: /runs/r1.log\n"; code != 0 || !strings.Contains(out, want) {
		t.Errorf("show = %d %q", code, out)
	}
}

func TestCardShow_CardGateRun(t *testing.T) {
	gate := strings.NewReplacer(`"exit_code":1`, `"exit_code":null`, `"log":"/runs/r1.log"`, `"log":""`, `"step":"unit"`, `"step":"shape"`,
		`"summary":"3 tests failed"`, `"summary":"section \"Scope\" is empty\nchecklist \"Tasks\" is missing"`).Replace(failedCard)
	s := newCardServer(t, http.StatusOK, gate)
	code, out, _ := runCard(s, nil, "card", "show", "74b3")
	want := "last run: shape stuck\nrun summary: section \"Scope\" is empty\nrun summary: checklist \"Tasks\" is missing\n"
	if code != 0 || !strings.HasSuffix(out, want) {
		t.Errorf("show = %d %q", code, out)
	}
}

func TestRestartCommand(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"74b3"}, `POST /cards/74b3/restart {}`},
		{[]string{"74b3", "--to-action", "--fact", "branch=card-1", "--fact", "url=a=b"},
			`POST /cards/74b3/restart {"facts":{"branch":"card-1","url":"a=b"},"to":"action"}`},
		{[]string{"74b3", "--fact", "branch=card-2"}, `POST /cards/74b3/restart {"facts":{"branch":"card-2"}}`},
		{[]string{"74b3", "--to-action"}, `POST /cards/74b3/restart {"to":"action"}`},
	} {
		s := newCardServer(t, http.StatusOK, draftCard)
		if code, out, errOut := runCard(s, nil, append([]string{"restart"}, tc.args...)...); code != 0 || !strings.Contains(out, "position: draft\n") {
			t.Fatalf("restart %v: %d %q %q", tc.args, code, out, errOut)
		}
		if len(s.got) != 1 || s.got[0] != tc.want {
			t.Errorf("restart %v request = %q want %q", tc.args, s.got, tc.want)
		}
	}
	s := newCardServer(t, http.StatusConflict, `{"error":{"code":"not_failed","message":"card has not failed"}}`)
	if code, _, errOut := runCard(s, nil, "restart", "74b3"); code != 1 || !strings.Contains(errOut, "not_failed") {
		t.Errorf("not failed: %d %q", code, errOut)
	}
}

func TestRestartUsageNamesDoneCase(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"restart", "-h"}, nil, &out, io.Discard, getenvEmpty, nil); code != 0 ||
		!strings.Contains(out.String(), "failed in done") || !strings.Contains(out.String(), "retries only the publish") {
		t.Errorf("restart usage = %d %q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"help"}, nil, io.Discard, &out, getenvEmpty, nil); code != 0 ||
		!strings.Contains(out.String(), "restart <card>") || !strings.Contains(out.String(), "retry the publish in done") {
		t.Errorf("help = %d %q", code, out.String())
	}
}

func TestReorderCommand(t *testing.T) {
	for _, dir := range []string{"top", "up", "down"} {
		s := newCardServer(t, http.StatusOK, draftCard)
		if code, out, errOut := runCard(s, nil, "reorder", "74b3", "--"+dir); code != 0 || !strings.Contains(out, "position: draft\n") {
			t.Fatalf("%s: %d %q %q", dir, code, out, errOut)
		}
		if want := `POST /cards/74b3/reorder {"to":"` + dir + `"}`; len(s.got) != 1 || s.got[0] != want {
			t.Errorf("%s request = %q", dir, s.got)
		}
	}
	s := newCardServer(t, http.StatusNotFound, `{"error":{"code":"card_not_found","message":"no card matches"}}`)
	if code, _, errOut := runCard(s, nil, "reorder", "ffff", "--up"); code != 1 || !strings.Contains(errOut, "card_not_found") {
		t.Errorf("not found: %d %q", code, errOut)
	}
}

func TestMoveCommand(t *testing.T) {
	s := newCardServer(t, http.StatusOK, draftCard)
	if code, out, errOut := runCard(s, nil, "move", "74b3", "--column", "intake"); code != 0 || !strings.Contains(out, "position: draft\n") {
		t.Fatalf("move: %d %q %q", code, out, errOut)
	}
	if want := `POST /cards/74b3/move {"column":"intake"}`; len(s.got) != 1 || s.got[0] != want {
		t.Errorf("move request = %q want %q", s.got, want)
	}
	s = newCardServer(t, http.StatusNotFound, `{"error":{"code":"unknown_column","message":"no such column"}}`)
	if code, _, errOut := runCard(s, nil, "move", "74b3", "--column", "nope"); code != 1 || !strings.Contains(errOut, "unknown_column") {
		t.Errorf("unknown column: %d %q", code, errOut)
	}
}

func TestAnswerReorder_Unreachable(t *testing.T) {
	down := &http.Client{Timeout: 50 * time.Millisecond}
	for _, args := range [][]string{{"answer", "a", "--pass", "--note", "x"}, {"reorder", "a", "--top"}, {"move", "a", "--column", "intake"}, {"restart", "a"}} {
		var stderr bytes.Buffer
		if code := run(append(args, "--addr", "127.0.0.1:1"), nil, io.Discard, &stderr, getenvEmpty, down); code != 1 || !strings.Contains(stderr.String(), "/cards/a/") {
			t.Errorf("%v: %d %q", args, code, stderr.String())
		}
	}
}

func TestAnswerReorder_Usage(t *testing.T) {
	cases := [][]string{
		{"answer", "a", "--note", "x"},
		{"answer", "a", "--pass", "--fail", "--note", "x"},
		{"answer", "a", "--pass"},
		{"answer", "a", "--pass", "--note", "  "},
		{"answer", "--pass", "--note", "x"},
		{"answer", "a", "--pass", "--note", "x", "--fact", "novalue"},
		{"answer", "a", "--pass", "--note", "x", "--fact", "=v"},
		{"reorder", "a"},
		{"reorder", "a", "--top", "--down"},
		{"reorder", "--up"},
		{"move", "a"},
		{"move", "a", "--column", "  "},
		{"move", "--column", "intake"},
		{"move", "a", "b", "--column", "intake"},
		{"restart"},
		{"restart", "a", "b"},
		{"restart", "a", "--fact", "novalue"},
		{"restart", "a", "--fact", "=v"},
	}
	for _, args := range cases {
		var stderr bytes.Buffer
		if code := run(args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "Usage: harness "+args[0]) {
			t.Errorf("%v: code=%d stderr=%q", args, code, stderr.String())
		}
	}
	for _, cmd := range []string{"answer", "restart"} {
		var stderr bytes.Buffer
		if code := run([]string{cmd, "a", "--fact"}, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "--fact requires a value") {
			t.Errorf("%s --fact without a value: %d %q", cmd, code, stderr.String())
		}
	}
	var stderr bytes.Buffer
	if code := run([]string{"restart", "a", "--to-publish"}, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "unknown argument: --to-publish") {
		t.Errorf("restart unknown flag: %d %q", code, stderr.String())
	}
}
