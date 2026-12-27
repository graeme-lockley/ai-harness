package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/runner"
)

func textEntry(at, text string) api.TranscriptEntry {
	return api.TranscriptEntry{At: at, Kind: api.TranscriptEntryKindText, Text: text}
}

func TestReplayBounds(t *testing.T) {
	r := replay{}
	for i := 0; i < ReplayEntries+1; i++ {
		r.add(textEntry("2026-12-23T13:50:56Z", string(rune('a'+i%26))), 1)
	}
	if len(r.entries) != ReplayEntries || !r.truncated || r.bytes != ReplayEntries {
		t.Fatalf("entry bound: len=%d bytes=%d truncated=%v", len(r.entries), r.bytes, r.truncated)
	}
	if r.entries[0].Text != "b" {
		t.Errorf("first kept entry = %q, want b", r.entries[0].Text)
	}
	snap := r.snapshot()
	snap[0].Text = "changed"
	if r.entries[0].Text == "changed" {
		t.Error("snapshot shares backing array with replay")
	}

	big := replay{}
	big.add(textEntry("2026-12-23T13:50:56Z", "huge"), ReplayBytes+1)
	if len(big.entries) != 0 || big.bytes != 0 || !big.truncated {
		t.Errorf("oversize entry kept: len=%d bytes=%d truncated=%v", len(big.entries), big.bytes, big.truncated)
	}
	big.add(textEntry("2026-12-23T13:50:56Z", "one"), 400_000)
	big.add(textEntry("2026-12-23T13:50:56Z", "two"), 400_000)
	big.add(textEntry("2026-12-23T13:50:56Z", "three"), 400_000)
	if len(big.entries) != 2 || big.entries[0].Text != "two" || big.bytes != 800_000 {
		t.Errorf("byte bound: %+v bytes=%d", big.entries, big.bytes)
	}
}

func TestParseTranscriptEntry(t *testing.T) {
	if _, err := parseTranscriptEntry([]byte(`{`)); err == nil {
		t.Error("bad JSON accepted")
	}
	if _, err := parseTranscriptEntry([]byte(`{"kind":"text"}`)); err == nil {
		t.Error("entry without at accepted")
	}
	if _, err := parseTranscriptEntry([]byte(`{"at":"x"}`)); err == nil {
		t.Error("entry with invalid kind accepted")
	}
	e, err := parseTranscriptEntry([]byte(`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"hi"}`))
	if err != nil || e.Text != "hi" {
		t.Errorf("valid entry = %+v, %v", e, err)
	}
}

func TestWatch_NeverUsedAndSlowSubscriber(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	snap, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status.Project != "acme/tools" || snap.Status.Board != testBoard || snap.Status.Live || snap.Status.Model != "fast" ||
		len(snap.Entries) != 0 || snap.Truncated {
		t.Errorf("never-used snapshot = %+v", snap)
	}
	if h.workspaces.ensureCalls != 0 {
		t.Error("Watch cloned never-used workspace")
	}
	if err := h.svc.Send(ctx, "acme/tools", testBoard, MessageRequest{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	st := receiveStatus(t, updates)
	if !st.Live || !st.Busy {
		t.Errorf("start status = %+v", st)
	}
	unwatch()
	unwatch() // second call is a no-op

	// Two subscribers share one project map; the slow one is dropped after 16 queued updates.
	_, ch1, un1, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	_, ch2, un2, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	defer un2()
	stPtr := api.ProjectSessionStatus{Project: "acme/tools", Board: testBoard}
	for i := 0; i < SubscriberQueue+1; i++ {
		h.svc.publish(Key{Project: "acme/tools", Board: testBoard}, Update{Status: &stPtr})
	}
	for i := 0; i < SubscriberQueue; i++ {
		for _, ch := range []<-chan Update{ch1, ch2} {
			select {
			case <-ch:
			case <-time.After(time.Second):
				t.Fatalf("ch%d update %d missing", i, i)
			}
		}
	}
	for _, ch := range []<-chan Update{ch1, ch2} {
		select {
		case _, ok := <-ch:
			if ok {
				t.Error("slow subscriber still open after queue overflow")
			}
		default:
			t.Error("slow subscriber channel should be closed")
		}
	}
	un1() // already removed by overflow
	un2() // drop the other; defer no-op
	// Publishing without subscribers exercises empty-map cleanup.
	h.svc.publish(Key{Project: "acme/tools", Board: testBoard}, Update{Status: &stPtr})
}

func TestWatch_ExistingTranscriptReplayAndErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("replay and truncated flag", func(t *testing.T) {
		h := newHarness(t)
		h.models.values["fast"] = "prov/fast"
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "fast"); err != nil {
			t.Fatal(err)
		}
		path := h.transcriptPath("acme/tools", testBoard)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		data := "\n" +
			`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"one"}` + "\n" +
			`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"two"}`
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		snap, _, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		if len(snap.Entries) != 2 || snap.Entries[0].Text != "one" || snap.Entries[1].Text != "two" || snap.Truncated {
			t.Errorf("snapshot = %+v", snap)
		}
		if snap.Status.Model != "fast" || snap.Status.Board != testBoard || snap.Status.Live {
			t.Errorf("snapshot status = %+v", snap.Status)
		}
		snap2, _, unwatch2, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch2()
		if len(snap2.Entries) != 2 {
			t.Errorf("second snapshot entries = %d, want 2", len(snap2.Entries))
		}
	})
	t.Run("truncated snapshot", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "reasoning"); err != nil {
			t.Fatal(err)
		}
		path := h.transcriptPath("acme/tools", testBoard)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for i := 0; i < ReplayEntries+3; i++ {
			b.WriteString(`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"x"}` + "\n")
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		snap, _, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		if len(snap.Entries) != ReplayEntries || !snap.Truncated {
			t.Errorf("truncated snapshot len=%d truncated=%v", len(snap.Entries), snap.Truncated)
		}
	})
	t.Run("missing transcript", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "reasoning"); err != nil {
			t.Fatal(err)
		}
		snap, _, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		if len(snap.Entries) != 0 || snap.Truncated {
			t.Errorf("snapshot = %+v", snap)
		}
	})
	t.Run("transcript error removes subscriber", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "reasoning"); err != nil {
			t.Fatal(err)
		}
		path := h.transcriptPath("acme/tools", testBoard)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := h.svc.Watch(ctx, "acme/tools", testBoard); err == nil {
			t.Error("Watch with unreadable transcript succeeded")
		}
		if h.svc.subs[Key{Project: "acme/tools", Board: testBoard}] != nil {
			t.Error("failed Watch leaked a subscriber")
		}
	})
	t.Run("invalid transcript", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.svc.SetModel(ctx, "acme/tools", testBoard, "reasoning"); err != nil {
			t.Fatal(err)
		}
		path := h.transcriptPath("acme/tools", testBoard)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := h.svc.Watch(ctx, "acme/tools", testBoard); err == nil {
			t.Error("Watch with invalid transcript succeeded")
		}
		if h.svc.subs[Key{Project: "acme/tools", Board: testBoard}] != nil {
			t.Error("failed Watch leaked a subscriber")
		}
	})
	t.Run("status error removes subscriber", func(t *testing.T) {
		h := newHarness(t)
		h.start(t, "acme/tools")
		boom := errors.New("status failed")
		h.ws.setStatusErr(boom)
		if _, _, _, err := h.svc.Watch(ctx, "acme/tools", testBoard); !errors.Is(err, boom) {
			t.Errorf("Watch status error = %v, want %v", err, boom)
		}
		if h.svc.subs[Key{Project: "acme/tools", Board: testBoard}] != nil {
			t.Error("failed Watch leaked a subscriber")
		}
	})
}

func TestWatch_TailFollowsTranscript(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	fs := h.start(t, "acme/tools")
	_, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
	if err != nil {
		t.Fatal(err)
	}
	defer unwatch()
	path := h.transcriptPath("acme/tools", testBoard)
	write := func(s string) {
		t.Helper()
		if _, err := fs.spec.Transcript.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"one"}` + "\n")
	write("\n")
	write(`{` + "\n")
	write(`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"two"}` + "\n")
	write(`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"partial"}`)
	fs.emit(runner.SessionEventPiStderr, "")
	u1 := receiveUpdate(t, updates)
	u2 := receiveUpdate(t, updates)
	if u1.Entry == nil || u1.Entry.Text != "one" || u2.Entry == nil || u2.Entry.Text != "two" {
		t.Fatalf("published = %+v, %+v", u1.Entry, u2.Entry)
	}
	waitFor(t, "follow warning", func() bool {
		return strings.Contains(h.logs.String(), "session transcript follow failed")
	})

	// The partial line is not consumed until its newline arrives.
	write("\n")
	fs.emit(runner.SessionEventPiStderr, "")
	u3 := receiveUpdate(t, updates)
	if u3.Entry == nil || u3.Entry.Text != "partial" {
		t.Errorf("partial entry = %+v", u3.Entry)
	}

	// A smaller file resets the offset to the start.
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	write(`{"at":"2026-12-23T13:50:56Z","kind":"text","text":"after-truncate"}` + "\n")
	fs.emit(runner.SessionEventPiStderr, "")
	u4 := receiveUpdate(t, updates)
	if u4.Entry == nil || u4.Entry.Text != "after-truncate" {
		t.Errorf("after truncate entry = %+v", u4.Entry)
	}

	// No new bytes yields no update; a later status event still flows.
	fs.emit(runner.SessionEventPiStderr, "")
	fs.emit(runner.SessionEventPiEvent, `{"type":"tool_execution_end"}`)
	sentinel := receiveUpdate(t, updates)
	if sentinel.Status == nil {
		t.Errorf("sentinel update = %+v, want status", sentinel)
	}
}

func TestWatch_TailReadErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("not exist is silent", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		_, updates, unwatch, err := h.svc.Watch(ctx, "acme/tools", testBoard)
		if err != nil {
			t.Fatal(err)
		}
		defer unwatch()
		if err := os.Remove(h.transcriptPath("acme/tools", testBoard)); err != nil {
			t.Fatal(err)
		}
		fs.emit(runner.SessionEventPiEvent, `{"type":"tool_execution_end"}`)
		st := receiveStatus(t, updates)
		if !st.Live {
			t.Errorf("status = %+v", st)
		}
		if strings.Contains(h.logs.String(), "session transcript follow failed") {
			t.Errorf("missing transcript should not warn:\n%s", h.logs.String())
		}
	})
	t.Run("read error warns", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		boom := errors.New("read failed")
		restore := readFile
		readFile = func(string) ([]byte, error) { return nil, boom }
		t.Cleanup(func() { readFile = restore })
		fs.emit(runner.SessionEventPiStderr, "")
		waitFor(t, "tail warning", func() bool {
			return strings.Contains(h.logs.String(), "session transcript follow failed")
		})
	})
}

func TestWatch_EventStreamEnds(t *testing.T) {
	ctx := context.Background()
	t.Run("events channel closed", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		fs.closeEvents()
		// Let the watcher observe the closed events channel before done closes.
		time.Sleep(20 * time.Millisecond)
		fs.finish()
		h.svc.wg.Wait()
		if st, err := h.svc.Status(ctx, "acme/tools", testBoard); err != nil || st.Live {
			t.Errorf("status after channel close = %+v, %v", st, err)
		}
	})
	t.Run("exited event", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		fs.emit(runner.SessionEventExited, "")
		waitFor(t, "exited status", func() bool {
			st, err := h.svc.Status(ctx, "acme/tools", testBoard)
			return err == nil && !st.Live
		})
		if !strings.Contains(h.logs.String(), "msg=\"session ended\"") {
			t.Errorf("missing ended log:\n%s", h.logs.String())
		}
		fs.finish()
		h.svc.wg.Wait()
	})
	t.Run("runner disconnected", func(t *testing.T) {
		h := newHarness(t)
		fs := h.start(t, "acme/tools")
		fs.finish()
		h.svc.wg.Wait()
		st, err := h.svc.Status(ctx, "acme/tools", testBoard)
		if err != nil || st.Live || st.Busy {
			t.Errorf("status after disconnect = %+v, %v", st, err)
		}
		if !strings.Contains(h.logs.String(), "msg=\"session ended\"") {
			t.Errorf("missing ended log:\n%s", h.logs.String())
		}
	})
	t.Run("stale live event ignored and no-live context", func(t *testing.T) {
		h := newHarness(t)
		e := &entry{project: "acme/tools"}
		old := &liveSession{sess: newFakeSession()}
		h.svc.handleEvent(e, old, runner.SessionEvent{Kind: runner.SessionEventPiStderr})
		if e.contextLocked() != nil {
			t.Error("contextLocked without live should be nil")
		}
	})
}
