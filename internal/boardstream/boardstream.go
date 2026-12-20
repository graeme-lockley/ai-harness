// Package boardstream pushes a board's snapshot to its subscribers whenever the board changes.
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

// TypeBoard is the type of every message on the board stream.
const TypeBoard = "board"

// Hub fans store changes out to subscribers. Changed never blocks, so the coordinator and the
// card resource can call it under their locks.
type Hub struct {
	log   *slog.Logger
	ping  time.Duration
	queue int
	now   func() time.Time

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
	return &Hub{log: log, ping: PingInterval, queue: QueueSize, now: time.Now, subs: map[*sub]struct{}{}}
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
	s := &sub{wake: make(chan struct{}, 1), stop: make(chan struct{})}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		conn.Close(StatusGoingAway, "server stopping")
		return
	}
	h.subs[s] = struct{}{}
	h.wg.Add(1)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.subs, s)
		h.mu.Unlock()
		h.wg.Done()
	}()

	h.log.InfoContext(ctx, "stream subscribed", "project", p.Name, "board", boardID, "since", since)
	st := &stream{hub: h, conn: conn, project: p, view: view, since: since, seq: since,
		queue: make(chan []byte, h.queue)}
	reason := st.run(ctx, s)
	h.log.InfoContext(ctx, "stream closed", "project", p.Name, "board", boardID, "reason", reason, "seq", st.seq)
}

// stream is one subscriber's state: the last board sent and its seq.
type stream struct {
	hub     *Hub
	conn    Conn
	project Project
	view    View
	since   int64
	seq     int64
	last    []byte
	queue   chan []byte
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
		}
	}
	cancel()
	st.conn.Close(e.status, e.reason)
	return e.reason
}

// check reads the board and queues it when it changed, or on the first read when the store has
// moved past since.
func (st *stream) check(ctx context.Context, first bool) (end, bool) {
	b, seq, err := st.view(ctx)
	switch {
	case errors.Is(err, ErrGone):
		return endGone, false
	case err != nil:
		return endError, false
	}
	data, _ := json.Marshal(b)
	if first && seq <= st.since {
		st.last = data
		return end{}, true
	}
	if bytes.Equal(data, st.last) {
		return end{}, true
	}
	msg, _ := json.Marshal(Message{Type: TypeBoard, TS: st.hub.now().UTC().Format(time.RFC3339Nano), Seq: seq,
		Data: Data{Project: st.project, Board: b}})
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
	t := time.NewTicker(st.hub.ping)
	defer t.Stop()
	failed := func(e end) end {
		if ctx.Err() != nil {
			return endClient
		}
		return e
	}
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
