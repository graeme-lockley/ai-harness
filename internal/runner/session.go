package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// SessionEvent is one pushed event of a live project session: a Pi RPC record, a Pi stderr
// line, or Pi's unexpected exit.
type SessionEvent struct {
	Kind   string
	Raw    json.RawMessage
	Line   string
	Code   int
	Signal string
}

// Session event kinds, matching the runner protocol message names.
const (
	SessionEventPiEvent  = "pi_event"
	SessionEventPiStderr = "pi_stderr"
	SessionEventExited   = "exited"
)

var errSessionEnded = errors.New("session ended")

// SessionSpec describes one long-lived project-session runner.
type SessionSpec struct {
	Project      string
	Board        string
	Dir          string
	Model        string
	SessionDir   string
	AppendPrompt string
	Resume       bool
	Env          []string
	Log          io.Writer
	Events       string
	Transcript   io.Writer
}

// Session is a live project-session runner connected back to the hub.
type Session struct {
	r *sessionRun
}

type sessionPayload struct {
	Cwd          string `json:"cwd"`
	Model        string `json:"model,omitempty"`
	SessionDir   string `json:"session_dir"`
	AppendPrompt string `json:"append_prompt,omitempty"`
	Resume       bool   `json:"resume"`
}

type promptPayload struct {
	Text string `json:"text"`
	Mode string `json:"mode"`
}

// PromptMessage is one operator message: Text is what crosses the wire to Pi (context preamble
// included), User is the operator's typed text the transcript records, and Mode is the
// effective delivery mode.
type PromptMessage struct {
	Text string
	User string
	Mode string
}

type commandPayload struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}

type commandResultPayload struct {
	ID      string          `json:"id"`
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   string          `json:"error,omitempty"`
}

type exitedPayload struct {
	Code   int    `json:"code"`
	Signal string `json:"signal,omitempty"`
}

// CommandResult is the answer to a session Command, correlated with the command request.
type CommandResult struct {
	ID      string
	Success bool
	Data    json.RawMessage
	Error   string
}

// Session spawns a session-mode runner, waits for it to connect and ack the `session`
// message, and returns the live session. cx/hub close before the session is live returns an
// error and leaves no finished log.
func (h *Hub) Session(ctx context.Context, spec SessionSpec) (*Session, error) {
	info, err := os.Stat(spec.Dir)
	if err != nil {
		return nil, fmt.Errorf("session workspace: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("session workspace %s is not a directory", spec.Dir)
	}
	if _, err := os.Lstat(filepath.Join(spec.Dir, ".git")); err != nil {
		return nil, fmt.Errorf("session workspace %s is not a clone", spec.Dir)
	}
	tr := newTranscript(spec.Transcript, h.now)
	events, err := os.OpenFile(spec.Events, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("events file: %w", err)
	}
	tok := token()
	rendezvous := &session{conn: make(chan *websocket.Conn, 1), done: make(chan struct{})}
	h.mu.Lock()
	h.sessions[tok] = rendezvous
	url := h.url
	h.mu.Unlock()
	remove := func() {
		h.mu.Lock()
		delete(h.sessions, tok)
		h.mu.Unlock()
		close(rendezvous.done)
	}

	cmd := exec.Command(h.binary)
	cmd.Dir = spec.Dir
	env := slices.DeleteFunc(execute.ChildEnv(spec.Env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return name == "HARNESS_RUN_ID" || name == "HARNESS_BOARD"
	})
	if spec.Board != "" {
		env = append(env, "HARNESS_BOARD="+spec.Board)
	}
	cmd.Env = append(env, "HARNESS_RUNNER_URL="+url, "HARNESS_RUNNER_TOKEN="+tok, "HARNESS_RUNNER_MODE=session")
	cmd.Stdout, cmd.Stderr = spec.Log, spec.Log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		events.Close()
		remove()
		return nil, fmt.Errorf("runner did not start: %w", err)
	}
	pid := cmd.Process.Pid
	exited := make(chan int, 1)
	go func() {
		cmd.Wait()
		code := cmd.ProcessState.ExitCode()
		if code < 0 {
			code = 1
		}
		exited <- code
	}()
	fail := func(err error) (*Session, error) {
		syscall.Kill(-pid, syscall.SIGKILL)
		<-exited
		events.Close()
		remove()
		return nil, err
	}

	var conn *websocket.Conn
	timer := time.NewTimer(h.connect)
	defer timer.Stop()
	select {
	case conn = <-rendezvous.conn:
	case <-exited:
		events.Close()
		remove()
		return nil, errors.New("runner exited before it connected")
	case <-timer.C:
		h.log.WarnContext(ctx, "session runner failed to connect", "project", spec.Project, "board", spec.Board, "after", h.connect.String())
		return fail(fmt.Errorf("runner did not connect within %s", h.connect))
	case <-ctx.Done():
		return fail(ctx.Err())
	case <-h.stop:
		return fail(errors.New("hub closed"))
	}

	send := func(typ, id string, payload any) error {
		m := Message{Type: typ, TS: h.now().UTC().Format(time.RFC3339Nano), ID: id}
		if payload != nil {
			m.Payload, _ = json.Marshal(payload)
		}
		data, _ := json.Marshal(m)
		return conn.Write(context.Background(), websocket.MessageText, data)
	}
	_ = send("session", "session", sessionPayload{
		Cwd: spec.Dir, Model: spec.Model, SessionDir: spec.SessionDir,
		AppendPrompt: spec.AppendPrompt, Resume: spec.Resume,
	})

	hctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-h.stop:
			cancel()
		case <-hctx.Done():
		}
	}()
	for {
		_, data, err := conn.Read(hctx)
		if err != nil {
			conn.CloseNow()
			return fail(fmt.Errorf("session handshake: %w", err))
		}
		var m Message
		if json.Unmarshal(data, &m) == nil && m.Type == "ack" && m.ID == "session" {
			break
		}
	}
	cancel()

	r := &sessionRun{
		hub: h, spec: spec, conn: conn, events: events, render: newRenderer(spec.Log), transcript: tr,
		tok: tok, rendezvous: rendezvous, pid: pid, exited: exited,
		out: make(chan SessionEvent, 64), done: make(chan struct{}),
		acks: map[string]chan struct{}{}, cmds: map[string]chan CommandResult{},
	}
	h.log.InfoContext(ctx, "session runner started", "project", spec.Project, "board", spec.Board, "pid", pid,
		"model", spec.Model, "resume", spec.Resume)
	go r.run(ctx)
	return &Session{r: r}, nil
}

// sessionRun is the long-lived counterpart to conversation: it holds the connection and
// reads the wire until the session ends.
type sessionRun struct {
	hub        *Hub
	spec       SessionSpec
	conn       *websocket.Conn
	events     io.WriteCloser
	render     *renderer
	transcript *transcript
	tok        string
	rendezvous *session
	pid        int
	exited     <-chan int
	out        chan SessionEvent
	done       chan struct{}

	writeMu sync.Mutex
	mu      sync.Mutex
	acks    map[string]chan struct{}
	cmds    map[string]chan CommandResult
	ending  bool
	next    int
	ended   bool
}

func (r *sessionRun) send(typ, id string, payload any) error {
	m := Message{Type: typ, TS: r.hub.now().UTC().Format(time.RFC3339Nano), ID: id}
	if payload != nil {
		m.Payload, _ = json.Marshal(payload)
	}
	data, _ := json.Marshal(m)
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	return r.conn.Write(context.Background(), websocket.MessageText, data)
}

func (r *sessionRun) emit(ev SessionEvent) {
	select {
	case r.out <- ev:
	default:
	}
}

func (r *sessionRun) finish(ctx context.Context, reason string, code int, log bool) {
	r.mu.Lock()
	r.ended = true
	r.mu.Unlock()
	if log {
		r.hub.log.InfoContext(ctx, "session runner exited", "project", r.spec.Project, "board", r.spec.Board, "code", code, "reason", reason)
	}
	close(r.done)
	close(r.out)
}

func (r *sessionRun) run(ctx context.Context) {
	rctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	msgs := make(chan Message)
	go func() {
		defer close(msgs)
		for {
			_, data, err := r.conn.Read(rctx)
			if err != nil {
				return
			}
			var m Message
			if json.Unmarshal(data, &m) == nil {
				msgs <- m
			}
		}
	}()
	reason, code, log := "", 0, true
loop:
	for {
		select {
		case m, open := <-msgs:
			if !open {
				if r.isEnding() {
					reason, code = "ended by server", 0
				} else {
					reason = "runner disconnected"
				}
				break loop
			}
			switch m.Type {
			case "pi_event":
				raw := append([]byte(nil), m.Payload...)
				r.events.Write(append(raw, '\n'))
				r.render.event(raw)
				r.transcript.event(raw)
				r.emit(SessionEvent{Kind: SessionEventPiEvent, Raw: raw})
			case "pi_stderr":
				var p struct{ Line string }
				json.Unmarshal(m.Payload, &p)
				r.render.line("pi: " + p.Line)
				r.transcript.stderr(p.Line)
				r.emit(SessionEvent{Kind: SessionEventPiStderr, Line: p.Line})
			case "ack":
				r.resolveAck(m.ID)
			case "command_result":
				r.resolveCommand(m)
			case "exited":
				var p exitedPayload
				json.Unmarshal(m.Payload, &p)
				r.emit(SessionEvent{Kind: SessionEventExited, Code: p.Code, Signal: p.Signal})
				reason, code = "pi exited", p.Code
				break loop
			}
		case <-ctx.Done():
			log = false
			break loop
		case <-r.hub.stop:
			log = false
			break loop
		}
	}
	cancel()
	for range msgs {
	}
	runnerCode := r.cleanup()
	if reason == "runner disconnected" {
		code = runnerCode
	}
	r.finish(ctx, reason, code, log)
}

func (r *sessionRun) isEnding() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ending
}

func (r *sessionRun) cleanup() int {
	r.conn.CloseNow()
	r.hub.mu.Lock()
	delete(r.hub.sessions, r.tok)
	r.hub.mu.Unlock()
	close(r.rendezvous.done)
	syscall.Kill(-r.pid, syscall.SIGKILL)
	code := <-r.exited
	r.events.Close()
	return code
}

// Events streams the session's Pi events, stderr lines and unexpected exit; it closes when
// the session ends. Events are dropped if the subscriber does not keep up.
func (s *Session) Events() <-chan SessionEvent { return s.r.out }

// Done closes when the session has ended.
func (s *Session) Done() <-chan struct{} { return s.r.done }

// End asks the runner to shut Pi down and close; Done closes when it has.
func (s *Session) End() {
	r := s.r
	r.mu.Lock()
	if r.ending || r.ended {
		r.mu.Unlock()
		return
	}
	r.ending = true
	r.mu.Unlock()
	_ = r.send("end", "end", nil)
}

// Prompt sends a prompt, steer or follow_up for Pi and waits for the runner's ack. The operator
// message is recorded in the transcript before it is sent, so it always precedes Pi's entries;
// a prompt after the session ended records nothing.
func (s *Session) Prompt(m PromptMessage) error {
	r := s.r
	id := r.nextID("prompt")
	ack, err := r.registerAck(id, func() { r.transcript.user(m.User, m.Mode) })
	if err != nil {
		return err
	}
	_ = r.send("prompt", id, promptPayload{Text: m.Text, Mode: m.Mode})
	return r.waitAck(id, ack)
}

// Abort asks Pi to stop the current turn and waits for the runner's ack; Pi stays alive.
func (s *Session) Abort() error {
	r := s.r
	return r.request("abort", r.nextID("abort"), nil)
}

// Command forwards a Pi RPC command and returns its matching command_result. A failed command
// is a result with Success false and Error set, not a Go error.
func (s *Session) Command(name string, args map[string]any) (CommandResult, error) {
	r := s.r
	id := r.nextID("command")
	res := make(chan CommandResult, 1)
	r.mu.Lock()
	if r.ended {
		r.mu.Unlock()
		return CommandResult{}, errSessionEnded
	}
	r.cmds[id] = res
	r.mu.Unlock()
	_ = r.send("command", id, commandPayload{Name: name, Args: args})
	select {
	case result := <-res:
		return result, nil
	case <-r.done:
		r.mu.Lock()
		delete(r.cmds, id)
		r.mu.Unlock()
		return CommandResult{}, errSessionEnded
	}
}

func (r *sessionRun) nextID(prefix string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	return fmt.Sprintf("%s-%d", prefix, r.next)
}

func (r *sessionRun) request(typ, id string, payload any) error {
	ack, err := r.registerAck(id, nil)
	if err != nil {
		return err
	}
	_ = r.send(typ, id, payload)
	return r.waitAck(id, ack)
}

// registerAck checks the session is still live and registers an ack channel for id, all under
// r.mu; before, when set, runs between the check and the registration.
func (r *sessionRun) registerAck(id string, before func()) (chan struct{}, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended {
		return nil, errSessionEnded
	}
	if before != nil {
		before()
	}
	ack := make(chan struct{})
	r.acks[id] = ack
	return ack, nil
}

// waitAck waits for the registered ack or the session ending.
func (r *sessionRun) waitAck(id string, ack chan struct{}) error {
	select {
	case <-ack:
		return nil
	case <-r.done:
		r.mu.Lock()
		delete(r.acks, id)
		r.mu.Unlock()
		return errSessionEnded
	}
}

func (r *sessionRun) resolveAck(id string) {
	r.mu.Lock()
	ch := r.acks[id]
	delete(r.acks, id)
	r.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (r *sessionRun) resolveCommand(m Message) {
	var p commandResultPayload
	_ = json.Unmarshal(m.Payload, &p)
	r.mu.Lock()
	ch := r.cmds[m.ID]
	delete(r.cmds, m.ID)
	r.mu.Unlock()
	if ch != nil {
		ch <- CommandResult{ID: m.ID, Success: p.Success, Data: p.Data, Error: p.Error}
	}
}
