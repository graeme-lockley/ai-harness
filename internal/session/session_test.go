package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

type logCapture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logCapture) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logCapture) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *logCapture) logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(l, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

type fakeProjects struct {
	mu       sync.Mutex
	projects map[string]project.Project
	err      error
	calls    []string
}

const testBoard = "build"

func newFakeProjects(names ...string) *fakeProjects {
	f := &fakeProjects{projects: map[string]project.Project{}}
	for _, name := range names {
		f.projects[name] = project.Project{ID: "id-" + name, Name: name, Boards: []string{testBoard}, State: project.StateServing, URL: "https://github.com/" + name}
	}
	return f
}

func (f *fakeProjects) ByName(_ context.Context, name string) (project.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	if f.err != nil {
		return project.Project{}, f.err
	}
	p, ok := f.projects[name]
	if !ok {
		return project.Project{}, fmt.Errorf("%w: %s is not registered", project.ErrUnknownProject, name)
	}
	return p, nil
}

type fakeWorkspace struct {
	mu          sync.Mutex
	dir         string
	status      sessionws.Status
	statusErr   error
	reset       sessionws.Status
	resetErr    error
	resetBranch []string
	statusCalls int
	resetCalls  int
}

func (w *fakeWorkspace) Dir() string { return w.dir }

func (w *fakeWorkspace) Status(context.Context) (sessionws.Status, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.statusCalls++
	if w.statusErr != nil {
		return sessionws.Status{}, w.statusErr
	}
	return w.status, nil
}

func (w *fakeWorkspace) Reset(_ context.Context, branch string) (sessionws.Status, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.resetCalls++
	w.resetBranch = append(w.resetBranch, branch)
	if w.resetErr != nil {
		return sessionws.Status{}, w.resetErr
	}
	return w.reset, nil
}

func (w *fakeWorkspace) setStatusErr(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.statusErr = err
}

type fakeWorkspaces struct {
	mu          sync.Mutex
	ws          *fakeWorkspace
	ensureErr   error
	ensureCalls int
	ensured     []string
}

func (f *fakeWorkspaces) Ensure(_ context.Context, name, board string) (Workspace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureCalls++
	f.ensured = append(f.ensured, name+"/"+board)
	if f.ensureErr != nil {
		return nil, f.ensureErr
	}
	return f.ws, nil
}

type fakeModels struct {
	values   map[string]string
	defines  map[string]bool
	modelErr map[string]error
}

func newFakeModels() *fakeModels {
	return &fakeModels{values: map[string]string{"fast": "prov/fast", "reasoning": "prov/reasoning"}}
}

func (m *fakeModels) Defines(name string) bool {
	if m.defines != nil {
		return m.defines[name]
	}
	_, ok := m.values[name]
	return ok
}

func (m *fakeModels) Model(name string) (string, error) {
	if m.modelErr != nil {
		if err := m.modelErr[name]; err != nil {
			return "", err
		}
	}
	if name == "" {
		return "", nil
	}
	if v, ok := m.values[name]; ok {
		return v, nil
	}
	return "", fmt.Errorf("model %q is not defined", name)
}

type fakeCards struct {
	cards map[string]cards.Card
	err   error
}

func (f *fakeCards) Get(_ context.Context, ref string) (cards.Card, error) {
	if f.err != nil {
		return cards.Card{}, f.err
	}
	c, ok := f.cards[ref]
	if !ok {
		return cards.Card{}, errors.New("card not found")
	}
	return c, nil
}

type promptCall struct {
	Text string
	User string
	Mode string
}

type commandCall struct {
	Name string
	Args map[string]any
}

type fakeSession struct {
	mu        sync.Mutex
	spec      runner.SessionSpec
	prompts   []promptCall
	promptErr error
	promptFn  func(text, mode string) error
	aborts    int
	abortErr  error
	commands  []commandCall
	commandFn func(name string, args map[string]any) (runner.CommandResult, error)
	ends      int
	endFn     func()
	events    chan runner.SessionEvent
	done      chan struct{}
	doneOnce  sync.Once
}

func newFakeSession() *fakeSession {
	return &fakeSession{
		events: make(chan runner.SessionEvent, 64),
		done:   make(chan struct{}),
	}
}

func (f *fakeSession) Prompt(m runner.PromptMessage) error {
	f.mu.Lock()
	f.prompts = append(f.prompts, promptCall{Text: m.Text, User: m.User, Mode: m.Mode})
	spec := f.spec
	fn := f.promptFn
	err := f.promptErr
	f.mu.Unlock()
	if m.User != "" && spec.Transcript != nil {
		entry := api.TranscriptEntry{At: time.Now().UTC().Format(time.RFC3339Nano),
			Kind: api.TranscriptEntryKindUser, Text: m.User, Mode: api.TranscriptEntryMode(m.Mode)}
		line, _ := json.Marshal(entry)
		_, _ = spec.Transcript.Write(append(line, '\n'))
	}
	if fn != nil {
		return fn(m.Text, m.Mode)
	}
	return err
}

func (f *fakeSession) Abort() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aborts++
	return f.abortErr
}

func (f *fakeSession) defaultCommand(name string) runner.CommandResult {
	switch name {
	case "new_session", "compact", "set_model":
		return runner.CommandResult{Success: true}
	default:
		return runner.CommandResult{Success: false, Error: "unsupported"}
	}
}

func (f *fakeSession) Command(name string, args map[string]any) (runner.CommandResult, error) {
	f.mu.Lock()
	f.commands = append(f.commands, commandCall{Name: name, Args: args})
	fn := f.commandFn
	f.mu.Unlock()
	if fn != nil {
		return fn(name, args)
	}
	return f.defaultCommand(name), nil
}

func (f *fakeSession) End() {
	f.mu.Lock()
	f.ends++
	fn := f.endFn
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
	f.finish()
}

func (f *fakeSession) finish() {
	f.doneOnce.Do(func() { close(f.done) })
}

func (f *fakeSession) closeEvents() { close(f.events) }

func (f *fakeSession) Done() <-chan struct{} { return f.done }
func (f *fakeSession) Events() <-chan runner.SessionEvent {
	return f.events
}

func (f *fakeSession) emit(kind string, raw string) {
	var r json.RawMessage
	if raw != "" {
		r = json.RawMessage(raw)
	}
	f.events <- runner.SessionEvent{Kind: kind, Raw: r}
}

func (f *fakeSession) snapshot() fakeSessionSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return fakeSessionSnapshot{
		prompts:  append([]promptCall(nil), f.prompts...),
		aborts:   f.aborts,
		commands: append([]commandCall(nil), f.commands...),
		ends:     f.ends,
	}
}

type fakeSessionSnapshot struct {
	prompts  []promptCall
	aborts   int
	commands []commandCall
	ends     int
}

type fakeRunner struct {
	mu       sync.Mutex
	sessions []*fakeSession
	ctxs     []context.Context
	err      error
	next     *fakeSession
}

func (r *fakeRunner) Session(ctx context.Context, spec runner.SessionSpec) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ctxs = append(r.ctxs, ctx)
	if r.err != nil {
		return nil, r.err
	}
	s := r.next
	r.next = nil
	if s == nil {
		s = newFakeSession()
	}
	s.mu.Lock()
	s.spec = spec
	s.mu.Unlock()
	r.sessions = append(r.sessions, s)
	return s, nil
}

func (r *fakeRunner) last() *fakeSession {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.sessions) == 0 {
		return nil
	}
	return r.sessions[len(r.sessions)-1]
}

func (r *fakeRunner) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sessions)
}

func (r *fakeRunner) shutdown() {
	r.mu.Lock()
	list := append([]*fakeSession(nil), r.sessions...)
	r.mu.Unlock()
	for _, s := range list {
		s.finish()
	}
}

type harness struct {
	svc        *Service
	projects   *fakeProjects
	workspaces *fakeWorkspaces
	ws         *fakeWorkspace
	runner     *fakeRunner
	models     *fakeModels
	cards      *fakeCards
	logs       *logCapture
	runsDir    string
	idle       time.Duration
}

func newHarness(t *testing.T, names ...string) *harness {
	t.Helper()
	if len(names) == 0 {
		names = []string{"acme/tools"}
	}
	wsDir := t.TempDir()
	runsDir := t.TempDir()
	h := &harness{
		projects: newFakeProjects(names...),
		ws:       &fakeWorkspace{dir: wsDir},
		models:   newFakeModels(),
		cards:    &fakeCards{cards: map[string]cards.Card{}},
		logs:     &logCapture{},
		runsDir:  runsDir,
		idle:     15 * time.Minute,
		runner:   &fakeRunner{},
	}
	h.workspaces = &fakeWorkspaces{ws: h.ws}
	h.svc = New(Config{
		Projects:   h.projects,
		Workspaces: h.workspaces,
		Runner:     h.runner,
		Models:     h.models,
		Cards:      h.cards,
		RunsDir:    runsDir,
		Idle:       h.idle,
		Log:        h.logs.logger(),
	})
	t.Cleanup(func() {
		h.runner.shutdown()
		h.svc.wg.Wait()
	})
	return h
}

func (h *harness) transcriptPath(projectName, board string) string {
	return filepath.Join(h.runsDir, filepath.FromSlash(projectName), "boards", board, "session", "session.transcript.jsonl")
}

func (h *harness) sessionDir(projectName, board string) string {
	return filepath.Join(h.runsDir, filepath.FromSlash(projectName), "boards", board, "session")
}

func (h *harness) start(t *testing.T, projectName string) *fakeSession {
	t.Helper()
	if err := h.svc.Send(context.Background(), projectName, testBoard, MessageRequest{Text: "hello"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	fs := h.runner.last()
	if fs == nil {
		t.Fatal("no runner session")
	}
	return fs
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func receiveUpdate(t *testing.T, ch <-chan Update) Update {
	t.Helper()
	select {
	case u, ok := <-ch:
		if !ok {
			t.Fatal("update channel closed")
		}
		return u
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for update")
		return Update{}
	}
}

func TestNewDefaults(t *testing.T) {
	projects := newFakeProjects("acme/tools")
	ws := &fakeWorkspace{dir: t.TempDir(), status: sessionws.Status{Branch: "main"}}
	svc := New(Config{
		Projects:   projects,
		Workspaces: &fakeWorkspaces{ws: ws},
		Runner:     &fakeRunner{},
		RunsDir:    t.TempDir(),
	})
	if svc.idle != DefaultIdle {
		t.Errorf("default idle = %v, want %v", svc.idle, DefaultIdle)
	}
	if svc.defaultModel != "" {
		t.Errorf("default model = %q, want empty without fast", svc.defaultModel)
	}
	if svc.models.Defines("fast") {
		t.Error("noModels.Defines(fast) = true")
	}
	if got, err := svc.models.Model(""); err != nil || got != "" {
		t.Errorf("noModels.Model(\"\") = %q, %v", got, err)
	}
	if _, err := svc.models.Model("fast"); err == nil {
		t.Error("noModels.Model(fast) succeeded")
	}
	status, err := svc.Status(context.Background(), "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	if status.Model != "" || status.Project != "acme/tools" || status.Board != testBoard || status.Live {
		t.Errorf("status = %+v, want idle with empty model", status)
	}
}

func TestStatus_NeverUsedAndLookupErrors(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	status, err := h.svc.Status(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	if status.Project != "acme/tools" || status.Board != testBoard || status.Model != "fast" || status.Live || status.Busy ||
		status.Branch != "" || status.Commit != "" || status.Files == nil || len(status.Files) != 0 ||
		status.Context != nil || status.StartedAt != "" || status.LastActivity != "" {
		t.Errorf("never-used status = %+v", status)
	}
	if h.workspaces.ensureCalls != 0 {
		t.Errorf("Ensure called %d times, want 0", h.workspaces.ensureCalls)
	}

	if _, err := h.svc.Status(ctx, "acme/missing", testBoard); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("unknown = %v, want ErrUnknownProject", err)
	}
	h.projects.projects["acme/tools"] = project.Project{ID: "x", Name: "acme/tools", State: project.StateError}
	if _, err := h.svc.Status(ctx, "acme/tools", testBoard); !errors.Is(err, ErrProjectRemoved) {
		t.Errorf("removed = %v, want ErrProjectRemoved", err)
	}
	boom := errors.New("registry down")
	h.projects.err = boom
	if _, err := h.svc.Status(ctx, "acme/tools", testBoard); !errors.Is(err, boom) {
		t.Errorf("registry error = %v, want %v", err, boom)
	}
}

func TestStatus_LiveGitLifecycleUsageAndHealth(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "acme/tools", "acme/other")
	fixed := time.Date(2026, 12, 23, 13, 50, 56, 0, time.UTC)
	restoreNow := now
	now = func() time.Time { return fixed }
	t.Cleanup(func() { now = restoreNow })

	h.ws.mu.Lock()
	h.ws.status = sessionws.Status{
		Branch: "main",
		Commit: "abc123",
		Ahead:  1,
		Behind: 2,
		Files: []sessionws.File{
			{Path: "a.go", XY: " M"},
			{Path: "b.go", XY: "R ", RenamedFrom: "old.go"},
		},
	}
	h.ws.mu.Unlock()

	fs := h.start(t, "acme/tools")
	spec := fs.spec
	if spec.Project != "acme/tools" || spec.Board != testBoard || spec.Dir != h.ws.Dir() || spec.Model != "prov/fast" ||
		spec.SessionDir != filepath.Join(h.sessionDir("acme/tools", testBoard), "pi") ||
		spec.Resume || spec.AppendPrompt != "" || spec.Log == nil || spec.Transcript == nil ||
		spec.Events != filepath.Join(h.sessionDir("acme/tools", testBoard), "session.events.jsonl") ||
		!slices.Equal(spec.Env, []string{"HARNESS_PROJECT=acme/tools", "HARNESS_BOARD=build"}) {
		t.Errorf("spec = %+v", spec)
	}
	snap := fs.snapshot()
	if len(snap.prompts) != 1 || snap.prompts[0].Text != "hello" || snap.prompts[0].Mode != ModePrompt {
		t.Errorf("prompts = %+v", snap.prompts)
	}
	if h.workspaces.ensureCalls != 1 {
		t.Errorf("ensure calls = %d, want 1", h.workspaces.ensureCalls)
	}

	status, err := h.svc.Status(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Live || !status.Busy || status.Model != "fast" || status.Project != "acme/tools" || status.Board != testBoard ||
		status.Branch != "main" || status.Commit != "abc123" || status.Ahead != 1 || status.Behind != 2 ||
		status.Dirty != 2 || len(status.Files) != 2 ||
		status.Files[1].Path != "b.go" || status.Files[1].Xy != "R " || status.Files[1].RenamedFrom != "old.go" ||
		status.Context != nil || status.StartedAt != "2026-12-23T13:50:56Z" ||
		status.LastActivity != "2026-12-23T13:50:56Z" {
		t.Errorf("live status = %+v", status)
	}

	health := h.svc.Health()
	if len(health) != 1 || health[0].Project != "acme/tools" || health[0].Board != testBoard || health[0].Model != "fast" ||
		!health[0].Busy || !health[0].StartedAt.Equal(fixed) || !health[0].LastActivity.Equal(fixed) {
		t.Errorf("health = %+v", health)
	}

	// A second live project sorts before the first by project name.
	if err := h.svc.Send(ctx, "acme/other", testBoard, MessageRequest{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	health = h.svc.Health()
	if len(health) != 2 || health[0].Project != "acme/other" || health[1].Project != "acme/tools" {
		t.Errorf("sorted health = %+v", health)
	}

	// Context usage comes from get_session_stats while live.
	fs.mu.Lock()
	fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
		if name == "get_session_stats" {
			return runner.CommandResult{Success: true, Data: json.RawMessage(`{"tokens":50,"limit":200}`)}, nil
		}
		return fs.defaultCommand(name), nil
	}
	fs.mu.Unlock()
	status, err = h.svc.Status(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	if status.Context == nil || status.Context.Tokens != 50 || status.Context.Limit != 200 || status.Context.Percent != 25 {
		t.Errorf("context = %+v", status.Context)
	}

	fs.mu.Lock()
	fs.commandFn = func(name string, _ map[string]any) (runner.CommandResult, error) {
		if name == "get_session_stats" {
			return runner.CommandResult{Success: true, Data: json.RawMessage(`{"contextTokens":30,"contextWindow":120,"percent":40}`)}, nil
		}
		return fs.defaultCommand(name), nil
	}
	fs.mu.Unlock()
	status, _ = h.svc.Status(ctx, "acme/tools", testBoard)
	if status.Context == nil || status.Context.Tokens != 30 || status.Context.Limit != 120 || status.Context.Percent != 40 {
		t.Errorf("fallback context = %+v", status.Context)
	}

	// Usage failures and unusable payloads leave context absent.
	for _, tc := range []struct {
		name string
		cmd  func(string, map[string]any) (runner.CommandResult, error)
	}{
		{"command error", func(string, map[string]any) (runner.CommandResult, error) {
			return runner.CommandResult{}, errors.New("busy")
		}},
		{"unsuccessful", func(string, map[string]any) (runner.CommandResult, error) {
			return runner.CommandResult{Success: false, Data: json.RawMessage(`{"tokens":1}`)}, nil
		}},
		{"empty data", func(string, map[string]any) (runner.CommandResult, error) {
			return runner.CommandResult{Success: true}, nil
		}},
		{"bad json", func(string, map[string]any) (runner.CommandResult, error) {
			return runner.CommandResult{Success: true, Data: json.RawMessage(`{`)}, nil
		}},
		{"no limit", func(string, map[string]any) (runner.CommandResult, error) {
			return runner.CommandResult{Success: true, Data: json.RawMessage(`{"tokens":5}`)}, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs.mu.Lock()
			fs.commandFn = tc.cmd
			fs.mu.Unlock()
			st, err := h.svc.Status(ctx, "acme/tools", testBoard)
			if err != nil {
				t.Fatal(err)
			}
			if st.Context != nil {
				t.Errorf("context = %+v, want absent", st.Context)
			}
		})
	}
}

func TestStatus_WorkspaceErrors(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.start(t, "acme/tools")
	boom := errors.New("git status failed")
	h.ws.setStatusErr(boom)
	if _, err := h.svc.Status(ctx, "acme/tools", testBoard); !errors.Is(err, boom) {
		t.Errorf("status error = %v, want %v", err, boom)
	}
	// Publishing still works: a fresh-status failure falls back to empty git fields and warns.
	h.ws.mu.Lock()
	h.ws.status = sessionws.Status{Branch: "main"}
	h.ws.mu.Unlock()
	if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "nope"); !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("set model = %v, want ErrUnknownModel", err)
	}
	if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	if !strings.Contains(h.logs.String(), "session workspace status failed") {
		t.Errorf("missing status warning:\n%s", h.logs.String())
	}
}

func TestStatus_EntryWithNoWorkspace(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.models.values["fast"] = "prov/fast"
	st, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast")
	if err != nil {
		t.Fatal(err)
	}
	if st.Live || st.Model != "fast" || st.Project != "acme/tools" || st.Board != testBoard || st.Branch != "" || st.StartedAt != "" || st.LastActivity != "" || st.Files == nil {
		t.Errorf("idle status = %+v", st)
	}
	if h.workspaces.ensureCalls != 0 {
		t.Errorf("Ensure called %d times, want 0", h.workspaces.ensureCalls)
	}
}

func TestEndAll(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "acme/a", "acme/b", "acme/c")
	fsA := h.start(t, "acme/a")
	h.models.values["fast"] = "prov/fast"
	if _, err := h.svc.SetModel(ctx, "acme/b", testBoard, "fast"); err != nil {
		t.Fatal(err)
	}
	fsC := h.start(t, "acme/c")

	h.svc.EndAll()
	if got := fsA.snapshot().ends; got != 1 {
		t.Errorf("a ends = %d, want 1", got)
	}
	if got := fsC.snapshot().ends; got != 1 {
		t.Errorf("c ends = %d, want 1", got)
	}
	if health := h.svc.Health(); len(health) != 0 {
		t.Errorf("health after EndAll = %+v", health)
	}
	st, err := h.svc.Status(ctx, "acme/a", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	if st.Live || st.Busy || st.StartedAt != "" {
		t.Errorf("status after EndAll = %+v", st)
	}
	if !strings.Contains(h.logs.String(), "msg=\"session ended\"") ||
		!strings.Contains(h.logs.String(), "project=acme/a") {
		t.Errorf("missing ended log:\n%s", h.logs.String())
	}
	h.runner.shutdown()
	h.svc.wg.Wait()
}

type unservedProjects struct{}

func (unservedProjects) Served(context.Context, string) (sessionws.Spec, bool, error) {
	return sessionws.Spec{}, false, nil
}

type servedProjects struct{ spec sessionws.Spec }

func (p servedProjects) Served(context.Context, string) (sessionws.Spec, bool, error) {
	return p.spec, true, nil
}

type failingGit struct{}

func (failingGit) Clone(context.Context, string, string) (string, error) {
	return "", errors.New("clone refused")
}
func (failingGit) Status(context.Context, string) (sessionws.Status, error) {
	return sessionws.Status{}, nil
}
func (failingGit) Reset(context.Context, string, string) (string, error) {
	return "", nil
}

func TestManagerWorkspaces_UsesBoardClone(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	wsDir := filepath.Join(t.TempDir(), "workspaces")
	manager := sessionws.New(sessionws.Exec{}, servedProjects{spec: sessionws.Spec{Name: "acme/tools", Remote: bare}}, wsDir, nil)
	ws, err := ManagerWorkspaces(manager).Ensure(ctx, "acme/tools", "build")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(wsDir, "acme", "tools", "session", "build")
	if ws.Dir() != want {
		t.Errorf("dir = %q, want %q", ws.Dir(), want)
	}
	if _, err := os.Stat(filepath.Join(want, ".git")); err != nil {
		t.Errorf("board clone missing .git: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wsDir, "acme", "tools", "session", ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("legacy project clone was created: %v", err)
	}
}

func TestSend_EnsureFailureDoesNotCreateWorkspace(t *testing.T) {
	ctx := context.Background()
	wsDir := filepath.Join(t.TempDir(), "workspaces")
	runsDir := t.TempDir()
	runnerStub := &fakeRunner{}
	manager := sessionws.New(failingGit{}, servedProjects{spec: sessionws.Spec{Name: "acme/tools", Remote: "remote"}}, wsDir, nil)
	svc := New(Config{
		Projects:   newFakeProjects("acme/tools"),
		Workspaces: ManagerWorkspaces(manager),
		Runner:     runnerStub,
		Models:     newFakeModels(),
		RunsDir:    runsDir,
	})
	if err := svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err == nil || err.Error() != "clone refused" {
		t.Fatalf("err = %v, want clone refused", err)
	}
	if runnerStub.count() != 0 {
		t.Errorf("runner sessions = %d, want 0", runnerStub.count())
	}
	if _, err := os.Stat(filepath.Join(wsDir, "acme", "tools", "session", "build")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed ensure left a workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(runsDir, "acme", "tools", "boards", "build", "session")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed ensure created the session run dir: %v", err)
	}
}

func TestSend_HealsEmptyBoardWorkspaceBeforeRunner(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	wsDir := filepath.Join(t.TempDir(), "workspaces")
	boardDir := filepath.Join(wsDir, "acme", "tools", "session", testBoard)
	if err := os.MkdirAll(boardDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runnerStub := &fakeRunner{}
	manager := sessionws.New(sessionws.Exec{}, servedProjects{spec: sessionws.Spec{Name: "acme/tools", Remote: bare}}, wsDir, nil)
	svc := New(Config{
		Projects:   newFakeProjects("acme/tools"),
		Workspaces: ManagerWorkspaces(manager),
		Runner:     runnerStub,
		Models:     newFakeModels(),
		RunsDir:    t.TempDir(),
	})
	t.Cleanup(func() {
		runnerStub.shutdown()
		svc.wg.Wait()
	})
	if err := svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	fs := runnerStub.last()
	if fs == nil {
		t.Fatal("no runner session")
	}
	if fs.spec.Dir != boardDir {
		t.Errorf("spec.Dir = %q, want %q", fs.spec.Dir, boardDir)
	}
	if _, err := os.Stat(filepath.Join(boardDir, ".git")); err != nil {
		t.Errorf("board clone missing .git: %v", err)
	}
	if _, err := os.Stat(filepath.Join(boardDir, ".ai-harness", "harness.yaml")); err != nil {
		t.Errorf("board clone missing .ai-harness/harness.yaml: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wsDir, "acme", "tools", "session", ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("legacy project clone was created: %v", err)
	}
}

func TestSeamAdapters(t *testing.T) {
	ctx := context.Background()
	manager := sessionws.New(nil, unservedProjects{}, t.TempDir(), nil)
	if _, err := ManagerWorkspaces(manager).Ensure(ctx, "acme/tools", testBoard); !errors.Is(err, sessionws.ErrNotServed) {
		t.Errorf("ManagerWorkspaces.Ensure = %v, want ErrNotServed", err)
	}
	hub := runner.New("/no/such/harness-runner", nil)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := runner.SessionSpec{
		Project: "acme/tools",
		Dir:     dir,
		Events:  filepath.Join(t.TempDir(), "events.jsonl"),
	}
	if _, err := HubRunner(hub).Session(ctx, spec); err == nil || !strings.Contains(err.Error(), "runner did not start") {
		t.Errorf("HubRunner.Session = %v, want runner did not start", err)
	}
}
