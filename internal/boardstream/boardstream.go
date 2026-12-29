// Package boardstream pushes snapshots to subscribers whenever what they watch changes: a
// board's cards, or the agent slot pool.
package boardstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

// Close statuses a stream ends with (RFC 6455).
const (
	StatusNormal          = 1000
	StatusGoingAway       = 1001
	StatusPolicyViolation = 1008
	StatusInternalError   = 1011
	StatusTryAgainLater   = 1013
)

// Defaults: how often a subscriber is pinged, and how many messages may wait for it before it
// is dropped as slow.
const (
	PingInterval = 30 * time.Second
	QueueSize    = 16
)

// ErrGone is what a View returns once its board is no longer served.
var ErrGone = errors.New("board gone")

// Conn is a subscriber's connection.
type Conn interface {
	Write(ctx context.Context, data []byte) error
	// Ping returns once the subscriber answers.
	Ping(ctx context.Context) error
	Close(status int, reason string) error
}

// View reads the subscribed board and the store seq it was read at.
type View func(ctx context.Context) (api.Board, int64, error)

// Project names the subscribed board's project.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Message is one board snapshot on the stream.
type Message struct {
	Type string `json:"type"`
	TS   string `json:"ts"`
	Seq  int64  `json:"seq"`
	Data Data   `json:"data"`
}

// Data is a board message's payload.
type Data struct {
	Project Project   `json:"project"`
	Board   api.Board `json:"board"`
}

// AgentsView reads the agent slot pool.
type AgentsView func(ctx context.Context) (api.HealthAgents, error)

// AgentsMessage is one pool snapshot on the agents stream.
type AgentsMessage struct {
	Type string           `json:"type"`
	TS   string           `json:"ts"`
	Data api.HealthAgents `json:"data"`
}

// Message types: every message on the board stream, and on the agents stream.
const (
	TypeBoard  = "board"
	TypeAgents = "agents"
)

// Hub fans store changes out to subscribers. Changed never blocks, so the coordinator and the
// card resource can call it under their locks.
type Hub struct {
	log          *slog.Logger
	ping         time.Duration
	queue        int
	poll         time.Duration
	overviewPoll time.Duration
	now          func() time.Time

	mu     sync.Mutex
	subs   map[*sub]struct{}
	closed bool
	wg     sync.WaitGroup
}

type sub struct {
	wake chan struct{}
	stop chan struct{}
}

// New builds a hub.
func New(log *slog.Logger) *Hub {
	return &Hub{log: log, ping: PingInterval, queue: QueueSize, poll: PollInterval, overviewPoll: OverviewPollInterval, now: time.Now, subs: map[*sub]struct{}{}}
}

// Changed tells every subscriber the store changed; each re-reads its board once it is free,
// so a burst of changes costs one read.
func (h *Hub) Changed() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// Close ends every stream with going away and refuses new ones, returning once all have ended.
func (h *Hub) Close() {
	h.mu.Lock()
	if !h.closed {
		h.closed = true
		for s := range h.subs {
			close(s.stop)
		}
	}
	h.mu.Unlock()
	h.wg.Wait()
}

// Serve streams board boardID of p to conn until ctx ends (the client went), the connection
// fails, the subscriber falls QueueSize messages behind, the board goes, or the hub closes.
// The current snapshot is sent at once when the store has moved past since; after that, a
// snapshot is sent whenever the board differs from the last one sent.
func (h *Hub) Serve(ctx context.Context, conn Conn, p Project, boardID string, since int64, view View) {
	h.serve(ctx, conn, feed{
		attrs: []any{"stream", TypeBoard, "project", p.Name, "board", boardID},
		since: since,
		seqd:  true,
		read: func(ctx context.Context) (any, int64, error) {
			b, seq, err := view(ctx)
			return b, seq, err
		},
		message: func(ts string, seq int64, data any) any {
			return Message{Type: TypeBoard, TS: ts, Seq: seq, Data: Data{Project: p, Board: data.(api.Board)}}
		},
	})
}

// ServeAgents streams the agent slot pool to conn until ctx ends, the connection fails, the
// subscriber falls QueueSize messages behind, or the hub closes. The current pool is sent at
// once; after that, whenever it differs from the last one sent.
func (h *Hub) ServeAgents(ctx context.Context, conn Conn, view AgentsView) {
	h.serve(ctx, conn, feed{
		attrs: []any{"stream", TypeAgents},
		since: -1,
		read: func(ctx context.Context) (any, int64, error) {
			a, err := view(ctx)
			return a, 0, err
		},
		message: func(ts string, _ int64, data any) any {
			return AgentsMessage{Type: TypeAgents, TS: ts, Data: data.(api.HealthAgents)}
		},
	})
}

// PushFeed is a pushed stream: initial messages are sent on connect in order, then every
// message from updates. A closed updates channel means the source dropped the subscriber as
// slow.
type PushFeed struct {
	Attrs   []any
	Initial [][]byte
	Updates <-chan []byte
}

// ServePush streams pushed messages to conn until ctx ends (the client went), the connection
// fails, the source drops the subscriber or closes (slow), the subscriber falls QueueSize
// messages behind, or the hub closes. It shares the board stream's ping, queue, logging and
// close rules.
func (h *Hub) ServePush(ctx context.Context, conn Conn, f PushFeed) {
	s, ok := h.join(conn)
	if !ok {
		return
	}
	defer h.leave(s)
	h.log.InfoContext(ctx, "stream subscribed", f.Attrs...)
	st := &stream{hub: h, conn: conn, queue: make(chan []byte, h.queue), initial: f.Initial}
	reason := st.runPush(ctx, s, f.Updates)
	closed := append(append([]any{}, f.Attrs...), "reason", reason)
	h.log.InfoContext(ctx, "stream closed", closed...)
}

// feed is what one stream watches: read returns the snapshot and the store seq it was read at,
// and message wraps a snapshot for the wire. seqd feeds log their seqs.
type feed struct {
	attrs   []any
	since   int64
	seqd    bool
	poll    time.Duration
	read    func(ctx context.Context) (any, int64, error)
	message func(ts string, seq int64, data any) any
}

// join registers a subscriber, or closes conn and is false once the hub has closed.
func (h *Hub) join(conn Conn) (*sub, bool) {
	s := &sub{wake: make(chan struct{}, 1), stop: make(chan struct{})}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		conn.Close(StatusGoingAway, "server stopping")
		return nil, false
	}
	h.subs[s] = struct{}{}
	h.wg.Add(1)
	return s, true
}

func (h *Hub) leave(s *sub) {
	h.mu.Lock()
	delete(h.subs, s)
	h.mu.Unlock()
	h.wg.Done()
}

func (h *Hub) serve(ctx context.Context, conn Conn, f feed) {
	s, ok := h.join(conn)
	if !ok {
		return
	}
	defer h.leave(s)

	subscribed := append([]any{}, f.attrs...)
	if f.seqd {
		subscribed = append(subscribed, "since", f.since)
	}
	h.log.InfoContext(ctx, "stream subscribed", subscribed...)
	st := &stream{hub: h, conn: conn, feed: f, seq: f.since, queue: make(chan []byte, h.queue)}
	reason := st.run(ctx, s)
	closed := append(append([]any{}, f.attrs...), "reason", reason)
	if f.seqd {
		closed = append(closed, "seq", st.seq)
	}
	h.log.InfoContext(ctx, "stream closed", closed...)
}

// stream is one subscriber's state: the last board sent and its seq.
type stream struct {
	hub     *Hub
	conn    Conn
	feed    feed
	seq     int64
	last    []byte
	queue   chan []byte
	initial [][]byte
}

// end is why a stream stopped and how its connection is closed.
type end struct {
	reason string
	status int
}

var (
	endClient   = end{"client", StatusNormal}
	endSlow     = end{"slow", StatusTryAgainLater}
	endPing     = end{"ping", StatusGoingAway}
	endGone     = end{"board_gone", StatusPolicyViolation}
	endShutdown = end{"shutdown", StatusGoingAway}
	endError    = end{"error", StatusInternalError}
)

func (st *stream) run(ctx context.Context, s *sub) string {
	ctx, cancel := context.WithCancel(ctx)
	writerDone := make(chan end, 1)
	go func() { writerDone <- st.write(ctx) }()

	var poll <-chan time.Time
	if st.feed.poll > 0 {
		t := time.NewTicker(st.feed.poll)
		defer t.Stop()
		poll = t.C
	}
	e, ok := st.check(ctx, true)
	for ok {
		select {
		case <-ctx.Done():
			e, ok = endClient, false
		case <-s.stop:
			e, ok = endShutdown, false
		case e = <-writerDone:
			ok = false
		case <-s.wake:
			e, ok = st.check(ctx, false)
		case <-poll:
			e, ok = st.check(ctx, false)
		}
	}
	cancel()
	st.conn.Close(e.status, e.reason)
	return e.reason
}

// runPush runs a pushed stream: the shared writer sends initial messages then queued updates,
// while this loop forwards source updates into the queue and ends the stream on any close rule.
func (st *stream) runPush(ctx context.Context, s *sub, updates <-chan []byte) string {
	ctx, cancel := context.WithCancel(ctx)
	writerDone := make(chan end, 1)
	go func() { writerDone <- st.write(ctx) }()

	var e end
	ok := true
	for ok {
		select {
		case <-ctx.Done():
			e, ok = endClient, false
		case <-s.stop:
			e, ok = endShutdown, false
		case e = <-writerDone:
			ok = false
		case msg, open := <-updates:
			if !open {
				e, ok = endSlow, false
				break
			}
			select {
			case st.queue <- msg:
			default:
				e, ok = endSlow, false
			}
		}
	}
	cancel()
	st.conn.Close(e.status, e.reason)
	return e.reason
}

// check reads the snapshot and queues it when it changed, or on the first read when the store
// has moved past since.
func (st *stream) check(ctx context.Context, first bool) (end, bool) {
	b, seq, err := st.feed.read(ctx)
	switch {
	case errors.Is(err, ErrGone):
		return endGone, false
	case err != nil:
		return endError, false
	}
	data, _ := json.Marshal(b)
	if first && seq <= st.feed.since {
		st.last = data
		return end{}, true
	}
	if bytes.Equal(data, st.last) {
		return end{}, true
	}
	msg, _ := json.Marshal(st.feed.message(st.hub.now().UTC().Format(time.RFC3339Nano), seq, b))
	select {
	case st.queue <- msg:
		st.last, st.seq = data, seq
		return end{}, true
	default:
		return endSlow, false
	}
}

// write sends queued messages and pings until ctx ends or the connection fails. A failure
// because the client went is reported as the client going.
func (st *stream) write(ctx context.Context) end {
	failed := func(e end) end {
		if ctx.Err() != nil {
			return endClient
		}
		return e
	}
	for _, msg := range st.initial {
		if err := st.conn.Write(ctx, msg); err != nil {
			return failed(endError)
		}
	}
	t := time.NewTicker(st.hub.ping)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return endClient
		case msg := <-st.queue:
			if err := st.conn.Write(ctx, msg); err != nil {
				return failed(endError)
			}
		case <-t.C:
			pctx, cancel := context.WithTimeout(ctx, st.hub.ping)
			err := st.conn.Ping(pctx)
			cancel()
			if err != nil {
				return failed(endPing)
			}
		}
	}
}
