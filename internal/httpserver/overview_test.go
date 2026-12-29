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
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/overview"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

type stubOverview struct {
	mu     sync.Mutex
	snap   overview.Snapshot
	err    error
	failAt int
	reads  int
}

func (o *stubOverview) Snapshot(context.Context) (overview.Snapshot, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reads++
	if o.err != nil {
		return overview.Snapshot{}, o.err
	}
	if o.failAt > 0 && o.reads == o.failAt {
		return overview.Snapshot{}, errors.New("view failed")
	}
	return o.snap, nil
}

func (o *stubOverview) set(s overview.Snapshot) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.snap = s
}

func (o *stubOverview) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.reads
}

func intPtr(n int) *int { return &n }

func overviewSnap(seq int64, activity string) overview.Snapshot {
	return overview.Snapshot{
		Seq:        seq,
		Thresholds: overview.DefaultThresholds(),
		Projects: []overview.Project{{
			ID: "p1", Name: "acme/tools", URL: "https://github.com/acme/tools",
			Throughput: overview.Throughput{ClosedToday: 1, Days: []overview.ThroughputDay{{Date: "2026-03-10", Closed: 1}}},
			Boards: []overview.Board{{
				ID: "build", Name: "Build", Project: "acme/tools", Activity: activity,
				LastActivityAt: "2026-03-10T11:55:00Z",
				Columns:        []overview.Column{{ID: "plan", Name: "Plan", State: overview.ColumnStateIdle, WIP: intPtr(1), Full: true, Ready: 1}},
				Cards: []overview.Card{{
					ID: "c1", Title: "Card", Column: "plan", SubColumn: "ready", Verb: overview.VerbWaitingForSeat,
					Since: "2026-03-10T11:58:00Z", AgeSeconds: 120,
					LastRun: &overview.Run{Step: "action", Status: "running", ElapsedSeconds: 10, Model: "m", LogTail: "tail"},
				}},
				Seams: []overview.Seam{{Kind: overview.SeamWaitingOnDependency, Card: "c1", TargetProject: "acme/tools", TargetBoard: "other", TargetCard: "c2", Label: "waiting on other #c2"}},
			}},
		}},
		Attention: []overview.AttentionItem{{Project: "acme/tools", Board: "build", Card: "c1", Title: "Card", Verb: overview.VerbWaitingForSeat, Since: "2026-03-10T11:58:00Z", AgeSeconds: 120}},
		Seats:     overview.Seats{Used: 1, Agents: 2, Projects: 1},
		Health:    []overview.HealthItem{{Kind: overview.HealthPullFailed, Project: "acme/tools", Message: "pull failed"}},
	}
}

type overviewEnv struct {
	srv  *httpserver.Server
	hub  *boardstream.Hub
	ov   *stubOverview
	logs *syncLogs
	ts   *httptest.Server
}

func newOverviewEnv(t *testing.T, snap overview.Snapshot) *overviewEnv {
	t.Helper()
	e := &overviewEnv{ov: &stubOverview{snap: snap}, logs: &syncLogs{}}
	log := slog.New(slog.NewJSONHandler(e.logs, nil))
	e.srv = httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, log)
	e.srv.SetOverview(e.ov)
	e.hub = boardstream.New(log)
	e.srv.SetHub(e.hub)
	e.ts = httptest.NewServer(e.srv.Handler())
	t.Cleanup(func() {
		e.hub.Close()
		e.ts.Close()
	})
	return e
}

func (e *overviewEnv) dial(t *testing.T, since string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/ws/overview?since="+since, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func readOverview(t *testing.T, c *websocket.Conn) boardstream.OverviewMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m boardstream.OverviewMessage
	if typ != websocket.MessageText || json.Unmarshal(data, &m) != nil {
		t.Fatalf("message %v %s", typ, data)
	}
	return m
}

func waitOverviewReads(t *testing.T, o *stubOverview, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); o.count() < n; {
		if time.Now().After(deadline) {
			t.Fatalf("overview reads = %d, want %d", o.count(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func waitOverviewLog(t *testing.T, logs *syncLogs, needle string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(logs.String(), needle); {
		if time.Now().After(deadline) {
			t.Fatalf("log lacks %q: %s", needle, logs.String())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestGetOverview(t *testing.T) {
	want := overviewSnap(3, overview.StateWorking)
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	srv.SetOverview(&stubOverview{snap: want})
	rec := get(t, srv, "/overview")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var got overview.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !snapshotEqual(got, want) {
		t.Errorf("got = %+v, want %+v", got, want)
	}
	for _, key := range []string{`"seq"`, `"moved_seconds"`, `"stalled_seconds"`, `"silent_seconds"`, `"activity"`, `"state"`, `"closed_today"`, `"log_tail"`, `"waiting_on"`, `"oldest_in_flow"`, `"health"`, `"attention"`, `"seats"`, `"thresholds"`, `"throughput"`} {
		if !strings.Contains(rec.Body.String(), key) {
			t.Errorf("body lacks %s: %s", key, rec.Body.String())
		}
	}
}

// snapshotEqual compares JSON-round-trippable snapshots, handling the WIP pointer.
func snapshotEqual(a, b overview.Snapshot) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func TestGetOverview_StoreUnavailable(t *testing.T) {
	none := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	if got := errorCode(get(t, none, "/overview")); got != "503 store_unavailable" {
		t.Errorf("nil overview: %s", got)
	}
	failing := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	failing.SetOverview(&stubOverview{err: errors.New("locked")})
	rec := get(t, failing, "/overview")
	if got := errorCode(rec); got != "503 store_unavailable" || !strings.Contains(rec.Body.String(), "locked") {
		t.Errorf("snapshot error: %s body %s", got, rec.Body.String())
	}
}

func TestOverviewStream_RejectsBadSince(t *testing.T) {
	e := newOverviewEnv(t, overviewSnap(3, overview.StateWorking))
	for _, path := range []string{"/ws/overview", "/ws/overview?since=", "/ws/overview?since=-1", "/ws/overview?since=abc"} {
		if got := errorCode(get(t, e.srv, path)); got != "400 invalid_request" {
			t.Errorf("%s: %s", path, got)
		}
	}
	if e.ov.count() != 0 {
		t.Errorf("bad since read the snapshot %d times", e.ov.count())
	}
}

func TestOverviewStream_NilSourcesUnavailable(t *testing.T) {
	hub := boardstream.New(logging.Discard())
	t.Cleanup(hub.Close)
	noOverview := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	noOverview.SetHub(hub)
	noHub := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	noHub.SetOverview(&stubOverview{snap: overviewSnap(1, overview.StateWorking)})
	none := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	for name, srv := range map[string]*httpserver.Server{"no overview": noOverview, "no hub": noHub, "neither": none} {
		if got := errorCode(get(t, srv, "/ws/overview?since=0")); got != "503 store_unavailable" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestOverviewStream_SnapshotError(t *testing.T) {
	e := newOverviewEnv(t, overviewSnap(1, overview.StateWorking))
	e.ov.err = errors.New("locked")
	rec := get(t, e.srv, "/ws/overview?since=0")
	if got := errorCode(rec); got != "503 store_unavailable" || !strings.Contains(rec.Body.String(), "locked") {
		t.Errorf("got %s body %s", got, rec.Body.String())
	}
}

func TestOverviewStream_StreamsSnapshot(t *testing.T) {
	first := overviewSnap(3, overview.StateWorking)
	e := newOverviewEnv(t, first)
	c := e.dial(t, "0")
	m := readOverview(t, c)
	if m.Type != boardstream.TypeOverview || m.Seq != 3 || !snapshotEqual(m.Data, first) {
		t.Fatalf("first = %+v", m)
	}
	if m.TS == "" {
		t.Error("message has no ts")
	}
	second := overviewSnap(4, overview.StateNeedsYou)
	e.ov.set(second)
	e.hub.Changed()
	if m := readOverview(t, c); m.Seq != 4 || !snapshotEqual(m.Data, second) {
		t.Fatalf("change = %+v", m)
	}
	if err := c.Close(websocket.StatusNormalClosure, "done"); err != nil {
		t.Fatal(err)
	}
	waitOverviewLog(t, e.logs, `"reason":"client"`)
	logs := e.logs.String()
	if !strings.Contains(logs, `"stream":"overview"`) || !strings.Contains(logs, `"since":0`) || !strings.Contains(logs, `"seq":4`) {
		t.Errorf("stream logs = %s", logs)
	}
}

func TestOverviewStream_BaselineAndChange(t *testing.T) {
	e := newOverviewEnv(t, overviewSnap(3, overview.StateWorking))
	c := e.dial(t, "3")
	// Pre-upgrade read plus the stream's initial baseline read; no message is sent for the
	// matching seq.
	waitOverviewReads(t, e.ov, 2)
	waitOverviewLog(t, e.logs, `"stream subscribed"`)
	second := overviewSnap(4, overview.StateSilent)
	e.ov.set(second)
	e.hub.Changed()
	if m := readOverview(t, c); m.Seq != 4 || m.Data.Projects[0].Boards[0].Activity != overview.StateSilent {
		t.Fatalf("change = %+v", m)
	}
	e.hub.Close()
	if got := readClose(t, c); got != websocket.StatusGoingAway {
		t.Errorf("close status = %v, want %v", got, websocket.StatusGoingAway)
	}
	waitOverviewLog(t, e.logs, `"reason":"shutdown"`)
}

func TestOverviewStream_ViewErrorClosesInternal(t *testing.T) {
	e := newOverviewEnv(t, overviewSnap(3, overview.StateWorking))
	e.ov.failAt = 2 // pre-upgrade read succeeds; the stream's first view fails.
	c := e.dial(t, "0")
	if got := readClose(t, c); got != websocket.StatusInternalError {
		t.Errorf("close status = %v, want %v", got, websocket.StatusInternalError)
	}
	waitOverviewLog(t, e.logs, `"reason":"error"`)
}

func TestOverviewStream_RejectsNonUpgrade(t *testing.T) {
	e := newOverviewEnv(t, overviewSnap(3, overview.StateWorking))
	if rec := get(t, e.srv, "/ws/overview?since=0"); rec.Code == http.StatusOK || rec.Code == http.StatusSwitchingProtocols {
		t.Errorf("a plain GET was upgraded: %d", rec.Code)
	}
}

func TestOverviewStream_Guard(t *testing.T) {
	e := newOverviewEnv(t, overviewSnap(3, overview.StateWorking))
	e.srv.SetGuard(httpserver.NewGuard(e.ts.Listener.Addr().String(), nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(e.ts.URL, "http") + "/ws/overview?since=0"
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://127.0.0.1:8742"}},
	})
	if err != nil {
		t.Fatalf("UI origin refused: %v", err)
	}
	defer c.CloseNow()
	if m := readOverview(t, c); m.Type != boardstream.TypeOverview {
		t.Errorf("message = %+v", m)
	}
	bad, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://evil.example"}},
	})
	if err == nil {
		_ = bad.CloseNow()
		t.Fatal("foreign origin was accepted")
	}
	if !strings.Contains(fmt.Sprint(err), "403") && !strings.Contains(e.logs.String(), `"code":"forbidden_origin"`) {
		t.Errorf("foreign origin error = %v logs = %s", err, e.logs.String())
	}
}
