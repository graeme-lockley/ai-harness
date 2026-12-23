package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// stubLogs finds run for every query it is asked, recording them, and ends it when ended is set.
type stubLogs struct {
	mu       sync.Mutex
	run      cards.LogRun
	byID     cards.LogRun
	err      error
	asked    []string
	ended    bool
	record   func(id, path string) error
	recorded []string
}

func (l *stubLogs) RunLog(_ context.Context, ref string, slot *int) (cards.LogRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot != nil {
		ref = fmt.Sprint("slot ", *slot)
	}
	l.asked = append(l.asked, ref)
	return l.run, l.err
}

func (l *stubLogs) RunLogByID(_ context.Context, id string) (cards.LogRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked = append(l.asked, "run "+id)
	return l.byID, l.err
}

func (l *stubLogs) RunEnded(_ context.Context, id string) (string, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return "ok", l.ended, nil
}

func (l *stubLogs) RecordTranscript(_ context.Context, id, path string) error {
	l.mu.Lock()
	l.recorded = append(l.recorded, id+" "+path)
	hook := l.record
	l.mu.Unlock()
	if hook != nil {
		return hook(id, path)
	}
	return nil
}

func (l *stubLogs) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended = true
}

func logsServer(l httpserver.RunLogs) *httpserver.Server {
	srv := agentsServer(nil, &stubCards{})
	if l != nil {
		srv.SetLogs(l)
	}
	return srv
}

func writeLog(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "r1.log")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readLog(t *testing.T, srv *httpserver.Server, query string) api.RunLogRead {
	t.Helper()
	rec := get(t, srv, "/logs?"+query)
	var out api.RunLogRead
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("GET /logs?%s = %d %s", query, rec.Code, rec.Body.String())
	}
	return out
}

func TestReadLog(t *testing.T) {
	logs := &stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Step: "action", Path: writeLog(t, "one\ntwo\nthree\n"), Running: true}}
	srv := logsServer(logs)
	got := readLog(t, srv, "card=c1")
	want := api.RunLogRead{Card: "c1", Run: "r1", Step: "action", Running: true, Size: 14, Content: "one\ntwo\nthree\n",
		Format: api.RunLogReadFormatText, Entries: []api.TranscriptEntry{}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("whole = %+v, want %+v", got, want)
	}
	if got := readLog(t, srv, "slot=0&limit=8"); !got.Truncated || got.Content != "three\n" || got.Size != 14 {
		t.Errorf("tail = %+v", got)
	}
	if got := readLog(t, srv, "slot=2&limit=3"); !got.Truncated || got.Content != "ee\n" {
		t.Errorf("a tail inside one line = %+v", got)
	}
	if got := readLog(t, srv, "card=c1&limit=99999999"); got.Truncated || got.Content != want.Content {
		t.Errorf("a limit past the maximum = %+v", got)
	}
	if fmt.Sprint(logs.asked) != "[c1 slot 0 slot 2 c1]" {
		t.Errorf("asked %v", logs.asked)
	}

	logs.run.Path = filepath.Join(t.TempDir(), "missing.log")
	if got := readLog(t, srv, "card=c1"); got.Size != 0 || got.Content != "" || got.Run != "r1" {
		t.Errorf("a log not yet created = %+v", got)
	}
	logs.run.Path = t.TempDir()
	if got := errorCode(get(t, srv, "/logs?card=c1")); got != "500 internal" {
		t.Errorf("a log that is a directory: %s", got)
	}
	locked := writeLog(t, "x")
	os.Chmod(locked, 0)
	logs.run.Path = locked
	if got := errorCode(get(t, srv, "/logs?card=c1")); got != "500 internal" {
		t.Errorf("an unreadable log: %s", got)
	}
}

func TestReadLog_RunSelector(t *testing.T) {
	logs := &stubLogs{byID: cards.LogRun{Card: "c1", Run: "r9", Step: "gate", Path: writeLog(t, "nine\n"), Running: true}}
	srv := logsServer(logs)
	got := readLog(t, srv, "run=r9")
	want := api.RunLogRead{Card: "c1", Run: "r9", Step: "gate", Running: true, Size: 5, Content: "nine\n",
		Format: api.RunLogReadFormatText, Entries: []api.TranscriptEntry{}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("run log = %+v, want %+v", got, want)
	}
	if fmt.Sprint(logs.asked) != "[run r9]" {
		t.Errorf("asked %v", logs.asked)
	}
}

func writeTranscript(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "r1.transcript.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadLog_Transcript(t *testing.T) {
	content := `{"at":"t1","kind":"text","text":"hello"}` + "\n" +
		`{"at":"t2","kind":"tool","call_id":"c1","name":"bash","args":{"command":"ls"},"started_at":"t2"}` + "\n"
	logs := &stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Step: "action",
		Path: writeLog(t, "plain log\n"), Transcript: writeTranscript(t, content), Running: true}}
	srv := logsServer(logs)
	want := api.RunLogRead{Card: "c1", Run: "r1", Step: "action", Running: true, Size: int64(len(content)),
		Format: api.RunLogReadFormatTranscript,
		Entries: []api.TranscriptEntry{
			{At: "t1", Kind: api.TranscriptEntryKindText, Text: "hello"},
			{At: "t2", Kind: api.TranscriptEntryKindTool, CallId: "c1", Name: "bash", Args: map[string]any{"command": "ls"}, StartedAt: "t2"},
		}}
	got := readLog(t, srv, "card=c1&format=transcript")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("transcript = %+v, want %+v", got, want)
	}
	if got := readLog(t, srv, "card=c1&format=transcript&limit=1"); !reflect.DeepEqual(got, want) {
		t.Errorf("limit applies to text only: %+v", got)
	}
	if got := readLog(t, srv, "card=c1&format=text"); got.Format != api.RunLogReadFormatText || got.Content != "plain log\n" || len(got.Entries) != 0 {
		t.Errorf("explicit text = %+v", got)
	}

	logs.run.Transcript = filepath.Join(t.TempDir(), "missing.transcript.jsonl")
	got = readLog(t, srv, "card=c1&format=transcript")
	if got.Format != api.RunLogReadFormatTranscript || got.Size != 0 || got.Content != "" || got.Entries == nil || len(got.Entries) != 0 {
		t.Errorf("missing transcript = %+v", got)
	}

	logs.run = cards.LogRun{Card: "c1", Run: "r1", Step: "action", Path: writeLog(t, "command out\n")}
	got = readLog(t, srv, "card=c1&format=transcript")
	if got.Format != api.RunLogReadFormatText || got.Content != "command out\n" || got.Size != 12 || len(got.Entries) != 0 {
		t.Errorf("fallback = %+v", got)
	}
}

func TestReadLog_TranscriptErrors(t *testing.T) {
	for name, path := range map[string]string{
		"not json":     writeTranscript(t, "not json\n"),
		"missing at":   writeTranscript(t, `{"kind":"text","text":"hi"}`+"\n"),
		"unknown kind": writeTranscript(t, `{"at":"t","kind":"bogus"}`+"\n"),
		"unreadable":   t.TempDir(),
	} {
		logs := &stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Path: writeLog(t, "x"), Transcript: path}}
		if got := errorCode(get(t, logsServer(logs), "/logs?card=c1&format=transcript")); got != "500 internal" {
			t.Errorf("%s: got %q, want 500 internal", name, got)
		}
	}
}

func TestReadLog_Errors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		srv   *httpserver.Server
		query string
		want  string
	}{
		{"no store", logsServer(nil), "card=c1", "503 store_unavailable"},
		{"neither", logsServer(&stubLogs{}), "", "400 invalid_request"},
		{"both", logsServer(&stubLogs{}), "card=c1&slot=0", "400 invalid_request"},
		{"card and run", logsServer(&stubLogs{}), "card=c1&run=r1", "400 invalid_request"},
		{"slot and run", logsServer(&stubLogs{}), "slot=0&run=r1", "400 invalid_request"},
		{"all three", logsServer(&stubLogs{}), "card=c1&slot=0&run=r1", "400 invalid_request"},
		{"bad slot with run", logsServer(&stubLogs{}), "slot=x&run=r1", "400 invalid_request"},
		{"bad slot", logsServer(&stubLogs{}), "slot=x", "400 invalid_request"},
		{"negative slot", logsServer(&stubLogs{}), "slot=-1", "400 invalid_request"},
		{"bad limit", logsServer(&stubLogs{}), "card=c1&limit=0", "400 invalid_request"},
		{"bad format", logsServer(&stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Path: writeLog(t, "x")}}), "card=c1&format=json", "400 invalid_request"},
		{"not found", logsServer(&stubLogs{err: fmt.Errorf("%w: c9", cards.ErrCardNotFound)}), "card=c9", "404 card_not_found"},
		{"slot free", logsServer(&stubLogs{err: fmt.Errorf("%w: 3", cards.ErrSlotFree)}), "slot=3", "404 slot_free"},
		{"run not found", logsServer(&stubLogs{err: fmt.Errorf("%w: r9", cards.ErrRunNotFound)}), "run=r9", "404 run_not_found"},
		{"no run log", logsServer(&stubLogs{err: fmt.Errorf("%w: c1", cards.ErrNoRunLog)}), "card=c1", "404 no_run_log"},
		{"ambiguous", logsServer(&stubLogs{err: fmt.Errorf("%w: c", cards.ErrAmbiguousCard)}), "card=c", "409 ambiguous_card"},
		{"store fails", logsServer(&stubLogs{err: errors.New("locked")}), "card=c1", "503 store_unavailable"},
	} {
		if got := errorCode(get(t, tc.srv, "/logs?"+tc.query)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLogStreamAcceptsUIOrigin(t *testing.T) {
	logs := &stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Path: writeLog(t, "first\n")}}
	srv := logsServer(logs)
	hub := boardstream.New(slog.New(slog.NewJSONHandler(&syncLogs{}, nil)))
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	srv.SetGuard(httpserver.NewGuard(ts.Listener.Addr().String(), nil))
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/logs?slot=0", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://127.0.0.1:8742"}},
	})
	if err != nil {
		t.Fatalf("UI origin was refused: %v", err)
	}
	defer c.CloseNow()
	_, data, err := c.Read(ctx)
	var chunk boardstream.LogMessage
	if err != nil || json.Unmarshal(data, &chunk) != nil || chunk.Type != boardstream.TypeLog {
		t.Fatalf("chunk %s: %v", data, err)
	}
}

// records parses the JSON log lines in buf and returns those with msg.
func records(buf *syncLogs, msg string) []map[string]any {
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func TestLogStreamRunSelector(t *testing.T) {
	logs := &stubLogs{byID: cards.LogRun{Card: "c1", Run: "r9", Step: "gate", Path: writeLog(t, "run nine\n")}}
	buf := &syncLogs{}
	log := slog.New(slog.NewJSONHandler(buf, nil))
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, &stubCards{}, log)
	srv.SetLogs(logs)
	hub := boardstream.New(log)
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/logs?run=r9", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	_, data, err := c.Read(ctx)
	var chunk boardstream.LogMessage
	if err != nil || json.Unmarshal(data, &chunk) != nil || chunk.Data.Text != "run nine\n" || chunk.Data.Run != "r9" {
		t.Fatalf("chunk %s %v", data, err)
	}
	logs.end()
	_, data, err = c.Read(ctx)
	var end boardstream.EndMessage
	if err != nil || json.Unmarshal(data, &end) != nil || end.Data.Outcome != "ok" {
		t.Fatalf("end %s %v", data, err)
	}
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Errorf("close = %v", err)
	}
	if fmt.Sprint(logs.asked) != "[run r9]" {
		t.Errorf("asked %v", logs.asked)
	}
	var followed, closed []map[string]any
	for deadline := time.Now().Add(5 * time.Second); ; {
		followed, closed = records(buf, "log followed"), records(buf, "log follow closed")
		if len(closed) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(followed) != 1 || followed[0]["card"] != "c1" || followed[0]["run_id"] != "r9" || followed[0]["path"] != logs.byID.Path {
		t.Errorf("log followed = %v", followed)
	}
	if len(closed) != 1 || closed[0]["card"] != "c1" || closed[0]["run_id"] != "r9" || closed[0]["reason"] != "ended" || closed[0]["bytes"] != float64(9) {
		t.Errorf("log follow closed = %v", closed)
	}
}

func TestLogStream(t *testing.T) {
	logs := &stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Path: writeLog(t, "first\n")}}
	srv := logsServer(logs)
	hub := boardstream.New(slog.New(slog.NewJSONHandler(&syncLogs{}, nil)))
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/logs?slot=0", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	_, data, err := c.Read(ctx)
	var chunk boardstream.LogMessage
	if err != nil || json.Unmarshal(data, &chunk) != nil || chunk.Type != boardstream.TypeLog || chunk.Data.Text != "first\n" || chunk.Data.Run != "r1" || chunk.Data.Format != boardstream.FormatText {
		t.Fatalf("chunk %s %v", data, err)
	}
	logs.end()
	_, data, err = c.Read(ctx)
	var end boardstream.EndMessage
	if err != nil || json.Unmarshal(data, &end) != nil || end.Type != boardstream.TypeEnd || end.Data.Outcome != "ok" {
		t.Fatalf("end %s %v", data, err)
	}
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Errorf("close = %v", err)
	}

	for name, s := range map[string]*httpserver.Server{"no hub": logsServer(logs), "no store": func() *httpserver.Server {
		s := logsServer(nil)
		s.SetHub(hub)
		return s
	}()} {
		if got := errorCode(get(t, s, "/ws/logs?slot=0")); got != "503 store_unavailable" {
			t.Errorf("%s: %s", name, got)
		}
	}
	if rec := get(t, srv, "/ws/logs?slot=0"); rec.Code == http.StatusOK || rec.Code == http.StatusSwitchingProtocols {
		t.Errorf("a plain GET was upgraded: %d", rec.Code)
	}
	if got := errorCode(get(t, srv, "/ws/logs?slot=0&format=json")); got != "400 invalid_request" {
		t.Errorf("bad format: %s", got)
	}
}

func TestLogStreamTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r1.transcript.jsonl")
	line1 := `{"at":"t1","kind":"text","text":"one"}` + "\n"
	if err := os.WriteFile(path, []byte(line1), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := &stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Step: "action", Path: writeLog(t, "plain\n"), Transcript: path}}
	srv := logsServer(logs)
	hub := boardstream.New(slog.New(slog.NewJSONHandler(&syncLogs{}, nil)))
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/logs?slot=0&format=transcript", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	readEntry := func() boardstream.TranscriptMessage {
		t.Helper()
		_, data, err := c.Read(ctx)
		var msg boardstream.TranscriptMessage
		if err != nil || json.Unmarshal(data, &msg) != nil || msg.Type != boardstream.TypeTranscript || msg.Data.Run != "r1" {
			t.Fatalf("transcript message %s: %v", data, err)
		}
		return msg
	}
	first := readEntry()
	if want := (api.TranscriptEntry{At: "t1", Kind: api.TranscriptEntryKindText, Text: "one"}); !reflect.DeepEqual(first.Data.Entry, want) {
		t.Errorf("first entry = %+v, want %+v", first.Data.Entry, want)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"at":"t2","kind":"note","text":"two"}` + "\n")
	f.Close()
	second := readEntry()
	if want := (api.TranscriptEntry{At: "t2", Kind: api.TranscriptEntryKindNote, Text: "two"}); !reflect.DeepEqual(second.Data.Entry, want) {
		t.Errorf("second entry = %+v, want %+v", second.Data.Entry, want)
	}
	logs.end()
	_, data, err := c.Read(ctx)
	var end boardstream.EndMessage
	if err != nil || json.Unmarshal(data, &end) != nil || end.Data.Outcome != "ok" {
		t.Fatalf("end %s %v", data, err)
	}
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Errorf("close = %v", err)
	}
}

func TestLogStreamTranscriptFallback(t *testing.T) {
	logs := &stubLogs{run: cards.LogRun{Card: "c1", Run: "r1", Path: writeLog(t, "command out\n")}}
	srv := logsServer(logs)
	hub := boardstream.New(slog.New(slog.NewJSONHandler(&syncLogs{}, nil)))
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/logs?card=c1&format=transcript", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	_, data, err := c.Read(ctx)
	var chunk boardstream.LogMessage
	if err != nil || json.Unmarshal(data, &chunk) != nil || chunk.Type != boardstream.TypeLog ||
		chunk.Data.Format != boardstream.FormatText || chunk.Data.Text != "command out\n" || chunk.Data.Run != "r1" {
		t.Fatalf("chunk %s %v", data, err)
	}
	logs.end()
	_, data, err = c.Read(ctx)
	var end boardstream.EndMessage
	if err != nil || json.Unmarshal(data, &end) != nil || end.Type != boardstream.TypeEnd || end.Data.Outcome != "ok" {
		t.Fatalf("end %s %v", data, err)
	}
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Errorf("close = %v", err)
	}
}

func TestReadLog_RebuildTranscript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "r1.log")
	if err := os.WriteFile(path, []byte("plain log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	events := `{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"hello"}]}}` + "\n" +
		`not json` + "\n" +
		`{"type":"agent_settled"}` + "\n"
	if err := os.WriteFile(execute.EventsFile(path), []byte(events), 0o644); err != nil {
		t.Fatal(err)
	}
	started, ended := "2026-01-02T03:04:05Z", "2026-01-02T03:04:15Z"
	run := cards.LogRun{Card: "c1", Run: "r1", Step: "action", Path: path, StartedAt: started, EndedAt: ended}
	logs := &stubLogs{run: run, byID: run}
	logs.record = func(id, p string) error {
		logs.mu.Lock()
		logs.run.Transcript = p
		logs.byID.Transcript = p
		logs.mu.Unlock()
		return nil
	}
	buf := &syncLogs{}
	log := slog.New(slog.NewJSONHandler(buf, nil))
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, &stubCards{}, log)
	srv.SetLogs(logs)

	target := execute.TranscriptFile(path)
	got := readLog(t, srv, "run=r1&format=transcript")
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("transcript not cached: %v", err)
	}
	want := api.RunLogRead{Card: "c1", Run: "r1", Step: "action", Format: api.RunLogReadFormatTranscript,
		Size: info.Size(),
		Entries: []api.TranscriptEntry{
			{At: started, Kind: api.TranscriptEntryKindText, Text: "hello"},
			{At: ended, Kind: api.TranscriptEntryKindSettled},
		}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rebuilt = %+v, want %+v", got, want)
	}
	if fmt.Sprint(logs.recorded) != "[r1 "+target+"]" {
		t.Errorf("recorded = %v", logs.recorded)
	}
	rebuilt := records(buf, "transcript rebuilt")
	if len(rebuilt) != 1 || rebuilt[0]["run"] != "r1" || rebuilt[0]["card"] != "c1" || rebuilt[0]["entries"] != float64(2) {
		t.Errorf("transcript rebuilt records = %v", rebuilt)
	}

	if err := os.Remove(execute.EventsFile(path)); err != nil {
		t.Fatal(err)
	}
	if got := readLog(t, srv, "run=r1&format=transcript"); !reflect.DeepEqual(got, want) {
		t.Errorf("cached = %+v, want %+v", got, want)
	}
	if len(logs.recorded) != 1 {
		t.Errorf("recorded %d times, want once", len(logs.recorded))
	}
}

func TestReadLog_RebuildTranscript_EmptyOrMalformedEvents(t *testing.T) {
	for name, content := range map[string]string{
		"empty":     "",
		"malformed": "not json\n{bad}\n",
	} {
		path := writeLog(t, "plain log\n")
		if err := os.WriteFile(execute.EventsFile(path), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		run := cards.LogRun{Card: "c1", Run: "r1", Step: "action", Path: path,
			StartedAt: "2026-01-02T03:04:05Z", EndedAt: "2026-01-02T03:04:15Z"}
		logs := &stubLogs{run: run, byID: run}
		srv := logsServer(logs)
		got := readLog(t, srv, "run=r1&format=transcript")
		if got.Format != api.RunLogReadFormatTranscript || got.Entries == nil || len(got.Entries) != 0 || got.Content != "" {
			t.Errorf("%s: got %+v", name, got)
		}
		if len(logs.recorded) != 1 {
			t.Errorf("%s: recorded %d times", name, len(logs.recorded))
		}
	}
}

func TestReadLog_RebuildTranscript_LiveUntouched(t *testing.T) {
	path := writeLog(t, "live log\n")
	if err := os.WriteFile(execute.EventsFile(path), []byte(`{"type":"agent_settled"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := cards.LogRun{Card: "c1", Run: "r1", Step: "action", Path: path, Running: true}
	logs := &stubLogs{run: run, byID: run}
	srv := logsServer(logs)
	got := readLog(t, srv, "run=r1&format=transcript")
	if got.Format != api.RunLogReadFormatText || got.Content != "live log\n" {
		t.Errorf("live run = %+v", got)
	}
	if len(logs.recorded) != 0 {
		t.Errorf("live run was recorded: %v", logs.recorded)
	}
	if _, err := os.Stat(execute.TranscriptFile(path)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("live run wrote a transcript: %v", err)
	}
}

func TestReadLog_RebuildTranscript_Errors(t *testing.T) {
	validEvents := []byte(`{"type":"agent_settled"}` + "\n")
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, path string) cards.LogRun
	}{
		{"bad started_at", func(t *testing.T, path string) cards.LogRun {
			os.WriteFile(execute.EventsFile(path), validEvents, 0o644)
			return cards.LogRun{Card: "c1", Run: "r1", Path: path, StartedAt: "bad", EndedAt: "2026-01-02T03:04:15Z"}
		}},
		{"bad ended_at", func(t *testing.T, path string) cards.LogRun {
			os.WriteFile(execute.EventsFile(path), validEvents, 0o644)
			return cards.LogRun{Card: "c1", Run: "r1", Path: path, StartedAt: "2026-01-02T03:04:05Z", EndedAt: "bad"}
		}},
		{"unreadable events", func(t *testing.T, path string) cards.LogRun {
			events := execute.EventsFile(path)
			os.WriteFile(events, validEvents, 0o644)
			os.Chmod(events, 0)
			return cards.LogRun{Card: "c1", Run: "r1", Path: path, StartedAt: "2026-01-02T03:04:05Z", EndedAt: "2026-01-02T03:04:15Z"}
		}},
		{"events is a directory", func(t *testing.T, path string) cards.LogRun {
			os.Mkdir(execute.EventsFile(path), 0o755)
			return cards.LogRun{Card: "c1", Run: "r1", Path: path, StartedAt: "2026-01-02T03:04:05Z", EndedAt: "2026-01-02T03:04:15Z"}
		}},
		{"record fails", func(t *testing.T, path string) cards.LogRun {
			os.WriteFile(execute.EventsFile(path), validEvents, 0o644)
			return cards.LogRun{Card: "c1", Run: "r1", Path: path, StartedAt: "2026-01-02T03:04:05Z", EndedAt: "2026-01-02T03:04:15Z"}
		}},
	} {
		path := filepath.Join(t.TempDir(), "r1.log")
		os.WriteFile(path, []byte("plain\n"), 0o644)
		run := tc.setup(t, path)
		logs := &stubLogs{run: run, byID: run}
		if tc.name == "record fails" {
			logs.record = func(string, string) error { return errors.New("db locked") }
		}
		if got := errorCode(get(t, logsServer(logs), "/logs?run=r1&format=transcript")); got != "500 internal" {
			t.Errorf("%s: got %q, want 500 internal", tc.name, got)
		}
	}
}
