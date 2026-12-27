package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/session"
)

type sessionStreamEnv struct {
	url     string
	hub     *boardstream.Hub
	logs    *syncLogs
	srv     *httpserver.Server
	sess    *stubSessions
	unwatch atomic.Int32
}

func newSessionStreamEnv(t *testing.T, snap session.Snapshot, updates chan session.Update, watchErr error) *sessionStreamEnv {
	t.Helper()
	e := &sessionStreamEnv{logs: &syncLogs{}}
	log := slog.New(slog.NewJSONHandler(e.logs, nil))
	e.hub = boardstream.New(log)
	e.sess = &stubSessions{
		watchSnap: snap, watchCh: updates, watchErr: watchErr,
		watchUnwatch: func() { e.unwatch.Add(1) },
	}
	e.srv = httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, log)
	e.srv.SetHub(e.hub)
	e.srv.SetSessions(e.sess)
	ts := httptest.NewServer(e.srv.Handler())
	t.Cleanup(func() {
		e.hub.Close()
		ts.Close()
	})
	e.url = "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/session?project=acme/tools&board=build"
	return e
}

func (e *sessionStreamEnv) dial(t *testing.T) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, e.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

type sessionStreamMessage struct {
	Type string          `json:"type"`
	TS   string          `json:"ts"`
	Data json.RawMessage `json:"data"`
}

func readSessionStreamMessage(t *testing.T, c *websocket.Conn) sessionStreamMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("message type = %v", typ)
	}
	var m sessionStreamMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("message %s: %v", data, err)
	}
	if _, err := time.Parse(time.RFC3339Nano, m.TS); err != nil {
		t.Errorf("ts %q: %v", m.TS, err)
	}
	return m
}

func waitForString(t *testing.T, fn func() string, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(fn(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("never saw %q in:\n%s", want, fn())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSessionStream_ReplayAndFollow(t *testing.T) {
	updates := make(chan session.Update, 8)
	snap := session.Snapshot{
		Status: api.ProjectSessionStatus{
			Project: "acme/tools", Board: "build", Live: true, Busy: true, Model: "fast", Branch: "main", Commit: "abc",
			Files: []api.ProjectSessionFile{},
		},
		Entries: []api.TranscriptEntry{
			{At: "2026-12-23T13:50:56Z", Kind: api.TranscriptEntryKindText, Text: "one"},
			{At: "2026-12-23T13:50:56Z", Kind: api.TranscriptEntryKindText, Text: "two"},
		},
		Truncated: true,
	}
	e := newSessionStreamEnv(t, snap, updates, nil)
	c := e.dial(t)

	first := readSessionStreamMessage(t, c)
	if first.Type != "status" {
		t.Fatalf("first type = %q", first.Type)
	}
	var st api.ProjectSessionStatus
	if err := json.Unmarshal(first.Data, &st); err != nil {
		t.Fatal(err)
	}
	if st.Project != "acme/tools" || st.Board != "build" || !st.Live || !st.Busy || st.Model != "fast" || st.Branch != "main" {
		t.Errorf("status = %+v", st)
	}

	second := readSessionStreamMessage(t, c)
	if second.Type != "entry" {
		t.Fatalf("second type = %q", second.Type)
	}
	var firstData map[string]json.RawMessage
	if err := json.Unmarshal(second.Data, &firstData); err != nil {
		t.Fatal(err)
	}
	var firstEntry api.TranscriptEntry
	if err := json.Unmarshal(firstData["entry"], &firstEntry); err != nil || firstEntry.Text != "one" {
		t.Errorf("first entry = %+v, %v", firstEntry, err)
	}
	if string(firstData["truncated"]) != "true" {
		t.Errorf("first replayed truncated = %s", firstData["truncated"])
	}

	third := readSessionStreamMessage(t, c)
	var thirdData map[string]json.RawMessage
	if err := json.Unmarshal(third.Data, &thirdData); err != nil {
		t.Fatal(err)
	}
	var secondEntry api.TranscriptEntry
	if err := json.Unmarshal(thirdData["entry"], &secondEntry); err != nil || secondEntry.Text != "two" {
		t.Errorf("second entry = %+v, %v", secondEntry, err)
	}
	if _, present := thirdData["truncated"]; present {
		t.Errorf("later replayed entry carries truncated: %v", thirdData)
	}

	// An empty update is ignored; live status and entry updates follow in order.
	updates <- session.Update{}
	liveStatus := api.ProjectSessionStatus{Project: "acme/tools", Board: "build", Live: true, Busy: false, Model: "fast", Files: []api.ProjectSessionFile{}}
	updates <- session.Update{Status: &liveStatus}
	liveEntry := api.TranscriptEntry{At: "2026-12-23T13:50:57Z", Kind: api.TranscriptEntryKindText, Text: "three"}
	updates <- session.Update{Entry: &liveEntry}

	live := readSessionStreamMessage(t, c)
	if live.Type != "status" {
		t.Fatalf("live message type = %q, data %s", live.Type, live.Data)
	}
	if err := json.Unmarshal(live.Data, &st); err != nil || st.Busy || st.Board != "build" {
		t.Errorf("live status = %+v, %v", st, err)
	}
	entryMsg := readSessionStreamMessage(t, c)
	if entryMsg.Type != "entry" {
		t.Fatalf("entry message type = %q", entryMsg.Type)
	}
	var liveData map[string]json.RawMessage
	if err := json.Unmarshal(entryMsg.Data, &liveData); err != nil {
		t.Fatal(err)
	}
	var gotEntry api.TranscriptEntry
	if err := json.Unmarshal(liveData["entry"], &gotEntry); err != nil || gotEntry.Text != "three" {
		t.Errorf("live entry = %+v, %v", gotEntry, err)
	}
	if _, present := liveData["truncated"]; present {
		t.Errorf("live entry carries truncated: %v", liveData)
	}

	waitForString(t, e.logs.String, `"stream subscribed"`)
	if !strings.Contains(e.logs.String(), `"stream":"session"`) || !strings.Contains(e.logs.String(), `"project":"acme/tools"`) || !strings.Contains(e.logs.String(), `"board":"build"`) {
		t.Errorf("subscription log:\n%s", e.logs.String())
	}
	if err := c.Close(websocket.StatusNormalClosure, "done"); err != nil {
		t.Fatal(err)
	}
	waitForString(t, e.logs.String, `"reason":"client"`)
	// The handler logs the client close inside ServePush and unwatches only after it returns.
	waitForString(t, func() string { return fmt.Sprint(e.unwatch.Load() > 0) }, "true")
}

func TestSessionStream_GuardRejectsBadOrigin(t *testing.T) {
	e := newSessionStreamEnv(t, session.Snapshot{Status: api.ProjectSessionStatus{Project: "acme/tools", Files: []api.ProjectSessionFile{}}}, make(chan session.Update), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"https://evil.example"}},
	})
	if err == nil {
		t.Fatal("bad origin was accepted")
	}
	if resp == nil {
		t.Fatal("no response for bad origin")
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusSwitchingProtocols {
		t.Errorf("status = %d", resp.StatusCode)
	}
}

func TestSessionStream_RequiresBoard(t *testing.T) {
	hub := boardstream.New(loggingDiscard())
	t.Cleanup(hub.Close)
	for _, path := range []string{
		"/ws/session?project=acme/tools",
		"/ws/session?project=acme/tools&board=",
		"/ws/session?project=acme/tools&board=%20",
	} {
		sessions := &stubSessions{}
		srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, loggingDiscard())
		srv.SetHub(hub)
		srv.SetSessions(sessions)
		rec := get(t, srv, path)
		var body api.Error
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if got := fmt.Sprint(rec.Code, " ", body.Error.Code); got != "400 invalid_request" {
			t.Errorf("%s: got %q, want 400 invalid_request", path, got)
		}
		if len(sessions.calls) != 0 {
			t.Errorf("%s called service: %v", path, sessions.calls)
		}
	}
}

func TestSessionStream_Rejected(t *testing.T) {
	hub := boardstream.New(loggingDiscard())
	t.Cleanup(hub.Close)
	withSessions := func(s *stubSessions) *httpserver.Server {
		srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, loggingDiscard())
		srv.SetHub(hub)
		if s != nil {
			srv.SetSessions(s)
		}
		return srv
	}
	cases := []struct {
		name string
		srv  func() *httpserver.Server
		path string
		want string
	}{
		{"no hub", func() *httpserver.Server {
			srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, loggingDiscard())
			srv.SetSessions(&stubSessions{})
			return srv
		}, "/ws/session?project=acme/tools&board=build", "503 store_unavailable"},
		{"no sessions", func() *httpserver.Server { return withSessions(nil) }, "/ws/session?project=acme/tools&board=build", "503 store_unavailable"},
		{"no project", func() *httpserver.Server { return withSessions(&stubSessions{}) }, "/ws/session?board=build", "400 invalid_request"},
		{"no board", func() *httpserver.Server { return withSessions(&stubSessions{}) }, "/ws/session?project=acme/tools", "400 invalid_request"},

		{"unknown project", func() *httpserver.Server {
			return withSessions(&stubSessions{watchErr: fmt.Errorf("%w: acme/web", session.ErrUnknownProject)})
		}, "/ws/session?project=acme/web&board=build", "404 unknown_project"},
		{"unknown board", func() *httpserver.Server {
			return withSessions(&stubSessions{watchErr: fmt.Errorf("%w: build", session.ErrUnknownBoard)})
		}, "/ws/session?project=acme/tools&board=build", "404 unknown_board"},
		{"project removed", func() *httpserver.Server {
			return withSessions(&stubSessions{watchErr: fmt.Errorf("%w: acme/tools", session.ErrProjectRemoved)})
		}, "/ws/session?project=acme/tools&board=build", "409 project_removed"},
		{"watch fails", func() *httpserver.Server {
			return withSessions(&stubSessions{watchErr: errors.New("disk gone")})
		}, "/ws/session?project=acme/tools&board=build", "500 internal"},
	}
	for _, tc := range cases {
		rec := get(t, tc.srv(), tc.path)
		var body api.Error
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if got := fmt.Sprint(rec.Code, " ", body.Error.Code); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	t.Run("upgrade failure unsubscribes", func(t *testing.T) {
		var unwatched atomic.Bool
		sessions := &stubSessions{watchUnwatch: func() { unwatched.Store(true) }}
		srv := withSessions(sessions)
		rec := get(t, srv, "/ws/session?project=acme/tools&board=build")
		if unwatched.Load() == false {
			t.Errorf("status = %d, unwatch not called", rec.Code)
		}
	})

	t.Run("close codes on shutdown and write errors", func(t *testing.T) {
		// Verify post-upgrade close codes:
		// 1001 going away when server/hub closes.
		updates := make(chan session.Update)
		snap := session.Snapshot{Status: api.ProjectSessionStatus{Project: "acme/tools"}}
		e := newSessionStreamEnv(t, snap, updates, nil)
		c, _, err := websocket.Dial(context.Background(), e.url, nil)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.CloseNow()
		// Read initial snapshot message.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _, err = c.Read(ctx)
		cancel()
		if err != nil {
			t.Fatalf("read snapshot: %v", err)
		}
		// Closing the hub sends 1001 going away.
		e.hub.Close()
		ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel2()
		_, _, err = c.Read(ctx2)
		if websocket.CloseStatus(err) != websocket.StatusGoingAway {
			t.Errorf("close error = %v, want StatusGoingAway (1001)", err)
		}
	})
}

func TestSessionStream_LogsBoard(t *testing.T) {
	updates := make(chan session.Update)
	snap := session.Snapshot{Status: api.ProjectSessionStatus{
		Project: "acme/tools", Board: "build", Files: []api.ProjectSessionFile{},
	}}
	e := newSessionStreamEnv(t, snap, updates, nil)
	c := e.dial(t)
	first := readSessionStreamMessage(t, c)
	if first.Type != "status" {
		t.Fatalf("first type = %q", first.Type)
	}
	waitForString(t, e.logs.String, `"stream subscribed"`)
	logs := e.logs.String()
	if !strings.Contains(logs, `"stream":"session"`) ||
		!strings.Contains(logs, `"project":"acme/tools"`) ||
		!strings.Contains(logs, `"board":"build"`) {
		t.Errorf("subscription log:\n%s", logs)
	}
	if err := c.Close(websocket.StatusNormalClosure, "done"); err != nil {
		t.Fatal(err)
	}
	waitForString(t, func() string { return fmt.Sprint(e.unwatch.Load() > 0) }, "true")
}

func loggingDiscard() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}
