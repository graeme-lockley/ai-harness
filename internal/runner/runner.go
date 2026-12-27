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

// TransientSpec describes one cardless onboarding agent run: no card, slot, status or card
// log, and no transcript. Its events go only to Events; Log receives fixed harness notes only.
type TransientSpec struct {
	Project  string
	RunID    string
	Model    string
	Prompt   string
	Dir      string
	Skills   []string
	Events   string
	Log      io.Writer
	Activity io.Writer
	Budget   time.Duration
}

// runCall is one runner process and its connection, shared by card runs and transient runs.
type runCall struct {
	hub            *Hub
	card           bool
	project        string
	runID          string
	cardID         string
	slot           int
	model          string
	prompt         string
	dir            string
	skills         []string
	deployedSkills []string
	env            []string
	budget         time.Duration
	eventsPath     string
	log            io.Writer
	transcript     *transcript
	render         *renderer
}

// Run runs one card agent and returns its result, or false when ctx ends or the hub closes first.
func (h *Hub) Run(ctx context.Context, spec execute.AgentSpec) (execute.AgentResult, bool) {
	tr := newTranscript(spec.Transcript, h.now)
	h.setStatus(spec.Card, Starting)
	defer h.setStatus(spec.Card, Stopped)
	c := &runCall{hub: h, card: true, project: spec.Project, runID: spec.RunID, cardID: spec.Card,
		slot: spec.Slot, model: spec.Model, prompt: spec.Prompt, dir: spec.Dir, deployedSkills: spec.DeployedSkills,
		env: spec.Env, budget: spec.Budget, eventsPath: spec.Events, log: spec.Log, transcript: tr,
		render: newRenderer(spec.Log)}
	return c.run(ctx)
}

// RunTransient runs one onboarding agent without a card, workspace, card log, transcript or
// status entry. It returns its result, or false when ctx ends or the hub closes first.
func (h *Hub) RunTransient(ctx context.Context, spec TransientSpec) (execute.AgentResult, bool) {
	log := spec.Log
	if log == nil {
		log = io.Discard
	}
	render := newRenderer(io.Discard)
	render.activity = spec.Activity
	c := &runCall{hub: h, project: spec.Project, runID: spec.RunID, model: spec.Model, prompt: spec.Prompt,
		dir: spec.Dir, skills: spec.Skills, budget: spec.Budget, eventsPath: spec.Events, log: log,
		transcript: newTranscript(io.Discard, h.now), render: render}
	return c.run(ctx)
}

func (c *runCall) note(s string) {
	fmt.Fprintf(c.log, "harness: %s\n", s)
	c.transcript.note(s)
}

func (c *runCall) safeNote(s string) {
	fmt.Fprintf(c.log, "harness: %s\n", s)
}

func (c *runCall) started(ctx context.Context, pid int) {
	if c.card {
		c.hub.log.InfoContext(ctx, "agent started", "project", c.project, "card", c.cardID, "run_id", c.runID,
			"slot", c.slot, "model", c.model, "pid", pid)
		return
	}
	c.hub.log.InfoContext(ctx, "onboarding agent started", "project", c.project, "run_id", c.runID, "model", c.model)
}

func (c *runCall) finished(ctx context.Context, outcome string) {
	if c.card {
		c.hub.log.InfoContext(ctx, "agent finished", "project", c.project, "card", c.cardID, "run_id", c.runID, "outcome", outcome)
		return
	}
	c.hub.log.InfoContext(ctx, "onboarding agent finished", "project", c.project, "run_id", c.runID, "outcome", outcome)
}

func (c *runCall) connectFailed(ctx context.Context) {
	if c.card {
		c.hub.log.WarnContext(ctx, "agent failed to connect", "card", c.cardID, "run_id", c.runID, "after", c.hub.connect.String())
		return
	}
	c.hub.log.WarnContext(ctx, "agent failed to connect", "project", c.project, "run_id", c.runID, "after", c.hub.connect.String())
}

func (c *runCall) run(ctx context.Context) (execute.AgentResult, bool) {
	stuck := func(format string, args ...any) (execute.AgentResult, bool) {
		summary := fmt.Sprintf(format, args...)
		if c.card {
			c.note(summary)
		} else {
			c.safeNote("agent failed")
		}
		c.finished(ctx, execute.Stuck)
		return execute.AgentResult{Outcome: execute.Stuck, Summary: summary}, true
	}

	events, err := os.OpenFile(c.eventsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return stuck("events file: %v", err)
	}
	defer events.Close()

	tok := token()
	s := &session{conn: make(chan *websocket.Conn, 1), done: make(chan struct{})}
	c.hub.mu.Lock()
	c.hub.sessions[tok] = s
	url := c.hub.url
	c.hub.mu.Unlock()
	defer func() {
		c.hub.mu.Lock()
		delete(c.hub.sessions, tok)
		c.hub.mu.Unlock()
		close(s.done)
	}()

	cmd := exec.Command(c.hub.binary)
	cmd.Dir = c.dir
	cmd.Env = append(execute.ChildEnv(c.env),
		"HARNESS_RUNNER_URL="+url, "HARNESS_RUNNER_TOKEN="+tok, "HARNESS_RUN_ID="+c.runID)
	stdout := io.Writer(io.Discard)
	if c.card {
		stdout = c.log
	}
	cmd.Stdout, cmd.Stderr = stdout, stdout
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
	c.started(ctx, pid)

	var conn *websocket.Conn
	timer := time.NewTimer(c.hub.connect)
	defer timer.Stop()
	select {
	case conn = <-s.conn:
	case <-exited:
		return stuck("runner exited before it connected")
	case <-timer.C:
		c.connectFailed(ctx)
		return stuck("runner did not connect within %s", c.hub.connect)
	case <-ctx.Done():
		return execute.AgentResult{}, false
	case <-c.hub.stop:
		return execute.AgentResult{}, false
	}
	defer conn.CloseNow()

	conv := &conversation{hub: c.hub, call: c, conn: conn, events: events, render: c.render, transcript: c.transcript}
	res, ok := conv.run(ctx, exited)
	if ok {
		if c.card {
			c.note(fmt.Sprintf("agent finished: %s%s", res.Outcome, suffix(res.Summary)))
		} else {
			c.safeNote("agent finished: " + res.Outcome)
		}
		c.finished(ctx, res.Outcome)
	}
	return res, ok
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
	call       *runCall
	conn       *websocket.Conn
	events     io.Writer
	render     *renderer
	transcript *transcript
}

type runPayload struct {
	Prompt         string   `json:"prompt"`
	Model          string   `json:"model,omitempty"`
	Cwd            string   `json:"cwd"`
	Skills         []string `json:"skills,omitempty"`
	DeployedSkills []string `json:"deployed_skills,omitempty"`
}

type resultPayload struct {
	Outcome string `json:"outcome"`
	Summary string `json:"summary"`
}

func (c *conversation) send(ctx context.Context, typ, id string, payload any) {
	m := Message{Type: typ, TS: c.hub.now().UTC().Format(time.RFC3339Nano), RunID: c.call.runID, ID: id}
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

	c.send(rctx, "run", "run", runPayload{
		Prompt: c.call.prompt, Model: c.call.model, Cwd: c.call.dir,
		Skills: c.call.skills, DeployedSkills: c.call.deployedSkills,
	})
	budget := time.NewTimer(c.call.budget)
	defer budget.Stop()
	for {
		select {
		case m, open := <-msgs:
			if !open {
				return c.end(execute.Stuck, "runner disconnected before it reported")
			}
			switch m.Type {
			case "ack":
				if m.ID == "run" && c.call.card {
					c.hub.setStatus(c.call.cardID, Running)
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
			return c.end(execute.Stuck, fmt.Sprintf("budget %s exceeded", c.call.budget))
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
