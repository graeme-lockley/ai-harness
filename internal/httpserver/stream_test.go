package httpserver_test

import (
	"bytes"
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

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

const streamProject = "6e492a7c-bb12-46a1-bf88-c96427f02a33"

// liveBoards is a board lister the test can change while streams read it.
type liveBoards struct {
	mu     sync.Mutex
	boards []string
	err    error
}

func (b *liveBoards) Boards(context.Context) ([]project.ProjectBoards, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var loaded []board.Loaded
	for _, id := range b.boards {
		loaded = append(loaded, board.Loaded{Ref: board.BoardRef{ID: id}, Errors: []string{"not checked"}})
	}
	return []project.ProjectBoards{{Project: project.Project{ID: streamProject, Name: "acme/tools"}, Boards: loaded}}, b.err
}

func (b *liveBoards) set(err error, boards ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.boards, b.err = boards, err
}

// liveCards holds the drafts of every board, and the seq, under a lock.
type liveCards struct {
	stubCards
	mu     sync.Mutex
	drafts []string
	seq    int64
}

func (c *liveCards) Positions(context.Context, string, string) (cards.Positions, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var refs []cards.Ref
	for _, id := range c.drafts {
		refs = append(refs, cards.Ref{ID: id})
	}
	return cards.Positions{{Column: cards.Draft}: refs}, nil
}

func (c *liveCards) Seq(context.Context) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq, nil
}

func (c *liveCards) draft(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drafts = append(c.drafts, id)
	c.seq++
}

type streamEnv struct {
	url    string
	addr   string
	srv    *httpserver.Server
	hub    *boardstream.Hub
	boards *liveBoards
	cards  *liveCards
	logs   *syncLogs
}

type syncLogs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *syncLogs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *syncLogs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func newStreamEnv(t *testing.T) *streamEnv {
	t.Helper()
	e := &streamEnv{boards: &liveBoards{boards: []string{"build"}}, cards: &liveCards{seq: 3}, logs: &syncLogs{}}
	log := slog.New(slog.NewJSONHandler(e.logs, nil))
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, e.boards, e.cards, log)
	e.hub = boardstream.New(log)
	srv.SetHub(e.hub)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		e.hub.Close()
		ts.Close()
	})
	e.url = "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/board?project=acme/tools&board=build"
	e.addr = ts.Listener.Addr().String()
	e.srv = srv
	return e
}

func (e *streamEnv) dial(t *testing.T, since int64) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, fmt.Sprintf("%s&since=%d", e.url, since), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func TestBoardStreamAcceptsUIOrigin(t *testing.T) {
	e := newStreamEnv(t)
	e.srv.SetGuard(httpserver.NewGuard(e.addr, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, fmt.Sprintf("%s&since=3", e.url), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://127.0.0.1:8742"}},
	})
	if err != nil {
		t.Fatalf("UI origin was refused: %v", err)
	}
	defer c.CloseNow()
	e.waitSubscribed(t, 1)
}

// waitSubscribed waits until n streams have logged that they subscribed.
func (e *streamEnv) waitSubscribed(t *testing.T, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); strings.Count(e.logs.String(), `"stream subscribed"`) < n; {
		if time.Now().After(deadline) {
			t.Fatalf("subscribers never reached %d: %s", n, e.logs.String())
		}
		time.Sleep(time.Millisecond)
	}
}

func readMessage(t *testing.T, c *websocket.Conn) boardstream.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m boardstream.Message
	if typ != websocket.MessageText || json.Unmarshal(data, &m) != nil {
		t.Fatalf("message %v %s", typ, data)
	}
	return m
}

func readClose(t *testing.T, c *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err == nil {
		t.Fatalf("got a message, want a close: %s", data)
	}
	return websocket.CloseStatus(err)
}

func drafts(m boardstream.Message) []string {
	var ids []string
	for _, r := range m.Data.Board.Draft {
		ids = append(ids, r.Id)
	}
	return ids
}

func TestBoardStream_SendsChanges(t *testing.T) {
	e := newStreamEnv(t)
	c := e.dial(t, 0)
	m := readMessage(t, c)
	if m.Type != boardstream.TypeBoard || m.Seq != 3 || m.Data.Project.ID != streamProject || m.Data.Project.Name != "acme/tools" ||
		m.Data.Board.Id != "build" || len(m.Data.Board.Draft) != 0 {
		t.Fatalf("first message = %+v", m)
	}
	e.cards.draft("d1")
	e.hub.Changed()
	if m := readMessage(t, c); m.Seq != 4 || fmt.Sprint(drafts(m)) != "[d1]" {
		t.Fatalf("change = %+v", m)
	}
	if err := c.Close(websocket.StatusNormalClosure, "done"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(e.logs.String(), `"reason":"client"`); {
		if time.Now().After(deadline) {
			t.Fatalf("client close not logged: %s", e.logs.String())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestBoardStream_SinceCurrentWaits(t *testing.T) {
	e := newStreamEnv(t)
	c := e.dial(t, 3)
	e.waitSubscribed(t, 1)
	e.cards.draft("d1")
	e.hub.Changed()
	if m := readMessage(t, c); m.Seq != 4 || fmt.Sprint(drafts(m)) != "[d1]" {
		t.Fatalf("first message = %+v", m)
	}
}

func TestBoardStream_CarriesColumnDefinition(t *testing.T) {
	const src = `id: good
version: 1
entry: a
columns:
  - id: a
    description: "Do the thing."
    gates:
      - { id: check, type: command, description: "Check the thing.", run: make check }
`
	good, errs := board.ParseBoard("good", []byte(src))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	boards := stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards: []board.Loaded{
			{Ref: board.BoardRef{ID: "good", Priority: 1}, Board: good},
			{Ref: board.BoardRef{ID: "bad"}, Errors: []string{`entry "x" is not a column of this board`}},
		},
	}}}
	log := logging.Discard()
	hub := boardstream.New(log)
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, boards, &stubCards{seq: 7}, log)
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})
	dial := func(boardID string) *websocket.Conn {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		url := fmt.Sprintf("ws%s/ws/board?project=acme/tools&board=%s&since=0", strings.TrimPrefix(ts.URL, "http"), boardID)
		c, _, err := websocket.Dial(ctx, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		return c
	}
	m := readMessage(t, dial("good"))
	if m.Type != boardstream.TypeBoard || m.Data.Board.Id != "good" || len(m.Data.Board.Columns) != 1 {
		t.Fatalf("first message = %+v", m)
	}
	def := m.Data.Board.Columns[0].Definition
	if def.Description != "Do the thing." || len(def.Gates) != 1 || def.Gates[0].Id != "check" ||
		def.Gates[0].Description != "Check the thing." {
		t.Errorf("stream definition = %+v", def)
	}
	bad := readMessage(t, dial("bad"))
	if bad.Data.Board.Id != "bad" || bad.Data.Board.State != api.BoardStateInvalid || len(bad.Data.Board.Columns) != 0 {
		t.Errorf("invalid board message = %+v", bad.Data.Board)
	}
}

func TestBoardStream_Closes(t *testing.T) {
	cases := []struct {
		name   string
		change func(*streamEnv)
		want   websocket.StatusCode
	}{
		{"board gone", func(e *streamEnv) { e.boards.set(nil, "ideas") }, websocket.StatusPolicyViolation},
		{"store fails", func(e *streamEnv) { e.boards.set(errors.New("database is locked"), "build") }, websocket.StatusInternalError},
		{"server stops", func(*streamEnv) {}, websocket.StatusGoingAway},
	}
	for _, tc := range cases {
		e := newStreamEnv(t)
		c := e.dial(t, 3)
		e.waitSubscribed(t, 1)
		tc.change(e)
		if tc.want == websocket.StatusGoingAway {
			go e.hub.Close()
		} else {
			e.hub.Changed()
		}
		if got := readClose(t, c); got != tc.want {
			t.Errorf("%s: close status = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBoardStream_Rejected(t *testing.T) {
	boards := &liveBoards{boards: []string{"build"}}
	hub := boardstream.New(logging.Discard())
	t.Cleanup(hub.Close)
	newSrv := func(b httpserver.BoardLister, cs httpserver.CardService, h *boardstream.Hub) *httpserver.Server {
		srv := httpserver.New(runtime.New("", 1, "", ""), nil, b, cs, logging.Discard())
		if h != nil {
			srv.SetHub(h)
		}
		return srv
	}
	cases := []struct {
		name  string
		srv   *httpserver.Server
		query string
		want  string
	}{
		{"no hub", newSrv(boards, &liveCards{}, nil), "project=acme/tools&board=build&since=0", "503 store_unavailable"},
		{"no store", newSrv(nil, &liveCards{}, hub), "project=acme/tools&board=build&since=0", "503 store_unavailable"},
		{"no card service", newSrv(boards, nil, hub), "project=acme/tools&board=build&since=0", "503 store_unavailable"},
		{"no project", newSrv(boards, &liveCards{}, hub), "board=build&since=0", "400 invalid_request"},
		{"no board", newSrv(boards, &liveCards{}, hub), "project=acme/tools&since=0", "400 invalid_request"},
		{"no since", newSrv(boards, &liveCards{}, hub), "project=acme/tools&board=build", "400 invalid_request"},
		{"bad since", newSrv(boards, &liveCards{}, hub), "project=acme/tools&board=build&since=x", "400 invalid_request"},
		{"negative since", newSrv(boards, &liveCards{}, hub), "project=acme/tools&board=build&since=-1", "400 invalid_request"},
		{"unknown project", newSrv(boards, &liveCards{}, hub), "project=acme/web&board=build&since=0", "404 unknown_project"},
		{"unknown board", newSrv(boards, &liveCards{}, hub), "project=acme/tools&board=ideas&since=0", "404 unknown_board"},
		{"read failed", newSrv(stubBoards{err: errors.New("database is locked")}, &liveCards{}, hub),
			"project=acme/tools&board=build&since=0", "503 store_unavailable"},
	}
	for _, tc := range cases {
		rec := get(t, tc.srv, "/ws/board?"+tc.query)
		var e api.Error
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if got := fmt.Sprint(rec.Code, " ", e.Error.Code); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	rec := get(t, newSrv(boards, &liveCards{}, hub), "/ws/board?project=acme/tools&board=build&since=0")
	if rec.Code == http.StatusOK || rec.Code == http.StatusSwitchingProtocols {
		t.Errorf("a plain GET was upgraded: %d", rec.Code)
	}
}

func TestSetRunner(t *testing.T) {
	srv := httpserver.New(runtime.New("x", 1, "", ""), nil, nil, nil, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	srv.SetRunner(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for method, want := range map[string]int{http.MethodGet: http.StatusTeapot, http.MethodPost: http.StatusMethodNotAllowed} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(method, "/runner", nil))
		if rec.Code != want {
			t.Errorf("%s /runner = %d, want %d", method, rec.Code, want)
		}
	}
}
