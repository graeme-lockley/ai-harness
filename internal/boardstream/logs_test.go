package boardstream

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

// logConn records raw messages; the failAt'th write fails (never when zero), after cancel is
// called when it is set.
type logConn struct {
	mu     sync.Mutex
	msgs   [][]byte
	writes int
	failAt int
	cancel func()
	closed chan string
}

func newLogConn() *logConn { return &logConn{closed: make(chan string, 1)} }

func (c *logConn) Write(_ context.Context, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes++
	if c.failAt > 0 && c.writes >= c.failAt {
		if c.cancel != nil {
			c.cancel()
		}
		return errors.New("broken pipe")
	}
	c.msgs = append(c.msgs, data)
	return nil
}

func (c *logConn) Ping(context.Context) error { return nil }

func (c *logConn) Close(status int, reason string) error {
	c.closed <- strings.TrimSpace(strings.Join([]string{itoa(status), reason}, " "))
	return nil
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// texts is the log text sent and the end outcome, if any.
func (c *logConn) texts(t *testing.T) (string, []int64, string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var text strings.Builder
	var offsets []int64
	outcome := ""
	for _, raw := range c.msgs {
		var m struct {
			Type string `json:"type"`
			TS   string `json:"ts"`
			Data struct {
				Run     string `json:"run"`
				Offset  int64  `json:"offset"`
				Text    string `json:"text"`
				Format  string `json:"format"`
				Outcome string `json:"outcome"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &m); err != nil || m.Data.Run != "r1" || m.TS != "2026-12-20T09:00:00Z" {
			t.Fatalf("message %s: %v", raw, err)
		}
		switch m.Type {
		case TypeLog:
			if m.Data.Format != FormatText {
				t.Fatalf("log format %q", m.Data.Format)
			}
			text.WriteString(m.Data.Text)
			offsets = append(offsets, m.Data.Offset)
		case TypeEnd:
			outcome = m.Data.Outcome
		default:
			t.Fatalf("type %q", m.Type)
		}
	}
	return text.String(), offsets, outcome
}

// transcripts is the transcript entries sent and the end outcome, if any.
func (c *logConn) transcripts(t *testing.T) ([]api.TranscriptEntry, string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var entries []api.TranscriptEntry
	outcome := ""
	for _, raw := range c.msgs {
		var m struct {
			Type string `json:"type"`
			TS   string `json:"ts"`
			Data struct {
				Run     string              `json:"run"`
				Entry   api.TranscriptEntry `json:"entry"`
				Outcome string              `json:"outcome"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &m); err != nil || m.Data.Run != "r1" || m.TS != "2026-12-20T09:00:00Z" {
			t.Fatalf("message %s: %v", raw, err)
		}
		switch m.Type {
		case TypeTranscript:
			entries = append(entries, m.Data.Entry)
		case TypeEnd:
			outcome = m.Data.Outcome
		default:
			t.Fatalf("type %q", m.Type)
		}
	}
	return entries, outcome
}

func (c *logConn) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.msgs)
}

func (c *logConn) waitClosed(t *testing.T) string {
	t.Helper()
	select {
	case s := <-c.closed:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("not closed")
		return ""
	}
}

// runState is a run the test ends.
type runState struct {
	mu      sync.Mutex
	outcome string
	ended   bool
	err     error
}

func (r *runState) end(outcome string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outcome, r.ended = outcome, true
}

func (r *runState) get(context.Context) (string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.outcome, r.ended, r.err
}

func logHub() (*Hub, *syncBuffer) {
	h, logs := newHub()
	h.poll = time.Millisecond
	return h, logs
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatalf("never %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFollowLog_GrowsAndEnds(t *testing.T) {
	h, logs := logHub()
	path := filepath.Join(t.TempDir(), "r1.log")
	run := &runState{}
	conn := newLogConn()
	done := make(chan struct{})
	go func() {
		h.FollowLog(context.Background(), conn, LogRun{Card: "c1", Run: "r1", Path: path, Ended: run.get})
		close(done)
	}()
	settle(t, h, 1)

	if err := os.WriteFile(path, []byte("a\n\xe2\x82"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sent the first line", func() bool { return conn.count() == 1 })
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("\xac\ntail \xe2")
	f.Close()
	waitFor(t, "sent the completed rune", func() bool { return conn.count() == 2 })
	run.end("stuck")
	<-done

	text, offsets, outcome := conn.texts(t)
	if text != "a\n€\ntail \uFFFD" || len(offsets) != 3 || offsets[0] != 0 || offsets[1] != 2 || offsets[2] != 11 || outcome != "stuck" {
		t.Errorf("text %q offsets %v outcome %q", text, offsets, outcome)
	}
	if s := conn.waitClosed(t); s != "1000 ended" {
		t.Errorf("closed = %s", s)
	}
	if r := logs.records(t, "log followed"); len(r) != 1 || r[0]["card"] != "c1" || r[0]["run_id"] != "r1" || r[0]["path"] != path {
		t.Errorf("log followed = %v", r)
	}
	if r := logs.records(t, "log follow closed"); len(r) != 1 || r[0]["reason"] != "ended" || r[0]["bytes"] != float64(12) {
		t.Errorf("log follow closed = %v", r)
	}
}

func TestFollowLog_Chunks(t *testing.T) {
	h, _ := logHub()
	path := filepath.Join(t.TempDir(), "r1.log")
	body := strings.Repeat("x", ChunkSize+10)
	os.WriteFile(path, []byte(body), 0o644)
	conn := newLogConn()
	h.FollowLog(context.Background(), conn, LogRun{Run: "r1", Path: path, Ended: (&runState{ended: true, outcome: "ok"}).get})
	if text, offsets, outcome := conn.texts(t); text != body || len(offsets) != 2 || offsets[1] != ChunkSize || outcome != "ok" {
		t.Errorf("offsets %v outcome %q", offsets, outcome)
	}
}

func TestFollowLog_Ends(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "r1.log")
	os.WriteFile(path, []byte("line\n"), 0o644)
	locked := filepath.Join(dir, "locked.log")
	os.WriteFile(locked, nil, 0o000)
	ended := (&runState{ended: true}).get
	cases := []struct {
		name string
		run  LogRun
		conn func() *logConn
		want string
	}{
		{"ended fails", LogRun{Run: "r1", Path: path, Ended: (&runState{err: errors.New("locked")}).get}, newLogConn, "1011 error"},
		{"open fails", LogRun{Run: "r1", Path: locked, Ended: ended}, newLogConn, "1011 error"},
		{"read fails", LogRun{Run: "r1", Path: dir, Ended: ended}, newLogConn, "1011 error"},
		{"write fails", LogRun{Run: "r1", Path: path, Ended: ended}, func() *logConn { c := newLogConn(); c.failAt = 1; return c }, "1011 error"},
		{"end write fails", LogRun{Run: "r1", Path: path, Ended: ended}, func() *logConn { c := newLogConn(); c.failAt = 2; return c }, "1011 error"},
	}
	for _, tc := range cases {
		h, logs := logHub()
		conn := tc.conn()
		h.FollowLog(context.Background(), conn, tc.run)
		if s := conn.waitClosed(t); s != tc.want {
			t.Errorf("%s: closed = %s", tc.name, s)
		}
		if r := logs.records(t, "log follow closed"); len(r) != 1 || r[0]["reason"] != "error" {
			t.Errorf("%s: records = %v", tc.name, r)
		}
	}

	h, _ := logHub()
	ctx, cancel := context.WithCancel(context.Background())
	conn := newLogConn()
	conn.failAt, conn.cancel = 1, cancel
	h.FollowLog(ctx, conn, LogRun{Run: "r1", Path: path, Ended: (&runState{}).get})
	if s := conn.waitClosed(t); s != "1000 client" {
		t.Errorf("a write failing as the client goes: %s", s)
	}
}

func TestFollowTranscript_GrowsAndEnds(t *testing.T) {
	h, logs := logHub()
	path := filepath.Join(t.TempDir(), "r1.transcript.jsonl")
	run := &runState{}
	conn := newLogConn()
	done := make(chan struct{})
	go func() {
		h.FollowTranscript(context.Background(), conn, LogRun{Card: "c1", Run: "r1", Path: "unused.log", Transcript: path, Ended: run.get})
		close(done)
	}()
	settle(t, h, 1)

	os.WriteFile(path, nil, 0o644)
	time.Sleep(20 * time.Millisecond)
	if conn.count() != 0 {
		t.Fatalf("an empty transcript sent %d messages", conn.count())
	}
	line1 := `{"at":"t1","kind":"text","text":"one"}` + "\n"
	if err := os.WriteFile(path, []byte(line1+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sent the first transcript entry", func() bool { return conn.count() == 1 })
	part := `{"at":"t2","kind":"text","te`
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(part)
	f.Close()
	time.Sleep(20 * time.Millisecond)
	if conn.count() != 1 {
		t.Fatalf("a line cut short was sent: %d messages", conn.count())
	}
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`xt":"two"}` + "\n")
	f.Close()
	waitFor(t, "sent the completed line", func() bool { return conn.count() == 2 })
	last := `{"at":"t3","kind":"note","text":"three"}`
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(last)
	f.Close()
	run.end("stuck")
	<-done

	entries, outcome := conn.transcripts(t)
	want := []api.TranscriptEntry{
		{At: "t1", Kind: api.TranscriptEntryKindText, Text: "one"},
		{At: "t2", Kind: api.TranscriptEntryKindText, Text: "two"},
		{At: "t3", Kind: api.TranscriptEntryKindNote, Text: "three"},
	}
	if len(entries) != len(want) {
		t.Fatalf("entries = %+v", entries)
	}
	for i := range want {
		if !reflect.DeepEqual(entries[i], want[i]) {
			t.Errorf("entry %d = %+v, want %+v", i, entries[i], want[i])
		}
	}
	if outcome != "stuck" {
		t.Errorf("outcome = %q", outcome)
	}
	if s := conn.waitClosed(t); s != "1000 ended" {
		t.Errorf("closed = %s", s)
	}
	if r := logs.records(t, "transcript followed"); len(r) != 1 || r[0]["card"] != "c1" || r[0]["run_id"] != "r1" || r[0]["path"] != path {
		t.Errorf("transcript followed = %v", r)
	}
	if r := logs.records(t, "transcript follow closed"); len(r) != 1 || r[0]["reason"] != "ended" || r[0]["bytes"] != float64(len(line1)+1+len(`{"at":"t2","kind":"text","text":"two"}`)+1+len(last)) {
		t.Errorf("transcript follow closed = %v", r)
	}
}

func TestFollowTranscript_Errors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "r1.transcript.jsonl")
	os.WriteFile(path, []byte(`{"at":"t1","kind":"text","text":"one"}`+"\n"), 0o644)
	locked := filepath.Join(dir, "locked.transcript.jsonl")
	os.WriteFile(locked, nil, 0o000)
	notJSON := filepath.Join(dir, "bad.transcript.jsonl")
	os.WriteFile(notJSON, []byte("not json\n"), 0o644)
	badKind := filepath.Join(dir, "kind.transcript.jsonl")
	os.WriteFile(badKind, []byte(`{"at":"t","kind":"bogus"}`+"\n"), 0o644)
	ended := (&runState{ended: true}).get
	cases := []struct {
		name string
		run  LogRun
		conn func() *logConn
	}{
		{"ended fails", LogRun{Run: "r1", Transcript: path, Ended: (&runState{err: errors.New("locked")}).get}, newLogConn},
		{"open fails", LogRun{Run: "r1", Transcript: locked, Ended: ended}, newLogConn},
		{"read fails", LogRun{Run: "r1", Transcript: dir, Ended: ended}, newLogConn},
		{"not json", LogRun{Run: "r1", Transcript: notJSON, Ended: ended}, newLogConn},
		{"unknown kind", LogRun{Run: "r1", Transcript: badKind, Ended: ended}, newLogConn},
		{"write fails", LogRun{Run: "r1", Transcript: path, Ended: ended}, func() *logConn { c := newLogConn(); c.failAt = 1; return c }},
		{"end write fails", LogRun{Run: "r1", Transcript: path, Ended: ended}, func() *logConn { c := newLogConn(); c.failAt = 2; return c }},
	}
	for _, tc := range cases {
		h, logs := logHub()
		conn := tc.conn()
		h.FollowTranscript(context.Background(), conn, tc.run)
		if s := conn.waitClosed(t); s != "1011 error" {
			t.Errorf("%s: closed = %s", tc.name, s)
		}
		if r := logs.records(t, "transcript follow closed"); len(r) != 1 || r[0]["reason"] != "error" {
			t.Errorf("%s: records = %v", tc.name, r)
		}
	}

	h, _ := logHub()
	ctx, cancel := context.WithCancel(context.Background())
	conn := newLogConn()
	conn.failAt, conn.cancel = 1, cancel
	h.FollowTranscript(ctx, conn, LogRun{Run: "r1", Transcript: path, Ended: (&runState{}).get})
	if s := conn.waitClosed(t); s != "1000 client" {
		t.Errorf("a write failing as the client goes: %s", s)
	}
}

func TestFollowLog_ClientAndShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.log")
	h, _ := logHub()
	ctx, cancel := context.WithCancel(context.Background())
	conn := newLogConn()
	done := make(chan struct{})
	go func() {
		h.FollowLog(ctx, conn, LogRun{Run: "r1", Path: path, Ended: (&runState{}).get})
		close(done)
	}()
	settle(t, h, 1)
	cancel()
	<-done
	if s := conn.waitClosed(t); s != "1000 client" {
		t.Errorf("client gone = %s", s)
	}

	empty := filepath.Join(t.TempDir(), "empty.log")
	os.WriteFile(empty, nil, 0o644)
	conn = newLogConn()
	go h.FollowLog(context.Background(), conn, LogRun{Run: "r1", Path: empty, Ended: (&runState{}).get})
	settle(t, h, 1)
	h.Close()
	if s := conn.waitClosed(t); s != "1001 shutdown" {
		t.Errorf("hub closed = %s", s)
	}
	conn = newLogConn()
	h.FollowLog(context.Background(), conn, LogRun{Run: "r1", Path: path, Ended: (&runState{}).get})
	if s := conn.waitClosed(t); s != "1001 server stopping" {
		t.Errorf("after close = %s", s)
	}
}

func TestWhole(t *testing.T) {
	for in, want := range map[string]int{
		"": 0, "a": 1, "€": 3, "a€": 4, "\xe2\x82": 0, "a\xe2": 1, "\x80\x80\x80\x80\x80": 5, "ab\x80": 3,
	} {
		if got := whole([]byte(in)); got != want {
			t.Errorf("whole(%q) = %d, want %d", in, got, want)
		}
	}
}
