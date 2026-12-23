// Package runner runs agent steps: for each run it spawns the Pi runner (`harness-runner`),
// which dials back to the hub's `/runner` WebSocket with a single-use token, and speaks the
// runner protocol (docs/runner/protocol.yaml) with it — sending the run, rendering Pi's events
// into the run log, applying the budget, and taking the result.
package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// Path is where runners connect, on the server's listener.
const Path = "/runner"

// Live status of a card's agent.
const (
	Starting = "starting"
	Running  = "running"
	Stopped  = "stopped"
)

// Defaults: how long a spawned runner has to connect, and how long it has to exit after its
// result or a cancel before its process group is killed.
const (
	ConnectTimeout = 30 * time.Second
	Grace          = 10 * time.Second
)

// Message is the protocol envelope.
type Message struct {
	Type    string          `json:"type"`
	TS      string          `json:"ts"`
	RunID   string          `json:"run_id,omitempty"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Hub spawns runners and serves their connections.
type Hub struct {
	binary  string
	log     *slog.Logger
	connect time.Duration
	grace   time.Duration
	now     func() time.Time

	mu       sync.Mutex
	url      string
	sessions map[string]*session
	status   map[string]string
	onStatus func()
	closed   bool
	stop     chan struct{}
}

// session is one run's connection rendezvous.
type session struct {
	used bool
	conn chan *websocket.Conn
	done chan struct{}
}

// New builds a hub that spawns binary.
func New(binary string, log *slog.Logger) *Hub {
	return &Hub{binary: binary, log: log, connect: ConnectTimeout, grace: Grace, now: time.Now,
		sessions: map[string]*session{}, status: map[string]string{}, onStatus: func() {}, stop: make(chan struct{})}
}

// SetOnStatus sets what is told whenever an agent's status changes; it must not block.
func (h *Hub) SetOnStatus(f func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onStatus = f
}

// SetAddr tells the hub the server's listening address, which runners dial.
func (h *Hub) SetAddr(addr string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.url = "ws://" + addr + Path
}

// Status is the live status of card's agent: Starting, Running, Stopped once a run has ended,
// or "" when the card has had no run since the server started.
func (h *Hub) Status(card string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status[card]
}

func (h *Hub) setStatus(card, status string) {
	h.mu.Lock()
	h.status[card] = status
	onStatus := h.onStatus
	h.mu.Unlock()
	onStatus()
}

// Close ends every run without a result, as a server stop does, and refuses new ones.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		close(h.stop)
	}
}

// ServeHTTP accepts a runner whose bearer token belongs to a run waiting for it; anything else
// gets 401. The connection is held until the run is done with it.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	h.mu.Lock()
	s := h.sessions[token]
	ok := bearer && s != nil && !s.used
	if ok {
		s.used = true
	}
	h.mu.Unlock()
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(-1)
	s.conn <- conn
	<-s.done
}

// token is 32 random bytes, hex-encoded.
func token() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Run runs one agent and returns its result, or false when ctx ends or the hub closes first.
func (h *Hub) Run(ctx context.Context, spec execute.AgentSpec) (execute.AgentResult, bool) {
	tr := newTranscript(spec.Transcript, h.now)
	note := func(s string) {
		fmt.Fprintf(spec.Log, "harness: %s\n", s)
		tr.note(s)
	}
	stuck := func(format string, args ...any) (execute.AgentResult, bool) {
		summary := fmt.Sprintf(format, args...)
		note(summary)
		h.finished(ctx, spec, execute.Stuck)
		return execute.AgentResult{Outcome: execute.Stuck, Summary: summary}, true
	}
	h.setStatus(spec.Card, Starting)
	defer h.setStatus(spec.Card, Stopped)

	events, err := os.OpenFile(spec.Events, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return stuck("events file: %v", err)
	}
	defer events.Close()

	tok := token()
	s := &session{conn: make(chan *websocket.Conn, 1), done: make(chan struct{})}
	h.mu.Lock()
	h.sessions[tok] = s
	url := h.url
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.sessions, tok)
		h.mu.Unlock()
		close(s.done)
	}()

	cmd := exec.Command(h.binary)
	cmd.Dir = spec.Dir
	cmd.Env = append(execute.ChildEnv(spec.Env),
		"HARNESS_RUNNER_URL="+url, "HARNESS_RUNNER_TOKEN="+tok, "HARNESS_RUN_ID="+spec.RunID)
	cmd.Stdout, cmd.Stderr = spec.Log, spec.Log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return stuck("runner did not start: %v", err)
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	pid := cmd.Process.Pid
	// Whatever is left of the runner and Pi goes when the run ends.
	defer func() {
		syscall.Kill(-pid, syscall.SIGKILL)
		<-exited
	}()
	h.log.InfoContext(ctx, "agent started", "project", spec.Project, "card", spec.Card, "run_id", spec.RunID,
		"slot", spec.Slot, "model", spec.Model, "pid", pid)

	var conn *websocket.Conn
	timer := time.NewTimer(h.connect)
	defer timer.Stop()
	select {
	case conn = <-s.conn:
	case <-exited:
		return stuck("runner exited before it connected")
	case <-timer.C:
		h.log.WarnContext(ctx, "agent failed to connect", "card", spec.Card, "run_id", spec.RunID, "after", h.connect.String())
		return stuck("runner did not connect within %s", h.connect)
	case <-ctx.Done():
		return execute.AgentResult{}, false
	case <-h.stop:
		return execute.AgentResult{}, false
	}
	defer conn.CloseNow()

	c := &conversation{hub: h, spec: spec, conn: conn, events: events, render: newRenderer(spec.Log), transcript: tr}
	res, ok := c.run(ctx, exited)
	if ok {
		note(fmt.Sprintf("agent finished: %s%s", res.Outcome, suffix(res.Summary)))
		h.finished(ctx, spec, res.Outcome)
	}
	return res, ok
}

func (h *Hub) finished(ctx context.Context, spec execute.AgentSpec, outcome string) {
	h.log.InfoContext(ctx, "agent finished", "project", spec.Project, "card", spec.Card, "run_id", spec.RunID, "outcome", outcome)
}

func suffix(summary string) string {
	if summary == "" {
		return ""
	}
	return ": " + summary
}

// conversation is the protocol with one connected runner.
type conversation struct {
	hub        *Hub
	spec       execute.AgentSpec
	conn       *websocket.Conn
	events     io.Writer
	render     *renderer
	transcript *transcript
}

type runPayload struct {
	Prompt string `json:"prompt"`
	Model  string `json:"model,omitempty"`
	Cwd    string `json:"cwd"`
}

type resultPayload struct {
	Outcome string `json:"outcome"`
	Summary string `json:"summary"`
}

func (c *conversation) send(ctx context.Context, typ, id string, payload any) {
	m := Message{Type: typ, TS: c.hub.now().UTC().Format(time.RFC3339Nano), RunID: c.spec.RunID, ID: id}
	if payload != nil {
		m.Payload, _ = json.Marshal(payload)
	}
	data, _ := json.Marshal(m)
	// A failed write shows up as the read side ending.
	c.conn.Write(ctx, websocket.MessageText, data)
}

// run sends the run and reads until the runner reports, the budget runs out, the connection
// ends, or the server stops.
func (c *conversation) run(ctx context.Context, exited <-chan struct{}) (execute.AgentResult, bool) {
	rctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	msgs := make(chan Message)
	go func() {
		defer close(msgs)
		for {
			_, data, err := c.conn.Read(rctx)
			if err != nil {
				return
			}
			var m Message
			if json.Unmarshal(data, &m) == nil {
				msgs <- m
			}
		}
	}()
	// Cancelling ends the read, which closes the connection; whatever was read is dropped.
	defer func() {
		cancel()
		for range msgs {
		}
	}()

	c.send(rctx, "run", "run", runPayload{Prompt: c.spec.Prompt, Model: c.spec.Model, Cwd: c.spec.Dir})
	budget := time.NewTimer(c.spec.Budget)
	defer budget.Stop()
	for {
		select {
		case m, open := <-msgs:
			if !open {
				return c.end(execute.Stuck, "runner disconnected before it reported")
			}
			switch m.Type {
			case "ack":
				if m.ID == "run" {
					c.hub.setStatus(c.spec.Card, Running)
				}
			case "pi_event":
				c.events.Write(append(append([]byte(nil), m.Payload...), '\n'))
				c.render.event(m.Payload)
				c.transcript.event(m.Payload)
			case "pi_stderr":
				var p struct{ Line string }
				json.Unmarshal(m.Payload, &p)
				c.render.line("pi: " + p.Line)
				c.transcript.stderr(p.Line)
			case "result":
				var p resultPayload
				json.Unmarshal(m.Payload, &p)
				c.send(rctx, "ack", m.ID, nil)
				c.wait(exited)
				if p.Outcome != execute.OK && p.Outcome != execute.Unavailable {
					p.Outcome = execute.Stuck
				}
				return c.end(p.Outcome, p.Summary)
			}
		case <-budget.C:
			c.send(rctx, "cancel", "cancel", nil)
			c.wait(exited)
			return c.end(execute.Stuck, fmt.Sprintf("budget %s exceeded", c.spec.Budget))
		case <-ctx.Done():
			return execute.AgentResult{}, false
		case <-c.hub.stop:
			return execute.AgentResult{}, false
		}
	}
}

// wait gives the runner the grace period to exit on its own.
func (c *conversation) wait(exited <-chan struct{}) {
	t := time.NewTimer(c.hub.grace)
	defer t.Stop()
	select {
	case <-exited:
	case <-t.C:
	}
}

func (c *conversation) end(outcome, summary string) (execute.AgentResult, bool) {
	c.render.flush()
	return execute.AgentResult{Outcome: outcome, Summary: summary}, true
}
