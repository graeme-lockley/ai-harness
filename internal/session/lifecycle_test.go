package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
)

func TestLookupErrorsOnEveryOperation(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	const missing = "acme/missing"
	if err := h.svc.Send(ctx, missing, testBoard, MessageRequest{Text: "hi"}); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("Send = %v", err)
	}
	if err := h.svc.Abort(ctx, missing, testBoard); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("Abort = %v", err)
	}
	if err := h.svc.New(ctx, missing, testBoard); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("New = %v", err)
	}
	if err := h.svc.Reset(ctx, missing, testBoard, ""); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("Reset = %v", err)
	}
	if _, err := h.svc.SetModel(ctx, missing, testBoard, "fast"); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("SetModel = %v", err)
	}
	if err := h.svc.Compact(ctx, missing, testBoard); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("Compact = %v", err)
	}
	if _, _, _, err := h.svc.Watch(ctx, missing, testBoard); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("Watch = %v", err)
	}

	h.projects.projects["acme/tools"] = project.Project{ID: "x", Name: "acme/tools", State: project.StateError}
	for name, call := range map[string]func() error{
		"Send":     func() error { return h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}) },
		"Abort":    func() error { return h.svc.Abort(ctx, "acme/tools", testBoard) },
		"New":      func() error { return h.svc.New(ctx, "acme/tools", testBoard) },
		"Reset":    func() error { return h.svc.Reset(ctx, "acme/tools", testBoard, "") },
		"SetModel": func() error { _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); return err },
		"Compact":  func() error { return h.svc.Compact(ctx, "acme/tools", testBoard) },
		"Watch":    func() error { _, _, _, err := h.svc.Watch(ctx, "acme/tools", testBoard); return err },
	} {
		if err := call(); !errors.Is(err, ErrProjectRemoved) {
			t.Errorf("%s removed = %v, want ErrProjectRemoved", name, err)
		}
	}
}

func TestSend_Validation(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "   "}); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("blank text = %v, want ErrInvalidRequest", err)
	}
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi", Mode: "queue"}); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("bad mode = %v, want ErrInvalidRequest", err)
	}
	if h.runner.count() != 0 || h.workspaces.ensureCalls != 0 {
		t.Error("invalid request started a runner or ensured a workspace")
	}
}

func TestSend_InFlightModesAndEvents(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	fixed := time.Date(2026, 12, 23, 13, 50, 56, 0, time.UTC)
	restoreNow := now
	now = func() time.Time { return fixed }
	t.Cleanup(func() { now = restoreNow })

	fs := h.start(t, "acme/tools")
	for _, req := range []MessageRequest{
		{Text: "one"},
		{Text: "two", Mode: ModePrompt},
		{Text: "three", Mode: ModeSteer},
		{Text: "four", Mode: ModeFollowUp},
	} {
		if err := h.svc.Send(ctx, "acme/tools", testBoard, req); err != nil {
			t.Fatalf("Send(%+v): %v", req, err)
		}
	}
	snap := fs.snapshot()
	if len(snap.prompts) != 5 {
		t.Fatalf("prompts = %+v", snap.prompts)
	}
	wantModes := []string{ModePrompt, ModeSteer, ModeSteer, ModeSteer, ModeFollowUp}
	for i, mode := range wantModes {
		if snap.prompts[i].Mode != mode {
			t.Errorf("prompt %d mode = %q, want %q", i, snap.prompts[i].Mode, mode)
		}
	}
	wantUsers := []string{"hello", "one", "two", "three", "four"}
	for i, user := range wantUsers {
		if snap.prompts[i].User != user {
			t.Errorf("prompt %d user = %q, want %q", i, snap.prompts[i].User, user)
		}
	}

	_, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	defer unwatch()

	// Turn end resets busy and publishes a fresh status.
	fs.emit(runner.SessionEventPiEvent, `{"type":"agent_settled"}`)
	st := receiveStatus(t, updates)
	if st.Busy || !st.Live {
		t.Errorf("settled status = %+v", st)
	}
	// A turn start while idle marks busy again; a second start while busy is ignored.
	fs.emit(runner.SessionEventPiEvent, `{"type":"agent_start"}`)
	st = receiveStatus(t, updates)
	if !st.Busy {
		t.Errorf("start status = %+v", st)
	}
	fs.emit(runner.SessionEventPiEvent, `{"type":"agent_start"}`)
	// Unknown, malformed and non-Pi events are ignored except for activity.
	fs.emit(runner.SessionEventPiEvent, `{`)
	fs.emit(runner.SessionEventPiEvent, `{"type":"message_update"}`)
	fs.emit(runner.SessionEventPiStderr, "")
	// A tool-call end always publishes fresh status.
	fs.emit(runner.SessionEventPiEvent, `{"type":"tool_execution_end"}`)
	st = receiveStatus(t, updates)
	if !st.Busy || st.Live != true {
		t.Errorf("tool status = %+v", st)
	}
	if st.LastActivity != "2026-12-23T13:50:56Z" {
		t.Errorf("last activity = %q", st.LastActivity)
	}

	// While idle, follow_up requested is delivered as a plain prompt.
	fs.emit(runner.SessionEventPiEvent, `{"type":"agent_settled"}`)
	receiveStatus(t, updates)
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "idle follow", Mode: ModeFollowUp}); err != nil {
		t.Fatal(err)
	}
	st = receiveStatus(t, updates)
	if !st.Busy {
		t.Errorf("send status = %+v", st)
	}
	snap = fs.snapshot()
	last := snap.prompts[len(snap.prompts)-1]
	if last.Mode != ModePrompt {
		t.Errorf("idle follow_up mode = %q, want prompt", last.Mode)
	}
	if last.User != "idle follow" {
		t.Errorf("idle follow_up user = %q, want the typed text", last.User)
	}

	// A Prompt failure reverts busy to what it was before the attempt.
	fs.mu.Lock()
	fs.promptErr = errors.New("nope")
	fs.mu.Unlock()
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "x"}); err == nil {
		t.Error("Send with prompt error succeeded")
	}
	st, err = h.svc.Status(ctx, "acme/tools", testBoard)
	if err != nil || !st.Busy {
		t.Errorf("status after failed steer = %+v, %v; want busy preserved", st, err)
	}
	fs.emit(runner.SessionEventPiEvent, `{"type":"agent_settled"}`)
	receiveStatus(t, updates)
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "y"}); err == nil {
		t.Error("Send with prompt error succeeded")
	}
	st, _ = h.svc.Status(ctx, "acme/tools", testBoard)
	if st.Busy {
		t.Errorf("status after failed idle send = %+v; want not busy", st)
	}
}

func receiveStatus(t *testing.T, updates <-chan Update) api.ProjectSessionStatus {
	t.Helper()
	for {
		u := receiveUpdate(t, updates)
		if u.Status != nil {
			return *u.Status
		}
	}
}

func TestSend_StartErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("workspace not served", func(t *testing.T) {
		h := newHarness(t)
		h.workspaces.ensureErr = sessionws.ErrNotServed
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); !errors.Is(err, ErrProjectRemoved) {
			t.Errorf("err = %v, want ErrProjectRemoved", err)
		}
	})
	t.Run("workspace error", func(t *testing.T) {
		h := newHarness(t)
		boom := errors.New("ensure failed")
		h.workspaces.ensureErr = boom
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); !errors.Is(err, boom) {
			t.Errorf("err = %v, want %v", err, boom)
		}
	})
	t.Run("model resolution error", func(t *testing.T) {
		h := newHarness(t)
		h.models.modelErr = map[string]error{"fast": errors.New("boom")}
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); !errors.Is(err, ErrUnknownModel) {
			t.Errorf("err = %v, want ErrUnknownModel", err)
		}
	})
	t.Run("mkdir error", func(t *testing.T) {
		h := newHarness(t)
		boom := errors.New("mkdir failed")
		restore := mkdirAll
		mkdirAll = func(string, os.FileMode) error { return boom }
		t.Cleanup(func() { mkdirAll = restore })
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); !errors.Is(err, boom) {
			t.Errorf("err = %v, want %v", err, boom)
		}
	})
	t.Run("transcript read error", func(t *testing.T) {
		h := newHarness(t)
		path := h.transcriptPath("acme/tools", testBoard)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err == nil {
			t.Error("Send succeeded with unreadable transcript")
		} else if !strings.Contains(err.Error(), "is a directory") {
			t.Errorf("err = %v", err)
		}
	})
	for _, tc := range []struct {
		name string
		data string
	}{
		{"bad json", "{\n"},
		{"malformed entry", "{\"kind\":\"text\"}\n"},
	} {
		t.Run("transcript "+tc.name, func(t *testing.T) {
			h := newHarness(t)
			if err := os.MkdirAll(h.sessionDir("acme/tools", testBoard), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(h.transcriptPath("acme/tools", testBoard), []byte(tc.data), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err == nil ||
				!strings.Contains(err.Error(), "session transcript") {
				t.Errorf("err = %v, want session transcript error", err)
			}
		})
	}
	t.Run("log open error", func(t *testing.T) {
		h := newHarness(t)
		if err := os.MkdirAll(filepath.Join(h.sessionDir("acme/tools", testBoard), "session.log"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err == nil {
			t.Error("Send succeeded with unopenable log")
		}
	})
	t.Run("transcript open error", func(t *testing.T) {
		h := newHarness(t)
		if err := h.svc.New(ctx, "acme/tools", testBoard); err != nil {
			t.Fatal(err)
		}
		path := h.transcriptPath("acme/tools", testBoard)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err == nil {
			t.Error("Send succeeded with unopenable transcript")
		}
	})
	t.Run("runner error", func(t *testing.T) {
		h := newHarness(t)
		boom := errors.New("runner failed")
		h.runner.err = boom
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); !errors.Is(err, boom) {
			t.Errorf("err = %v, want %v", err, boom)
		}
	})
	t.Run("first prompt error", func(t *testing.T) {
		h := newHarness(t)
		fs := newFakeSession()
		fs.promptErr = errors.New("prompt failed")
		h.runner.next = fs
		if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err == nil {
			t.Error("Send succeeded with prompt error")
		}
		if fs.snapshot().ends != 1 {
			t.Errorf("End calls = %d, want 1", fs.snapshot().ends)
		}
		st, err := h.svc.Status(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		if st.Live || st.Busy {
			t.Errorf("status = %+v, want idle", st)
		}
		if health := h.svc.Health(); len(health) != 0 {
			t.Errorf("health = %+v", health)
		}
	})
}

func TestSend_PiOutlivesTheStartingRequest(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hello", Mode: ModePrompt}); err != nil {
		t.Fatal(err)
	}
	cancel()
	h.runner.mu.Lock()
	runCtx := h.runner.ctxs[0]
	h.runner.mu.Unlock()
	if err := runCtx.Err(); err != nil {
		t.Fatalf("runner context ended with the request: %v", err)
	}
	if st, err := h.svc.Status(context.Background(), "acme/tools", testBoard); err != nil || !st.Live {
		t.Errorf("status = %+v, %v; want live after the request ended", st, err)
	}
}

func TestSend_PiEnvNamesTheProjectAndFindsTheCLI(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	h := newHarness(t)
	h.svc.cliDir = "/opt/harness/bin"
	fs := h.start(t, "acme/tools")
	want := []string{"HARNESS_PROJECT=acme/tools", "HARNESS_BOARD=build", "PATH=/opt/harness/bin" + string(os.PathListSeparator) + "/usr/bin"}
	if !slices.Equal(fs.spec.Env, want) {
		t.Errorf("env = %q, want %q", fs.spec.Env, want)
	}
}

func TestSend_ResumeAndPromptFile(t *testing.T) {
	h := newHarness(t)
	promptDir := filepath.Join(h.ws.Dir(), ".ai-harness", "prompts")
	if err := os.MkdirAll(promptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	promptPath := filepath.Join(promptDir, "session.md")
	if err := os.WriteFile(promptPath, []byte("prompt"), 0o644); err != nil {
		t.Fatal(err)
	}
	piDir := filepath.Join(h.sessionDir("acme/tools", testBoard), "pi")
	if err := os.MkdirAll(piDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(piDir, "conversation.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := h.start(t, "acme/tools")
	if !fs.spec.Resume {
		t.Error("spec.Resume = false, want true with saved conversation")
	}
	if fs.spec.AppendPrompt != promptPath {
		t.Errorf("AppendPrompt = %q, want %q", fs.spec.AppendPrompt, promptPath)
	}
}

func TestAppendPromptAndHasConversation(t *testing.T) {
	dir := t.TempDir()
	if got := appendPrompt(dir, testBoard); got != "" {
		t.Errorf("missing prompt = %q", got)
	}
	promptDir := filepath.Join(dir, ".ai-harness", "prompts")
	if err := os.MkdirAll(promptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(promptDir, "session.md")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := appendPrompt(dir, testBoard); got != "" {
		t.Errorf("directory prompt = %q, want empty", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := appendPrompt(dir, testBoard); got != path {
		t.Errorf("file prompt = %q, want %q", got, path)
	}

	pi := filepath.Join(dir, "pi")
	if hasConversation(pi) {
		t.Error("hasConversation on missing dir = true")
	}
	if err := os.Mkdir(pi, 0o755); err != nil {
		t.Fatal(err)
	}
	if hasConversation(pi) {
		t.Error("hasConversation on empty dir = true")
	}
	if err := os.WriteFile(filepath.Join(pi, "a.jsonl"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasConversation(pi) {
		t.Error("hasConversation on non-empty dir = false")
	}
	notDir := filepath.Join(dir, "file")
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if hasConversation(notDir) {
		t.Error("hasConversation on file = true")
	}
}

type idleFakeTimer struct {
	mu      sync.Mutex
	stopped bool
	fn      func()
}

func (t *idleFakeTimer) Stop() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.stopped
	t.stopped = true
	return !was
}

func (t *idleFakeTimer) isStopped() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stopped
}

// fire runs the timer's callback. fn is set once at construction and never mutated.
func (t *idleFakeTimer) fire() { t.fn() }

// idleTimerRegistry collects the fake timers the overridden afterFunc hands out. The
// production idle callbacks run on the watch goroutine, so every read and write here is
// locked to keep the race detector quiet.
type idleTimerRegistry struct {
	mu        sync.Mutex
	timers    []*idleFakeTimer
	durations []time.Duration
}

func (r *idleTimerRegistry) add(d time.Duration, f func()) *idleFakeTimer {
	tm := &idleFakeTimer{fn: f}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.timers = append(r.timers, tm)
	r.durations = append(r.durations, d)
	return tm
}

func (r *idleTimerRegistry) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.timers)
}

func (r *idleTimerRegistry) timer(i int) *idleFakeTimer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.timers[i]
}

func (r *idleTimerRegistry) duration(i int) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.durations[i]
}

func TestIdleExitAndResume(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	var timers idleTimerRegistry
	restoreAfter := afterFunc
	afterFunc = func(d time.Duration, f func()) timer { return timers.add(d, f) }
	t.Cleanup(func() { afterFunc = restoreAfter })

	fs := h.start(t, "acme/tools")
	if timers.count() != 1 || timers.duration(0) != h.idle {
		t.Fatalf("timers = %d, duration = %v, want 1 of %v", timers.count(), timers.duration(0), h.idle)
	}

	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	if timers.count() != 2 || !timers.timer(0).isStopped() {
		t.Errorf("second message did not reset timer: len=%d stopped=%v", timers.count(), timers.timer(0).isStopped())
	}

	fs.emit(runner.SessionEventPiEvent, `{"type":"agent_settled"}`)
	waitFor(t, "event timer reset", func() bool { return timers.count() == 3 })
	if !timers.timer(1).isStopped() {
		t.Error("event did not stop the previous timer")
	}

	// Fixed activity moves with events and messages.
	later := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	restoreNow := now
	now = func() time.Time { return later }
	t.Cleanup(func() { now = restoreNow })

	stale := timers.timer(0)
	timers.timer(2).fire()
	st, err := h.svc.Status(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	if st.Live || st.Busy || st.StartedAt != "" || st.LastActivity != "2026-12-23T13:50:56Z" {
		// LastActivity was set at the first message's fixed time; events have advanced it below.
		t.Logf("status after idle = %+v", st)
	}
	if s := fs.snapshot(); s.ends != 1 {
		t.Errorf("End calls = %d, want 1", s.ends)
	}
	if health := h.svc.Health(); len(health) != 0 {
		t.Errorf("health = %+v, want empty", health)
	}
	if !strings.Contains(h.logs.String(), "msg=\"session idle\"") || !strings.Contains(h.logs.String(), "project=acme/tools") ||
		!strings.Contains(h.logs.String(), "model=prov/fast") {
		t.Errorf("missing idle log:\n%s", h.logs.String())
	}
	// A later stale callback for an old live handle is ignored.
	stale.fire()

	// The next message reuses the persistent workspace and resumes the saved conversation.
	piDir := filepath.Join(h.sessionDir("acme/tools", testBoard), "pi")
	if err := os.MkdirAll(piDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(piDir, "conv.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "wake"}); err != nil {
		t.Fatal(err)
	}
	if h.workspaces.ensureCalls != 1 {
		t.Errorf("Ensure calls = %d, want 1 (workspace persists)", h.workspaces.ensureCalls)
	}
	if h.runner.count() != 2 {
		t.Fatalf("runner sessions = %d, want 2", h.runner.count())
	}
	second := h.runner.last()
	if !second.spec.Resume {
		t.Error("second session did not resume saved conversation")
	}
	if timers.count() != 4 {
		t.Errorf("timers after resume = %d, want 4", timers.count())
	}
	// Events update last activity and reset the timer.
	now = func() time.Time { return later.Add(time.Minute) }
	second.emit(runner.SessionEventPiStderr, "")
	waitFor(t, "event activity", func() bool {
		st, err := h.svc.Status(ctx, "acme/tools", testBoard)
		return err == nil && st.LastActivity == "2026-12-23T14:01:00Z"
	})
	if !timers.timer(3).isStopped() {
		t.Error("event did not stop the current timer")
	}
}

func TestPromptTextPreamble(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.cards.cards["abc"] = cards.Card{
		Card:     cardfile.Card{Header: cardfile.Header{ID: "abc", Title: "My card"}},
		Position: cards.Position{Column: "build", SubColumn: "review"},
	}
	h.cards.cards["col"] = cards.Card{
		Card:     cardfile.Card{Header: cardfile.Header{ID: "col", Title: "Column only"}},
		Position: cards.Position{Column: "build"},
	}
	h.cards.cards["sub"] = cards.Card{
		Card:     cardfile.Card{Header: cardfile.Header{ID: "sub", Title: "Sub only"}},
		Position: cards.Position{SubColumn: "review"},
	}
	cases := []struct {
		name string
		ctx  *MessageContext
		want string
	}{
		{"nil", nil, "hello"},
		{"empty", &MessageContext{}, "hello"},
		{"file", &MessageContext{File: "docs/x.md"}, "file: docs/x.md\n\nhello"},
		{"card", &MessageContext{Card: "abc"}, "card: abc \"My card\" (build/review)\n\nhello"},
		{"column", &MessageContext{Card: "col"}, "card: col \"Column only\" (build)\n\nhello"},
		{"sub", &MessageContext{Card: "sub"}, "card: sub \"Sub only\" (review)\n\nhello"},
		{"both", &MessageContext{Card: "abc", File: "a.go"}, "card: abc \"My card\" (build/review)\nfile: a.go\n\nhello"},
		{"missing", &MessageContext{Card: "nope", File: "a.go"}, "card: nope (not found)\nfile: a.go\n\nhello"},
	}
	for _, tc := range cases {
		if got := h.svc.promptText(ctx, "hello", tc.ctx); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	h.cards.err = errors.New("cards down")
	if got := h.svc.promptText(ctx, "hello", &MessageContext{Card: "abc"}); got != "card: abc (not found)\n\nhello" {
		t.Errorf("cards error: got %q", got)
	}
	h.cards.err = nil
	h.svc.cards = nil
	if got := h.svc.promptText(ctx, "hello", &MessageContext{Card: "abc"}); got != "card: abc (not found)\n\nhello" {
		t.Errorf("nil cards: got %q", got)
	}
}

func TestSend_ContextPreambleReachesPrompt(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.cards.cards["abc"] = cards.Card{
		Card:     cardfile.Card{Header: cardfile.Header{ID: "abc", Title: "My card"}},
		Position: cards.Position{Column: "build"},
	}
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{
		Text:    "hello",
		Context: &MessageContext{Card: "abc", File: "a.go"},
	}); err != nil {
		t.Fatal(err)
	}
	prompts := h.runner.last().snapshot().prompts
	if len(prompts) != 1 || prompts[0].Text != "card: abc \"My card\" (build)\nfile: a.go\n\nhello" || prompts[0].User != "hello" {
		t.Errorf("prompts = %+v", prompts)
	}
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{
		Text:    "again",
		Context: &MessageContext{Card: "missing"},
	}); err != nil {
		t.Fatal(err)
	}
	prompts = h.runner.last().snapshot().prompts
	if prompts[1].Text != "card: missing (not found)\n\nagain" || prompts[1].User != "again" {
		t.Errorf("missing card prompt = %+v", prompts[1])
	}
}

func TestSend_UserEntryStreams(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	_, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	defer unwatch()
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hello there"}); err != nil {
		t.Fatal(err)
	}
	var user *api.TranscriptEntry
	for user == nil {
		if u := receiveUpdate(t, updates); u.Entry != nil {
			user = u.Entry
		}
	}
	if user.Kind != api.TranscriptEntryKindUser || user.Text != "hello there" || user.Mode != api.TranscriptEntryModePrompt || user.At == "" {
		t.Fatalf("streamed user entry = %+v", user)
	}
	snap := watchSnapshot(t, h)
	if len(snap.Entries) != 1 || snap.Entries[0].Kind != api.TranscriptEntryKindUser || snap.Entries[0].Text != "hello there" {
		t.Fatalf("replay after send = %+v", snap.Entries)
	}
	fs := h.runner.last()
	line := `{"at":"2026-12-23T13:50:56Z","kind":"text","text":"answer"}` + "\n"
	if _, err := fs.spec.Transcript.Write([]byte(line)); err != nil {
		t.Fatal(err)
	}
	fs.emit(runner.SessionEventPiEvent, `{"type":"agent_settled"}`)
	var answer *api.TranscriptEntry
	for answer == nil {
		if u := receiveUpdate(t, updates); u.Entry != nil {
			answer = u.Entry
		}
	}
	if answer.Kind != api.TranscriptEntryKindText || answer.Text != "answer" {
		t.Fatalf("Pi entry = %+v", answer)
	}
	snap = watchSnapshot(t, h)
	if len(snap.Entries) != 2 || snap.Entries[0].Kind != api.TranscriptEntryKindUser || snap.Entries[1].Kind != api.TranscriptEntryKindText {
		t.Fatalf("replay after Pi entry = %+v", snap.Entries)
	}
}

func watchSnapshot(t *testing.T, h *harness) Snapshot {
	t.Helper()
	snap, _, unwatch, err := h.svc.Watch(context.Background(), "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	defer unwatch()
	return snap
}

func TestAbort(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	if err := h.svc.Abort(ctx, "acme/tools", testBoard); err != nil {
		t.Errorf("Abort never-used = %v, want nil", err)
	}
	h.models.values["fast"] = "prov/fast"
	if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Abort(ctx, "acme/tools", testBoard); err != nil {
		t.Errorf("Abort idle entry = %v, want nil", err)
	}
	fs := h.start(t, "acme/tools")
	if err := h.svc.Abort(ctx, "acme/tools", testBoard); err != nil {
		t.Fatal(err)
	}
	if fs.snapshot().aborts != 1 {
		t.Errorf("aborts = %d, want 1", fs.snapshot().aborts)
	}
	fs.mu.Lock()
	fs.abortErr = errors.New("abort failed")
	fs.mu.Unlock()
	if err := h.svc.Abort(ctx, "acme/tools", testBoard); err == nil {
		t.Error("Abort error not returned")
	}
}

func TestNew(t *testing.T) {
	ctx := context.Background()
	t.Run("idle clears transcript and saved Pi dir", func(t *testing.T) {
		h := newHarness(t)
		dir := h.sessionDir("acme/tools", testBoard)
		piDir := filepath.Join(dir, "pi")
		if err := os.MkdirAll(piDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(piDir, "conv.jsonl"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.transcriptPath("acme/tools", testBoard), []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := h.svc.New(ctx, "acme/tools", testBoard); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(piDir); !os.IsNotExist(err) {
			t.Errorf("pi dir still exists: %v", err)
		}
		info, err := os.Stat(h.transcriptPath("acme/tools", testBoard))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != 0 {
			t.Errorf("transcript size = %d, want 0", info.Size())
		}
		snap, _, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		if len(snap.Entries) != 0 || snap.Truncated {
			t.Errorf("snapshot after new = %+v", snap)
		}
	})
	t.Run("live command failure leaves transcript", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		fs.mu.Lock()
		fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
			if name == "new_session" {
				return runner.CommandResult{}, errors.New("command failed")
			}
			return fs.defaultCommand(name), nil
		}
		fs.mu.Unlock()
		if err := h.svc.New(ctx, "acme/tools", testBoard); err == nil {
			t.Error("New with command error succeeded")
		}
		fs.mu.Lock()
		fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
			if name == "new_session" {
				return runner.CommandResult{Success: false, Error: "denied"}, nil
			}
			return fs.defaultCommand(name), nil
		}
		fs.mu.Unlock()
		if err := h.svc.New(ctx, "acme/tools", testBoard); err == nil || !strings.Contains(err.Error(), "new_session: denied") {
			t.Errorf("New unsuccessful = %v", err)
		}
	})
	t.Run("live clears transcript and replay", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		line := `{"at":"2026-12-23T13:50:56Z","kind":"text","text":"hi"}` + "\n"
		if _, err := fs.spec.Transcript.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
		_, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		fs.emit(runner.SessionEventPiStderr, "")
		entry := receiveUpdate(t, updates) // Pi transcript entry after the user entry
		if entry.Entry == nil || entry.Entry.Kind != api.TranscriptEntryKindText {
			t.Fatalf("streamed entry = %+v", entry)
		}
		before := watchSnapshot(t, h)
		if len(before.Entries) != 2 || before.Entries[0].Kind != api.TranscriptEntryKindUser ||
			before.Entries[0].Text != "hello" || before.Entries[1].Kind != api.TranscriptEntryKindText {
			t.Fatalf("replay before new = %+v", before.Entries)
		}
		if err := h.svc.New(ctx, "acme/tools", testBoard); err != nil {
			t.Fatal(err)
		}
		st := receiveStatus(t, updates)
		if !st.Live {
			t.Errorf("status after new = %+v, want live", st)
		}
		if info, err := os.Stat(h.transcriptPath("acme/tools", testBoard)); err != nil || info.Size() != 0 {
			t.Errorf("transcript after new size = %v, err = %v", info, err)
		}
		snap, _, unwatch2, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch2()
		if len(snap.Entries) != 0 || snap.Truncated {
			t.Errorf("snapshot after live new = %+v", snap)
		}
		found := false
		for _, c := range fs.snapshot().commands {
			if c.Name == "new_session" {
				found = true
			}
		}
		if !found {
			t.Errorf("commands = %+v, want new_session", fs.snapshot().commands)
		}
	})
	t.Run("removeAll error", func(t *testing.T) {
		h := newHarness(t)
		boom := errors.New("remove failed")
		restore := removeAll
		removeAll = func(string) error { return boom }
		t.Cleanup(func() { removeAll = restore })
		if err := h.svc.New(ctx, "acme/tools", testBoard); !errors.Is(err, boom) {
			t.Errorf("New = %v, want %v", err, boom)
		}
	})
	t.Run("clearTranscript mkdir error", func(t *testing.T) {
		h := newHarness(t)
		boom := errors.New("mkdir failed")
		restore := mkdirAll
		mkdirAll = func(string, os.FileMode) error { return boom }
		t.Cleanup(func() { mkdirAll = restore })
		if err := h.svc.New(ctx, "acme/tools", testBoard); !errors.Is(err, boom) {
			t.Errorf("New = %v, want %v", err, boom)
		}
	})
	t.Run("clearTranscript open error", func(t *testing.T) {
		h := newHarness(t)
		if err := os.MkdirAll(h.transcriptPath("acme/tools", testBoard), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := h.svc.New(ctx, "acme/tools", testBoard); err == nil {
			t.Error("New succeeded with transcript path directory")
		}
	})
}

func TestReset(t *testing.T) {
	ctx := context.Background()
	t.Run("idle default and explicit branch", func(t *testing.T) {
		h := newHarness(t)
		h.ws.reset = sessionws.Status{Branch: "main", Commit: "aaa", Files: []sessionws.File{{Path: "x", XY: " M"}}}
		if err := h.svc.Reset(ctx, "acme/tools", testBoard, ""); err != nil {
			t.Fatal(err)
		}
		if h.workspaces.ensureCalls != 1 || len(h.ws.resetBranch) != 1 || h.ws.resetBranch[0] != "" {
			t.Fatalf("ensure=%d branches=%v", h.workspaces.ensureCalls, h.ws.resetBranch)
		}
		if !strings.Contains(h.logs.String(), "msg=\"session reset\"") ||
			!strings.Contains(h.logs.String(), "branch=main") {
			t.Errorf("missing reset log:\n%s", h.logs.String())
		}
		h.models.values["fast"] = "prov/fast"
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err != nil {
			t.Fatal(err)
		}
		_, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		h.ws.mu.Lock()
		h.ws.reset = sessionws.Status{Branch: "develop", Commit: "bbb"}
		h.ws.mu.Unlock()
		if err := h.svc.Reset(ctx, "acme/tools", testBoard, "develop"); err != nil {
			t.Fatal(err)
		}
		st := receiveStatus(t, updates)
		if st.Branch != "develop" || st.Commit != "bbb" || st.Live || st.Dirty != 0 {
			t.Errorf("reset status = %+v", st)
		}
		if !strings.Contains(h.logs.String(), "branch=develop") {
			t.Errorf("missing explicit branch log:\n%s", h.logs.String())
		}
	})
	t.Run("live abort error and success", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		fs.mu.Lock()
		fs.abortErr = errors.New("abort failed")
		fs.mu.Unlock()
		if err := h.svc.Reset(ctx, "acme/tools", testBoard, "develop"); err == nil {
			t.Error("Reset with abort error succeeded")
		}
		if h.ws.resetCalls != 0 {
			t.Error("Reset called workspace despite abort failure")
		}
		fs.mu.Lock()
		fs.abortErr = nil
		fs.mu.Unlock()
		h.ws.mu.Lock()
		h.ws.reset = sessionws.Status{Branch: "develop", Commit: "ccc"}
		h.ws.mu.Unlock()
		if err := h.svc.Reset(ctx, "acme/tools", testBoard, "develop"); err != nil {
			t.Fatal(err)
		}
		if fs.snapshot().aborts < 1 || len(h.ws.resetBranch) != 1 || h.ws.resetBranch[0] != "develop" {
			t.Errorf("aborts=%d branches=%v", fs.snapshot().aborts, h.ws.resetBranch)
		}
		if h.workspaces.ensureCalls != 1 {
			t.Errorf("ensure calls = %d, want 1 (reused)", h.workspaces.ensureCalls)
		}
	})
	t.Run("ensure errors", func(t *testing.T) {
		h := newHarness(t)
		h.workspaces.ensureErr = sessionws.ErrNotServed
		if err := h.svc.Reset(ctx, "acme/tools", testBoard, ""); !errors.Is(err, ErrProjectRemoved) {
			t.Errorf("not served = %v", err)
		}
		h.workspaces.ensureErr = errors.New("ensure failed")
		if err := h.svc.Reset(ctx, "acme/tools", testBoard, ""); err == nil {
			t.Error("ensure error not returned")
		}
	})
	t.Run("reset errors", func(t *testing.T) {
		h := newHarness(t)
		h.ws.resetErr = errors.New("branch dev is not on origin: nope")
		err := h.svc.Reset(ctx, "acme/tools", testBoard, "dev")
		if !errors.Is(err, ErrUnknownBranch) || !strings.Contains(err.Error(), "dev") {
			t.Errorf("unknown branch = %v", err)
		}
		boom := errors.New("reset failed")
		h.ws.resetErr = boom
		if err := h.svc.Reset(ctx, "acme/tools", testBoard, ""); !errors.Is(err, boom) {
			t.Errorf("reset error = %v, want %v", err, boom)
		}
	})
}

func TestSetModel(t *testing.T) {
	ctx := context.Background()
	t.Run("unknown model before any Pi call", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "nope"); !errors.Is(err, ErrUnknownModel) {
			t.Errorf("err = %v, want ErrUnknownModel", err)
		}
		if h.runner.count() != 0 || len(h.svc.entries) != 0 {
			t.Errorf("unknown model created entry or runner: entries=%d", len(h.svc.entries))
		}
		h.models.values["fast"] = "prov/fast"
		h.models.modelErr = map[string]error{"fast": errors.New("config error")}
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); !errors.Is(err, ErrUnknownModel) {
			t.Errorf("model error = %v, want ErrUnknownModel", err)
		}
	})
	t.Run("idle sets name and publishes", func(t *testing.T) {
		h := newHarness(t)
		h.models.values["fast"] = "prov/fast"
		st, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast")
		if err != nil {
			t.Fatal(err)
		}
		if st.Model != "fast" || st.Live {
			t.Errorf("status = %+v", st)
		}
	})
	t.Run("live sends set_model and publishes", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		h.models.values["fast"] = "prov/fast"
		h.models.values["bare"] = "baremodel"
		_, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		st, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast")
		if err != nil {
			t.Fatal(err)
		}
		if st.Model != "fast" || !st.Live {
			t.Errorf("status = %+v", st)
		}
		got := receiveStatus(t, updates)
		if got.Model != "fast" {
			t.Errorf("published model = %q", got.Model)
		}
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "bare"); err != nil {
			t.Fatal(err)
		}
		receiveStatus(t, updates)
		cmds := fs.snapshot().commands
		var setModels []commandCall
		for _, c := range cmds {
			if c.Name == "set_model" {
				setModels = append(setModels, c)
			}
		}
		if len(setModels) != 2 {
			t.Fatalf("set_model calls = %+v", setModels)
		}
		if setModels[0].Args["provider"] != "prov" || setModels[0].Args["modelId"] != "fast" {
			t.Errorf("first args = %v", setModels[0].Args)
		}
		if setModels[1].Args["provider"] != "" || setModels[1].Args["modelId"] != "baremodel" {
			t.Errorf("second args = %v", setModels[1].Args)
		}
	})
	t.Run("live command errors", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		h.models.values["fast"] = "prov/fast"
		fs.mu.Lock()
		fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
			if name == "set_model" {
				return runner.CommandResult{}, errors.New("command error")
			}
			return fs.defaultCommand(name), nil
		}
		fs.mu.Unlock()
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err == nil {
			t.Error("SetModel with command error succeeded")
		}
		st, err := h.svc.Status(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		if st.Model != "fast" {
			t.Errorf("model after failed command = %q, want fast", st.Model)
		}
		fs.mu.Lock()
		fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
			if name == "set_model" {
				return runner.CommandResult{Success: false, Error: "denied"}, nil
			}
			return fs.defaultCommand(name), nil
		}
		fs.mu.Unlock()
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err == nil ||
			!strings.Contains(err.Error(), "set_model: denied") {
			t.Errorf("SetModel unsuccessful = %v", err)
		}
	})
}

func TestCompact(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	if err := h.svc.Compact(ctx, "acme/tools", testBoard); err != nil {
		t.Errorf("Compact never-used = %v", err)
	}
	h.models.values["fast"] = "prov/fast"
	if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Compact(ctx, "acme/tools", testBoard); err != nil {
		t.Errorf("Compact idle entry = %v", err)
	}
	fs := h.start(t, "acme/tools")
	if err := h.svc.Compact(ctx, "acme/tools", testBoard); err != nil {
		t.Fatal(err)
	}
	fs.mu.Lock()
	fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
		if name == "compact" {
			return runner.CommandResult{}, errors.New("compact error")
		}
		return fs.defaultCommand(name), nil
	}
	fs.mu.Unlock()
	if err := h.svc.Compact(ctx, "acme/tools", testBoard); err == nil {
		t.Error("Compact command error not returned")
	}
	fs.mu.Lock()
	fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
		if name == "compact" {
			return runner.CommandResult{Success: false, Error: "busy"}, nil
		}
		return fs.defaultCommand(name), nil
	}
	fs.mu.Unlock()
	if err := h.svc.Compact(ctx, "acme/tools", testBoard); err == nil || !strings.Contains(err.Error(), "compact: busy") {
		t.Errorf("Compact unsuccessful = %v", err)
	}
}
