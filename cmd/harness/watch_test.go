package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
)

const watchBoard = `{"id":"build","priority":1,"state":"valid","errors":[],"entry":"intake","draft":[],"closed":[],"stranded":[],"columns":[
 {"id":"intake","wip":null,"action":"human","gates":[],"ready":%s,"doing":[],"done":[],"published":[],"full":false}]}`

func watchSnapshot(seq int, ready string) string {
	return fmt.Sprintf(`{"seq":%d,"projects":[{"id":"6e492a7c-bb12-46a1-bf88-c96427f02a33","name":"acme/tools","boards":[%s]}]}`,
		seq, fmt.Sprintf(watchBoard, ready))
}

// watchServer answers GET /boards and /ws/board through the given handlers, passing each the
// round it is in: the number of GET /boards requests so far.
type watchServer struct {
	mu     sync.Mutex
	rounds int
	boards func(round int, w http.ResponseWriter, r *http.Request)
	stream func(round int, w http.ResponseWriter, r *http.Request)
}

func (s *watchServer) start(t *testing.T) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if r.URL.Path == "/boards" {
			s.rounds++
		}
		round := s.rounds
		s.mu.Unlock()
		switch r.URL.Path {
		case "/boards":
			if q := r.URL.Query(); q.Get("project") != "acme/tools" || q.Get("board") != "build" {
				t.Errorf("GET /boards query = %s", r.URL.RawQuery)
			}
			s.boards(round, w, r)
		case "/ws/board":
			s.stream(round, w, r)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// stubWatch replaces the watch seams: the context the test cancels, and a sleep that records
// each wait and fails on call failAt (0 never fails).
func stubWatch(t *testing.T, failAt int) (cancel context.CancelFunc, waits func() []time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var got []time.Duration
	oldCtx, oldSleep := watchContext, sleep
	watchContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	sleep = func(_ context.Context, d time.Duration) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, d)
		if len(got) == failAt {
			return context.Canceled
		}
		return nil
	}
	t.Cleanup(func() {
		watchContext, sleep = oldCtx, oldSleep
		cancel()
	})
	return cancel, func() []time.Duration {
		mu.Lock()
		defer mu.Unlock()
		return append([]time.Duration(nil), got...)
	}
}

var watchArgs = []string{"status", "--watch", "--project", "acme/tools", "--board", "build"}

func TestRun_StatusWatch(t *testing.T) {
	cancel, waits := stubWatch(t, 0)
	srv := &watchServer{}
	srv.boards = func(round int, w http.ResponseWriter, r *http.Request) {
		if round == 2 {
			writeJSON(w, http.StatusServiceUnavailable, `{"error":{"code":"store_unavailable","message":"the store is not open"}}`)
			return
		}
		writeJSON(w, http.StatusOK, watchSnapshot(round, "[]"))
	}
	srv.stream = func(round int, w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("since"); got != fmt.Sprint(round) {
			t.Errorf("round %d: since = %s", round, got)
		}
		if round == 3 {
			writeJSON(w, http.StatusNotFound, `{"error":{"code":"unknown_board","message":"gone"}}`)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		ctx := r.Context()
		switch round {
		case 1:
			msg := fmt.Sprintf(`{"type":"board","ts":"2026-12-20T00:00:00Z","seq":7,"data":{"project":{"id":"p","name":"acme/tools"},"board":%s}}`,
				fmt.Sprintf(watchBoard, `[{"id":"c1"}]`))
			_ = c.Write(ctx, websocket.MessageText, []byte(msg))
			_ = c.Close(websocket.StatusTryAgainLater, "slow")
		case 4:
			_ = c.Write(ctx, websocket.MessageText, []byte("not json"))
			_ = c.Close(websocket.StatusNormalClosure, "")
		default:
			cancel()
			<-c.CloseRead(ctx).Done()
		}
	}
	ts := srv.start(t)

	var stdout, stderr bytes.Buffer
	if code := run(append(watchArgs, "--addr", ts.URL), nil, &stdout, &stderr, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d stderr = %s", code, stderr.String())
	}
	frames := strings.Split(stdout.String(), "\033[H\033[2J")
	if len(frames) != 6 || !strings.Contains(frames[1], "wip unlimited  ready 0") ||
		!strings.Contains(frames[2], "wip unlimited  ready 1") {
		t.Errorf("frames = %q", frames)
	}
	for _, want := range []string{
		"board stream closed: slow (1013); reconnecting in 1s",
		"store_unavailable: the store is not open; reconnecting in 2s",
		"GET /ws/board: ",
		"; reconnecting in 4s",
		"decode board message: ",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr.String())
		}
	}
	if got := fmt.Sprint(waits()); got != "[1s 2s 4s 1s]" {
		t.Errorf("waits = %s", got)
	}
}

func TestRun_StatusWatchBacksOff(t *testing.T) {
	_, waits := stubWatch(t, 7)
	srv := &watchServer{boards: func(_ int, w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusServiceUnavailable, `{"error":{"code":"store_unavailable","message":"the store is not open"}}`)
	}}
	ts := srv.start(t)
	if code := run(append(watchArgs, "--addr", ts.URL), nil, io.Discard, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if got := fmt.Sprint(waits()); got != "[1s 2s 4s 8s 16s 30s 30s]" {
		t.Errorf("waits = %s", got)
	}
}

func TestRun_StatusWatchEnds(t *testing.T) {
	cancel, _ := stubWatch(t, 0)
	srv := &watchServer{boards: func(round int, w http.ResponseWriter, _ *http.Request) {
		if round == 1 {
			writeJSON(w, http.StatusNotFound, `{"error":{"code":"unknown_board","message":"no board build"}}`)
			return
		}
		cancel()
	}}
	ts := srv.start(t)
	var stderr bytes.Buffer
	if code := run(append(watchArgs, "--addr", ts.URL), nil, io.Discard, &stderr, getenvEmpty, ts.Client()); code != 1 ||
		!strings.Contains(stderr.String(), "unknown_board: no board build") {
		t.Fatalf("unknown board: code = %d stderr = %s", code, stderr.String())
	}
	if code := run(append(watchArgs, "--addr", ts.URL), nil, io.Discard, &stderr, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("Ctrl-C during GET: code = %d", code)
	}
}

func TestRun_StatusWatchUsage(t *testing.T) {
	for _, args := range [][]string{
		{"status", "--watch"},
		{"status", "--watch", "--project", "acme/tools"},
		{"status", "--watch", "--board", "build"},
		append(watchArgs, "--json"),
	} {
		var stderr bytes.Buffer
		if code := run(args, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "Usage: harness status") {
			t.Errorf("%v: code = %d stderr = %q", args, code, stderr.String())
		}
	}
}

func TestRun_StatusFilters(t *testing.T) {
	srv := &watchServer{boards: func(_ int, w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, watchSnapshot(1, "[]"))
	}}
	ts := srv.start(t)
	var stdout bytes.Buffer
	if code := run([]string{"status", "--project", "acme/tools", "--board", "build", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty,
		ts.Client()); code != 0 || !strings.HasPrefix(stdout.String(), "acme/tools\n  build (priority 1)\n") {
		t.Fatalf("code = %d stdout = %q", code, stdout.String())
	}
}

func TestWatchSeams(t *testing.T) {
	ctx, stop := watchContext()
	stop()
	<-ctx.Done()

	if err := sleep(context.Background(), time.Millisecond); err != nil {
		t.Errorf("sleep = %v", err)
	}
	if err := sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled sleep = %v", err)
	}
}

func TestFollow_DroppedConnection(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		_ = c.CloseNow()
	}))
	defer ts.Close()
	conn, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	err = follow(context.Background(), io.Discard, conn, api.BoardsSnapshot{})
	var closed websocket.CloseError
	if err == nil || errors.As(err, &closed) || !strings.HasPrefix(err.Error(), "board stream: ") {
		t.Errorf("follow = %v", err)
	}
}
