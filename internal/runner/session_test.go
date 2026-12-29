package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

func sessionSpec(t *testing.T, script string) SessionSpec {
	t.Helper()
	t.Setenv("FAKE_RUNNER", script)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	harness := filepath.Join(dir, ".harness")
	if err := os.MkdirAll(harness, 0o755); err != nil {
		t.Fatal(err)
	}
	logf, err := os.Create(filepath.Join(dir, "session.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logf.Close() })
	transcriptf, err := os.Create(filepath.Join(dir, "session.transcript.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { transcriptf.Close() })
	return SessionSpec{
		Project: "acme/tools", Board: "build", Dir: dir, Model: "litellm/deepseek-v4-flash",
		SessionDir:   filepath.Join(harness, "session", "pi"),
		AppendPrompt: filepath.Join(harness, "append.md"),
		Resume:       true,
		Log:          logf,
		Events:       filepath.Join(dir, "session.events.jsonl"),
		Transcript:   transcriptf,
		Env:          []string{"PROJECT_HOME=" + dir, "SYSTEM_HOME=" + filepath.Join(dir, "system")},
	}
}

func sessionLog(t *testing.T, s SessionSpec) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.Dir, "session.log"))
	return string(b)
}

func sessionTranscript(t *testing.T, s SessionSpec) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.Dir, "session.transcript.jsonl"))
	return string(b)
}

func waitSessionDone(t *testing.T, s *Session) {
	t.Helper()
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("session did not finish")
	}
}

func collectSessionEvents(s *Session) (<-chan []SessionEvent, func() []SessionEvent) {
	var mu sync.Mutex
	done := make(chan []SessionEvent, 1)
	go func() {
		var evs []SessionEvent
		for ev := range s.Events() {
			evs = append(evs, ev)
		}
		done <- evs
	}()
	return done, func() []SessionEvent {
		mu.Lock()
		defer mu.Unlock()
		select {
		case evs := <-done:
			return evs
		case <-time.After(3 * time.Second):
			return nil
		}
	}
}

func TestSession_Lifecycle(t *testing.T) {
	h, logs := newHub(t, fake)
	spec := sessionSpec(t, "sess-ok")
	s, err := h.Session(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	_, gotEvents := collectSessionEvents(s)
	if err := s.r.send("prompt", "probe", map[string]any{"text": "hi", "mode": "prompt"}); err != nil {
		t.Fatal(err)
	}
	s.End()
	waitSessionDone(t, s)
	s.End() // idempotent after the session ended
	evs := gotEvents()
	if len(evs) != 5 {
		t.Fatalf("events = %d: %+v", len(evs), evs)
	}
	if evs[0].Kind != SessionEventPiEvent || !strings.Contains(string(evs[0].Raw), "agent_start") {
		t.Errorf("first event = %+v", evs[0])
	}
	if evs[3].Kind != SessionEventPiStderr || evs[3].Line != "session ready" {
		t.Errorf("stderr event = %+v", evs[3])
	}
	if evs[4].Kind != SessionEventPiEvent || !strings.Contains(string(evs[4].Raw), "agent_settled") {
		t.Errorf("last event = %+v", evs[4])
	}
	events, _ := os.ReadFile(spec.Events)
	lines := strings.Split(strings.TrimSpace(string(events)), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], "agent_start") || !strings.Contains(lines[3], "agent_settled") {
		t.Errorf("events file =\n%s", events)
	}
	entries := decodeEntries(t, sessionTranscript(t, spec))
	want := []api.TranscriptEntry{
		{At: entries[0].At, Kind: api.TranscriptEntryKindText, Text: "Working on it."},
		{At: entries[1].At, Kind: api.TranscriptEntryKindStderr, Text: "session ready"},
		{At: entries[2].At, Kind: api.TranscriptEntryKindSettled},
	}
	if len(entries) != len(want) {
		t.Fatalf("transcript entries = %d, want %d:\n%s", len(entries), len(want), sessionTranscript(t, spec))
	}
	for i := range want {
		got, _ := json.Marshal(entries[i])
		w, _ := json.Marshal(want[i])
		if string(got) != string(w) {
			t.Errorf("entry %d = %s, want %s", i, got, w)
		}
	}
	log := sessionLog(t, spec)
	if !strings.Contains(log, "assistant: Working on it.\npi: session ready\npi: settled\n") {
		t.Errorf("log =\n%s", log)
	}
	started := logs.records(t, "session runner started")
	if len(started) != 1 || started[0]["project"] != "acme/tools" || started[0]["board"] != "build" || started[0]["model"] != "litellm/deepseek-v4-flash" ||
		started[0]["resume"] != true || started[0]["pid"] == nil {
		t.Errorf("started records = %v", started)
	}
	if strings.Contains(logs.String(), "HARNESS_RUNNER_TOKEN") || strings.Contains(logs.String(), spec.AppendPrompt) {
		t.Errorf("logs leak secrets or paths: %s", logs.String())
	}
	fin := logs.records(t, "session runner exited")
	if len(fin) != 1 || fin[0]["project"] != "acme/tools" || fin[0]["board"] != "build" || fin[0]["reason"] != "ended by server" || fin[0]["code"] != float64(0) {
		t.Errorf("finished records = %v", fin)
	}
}

func TestSession_PiExited(t *testing.T) {
	h, logs := newHub(t, fake)
	spec := sessionSpec(t, "sess-exited")
	s, err := h.Session(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	_, gotEvents := collectSessionEvents(s)
	waitSessionDone(t, s)
	evs := gotEvents()
	if len(evs) != 6 {
		t.Fatalf("events = %d: %+v", len(evs), evs)
	}
	last := evs[len(evs)-1]
	if last.Kind != SessionEventExited || last.Code != 7 || last.Signal != "SIGTERM" {
		t.Errorf("exited event = %+v", last)
	}
	fin := logs.records(t, "session runner exited")
	if len(fin) != 1 || fin[0]["reason"] != "pi exited" || fin[0]["code"] != float64(7) {
		t.Errorf("finished records = %v", fin)
	}
}

func TestSession_MessagePayload(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		h, _ := newHub(t, fake)
		spec := sessionSpec(t, "sess-ok")
		s, err := h.Session(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		s.End()
		waitSessionDone(t, s)
		msgs := sessionMessages(t, spec.Dir)
		if len(msgs) == 0 || msgs[0].Type != "session" {
			t.Fatalf("session messages = %+v", msgs)
		}
		var payload map[string]any
		if err := json.Unmarshal(msgs[0].Payload, &payload); err != nil {
			t.Fatalf("bad session payload %s: %v", msgs[0].Payload, err)
		}
		want := map[string]any{
			"cwd":           spec.Dir,
			"model":         "litellm/deepseek-v4-flash",
			"session_dir":   spec.SessionDir,
			"append_prompt": spec.AppendPrompt,
			"resume":        true,
		}
		if len(payload) != len(want) {
			t.Errorf("payload = %v, want %v", payload, want)
		}
		for k, v := range want {
			if payload[k] != v {
				t.Errorf("payload %s = %v, want %v", k, payload[k], v)
			}
		}
	})
	t.Run("minimal", func(t *testing.T) {
		h, logs := newHub(t, fake)
		spec := sessionSpec(t, "sess-ok")
		spec.Model = ""
		spec.AppendPrompt = ""
		spec.Resume = false
		s, err := h.Session(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		s.End()
		waitSessionDone(t, s)
		msgs := sessionMessages(t, spec.Dir)
		if len(msgs) == 0 || msgs[0].Type != "session" {
			t.Fatalf("session messages = %+v", msgs)
		}
		var payload map[string]any
		if err := json.Unmarshal(msgs[0].Payload, &payload); err != nil {
			t.Fatalf("bad session payload %s: %v", msgs[0].Payload, err)
		}
		want := map[string]any{
			"cwd":         spec.Dir,
			"session_dir": spec.SessionDir,
			"resume":      false,
		}
		if len(payload) != len(want) {
			t.Errorf("payload = %v, want %v", payload, want)
		}
		for k, v := range want {
			if payload[k] != v {
				t.Errorf("payload %s = %v, want %v", k, payload[k], v)
			}
		}
		started := logs.records(t, "session runner started")
		if len(started) != 1 || started[0]["resume"] != false || started[0]["model"] != "" {
			t.Errorf("started records = %v", started)
		}
	})
}

func TestSession_RunnerDisconnected(t *testing.T) {
	h, logs := newHub(t, fake)
	spec := sessionSpec(t, "sess-disconnect")
	s, err := h.Session(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	waitSessionDone(t, s)
	fin := logs.records(t, "session runner exited")
	if len(fin) != 1 || fin[0]["project"] != "acme/tools" || fin[0]["board"] != "build" || fin[0]["reason"] != "runner disconnected" || fin[0]["code"] != float64(1) {
		t.Errorf("finished records = %v", fin)
	}
}

func TestSession_Env(t *testing.T) {
	h, _ := newHub(t, fake)
	spec := sessionSpec(t, "sess-env")
	for _, k := range []string{"HARNESS_BOARD", "HARNESS_CARD", "HARNESS_FACTS", "HARNESS_REQUIREMENTS", "HARNESS_OUTPUT", "HARNESS_RUN_ID"} {
		t.Setenv(k, "leak")
	}
	t.Setenv("HARNESS_ADDR", "127.0.0.1:9999")
	s, err := h.Session(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	s.End()
	waitSessionDone(t, s)
	log := sessionLog(t, spec)
	for _, want := range []string{
		"env PROJECT_HOME=" + spec.Dir + " set=true",
		"env SYSTEM_HOME=" + filepath.Join(spec.Dir, "system") + " set=true",
		"env HARNESS_ADDR=127.0.0.1:9999 set=true",
		"env HARNESS_BOARD=build set=true",
		"env HARNESS_CARD= set=false",
		"env HARNESS_FACTS= set=false",
		"env HARNESS_REQUIREMENTS= set=false",
		"env HARNESS_OUTPUT= set=false",
		"env HARNESS_RUNNER_MODE=session set=true",
		"env HARNESS_RUN_ID= set=false",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

func TestSession_BoardEnvEmpty(t *testing.T) {
	h, _ := newHub(t, fake)
	spec := sessionSpec(t, "sess-env")
	spec.Board = ""
	t.Setenv("HARNESS_BOARD", "leak")
	s, err := h.Session(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	s.End()
	waitSessionDone(t, s)
	log := sessionLog(t, spec)
	if !strings.Contains(log, "env HARNESS_BOARD= set=false\n") {
		t.Errorf("log =\n%s", log)
	}
}

func TestSession_ConnectFailure(t *testing.T) {
	h, logs := newHub(t, fake)
	h.connect = 80 * time.Millisecond
	spec := sessionSpec(t, "silent")
	_, err := h.Session(context.Background(), spec)
	if err == nil || !strings.Contains(err.Error(), "runner did not connect within 80ms") {
		t.Fatalf("err = %v", err)
	}
	warn := logs.records(t, "session runner failed to connect")
	if len(warn) != 1 || warn[0]["level"] != "WARN" || warn[0]["project"] != "acme/tools" || warn[0]["board"] != "build" || warn[0]["after"] != "80ms" {
		t.Errorf("warn records = %v", warn)
	}
	if len(logs.records(t, "session runner started")) != 0 || len(logs.records(t, "session runner exited")) != 0 {
		t.Errorf("unexpected lifecycle records: %s", logs.String())
	}
}

func TestSession_ExitBeforeConnect(t *testing.T) {
	h, _ := newHub(t, fake)
	spec := sessionSpec(t, "sess-exit")
	_, err := h.Session(context.Background(), spec)
	if err == nil || err.Error() != "runner exited before it connected" {
		t.Fatalf("err = %v", err)
	}
}

func TestSession_WorkspaceDirValidation(t *testing.T) {
	t.Run("missing directory", func(t *testing.T) {
		h, _ := newHub(t, fake)
		spec := sessionSpec(t, "sess-ok")
		missing := filepath.Join(t.TempDir(), "missing")
		events := filepath.Join(t.TempDir(), "events.jsonl")
		spec.Dir = missing
		spec.Events = events
		_, err := h.Session(context.Background(), spec)
		if err == nil || !strings.Contains(err.Error(), "session workspace") {
			t.Fatalf("err = %v, want session workspace error", err)
		}
		if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Session created the missing workspace: %v", err)
		}
		if _, err := os.Stat(events); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Session created the events file: %v", err)
		}
	})
	t.Run("not a directory", func(t *testing.T) {
		h, _ := newHub(t, fake)
		spec := sessionSpec(t, "sess-ok")
		file := filepath.Join(t.TempDir(), "workspace-file")
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		events := filepath.Join(t.TempDir(), "events.jsonl")
		spec.Dir = file
		spec.Events = events
		_, err := h.Session(context.Background(), spec)
		if err == nil || !strings.Contains(err.Error(), "session workspace") || !strings.Contains(err.Error(), "is not a directory") {
			t.Fatalf("err = %v, want not a directory error", err)
		}
		if _, err := os.Stat(events); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Session created the events file: %v", err)
		}
	})
	t.Run("not a clone", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(t.TempDir(), "started")
		runner := filepath.Join(t.TempDir(), "runner")
		if err := os.WriteFile(runner, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		h, _ := newHub(t, runner)
		spec := sessionSpec(t, "sess-ok")
		events := filepath.Join(t.TempDir(), "events.jsonl")
		spec.Dir = dir
		spec.Events = events
		_, err := h.Session(context.Background(), spec)
		if err == nil || err.Error() != "session workspace "+dir+" is not a clone" {
			t.Fatalf("err = %v, want not a clone error", err)
		}
		if _, err := os.Stat(events); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Session created the events file: %v", err)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Session started the runner: %v", err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("Session left entries in the empty workspace: %v", entries)
		}
	})
}

func TestSession_SetupFailures(t *testing.T) {
	t.Run("missing binary", func(t *testing.T) {
		h, _ := newHub(t, filepath.Join(t.TempDir(), "nope"))
		spec := sessionSpec(t, "sess-ok")
		_, err := h.Session(context.Background(), spec)
		if err == nil || !strings.Contains(err.Error(), "runner did not start") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("events file", func(t *testing.T) {
		h, _ := newHub(t, fake)
		spec := sessionSpec(t, "sess-ok")
		spec.Events = filepath.Join(spec.Dir, "missing", "events.jsonl")
		_, err := h.Session(context.Background(), spec)
		if err == nil || !strings.Contains(err.Error(), "events file") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("handshake", func(t *testing.T) {
		h, logs := newHub(t, fake)
		spec := sessionSpec(t, "badtoken")
		_, err := h.Session(context.Background(), spec)
		if err == nil || !strings.Contains(err.Error(), "session handshake") {
			t.Fatalf("err = %v", err)
		}
		if len(logs.records(t, "session runner started")) != 0 || len(logs.records(t, "session runner exited")) != 0 {
			t.Errorf("unexpected lifecycle records: %s", logs.String())
		}
	})
	t.Run("hub closed during handshake", func(t *testing.T) {
		h, logs := newHub(t, fake)
		spec := sessionSpec(t, "sess-noack")
		errCh := make(chan error, 1)
		go func() {
			_, err := h.Session(context.Background(), spec)
			errCh <- err
		}()
		deadline := time.Now().Add(3 * time.Second)
		for {
			b, _ := os.ReadFile(filepath.Join(spec.Dir, "session-commands.jsonl"))
			if strings.Contains(string(b), `"type":"session"`) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("runner did not receive session")
			}
			time.Sleep(10 * time.Millisecond)
		}
		h.Close()
		if err := <-errCh; err == nil || !strings.Contains(err.Error(), "session handshake") {
			t.Fatalf("err = %v", err)
		}
		if len(logs.records(t, "session runner started")) != 0 || len(logs.records(t, "session runner exited")) != 0 {
			t.Errorf("unexpected lifecycle records: %s", logs.String())
		}
	})
	t.Run("ctx cancelled before connect", func(t *testing.T) {
		h, _ := newHub(t, fake)
		spec := sessionSpec(t, "silent")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := h.Session(ctx, spec)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("hub closed before connect", func(t *testing.T) {
		h, _ := newHub(t, fake)
		spec := sessionSpec(t, "silent")
		h.Close()
		_, err := h.Session(context.Background(), spec)
		if err == nil || err.Error() != "hub closed" {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestSession_Stopped(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(*Hub, context.CancelFunc)
	}{
		{"ctx", func(_ *Hub, cancel context.CancelFunc) { cancel() }},
		{"hub", func(h *Hub, _ context.CancelFunc) { h.Close() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, logs := newHub(t, fake)
			spec := sessionSpec(t, "sess-hang")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s, err := h.Session(ctx, spec)
			if err != nil {
				t.Fatal(err)
			}
			tc.stop(h, cancel)
			waitSessionDone(t, s)
			if len(logs.records(t, "session runner exited")) != 0 {
				t.Errorf("stopped session logged a finished record: %s", logs.String())
			}
		})
	}
}

type recordedSessionMessage struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Payload json.RawMessage `json:"payload"`
}

func sessionMessages(t *testing.T, dir string) []recordedSessionMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "session-commands.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out []recordedSessionMessage
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var m recordedSessionMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad session message %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestSession_PromptAbortCommand(t *testing.T) {
	h, logs := newHub(t, fake)
	spec := sessionSpec(t, "sess-command")
	s, err := h.Session(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	_, gotEvents := collectSessionEvents(s)
	if err := s.Prompt(PromptMessage{Text: "change course", User: "change course", Mode: "steer"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Abort(); err != nil {
		t.Fatal(err)
	}
	model, err := s.Command("set_model", map[string]any{"model": "other/model"})
	if err != nil {
		t.Fatal(err)
	}
	if !model.Success || !strings.Contains(string(model.Data), `"name":"set_model"`) ||
		!strings.Contains(string(model.Data), `"model":"other/model"`) {
		t.Errorf("set_model result = %+v data=%s", model, model.Data)
	}
	refused, err := s.Command("compact", nil)
	if err != nil {
		t.Fatal(err)
	}
	if refused.Success || refused.Error != "compact refused" || len(refused.Data) != 0 {
		t.Errorf("compact result = %+v", refused)
	}
	s.End()
	waitSessionDone(t, s)
	evs := gotEvents()
	last := evs[len(evs)-1]
	if last.Kind != SessionEventPiEvent || !strings.Contains(string(last.Raw), `"aborted":true`) {
		t.Errorf("abort event = %+v", evs)
	}
	msgs := sessionMessages(t, spec.Dir)
	var prompt, abort *recordedSessionMessage
	var commands []recordedSessionMessage
	for i := range msgs {
		switch msgs[i].Type {
		case "prompt":
			prompt = &msgs[i]
		case "abort":
			abort = &msgs[i]
		case "command":
			commands = append(commands, msgs[i])
		}
	}
	if prompt == nil || string(prompt.Payload) != `{"text":"change course","mode":"steer"}` {
		t.Errorf("prompt message = %+v", prompt)
	}
	if abort == nil || len(abort.Payload) != 0 {
		t.Errorf("abort message = %+v", abort)
	}
	if len(commands) != 2 {
		t.Fatalf("command messages = %+v", commands)
	}
	if model.ID != commands[0].ID || refused.ID != commands[1].ID {
		t.Errorf("result ids = %q,%q command ids = %q,%q", model.ID, refused.ID, commands[0].ID, commands[1].ID)
	}
	if string(commands[0].Payload) != `{"name":"set_model","args":{"model":"other/model"}}` {
		t.Errorf("set_model payload = %s", commands[0].Payload)
	}
	if string(commands[1].Payload) != `{"name":"compact"}` {
		t.Errorf("compact payload = %s", commands[1].Payload)
	}
	if got := logs.records(t, "session runner exited"); len(got) != 1 || got[0]["reason"] != "ended by server" {
		t.Errorf("finished records = %v", got)
	}
	if strings.Contains(logs.String(), "change course") || strings.Contains(logs.String(), "other/model") {
		t.Errorf("logs contain prompt text: %s", logs.String())
	}
	if err := s.Prompt(PromptMessage{Text: "late", User: "late", Mode: "prompt"}); !errors.Is(err, errSessionEnded) {
		t.Errorf("Prompt after end err = %v", err)
	}
	users := 0
	for _, e := range decodeEntries(t, sessionTranscript(t, spec)) {
		if e.Kind == api.TranscriptEntryKindUser {
			users++
			if e.Text != "change course" {
				t.Errorf("user entry text = %q", e.Text)
			}
		}
	}
	if users != 1 {
		t.Errorf("user entries after late prompt = %d, want 1", users)
	}
	if err := s.Abort(); !errors.Is(err, errSessionEnded) {
		t.Errorf("Abort after end err = %v", err)
	}
	if _, err := s.Command("get_state", nil); !errors.Is(err, errSessionEnded) {
		t.Errorf("Command after end err = %v", err)
	}
}

func TestSession_PromptRecordsUserEntry(t *testing.T) {
	h, logs := newHub(t, fake)
	spec := sessionSpec(t, "sess-command")
	s, err := h.Session(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	ruled := "card: abc \"Fix\" (build)\n\nchange course"
	if err := s.Prompt(PromptMessage{Text: ruled, User: "change course", Mode: "steer"}); err != nil {
		t.Fatal(err)
	}
	s.End()
	waitSessionDone(t, s)
	entries := decodeEntries(t, sessionTranscript(t, spec))
	if len(entries) == 0 || entries[0].Kind != api.TranscriptEntryKindUser ||
		entries[0].Text != "change course" || entries[0].Mode != api.TranscriptEntryModeSteer || entries[0].At == "" {
		t.Fatalf("transcript = %+v", entries)
	}
	for _, e := range entries[1:] {
		if e.Kind == api.TranscriptEntryKindUser {
			t.Fatalf("extra user entry: %+v", entries)
		}
	}
	for _, m := range sessionMessages(t, spec.Dir) {
		if m.Type == "prompt" && string(m.Payload) != `{"text":"card: abc \"Fix\" (build)\n\nchange course","mode":"steer"}` {
			t.Errorf("prompt payload = %s", m.Payload)
		}
	}
	if strings.Contains(logs.String(), "change course") {
		t.Errorf("logs contain prompt text: %s", logs.String())
	}
}

func TestSession_StopWhileWaiting(t *testing.T) {
	h, _ := newHub(t, fake)
	spec := sessionSpec(t, "sess-hang")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := h.Session(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	errCh := make(chan error, 2)
	go func() { errCh <- s.Prompt(PromptMessage{Text: "waiting", User: "waiting", Mode: "prompt"}) }()
	go func() {
		_, err := s.Command("get_state", nil)
		errCh <- err
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		b, _ := os.ReadFile(filepath.Join(spec.Dir, "session-commands.jsonl"))
		if strings.Contains(string(b), `"type":"prompt"`) && strings.Contains(string(b), `"type":"command"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting calls were not forwarded:\n%s", b)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	waitSessionDone(t, s)
	for range 2 {
		if err := <-errCh; !errors.Is(err, errSessionEnded) {
			t.Errorf("waiting call err = %v", err)
		}
	}
}
