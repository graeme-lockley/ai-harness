package boardstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

// fakeConn records messages and how it was closed. Writes block while block is set, until ctx
// ends; Ping fails from the pingFailAt'th call on (never when zero).
type fakeConn struct {
	msgs       chan Message
	raw        chan []byte
	closed     chan string
	block      bool
	writeErr   error
	pingFailAt int

	mu    sync.Mutex
	pings int
}

func newConn() *fakeConn {
	return &fakeConn{msgs: make(chan Message, 64), raw: make(chan []byte, 64), closed: make(chan string, 1)}
}

func (c *fakeConn) Write(ctx context.Context, data []byte) error {
	if c.block {
		<-ctx.Done()
		return ctx.Err()
	}
	if c.writeErr != nil {
		return c.writeErr
	}
	var m Message
	if err := json.Unmarshal(data, &m); err != nil {
		panic(err)
	}
	c.msgs <- m
	c.raw <- data
	return nil
}

func (c *fakeConn) Ping(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pings++
	if c.pingFailAt > 0 && c.pings >= c.pingFailAt {
		return errors.New("no pong")
	}
	return nil
}

func (c *fakeConn) Close(status int, reason string) error {
	c.closed <- fmt.Sprint(status, " ", reason)
	return nil
}

func (c *fakeConn) next(t *testing.T) Message {
	t.Helper()
	select {
	case m := <-c.msgs:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
		return Message{}
	}
}

func (c *fakeConn) waitClosed(t *testing.T) string {
	t.Helper()
	select {
	case s := <-c.closed:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("not closed")
		return ""
	}
}

// fakeBoard is a board view the test changes.
type fakeBoard struct {
	mu    sync.Mutex
	entry string
	seq   int64
	err   error
	reads int
}

func (b *fakeBoard) set(entry string, seq int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entry, b.seq = entry, seq
}

func (b *fakeBoard) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reads
}

func (b *fakeBoard) fail(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.err = err
}

func (b *fakeBoard) view(context.Context) (api.Board, int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads++
	return api.Board{Id: "build", Entry: b.entry}, b.seq, b.err
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) records(t *testing.T, msg string) []map[string]any {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(s.b.String()), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad record %q: %v", line, err)
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func newHub() (*Hub, *syncBuffer) {
	logs := &syncBuffer{}
	h := New(slog.New(slog.NewJSONHandler(logs, nil)))
	h.now = func() time.Time { return time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC) }
	return h, logs
}

var acme = Project{ID: "p1", Name: "acme/tools"}

// serve runs Serve in the background; done closes when it returns.
func serve(h *Hub, ctx context.Context, conn Conn, since int64, view View) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		h.Serve(ctx, conn, acme, "build", since, view)
		close(done)
	}()
	return done
}

// settle waits until h has n subscribers.
func settle(t *testing.T, h *Hub, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		got := len(h.subs)
		h.mu.Unlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("subscribers = %d, want %d", got, n)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestServe_SendsOnlyChanges(t *testing.T) {
	h, logs := newHub()
	b := &fakeBoard{entry: "intake", seq: 5}
	ctx, cancel := context.WithCancel(context.Background())
	a, c := newConn(), newConn()
	doneA, doneC := serve(h, ctx, a, 5, b.view), serve(h, ctx, c, 5, b.view)
	for deadline := time.Now().Add(5 * time.Second); b.count() < 2; {
		if time.Now().After(deadline) {
			t.Fatal("the streams never read the board")
		}
		time.Sleep(time.Millisecond)
	}

	b.set("intake", 6)
	h.Changed()
	for deadline := time.Now().Add(5 * time.Second); b.count() < 4; {
		if time.Now().After(deadline) {
			t.Fatal("the unchanged board was never re-read")
		}
		time.Sleep(time.Millisecond)
	}
	b.set("triage", 7)
	h.Changed()
	for _, conn := range []*fakeConn{a, c} {
		m := conn.next(t)
		if m.Type != TypeBoard || m.Seq != 7 || m.TS != "2026-12-20T09:00:00Z" || m.Data.Project != acme || m.Data.Board.Entry != "triage" {
			t.Errorf("message = %+v", m)
		}
	}

	cancel()
	<-doneA
	<-doneC
	if s := a.waitClosed(t); s != "1000 client" {
		t.Errorf("closed = %s", s)
	}
	if r := logs.records(t, "stream subscribed"); len(r) != 2 || r[0]["stream"] != "board" || r[0]["project"] != "acme/tools" || r[0]["board"] != "build" || r[0]["since"] != float64(5) {
		t.Errorf("stream subscribed = %v", r)
	}
	if r := logs.records(t, "stream closed"); len(r) != 2 || r[0]["reason"] != "client" || r[0]["seq"] != float64(7) {
		t.Errorf("stream closed = %v", r)
	}
	if len(a.msgs)+len(c.msgs) != 0 {
		t.Error("an unchanged board was sent")
	}
}

func TestServe_SinceBehindSendsAtOnce(t *testing.T) {
	h, _ := newHub()
	b := &fakeBoard{entry: "intake", seq: 9}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := newConn()
	serve(h, ctx, conn, 4, b.view)
	if m := conn.next(t); m.Seq != 9 || m.Data.Board.Entry != "intake" {
		t.Errorf("catch-up = %+v", m)
	}
}

func TestServe_SlowSubscriberIsDropped(t *testing.T) {
	h, logs := newHub()
	h.queue = 1
	b := &fakeBoard{entry: "e0", seq: 1}
	conn := newConn()
	conn.block = true
	done := serve(h, context.Background(), conn, 0, b.view)
	for i := 1; ; i++ {
		select {
		case <-done:
			if s := conn.waitClosed(t); s != "1013 slow" {
				t.Errorf("closed = %s", s)
			}
			if r := logs.records(t, "stream closed"); len(r) != 1 || r[0]["reason"] != "slow" {
				t.Errorf("stream closed = %v", r)
			}
			return
		default:
		}
		if i > 1000 {
			t.Fatal("a slow subscriber was never dropped")
		}
		b.set(fmt.Sprint("e", i), int64(i+1))
		h.Changed()
		time.Sleep(time.Millisecond)
	}
}

func TestServe_Ping(t *testing.T) {
	h, _ := newHub()
	h.ping = time.Millisecond
	conn := newConn()
	conn.pingFailAt = 3
	b := &fakeBoard{seq: 1}
	<-serve(h, context.Background(), conn, 1, b.view)
	if s := conn.waitClosed(t); s != "1001 ping" {
		t.Errorf("closed = %s", s)
	}
}

func TestServe_Ends(t *testing.T) {
	gone := &fakeBoard{seq: 1}
	broken := &fakeBoard{seq: 1, err: errors.New("database is locked")}
	cases := []struct {
		name  string
		since int64
		board *fakeBoard
		conn  func() *fakeConn
		after func(*testing.T, *Hub, *fakeBoard)
		want  string
	}{
		{"board gone", 1, gone, newConn, func(t *testing.T, h *Hub, b *fakeBoard) {
			settle(t, h, 1)
			b.fail(fmt.Errorf("%w: build", ErrGone))
			h.Changed()
		}, "1008 board_gone"},
		{"view fails", 1, broken, newConn, func(*testing.T, *Hub, *fakeBoard) {}, "1011 error"},
		{"write fails", 0, &fakeBoard{seq: 1}, func() *fakeConn {
			c := newConn()
			c.writeErr = errors.New("broken pipe")
			return c
		}, func(*testing.T, *Hub, *fakeBoard) {}, "1011 error"},
	}
	for _, tc := range cases {
		h, _ := newHub()
		conn := tc.conn()
		done := serve(h, context.Background(), conn, tc.since, tc.board.view)
		tc.after(t, h, tc.board)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: never ended", tc.name)
		}
		if s := conn.waitClosed(t); s != tc.want {
			t.Errorf("%s: closed = %s", tc.name, s)
		}
	}
}

func TestServe_ClientGoneMidWrite(t *testing.T) {
	h, logs := newHub()
	conn := newConn()
	conn.block = true
	ctx, cancel := context.WithCancel(context.Background())
	b := &fakeBoard{seq: 2}
	done := serve(h, ctx, conn, 1, b.view)
	time.Sleep(10 * time.Millisecond)
	cancel()
	<-done
	if r := logs.records(t, "stream closed"); len(r) != 1 || r[0]["reason"] != "client" {
		t.Errorf("stream closed = %v", r)
	}
}

func TestWrite_ClientGone(t *testing.T) {
	h, _ := newHub()
	conn := newConn()
	conn.block = true
	st := &stream{hub: h, conn: conn, queue: make(chan []byte, 1)}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := st.write(ctx); e != endClient {
		t.Errorf("cancelled before writing = %+v", e)
	}

	ctx, cancel = context.WithCancel(context.Background())
	st.queue <- []byte("{}")
	go func() {
		for len(st.queue) > 0 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	if e := st.write(ctx); e != endClient {
		t.Errorf("cancelled mid-write = %+v", e)
	}
}

func TestClose(t *testing.T) {
	h, logs := newHub()
	conn := newConn()
	b := &fakeBoard{seq: 1}
	done := serve(h, context.Background(), conn, 1, b.view)
	settle(t, h, 1)
	h.Close()
	<-done
	if s := conn.waitClosed(t); s != "1001 shutdown" {
		t.Errorf("closed = %s", s)
	}
	if r := logs.records(t, "stream closed"); len(r) != 1 || r[0]["reason"] != "shutdown" {
		t.Errorf("stream closed = %v", r)
	}
	h.Close()

	late := newConn()
	h.Serve(context.Background(), late, acme, "build", 0, b.view)
	if s := late.waitClosed(t); s != "1001 server stopping" {
		t.Errorf("after close = %s", s)
	}
}

func TestServeAgents(t *testing.T) {
	h, logs := newHub()
	var mu sync.Mutex
	pool := api.HealthAgents{Slots: 2, Running: []api.HealthAgentRun{}}
	var viewErr error
	view := func(context.Context) (api.HealthAgents, error) {
		mu.Lock()
		defer mu.Unlock()
		return pool, viewErr
	}
	ctx, cancel := context.WithCancel(context.Background())
	conn := newConn()
	done := make(chan struct{})
	go func() {
		h.ServeAgents(ctx, conn, view)
		close(done)
	}()
	next := func() AgentsMessage {
		t.Helper()
		conn.next(t)
		var m AgentsMessage
		if err := json.Unmarshal(<-conn.raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := next(); m.Type != TypeAgents || m.TS != "2026-12-20T09:00:00Z" || m.Data.Slots != 2 || m.Data.Held != 0 {
		t.Errorf("first = %+v", m)
	}
	mu.Lock()
	pool = api.HealthAgents{Slots: 2, Held: 1, Running: []api.HealthAgentRun{{Slot: 0, CardId: "c0", PiStatus: "running"}}}
	mu.Unlock()
	h.Changed()
	if m := next(); m.Data.Held != 1 || m.Data.Running[0].PiStatus != "running" {
		t.Errorf("changed = %+v", m)
	}
	cancel()
	<-done
	if r := logs.records(t, "stream subscribed"); len(r) != 1 || r[0]["stream"] != "agents" || r[0]["since"] != nil {
		t.Errorf("stream subscribed = %v", r)
	}
	if r := logs.records(t, "stream closed"); len(r) != 1 || r[0]["stream"] != "agents" || r[0]["reason"] != "client" || r[0]["seq"] != nil {
		t.Errorf("stream closed = %v", r)
	}

	viewErr = errors.New("locked")
	conn = newConn()
	h.ServeAgents(context.Background(), conn, view)
	if s := conn.waitClosed(t); s != "1011 error" {
		t.Errorf("view failing closed = %s", s)
	}
}
