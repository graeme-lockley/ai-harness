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

	s = newCardServer(t, http.StatusUnprocessableEntity, `{"error":{"code":"unsupported_outcome","message":"--fail is not supported yet"}}`)
	if code, _, errOut := runCard(s, nil, "answer", "74b3", "--fail", "--note", "no"); code != 1 || !strings.Contains(errOut, "unsupported_outcome") {
		t.Errorf("fail: %d %q", code, errOut)
	}
	if !strings.Contains(s.got[0], `"outcome":"fail"`) || strings.Contains(s.got[0], "facts") {
		t.Errorf("fail request = %q", s.got)
	}

	s = newCardServer(t, http.StatusOK, "plain")
	if code, _, errOut := runCard(s, nil, "answer", "74b3", "--pass", "--note", "x"); code != 1 || !strings.Contains(errOut, "decode card") {
		t.Errorf("not JSON: %d %q", code, errOut)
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

func TestAnswerReorder_Unreachable(t *testing.T) {
	down := &http.Client{Timeout: 50 * time.Millisecond}
	for _, args := range [][]string{{"answer", "a", "--pass", "--note", "x"}, {"reorder", "a", "--top"}} {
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
	}
	for _, args := range cases {
		var stderr bytes.Buffer
		if code := run(args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "Usage: harness "+args[0]) {
			t.Errorf("%v: code=%d stderr=%q", args, code, stderr.String())
		}
	}
	var stderr bytes.Buffer
	if code := run([]string{"answer", "a", "--fact"}, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "--fact requires a value") {
		t.Errorf("--fact without a value: %d %q", code, stderr.String())
	}
}
