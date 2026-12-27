package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
)

func multiBoardHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	p := h.projects.projects["acme/tools"]
	p.Boards = []string{"build", "ideation"}
	h.projects.projects["acme/tools"] = p
	return h
}

func TestSession_BoardKeysAreIndependent(t *testing.T) {
	ctx := context.Background()
	h := multiBoardHarness(t)
	if err := h.svc.Send(ctx, "acme/tools", "build", MessageRequest{Text: "build hi"}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Send(ctx, "acme/tools", "ideation", MessageRequest{Text: "ideation hi"}); err != nil {
		t.Fatal(err)
	}
	if h.runner.count() != 2 {
		t.Fatalf("runner sessions = %d, want 2", h.runner.count())
	}
	h.runner.mu.Lock()
	build, ideation := h.runner.sessions[0], h.runner.sessions[1]
	h.runner.mu.Unlock()
	if build.spec.Board != "build" || ideation.spec.Board != "ideation" {
		t.Fatalf("spec boards = %q, %q", build.spec.Board, ideation.spec.Board)
	}
	if !slices.Contains(build.spec.Env, "HARNESS_BOARD=build") || !slices.Contains(ideation.spec.Env, "HARNESS_BOARD=ideation") {
		t.Fatalf("env = %q, %q", build.spec.Env, ideation.spec.Env)
	}
	if got := build.snapshot().prompts; len(got) != 1 || got[0].Text != "build hi" {
		t.Errorf("build prompts = %+v", got)
	}
	if got := ideation.snapshot().prompts; len(got) != 1 || got[0].Text != "ideation hi" {
		t.Errorf("ideation prompts = %+v", got)
	}
	for _, board := range []string{"build", "ideation"} {
		st, err := h.svc.Status(ctx, "acme/tools", board)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Live || !st.Busy {
			t.Errorf("%s status = %+v, want live busy", board, st)
		}
	}
	if h.workspaces.ensureCalls != 2 || !slices.Equal(h.workspaces.ensured, []string{"acme/tools/build", "acme/tools/ideation"}) {
		t.Errorf("ensured = %v", h.workspaces.ensured)
	}
	if err := h.svc.Abort(ctx, "acme/tools", "build"); err != nil {
		t.Fatal(err)
	}
	if build.snapshot().aborts != 1 || ideation.snapshot().aborts != 0 {
		t.Errorf("aborts after build abort = %d, %d; want 1, 0", build.snapshot().aborts, ideation.snapshot().aborts)
	}
	if err := h.svc.Reset(ctx, "acme/tools", "build", ""); err != nil {
		t.Fatal(err)
	}
	if build.snapshot().aborts != 2 || ideation.snapshot().aborts != 0 {
		t.Errorf("aborts after build reset = %d, %d; want 2, 0", build.snapshot().aborts, ideation.snapshot().aborts)
	}
	h.svc.mu.Lock()
	entries := len(h.svc.entries)
	_, buildOK := h.svc.entries[Key{Project: "acme/tools", Board: "build"}]
	_, ideationOK := h.svc.entries[Key{Project: "acme/tools", Board: "ideation"}]
	h.svc.mu.Unlock()
	if entries != 2 || !buildOK || !ideationOK {
		t.Errorf("entries = %d, keys build=%v ideation=%v", entries, buildOK, ideationOK)
	}
}

func TestSession_SameBoardSharesOneSession(t *testing.T) {
	ctx := context.Background()
	h := multiBoardHarness(t)
	fs := h.start(t, "acme/tools")
	if err := h.svc.Send(ctx, "acme/tools", "build", MessageRequest{Text: "second"}); err != nil {
		t.Fatal(err)
	}
	if h.runner.count() != 1 {
		t.Fatalf("runner sessions = %d, want 1", h.runner.count())
	}
	snap := fs.snapshot()
	if len(snap.prompts) != 2 || snap.prompts[1].Mode != ModeSteer {
		t.Errorf("prompts = %+v", snap.prompts)
	}
	if h.workspaces.ensureCalls != 1 {
		t.Errorf("ensure calls = %d, want 1", h.workspaces.ensureCalls)
	}
	_, _, unwatch1, err := h.svc.Watch(ctx, "acme/tools", "build")
	if err != nil {
		t.Fatal(err)
	}
	defer unwatch1()
	_, _, unwatch2, err := h.svc.Watch(ctx, "acme/tools", "build")
	if err != nil {
		t.Fatal(err)
	}
	defer unwatch2()
	key := Key{Project: "acme/tools", Board: "build"}
	h.svc.mu.Lock()
	subs := len(h.svc.subs[key])
	h.svc.mu.Unlock()
	if subs != 2 {
		t.Errorf("build subscribers = %d, want 2", subs)
	}
}

func TestSession_LookupRejectsUnknownOrRemovedBoard(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	calls := map[string]func() error{
		"Status":   func() error { _, err := h.svc.Status(ctx, "acme/tools", "ideation"); return err },
		"Send":     func() error { return h.svc.Send(ctx, "acme/tools", "ideation", MessageRequest{Text: "hi"}) },
		"Abort":    func() error { return h.svc.Abort(ctx, "acme/tools", "ideation") },
		"New":      func() error { return h.svc.New(ctx, "acme/tools", "ideation") },
		"Reset":    func() error { return h.svc.Reset(ctx, "acme/tools", "ideation", "") },
		"SetModel": func() error { _, err := h.svc.SetModel(ctx, "acme/tools", "ideation", "fast"); return err },
		"Compact":  func() error { return h.svc.Compact(ctx, "acme/tools", "ideation") },
		"Watch":    func() error { _, _, _, err := h.svc.Watch(ctx, "acme/tools", "ideation"); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrUnknownBoard) {
			t.Errorf("%s unknown board = %v, want ErrUnknownBoard", name, err)
		}
	}
	if h.runner.count() != 0 || h.workspaces.ensureCalls != 0 {
		t.Error("unknown board started a runner or ensured a workspace")
	}
	// A removed project is rejected before the board is considered.
	h.projects.projects["acme/tools"] = project.Project{ID: "x", Name: "acme/tools", Boards: []string{"build"}, State: project.StateError}
	if _, err := h.svc.Status(ctx, "acme/tools", "ideation"); !errors.Is(err, ErrProjectRemoved) {
		t.Errorf("removed project unknown board = %v, want ErrProjectRemoved", err)
	}
}

func TestSession_BoardPathRejectsUnsafeSegment(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	p := h.projects.projects["acme/tools"]
	p.Boards = []string{"", ".", "..", "a/b", `a\b`, "clean"}
	h.projects.projects["acme/tools"] = p
	for _, board := range []string{"", ".", "..", "a/b", `a\b`} {
		if err := h.svc.Send(ctx, "acme/tools", board, MessageRequest{Text: "hi"}); !errors.Is(err, ErrUnknownBoard) {
			t.Errorf("board %q error = %v, want ErrUnknownBoard", board, err)
		}
	}
	if h.runner.count() != 0 || h.workspaces.ensureCalls != 0 {
		t.Error("unsafe board started a runner or ensured a workspace")
	}
	if st, err := h.svc.Status(ctx, "acme/tools", "clean"); err != nil || st.Live {
		t.Errorf("clean board status = %+v, %v", st, err)
	}
}

func TestSession_BoardPathsKeepTranscriptAndPiSeparate(t *testing.T) {
	ctx := context.Background()
	h := multiBoardHarness(t)
	if err := h.svc.Send(ctx, "acme/tools", "build", MessageRequest{Text: "build-only"}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Send(ctx, "acme/tools", "ideation", MessageRequest{Text: "ideation-only"}); err != nil {
		t.Fatal(err)
	}
	h.runner.mu.Lock()
	build, ideation := h.runner.sessions[0], h.runner.sessions[1]
	h.runner.mu.Unlock()
	buildDir := h.sessionDir("acme/tools", "build")
	ideationDir := h.sessionDir("acme/tools", "ideation")
	if buildDir == ideationDir {
		t.Fatalf("board dirs collide: %q", buildDir)
	}
	buildTranscript, buildOK := build.spec.Transcript.(*os.File)
	ideationTranscript, ideationOK := ideation.spec.Transcript.(*os.File)
	if !buildOK || !ideationOK {
		t.Fatalf("transcripts are not files: %T, %T", build.spec.Transcript, ideation.spec.Transcript)
	}
	if build.spec.SessionDir != filepath.Join(buildDir, "pi") || build.spec.Events != filepath.Join(buildDir, "session.events.jsonl") ||
		buildTranscript.Name() != filepath.Join(buildDir, "session.transcript.jsonl") {
		t.Errorf("build spec paths = %+v", build.spec)
	}
	if ideation.spec.SessionDir != filepath.Join(ideationDir, "pi") || ideation.spec.Events != filepath.Join(ideationDir, "session.events.jsonl") ||
		ideationTranscript.Name() != filepath.Join(ideationDir, "session.transcript.jsonl") {
		t.Errorf("ideation spec paths = %+v", ideation.spec)
	}
	b, err := os.ReadFile(h.transcriptPath("acme/tools", "build"))
	if err != nil || !strings.Contains(string(b), "build-only") || strings.Contains(string(b), "ideation-only") {
		t.Errorf("build transcript = %q, %v", b, err)
	}
	i, err := os.ReadFile(h.transcriptPath("acme/tools", "ideation"))
	if err != nil || !strings.Contains(string(i), "ideation-only") || strings.Contains(string(i), "build-only") {
		t.Errorf("ideation transcript = %q, %v", i, err)
	}
	legacy := filepath.Join(h.runsDir, "acme", "tools", "session", "session.transcript.jsonl")
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy transcript stat = %v, want not exist", err)
	}
}

func TestSession_NewClearsOnlyItsBoardState(t *testing.T) {
	ctx := context.Background()
	h := multiBoardHarness(t)
	buildDir := h.sessionDir("acme/tools", "build")
	ideationDir := h.sessionDir("acme/tools", "ideation")
	for _, dir := range []string{buildDir, ideationDir} {
		if err := os.MkdirAll(filepath.Join(dir, "pi"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pi", "conversation.jsonl"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "session.transcript.jsonl"), []byte("{\"at\":\"2026-12-23T13:50:56Z\",\"kind\":\"text\",\"text\":\"old\"}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.svc.New(ctx, "acme/tools", "build"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(buildDir, "pi")); !os.IsNotExist(err) {
		t.Errorf("build pi stat = %v, want removed", err)
	}
	if b, err := os.ReadFile(h.transcriptPath("acme/tools", "build")); err != nil || len(b) != 0 {
		t.Errorf("build transcript = %q, %v; want empty", b, err)
	}
	if _, err := os.Stat(filepath.Join(ideationDir, "pi", "conversation.jsonl")); err != nil {
		t.Errorf("ideation pi removed: %v", err)
	}
	if b, err := os.ReadFile(h.transcriptPath("acme/tools", "ideation")); err != nil || !strings.Contains(string(b), "old") {
		t.Errorf("ideation transcript = %q, %v; want untouched", b, err)
	}

	// With both sessions live, New only asks the addressed board's session to reset.
	for _, board := range []string{"build", "ideation"} {
		if err := h.svc.Send(ctx, "acme/tools", board, MessageRequest{Text: board + " live"}); err != nil {
			t.Fatal(err)
		}
	}
	h.runner.mu.Lock()
	buildLive, ideationLive := h.runner.sessions[0], h.runner.sessions[1]
	h.runner.mu.Unlock()
	if err := h.svc.New(ctx, "acme/tools", "build"); err != nil {
		t.Fatal(err)
	}
	newSessions := func(fs *fakeSession) int {
		n := 0
		for _, c := range fs.snapshot().commands {
			if c.Name == "new_session" {
				n++
			}
		}
		return n
	}
	if got := newSessions(buildLive); got != 1 {
		t.Errorf("build new_session commands = %d, want 1", got)
	}
	if got := newSessions(ideationLive); got != 0 {
		t.Errorf("ideation new_session commands = %d, want 0", got)
	}
	if b, err := os.ReadFile(h.transcriptPath("acme/tools", "build")); err != nil || len(b) != 0 {
		t.Errorf("live build transcript = %q, %v; want empty", b, err)
	}
	if b, err := os.ReadFile(h.transcriptPath("acme/tools", "ideation")); err != nil || !strings.Contains(string(b), "ideation live") {
		t.Errorf("live ideation transcript = %q, %v; want intact", b, err)
	}
}

func TestSession_PerBoardPromptFallsBackToShared(t *testing.T) {
	dir := t.TempDir()
	prompts := filepath.Join(dir, ".ai-harness", "prompts")
	if err := os.MkdirAll(filepath.Join(prompts, "session"), 0o755); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(prompts, "session.md")
	buildPrompt := filepath.Join(prompts, "session", "build.md")
	ideationPrompt := filepath.Join(prompts, "session", "ideation.md")

	if got := appendPrompt(dir, "build"); got != "" {
		t.Errorf("no prompts = %q, want empty", got)
	}
	if err := os.WriteFile(shared, []byte("shared"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := appendPrompt(dir, "build"); got != shared {
		t.Errorf("shared fallback = %q, want %q", got, shared)
	}
	if err := os.Mkdir(buildPrompt, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := appendPrompt(dir, "build"); got != shared {
		t.Errorf("directory board prompt = %q, want shared %q", got, shared)
	}
	if err := os.Remove(buildPrompt); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(buildPrompt, []byte("build"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := appendPrompt(dir, "build"); got != buildPrompt {
		t.Errorf("board prompt = %q, want %q", got, buildPrompt)
	}
	if err := os.Remove(shared); err != nil {
		t.Fatal(err)
	}
	if got := appendPrompt(dir, "ideation"); got != "" {
		t.Errorf("missing board prompt without shared = %q, want empty (never another board)", got)
	}
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ideationPrompt, []byte("ideation"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := appendPrompt(dir, "ideation"); got != ideationPrompt {
		t.Errorf("board prompt with directory shared = %q, want %q", got, ideationPrompt)
	}

	ctx := context.Background()
	h := multiBoardHarness(t)
	h.ws.dir = dir
	if err := h.svc.Send(ctx, "acme/tools", "build", MessageRequest{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Send(ctx, "acme/tools", "ideation", MessageRequest{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	h.runner.mu.Lock()
	buildSpec, ideationSpec := h.runner.sessions[0].spec, h.runner.sessions[1].spec
	h.runner.mu.Unlock()
	if buildSpec.AppendPrompt != buildPrompt || ideationSpec.AppendPrompt != ideationPrompt {
		t.Errorf("spec prompts = %q, %q", buildSpec.AppendPrompt, ideationSpec.AppendPrompt)
	}
}

func TestSession_EnvIncludesBoard(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	got := sessionEnv("acme/tools", "build", "/opt/bin")
	want := []string{
		"HARNESS_PROJECT=acme/tools",
		"HARNESS_BOARD=build",
		"PATH=/opt/bin" + string(os.PathListSeparator) + "/usr/bin",
	}
	if !slices.Equal(got, want) {
		t.Errorf("env = %q, want %q", got, want)
	}
	if got := sessionEnv("acme/tools", "ideation", ""); !slices.Equal(got, []string{"HARNESS_PROJECT=acme/tools", "HARNESS_BOARD=ideation"}) {
		t.Errorf("env without cli dir = %q", got)
	}
}

func TestSession_BoardLogsCarryBoard(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	var timers idleTimerRegistry
	restoreAfter := afterFunc
	afterFunc = func(d time.Duration, f func()) timer { return timers.add(d, f) }
	t.Cleanup(func() { afterFunc = restoreAfter })
	fs := h.start(t, "acme/tools")
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	h.ws.setStatusErr(errors.New("status boom"))
	if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Reset(ctx, "acme/tools", testBoard, ""); err != nil {
		t.Fatal(err)
	}
	h.ws.setStatusErr(nil)
	if _, err := fs.spec.Transcript.Write([]byte("{\n")); err != nil {
		t.Fatal(err)
	}
	fs.emit(runner.SessionEventPiStderr, "")
	waitFor(t, "follow warning", func() bool {
		return strings.Contains(h.logs.String(), "session transcript follow failed")
	})
	timers.timer(timers.count() - 1).fire()
	if st, err := h.svc.Status(ctx, "acme/tools", testBoard); err != nil || st.Live {
		t.Fatalf("status after idle = %+v, %v", st, err)
	}
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "restart"}); err != nil {
		t.Fatal(err)
	}
	h.svc.EndAll()
	wantMsgs := []string{
		"session started", "session message", "session workspace status failed", "session reset",
		"session transcript follow failed", "session idle", "session ended",
	}
	logs := h.logs.String()
	for _, msg := range wantMsgs {
		found := false
		for _, line := range strings.Split(logs, "\n") {
			if !strings.Contains(line, "msg="+`"`+msg+`"`) {
				continue
			}
			found = true
			if !strings.Contains(line, "board="+testBoard) {
				t.Errorf("log %q missing board=%s: %s", msg, testBoard, line)
			}
		}
		if !found {
			t.Errorf("missing log message %q:\n%s", msg, logs)
		}
	}
}

func TestSession_HealthReportsBoardAndSortsByProjectThenBoard(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "acme/tools", "acme/other")
	for _, name := range []string{"acme/tools", "acme/other"} {
		p := h.projects.projects[name]
		p.Boards = []string{"zeta", "alpha"}
		h.projects.projects[name] = p
	}
	for _, tc := range []struct{ project, board string }{
		{"acme/tools", "zeta"},
		{"acme/tools", "alpha"},
		{"acme/other", "zeta"},
	} {
		if err := h.svc.Send(ctx, tc.project, tc.board, MessageRequest{Text: "hi"}); err != nil {
			t.Fatal(err)
		}
	}
	health := h.svc.Health()
	want := []struct{ project, board string }{
		{"acme/other", "zeta"},
		{"acme/tools", "alpha"},
		{"acme/tools", "zeta"},
	}
	if len(health) != len(want) {
		t.Fatalf("health = %+v, want %d entries", health, len(want))
	}
	for i, w := range want {
		if health[i].Project != w.project || health[i].Board != w.board || health[i].Model != "fast" {
			t.Errorf("health[%d] = %+v, want %s/%s model fast", i, health[i], w.project, w.board)
		}
	}
}
