package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReconcile_StopsRemovedBoardRetainingFiles(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	var timers idleTimerRegistry
	restoreAfter := afterFunc
	afterFunc = func(d time.Duration, f func()) timer { return timers.add(d, f) }
	t.Cleanup(func() { afterFunc = restoreAfter })

	fs := h.start(t, "acme/tools")
	dir := h.sessionDir("acme/tools", testBoard)
	if err := os.MkdirAll(filepath.Join(dir, "pi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pi", "conversation.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "session.events.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "session.log"), []byte("log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	key := Key{Project: "acme/tools", Board: testBoard}
	if timers.count() != 1 || timers.timer(0).isStopped() {
		t.Fatalf("timer before reconcile: count=%d", timers.count())
	}
	h.svc.Reconcile(ctx, "id-acme/tools", nil)

	if h.svc.existingEntry(key) != nil {
		t.Error("removed entry still in service")
	}
	if fs.snapshot().ends != 1 {
		t.Errorf("End calls = %d, want 1", fs.snapshot().ends)
	}
	if !timers.timer(0).isStopped() {
		t.Error("idle timer still active after reconcile")
	}
	for _, path := range []string{
		filepath.Join(dir, "session.transcript.jsonl"),
		filepath.Join(dir, "session.log"),
		filepath.Join(dir, "session.events.jsonl"),
		filepath.Join(dir, "pi", "conversation.jsonl"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("retained file %s: %v", path, err)
		}
	}
	if !strings.Contains(h.logs.String(), `msg="session ended"`) ||
		!strings.Contains(h.logs.String(), "project=acme/tools") ||
		!strings.Contains(h.logs.String(), "board="+testBoard) ||
		!strings.Contains(h.logs.String(), "model=prov/fast") {
		t.Errorf("missing ended log:\n%s", h.logs.String())
	}
	// Repeating the reconcile is a no-op.
	h.svc.Reconcile(ctx, "id-acme/tools", []string{"build"})
	if !strings.Contains(h.logs.String(), "board="+testBoard) {
		t.Errorf("logs missing board:\n%s", h.logs.String())
	}
}

func TestReconcile_RenameRetainsOldBoardFiles(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "old board message"}); err != nil {
		t.Fatal(err)
	}
	oldDir := h.sessionDir("acme/tools", testBoard)
	oldTranscript := h.transcriptPath("acme/tools", testBoard)
	p := h.projects.projects["acme/tools"]
	p.Boards = []string{"renamed"}
	h.projects.projects["acme/tools"] = p

	h.svc.Reconcile(ctx, p.ID, []string{"renamed"})
	if _, err := os.Stat(oldTranscript); err != nil {
		t.Fatalf("old transcript removed: %v", err)
	}
	if err := h.svc.Send(ctx, "acme/tools", "renamed", MessageRequest{Text: "new board message"}); err != nil {
		t.Fatal(err)
	}
	newDir := h.sessionDir("acme/tools", "renamed")
	if newDir == oldDir {
		t.Fatal("renamed board reused old board directory")
	}
	b, err := os.ReadFile(oldTranscript)
	if err != nil || !strings.Contains(string(b), "old board message") || strings.Contains(string(b), "new board message") {
		t.Errorf("old transcript = %q, %v", b, err)
	}
	b, err = os.ReadFile(h.transcriptPath("acme/tools", "renamed"))
	if err != nil || !strings.Contains(string(b), "new board message") {
		t.Errorf("renamed transcript = %q, %v", b, err)
	}
}

func TestReconcile_LeavesOtherBoardsAndProjects(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "acme/tools", "acme/other")
	tools := h.projects.projects["acme/tools"]
	tools.Boards = []string{"build", "ideation"}
	h.projects.projects["acme/tools"] = tools
	other := h.projects.projects["acme/other"]
	other.Boards = []string{"build"}
	h.projects.projects["acme/other"] = other

	if err := h.svc.Send(ctx, "acme/tools", "build", MessageRequest{Text: "tools build"}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Send(ctx, "acme/tools", "ideation", MessageRequest{Text: "tools ideation"}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Send(ctx, "acme/other", "build", MessageRequest{Text: "other build"}); err != nil {
		t.Fatal(err)
	}
	h.svc.Reconcile(ctx, tools.ID, []string{"ideation"})

	h.svc.mu.Lock()
	_, toolsBuild := h.svc.entries[Key{Project: "acme/tools", Board: "build"}]
	_, toolsIdeation := h.svc.entries[Key{Project: "acme/tools", Board: "ideation"}]
	_, otherBuild := h.svc.entries[Key{Project: "acme/other", Board: "build"}]
	count := len(h.svc.entries)
	h.svc.mu.Unlock()
	if toolsBuild || !toolsIdeation || !otherBuild || count != 2 {
		t.Fatalf("entries after reconcile = %d toolsBuild=%v toolsIdeation=%v otherBuild=%v", count, toolsBuild, toolsIdeation, otherBuild)
	}
	h.runner.mu.Lock()
	toolsBuildSession, toolsIdeationSession, otherBuildSession := h.runner.sessions[0], h.runner.sessions[1], h.runner.sessions[2]
	h.runner.mu.Unlock()
	if toolsBuildSession.snapshot().ends != 1 || toolsIdeationSession.snapshot().ends != 0 || otherBuildSession.snapshot().ends != 0 {
		t.Errorf("ends = %d, %d, %d; want 1, 0, 0",
			toolsBuildSession.snapshot().ends, toolsIdeationSession.snapshot().ends, otherBuildSession.snapshot().ends)
	}
	// An unknown project ID matches no entries.
	h.svc.Reconcile(ctx, "id-unknown", nil)
	h.svc.mu.Lock()
	count = len(h.svc.entries)
	h.svc.mu.Unlock()
	if count != 2 {
		t.Errorf("entries after unknown project reconcile = %d, want 2", count)
	}
}

func TestReconcile_ClosesSubscribersAndRejectsRaces(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	key := Key{Project: "acme/tools", Board: testBoard}
	fs := h.start(t, "acme/tools")
	h.svc.mu.Lock()
	e := h.svc.entries[key]
	h.svc.mu.Unlock()
	_, ch1, un1, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	_, ch2, un2, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	h.svc.Reconcile(ctx, "id-acme/tools", nil)
	for i, ch := range []<-chan Update{ch1, ch2} {
		select {
		case _, ok := <-ch:
			if ok {
				t.Errorf("channel %d delivered an update instead of closing", i)
			}
		default:
			t.Errorf("channel %d not closed", i)
		}
	}
	un1()
	un2()
	if h.svc.existingEntry(key) != nil {
		t.Error("entry survived reconcile")
	}
	if fs.snapshot().ends != 1 {
		t.Errorf("End calls = %d, want 1", fs.snapshot().ends)
	}

	// An operation that already resolved this entry sees the removed marker under entry.mu.
	h.svc.mu.Lock()
	h.svc.entries[key] = e
	h.svc.mu.Unlock()
	calls := map[string]func() error{
		"Status":   func() error { _, err := h.svc.Status(ctx, "acme/tools", testBoard); return err },
		"Send":     func() error { return h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}) },
		"Abort":    func() error { return h.svc.Abort(ctx, "acme/tools", testBoard) },
		"New":      func() error { return h.svc.New(ctx, "acme/tools", testBoard) },
		"Reset":    func() error { return h.svc.Reset(ctx, "acme/tools", testBoard, "") },
		"SetModel": func() error { _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); return err },
		"Compact":  func() error { return h.svc.Compact(ctx, "acme/tools", testBoard) },
		"Watch":    func() error { _, _, _, err := h.svc.Watch(ctx, "acme/tools", testBoard); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrUnknownBoard) {
			t.Errorf("%s on resolved removed entry = %v, want ErrUnknownBoard", name, err)
		}
	}
	if health := h.svc.Health(); len(health) != 0 {
		t.Errorf("health = %+v, want empty excluding removed entry", health)
	}
	h.svc.mu.Lock()
	delete(h.svc.entries, key)
	h.svc.mu.Unlock()

	// Once the registry no longer lists the board, fresh lookups reject it too.
	p := h.projects.projects["acme/tools"]
	p.Boards = []string{"ideation"}
	h.projects.projects["acme/tools"] = p
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrUnknownBoard) {
			t.Errorf("%s after board removal = %v, want ErrUnknownBoard", name, err)
		}
	}

	t.Run("trailing watch subscriber", func(t *testing.T) {
		h := newHarness(t)
		key := Key{Project: "acme/tools", Board: testBoard}
		if err := h.svc.New(ctx, "acme/tools", testBoard); err != nil {
			t.Fatal(err)
		}
		e := h.svc.existingEntry(key)
		e.mu.Lock()
		done := make(chan struct{})
		go func() {
			h.svc.Reconcile(ctx, "id-acme/tools", nil)
			close(done)
		}()
		waitFor(t, "entry removed from service", func() bool { return h.svc.existingEntry(key) == nil })
		h.svc.mu.Lock()
		sub := h.svc.addSubLocked(key)
		h.svc.mu.Unlock()
		e.mu.Unlock()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for reconcile")
		}
		select {
		case _, ok := <-sub.ch:
			if ok {
				t.Error("trailing subscriber delivered an update instead of closing")
			}
		default:
			t.Error("trailing subscriber not closed")
		}
		if h.svc.existingEntry(key) != nil {
			t.Error("entry survived reconcile")
		}
		h.svc.mu.Lock()
		subs := len(h.svc.subs)
		h.svc.mu.Unlock()
		if subs != 0 {
			t.Errorf("subscribers left after reconcile = %d", subs)
		}
		e.mu.Lock()
		removed := e.removed
		e.mu.Unlock()
		if !removed {
			t.Error("entry not marked removed")
		}
	})
}
