package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// fake is the fake runner (testdata/fakerunner), built once for the package's tests.
var fake string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakerunner")
	if err != nil {
		panic(err)
	}
	fake = filepath.Join(dir, "fakerunner")
	if out, err := exec.Command("go", "build", "-o", fake, "./testdata/fakerunner").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func (s *syncBuffer) records(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	sc := bufio.NewScanner(strings.NewReader(s.String()))
	for sc.Scan() {
		var rec map[string]any
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatalf("bad record %q", sc.Text())
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

// newHub serves a hub spawning binary, its server log in the returned buffer.
func newHub(t *testing.T, binary string) (*Hub, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	h := New(binary, slog.New(slog.NewJSONHandler(logs, nil)))
	h.grace = 200 * time.Millisecond
	srv := httptest.NewServer(h)
	h.SetAddr(srv.Listener.Addr().String())
	t.Cleanup(func() {
		h.Close()
		srv.Close()
	})
	return h, logs
}

// spec is a run in a fresh workspace playing script, logging to a file.
func spec(t *testing.T, script string) execute.AgentSpec {
	t.Helper()
	t.Setenv("FAKE_RUNNER", script)
	dir := t.TempDir()
	harness := filepath.Join(dir, ".harness")
	if err := os.MkdirAll(harness, 0o755); err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(harness, "card.md")
	os.WriteFile(card, []byte("---\nid: c1\n---\n"), 0o644)
	logf, err := os.Create(filepath.Join(dir, "r1.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logf.Close() })
	transcriptf, err := os.Create(filepath.Join(dir, "r1.transcript.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { transcriptf.Close() })
	return execute.AgentSpec{
		RunID: "r1", Project: "acme/tools", Card: "c1", Slot: 1, Model: "litellm/deepseek-v4-flash", Prompt: "Do the thing.",
		Dir: dir, Budget: time.Minute, Log: logf, Events: filepath.Join(dir, "r1.events.jsonl"), Transcript: transcriptf,
		Env: []string{"PROJECT_HOME=" + dir, "HARNESS_CARD=" + card, "HARNESS_OUTPUT=" + filepath.Join(harness, "output.json")},
	}
}

func logOf(t *testing.T, s execute.AgentSpec) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.Dir, "r1.log"))
	return string(b)
}

func transcriptOf(t *testing.T, s execute.AgentSpec) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.Dir, "r1.transcript.jsonl"))
	return string(b)
}

func TestRun_OK(t *testing.T) {
	h, logs := newHub(t, fake)
	var changes atomic.Int32
	h.SetOnStatus(func() { changes.Add(1) })
	s := spec(t, "ok")
	res, ok := h.Run(context.Background(), s)
	if !ok || res != (execute.AgentResult{Outcome: execute.OK}) {
		t.Fatalf("result = %+v %v\n%s", res, ok, logOf(t, s))
	}
	log := logOf(t, s)
	for _, want := range []string{
		"assistant: Working on it.\ntool bash: go test ./...\ntool bash failed: FAIL exit 1\npi: model: litellm/deepseek-v4-flash\n",
		"pi: settled\nharness: agent finished: ok\n",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	events, _ := os.ReadFile(s.Events)
	lines := strings.Split(strings.TrimSpace(string(events)), "\n")
	if len(lines) != 7 || !strings.Contains(lines[0], `"agent_start"`) || !strings.Contains(lines[6], `"agent_settled"`) {
		t.Errorf("events =\n%s", events)
	}
	entries := decodeEntries(t, transcriptOf(t, s))
	wantEntries := []api.TranscriptEntry{
		{At: entries[0].At, Kind: api.TranscriptEntryKindText, Text: "Working on it."},
		{At: entries[1].At, Kind: api.TranscriptEntryKindTool, CallId: "call-1", Name: "bash", Args: map[string]any{"command": "go test ./..."}, StartedAt: entries[1].StartedAt},
		{At: entries[2].At, Kind: api.TranscriptEntryKindTool, CallId: "call-1", EndedAt: entries[2].EndedAt, Result: "FAIL\nexit 1", Error: true},
		{At: entries[3].At, Kind: api.TranscriptEntryKindStderr, Text: "model: litellm/deepseek-v4-flash"},
		{At: entries[4].At, Kind: api.TranscriptEntryKindSettled},
		{At: entries[5].At, Kind: api.TranscriptEntryKindNote, Text: "agent finished: ok"},
	}
	if len(entries) != len(wantEntries) {
		t.Fatalf("transcript entries = %d, want %d:\n%s", len(entries), len(wantEntries), transcriptOf(t, s))
	}
	for i := range wantEntries {
		gj, _ := json.Marshal(entries[i])
		wj, _ := json.Marshal(wantEntries[i])
		if string(gj) != string(wj) {
			t.Errorf("transcript entry %d = %s, want %s", i, gj, wj)
		}
	}
	if entries[1].StartedAt == "" || entries[1].EndedAt != "" || entries[2].StartedAt != "" || entries[2].EndedAt == "" {
		t.Errorf("tool entries did not record start and end: %+v", entries[1:3])
	}
	if prompt, _ := os.ReadFile(filepath.Join(s.Dir, ".harness", "prompt.md")); string(prompt) != "Do the thing." {
		t.Errorf("prompt = %q", prompt)
	}
	if card, _ := os.ReadFile(filepath.Join(s.Dir, ".harness", "card.md")); !strings.Contains(string(card), "Edited by the agent.") {
		t.Errorf("the runner gets the harness variables: %q", card)
	}
	if h.Status("c1") != Stopped || h.Status("other") != "" {
		t.Errorf("status = %q", h.Status("c1"))
	}
	if n := changes.Load(); n != 3 {
		t.Errorf("status changes = %d, want starting, running and stopped", n)
	}
	started := logs.records(t, "agent started")
	if len(started) != 1 || started[0]["card"] != "c1" || started[0]["run_id"] != "r1" || started[0]["slot"] != float64(1) ||
		started[0]["model"] != "litellm/deepseek-v4-flash" || started[0]["pid"].(float64) <= 0 || started[0]["project"] != "acme/tools" {
		t.Errorf("agent started = %v", started)
	}
	if fin := logs.records(t, "agent finished"); len(fin) != 1 || fin[0]["outcome"] != "ok" || fin[0]["card"] != "c1" {
		t.Errorf("agent finished = %v", fin)
	}
	if strings.Contains(logs.String(), "Do the thing.") || strings.Contains(logs.String(), "TOKEN") {
		t.Error("the server log never carries the prompt or token")
	}
}

func TestRun_InheritedEnvIsStripped(t *testing.T) {
	t.Setenv("HARNESS_REQUIREMENTS", "/leaked.json")
	t.Setenv("PROJECT_HOME", "/leaked")
	h, _ := newHub(t, fake)
	s := spec(t, "env")
	res, ok := h.Run(context.Background(), s)
	if !ok || res.Outcome != execute.OK {
		t.Fatalf("result = %+v %v\n%s", res, ok, logOf(t, s))
	}
	log := logOf(t, s)
	for _, want := range []string{
		"env PROJECT_HOME=" + s.Dir + " set=true\n",
		"env HARNESS_CARD=" + filepath.Join(s.Dir, ".harness", "card.md") + " set=true\n",
		"env HARNESS_REQUIREMENTS= set=false\n",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

func TestRun_Outcomes(t *testing.T) {
	cases := []struct {
		script string
		budget time.Duration
		want   execute.AgentResult
	}{
		{"stuck", time.Minute, execute.AgentResult{Outcome: execute.Stuck, Summary: "the model fell over"}},
		{"unavailable", time.Minute, execute.AgentResult{Outcome: execute.Unavailable, Summary: "gateway down (UND_ERR_CONNECT_TIMEOUT)"}},
		{"odd", time.Minute, execute.AgentResult{Outcome: execute.Stuck}},
		{"hang", 300 * time.Millisecond, execute.AgentResult{Outcome: execute.Stuck, Summary: "budget 300ms exceeded"}},
		{"disconnect", time.Minute, execute.AgentResult{Outcome: execute.Stuck, Summary: "runner disconnected before it reported"}},
		{"exit", time.Minute, execute.AgentResult{Outcome: execute.Stuck, Summary: "runner exited before it connected"}},
	}
	for _, tc := range cases {
		h, logs := newHub(t, fake)
		s := spec(t, tc.script)
		s.Budget = tc.budget
		res, ok := h.Run(context.Background(), s)
		if !ok || res != tc.want {
			t.Errorf("%s: %+v %v\n%s", tc.script, res, ok, logOf(t, s))
		}
		if !strings.Contains(logOf(t, s), "harness: ") {
			t.Errorf("%s: the log records how it ended:\n%s", tc.script, logOf(t, s))
		}
		if fin := logs.records(t, "agent finished"); len(fin) != 1 || fin[0]["outcome"] != tc.want.Outcome {
			t.Errorf("%s: agent finished = %v", tc.script, fin)
		}
		entries := decodeEntries(t, transcriptOf(t, s))
		if len(entries) == 0 || entries[len(entries)-1].Kind != api.TranscriptEntryKindNote {
			t.Errorf("%s: transcript does not end in a note:\n%s", tc.script, transcriptOf(t, s))
			continue
		}
		last := entries[len(entries)-1].Text
		if !strings.HasPrefix(last, "agent finished: "+tc.want.Outcome) && last != res.Summary {
			t.Errorf("%s: transcript ends in note %q, summary %q", tc.script, last, res.Summary)
		}
	}
}

func TestRun_ConnectFailures(t *testing.T) {
	for _, script := range []string{"silent", "plainget"} {
		h, logs := newHub(t, fake)
		h.connect = 500 * time.Millisecond
		s := spec(t, script)
		res, ok := h.Run(context.Background(), s)
		if !ok || res.Outcome != execute.Stuck || res.Summary != "runner did not connect within 500ms" {
			t.Errorf("%s: %+v", script, res)
		}
		if w := logs.records(t, "agent failed to connect"); len(w) != 1 || w[0]["level"] != "WARN" || w[0]["card"] != "c1" {
			t.Errorf("%s: warn = %v", script, w)
		}
	}
}

func TestRun_TokenIsSingleUse(t *testing.T) {
	h, _ := newHub(t, fake)
	s := spec(t, "badtoken")
	h.Run(context.Background(), s)
	log := logOf(t, s)
	if !strings.Contains(log, "fakerunner: second use refused") || strings.Contains(log, "accepted") {
		t.Errorf("log =\n%s", log)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, Path, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestRun_SetupFailures(t *testing.T) {
	h, _ := newHub(t, filepath.Join(t.TempDir(), "missing"))
	s := spec(t, "ok")
	if res, _ := h.Run(context.Background(), s); !strings.HasPrefix(res.Summary, "runner did not start: ") {
		t.Errorf("missing binary: %+v", res)
	} else if entries := decodeEntries(t, transcriptOf(t, s)); len(entries) != 1 || entries[0].Kind != api.TranscriptEntryKindNote || entries[0].Text != res.Summary {
		t.Errorf("missing binary transcript = %+v", entries)
	}
	h, _ = newHub(t, fake)
	s = spec(t, "ok")
	s.Events = filepath.Join(s.Dir, "no", "such", "dir", "e.jsonl")
	if res, _ := h.Run(context.Background(), s); !strings.HasPrefix(res.Summary, "events file: ") {
		t.Errorf("events file: %+v", res)
	} else if entries := decodeEntries(t, transcriptOf(t, s)); len(entries) != 1 || entries[0].Kind != api.TranscriptEntryKindNote || entries[0].Text != res.Summary {
		t.Errorf("events file transcript = %+v", entries)
	}
}

func transientSpec(t *testing.T, script string) (TransientSpec, *syncBuffer) {
	t.Helper()
	t.Setenv("FAKE_RUNNER", script)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".harness"), 0o755); err != nil {
		t.Fatal(err)
	}
	log := &syncBuffer{}
	return TransientSpec{
		Project: "acme/tools", RunID: "ob-1", Model: "litellm/deepseek-v4-flash", Prompt: "Propose setup.",
		Dir: dir, Skills: []string{"/outside/skill/harness-onboarding"}, Events: filepath.Join(dir, ".harness", "events.jsonl"),
		Log: log, Budget: time.Minute,
	}, log
}

func TestRunTransient_OK(t *testing.T) {
	h, logs := newHub(t, fake)
	var changes atomic.Int32
	h.SetOnStatus(func() { changes.Add(1) })
	s, log := transientSpec(t, "ok")
	res, ok := h.RunTransient(context.Background(), s)
	if !ok || res != (execute.AgentResult{Outcome: execute.OK}) {
		t.Fatalf("result = %+v %v\n%s", res, ok, log.String())
	}
	if got := log.String(); got != "harness: agent finished: ok\n" {
		t.Errorf("transient log = %q, want only fixed harness note", got)
	}
	events, _ := os.ReadFile(s.Events)
	lines := strings.Split(strings.TrimSpace(string(events)), "\n")
	if len(lines) != 7 || !strings.Contains(lines[0], `"agent_start"`) || !strings.Contains(lines[6], `"agent_settled"`) {
		t.Errorf("events =\n%s", events)
	}
	raw, err := os.ReadFile(filepath.Join(s.Dir, ".harness", "run-payload.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Prompt string   `json:"prompt"`
		Model  string   `json:"model"`
		Cwd    string   `json:"cwd"`
		Skills []string `json:"skills"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Prompt != s.Prompt || payload.Model != s.Model || payload.Cwd != s.Dir || len(payload.Skills) != 1 || payload.Skills[0] != s.Skills[0] {
		t.Errorf("transient payload = %s", raw)
	}
	if strings.Contains(string(raw), `"deployed_skills"`) {
		t.Errorf("transient payload carried deployed_skills: %s", raw)
	}
	started := logs.records(t, "onboarding agent started")
	if len(started) != 1 || started[0]["project"] != "acme/tools" || started[0]["run_id"] != "ob-1" || started[0]["model"] != s.Model {
		t.Errorf("onboarding agent started = %v", started)
	}
	if _, hasPID := started[0]["pid"]; hasPID {
		t.Errorf("transient started log carries pid: %v", started[0])
	}
	fin := logs.records(t, "onboarding agent finished")
	if len(fin) != 1 || fin[0]["project"] != "acme/tools" || fin[0]["run_id"] != "ob-1" || fin[0]["outcome"] != "ok" {
		t.Errorf("onboarding agent finished = %v", fin)
	}
	if len(logs.records(t, "agent started")) != 0 || len(logs.records(t, "agent finished")) != 0 {
		t.Errorf("transient run used card log records: %s", logs.String())
	}
	if h.Status("c1") != "" || h.Status("") != "" || changes.Load() != 0 {
		t.Errorf("transient run touched card status: c1=%q empty=%q changes=%d", h.Status("c1"), h.Status(""), changes.Load())
	}
	if strings.Contains(logs.String(), s.Prompt) || strings.Contains(logs.String(), "Working on it") ||
		strings.Contains(logs.String(), "TOKEN") {
		t.Error("the server log carries prompt, assistant text or token")
	}
}

func TestRunTransient_CardPayloadHasNoSkills(t *testing.T) {
	h, _ := newHub(t, fake)
	s := spec(t, "ok")
	if res, ok := h.Run(context.Background(), s); !ok || res.Outcome != execute.OK {
		t.Fatalf("result = %+v %v", res, ok)
	}
	raw, err := os.ReadFile(filepath.Join(s.Dir, ".harness", "run-payload.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"skills"`) || strings.Contains(string(raw), `"deployed_skills"`) ||
		!strings.Contains(string(raw), `"prompt":"Do the thing."`) ||
		!strings.Contains(string(raw), `"model":"litellm/deepseek-v4-flash"`) {
		t.Errorf("card run payload = %s", raw)
	}
}

func TestRun_CardPayloadCarriesDeployedSkills(t *testing.T) {
	h, _ := newHub(t, fake)
	s := spec(t, "ok")
	s.DeployedSkills = []string{"/sys/skills/alpha"}
	if res, ok := h.Run(context.Background(), s); !ok || res.Outcome != execute.OK {
		t.Fatalf("result = %+v %v", res, ok)
	}
	raw, err := os.ReadFile(filepath.Join(s.Dir, ".harness", "run-payload.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"deployed_skills":["/sys/skills/alpha"]`) || strings.Contains(string(raw), `"skills"`) {
		t.Errorf("card run payload = %s", raw)
	}
}

func TestRunTransient_NilLogAndNoSkills(t *testing.T) {
	h, _ := newHub(t, fake)
	s, _ := transientSpec(t, "ok")
	s.Log = nil
	s.Skills = nil
	res, ok := h.RunTransient(context.Background(), s)
	if !ok || res.Outcome != execute.OK {
		t.Fatalf("result = %+v %v", res, ok)
	}
	raw, err := os.ReadFile(filepath.Join(s.Dir, ".harness", "run-payload.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"skills"`) {
		t.Errorf("empty transient skills were sent: %s", raw)
	}
	if _, err := os.Stat(s.Events); err != nil {
		t.Errorf("events not written: %v", err)
	}
	if h.Status("") != "" {
		t.Errorf("transient run touched status: %q", h.Status(""))
	}
}

func TestRunTransient_Outcomes(t *testing.T) {
	cases := []struct {
		script string
		budget time.Duration
		want   execute.AgentResult
	}{
		{"stuck", time.Minute, execute.AgentResult{Outcome: execute.Stuck, Summary: "the model fell over"}},
		{"unavailable", time.Minute, execute.AgentResult{Outcome: execute.Unavailable, Summary: "gateway down (UND_ERR_CONNECT_TIMEOUT)"}},
		{"odd", time.Minute, execute.AgentResult{Outcome: execute.Stuck}},
		{"hang", 300 * time.Millisecond, execute.AgentResult{Outcome: execute.Stuck, Summary: "budget 300ms exceeded"}},
		{"disconnect", time.Minute, execute.AgentResult{Outcome: execute.Stuck, Summary: "runner disconnected before it reported"}},
		{"exit", time.Minute, execute.AgentResult{Outcome: execute.Stuck, Summary: "runner exited before it connected"}},
	}
	for _, tc := range cases {
		h, logs := newHub(t, fake)
		s, log := transientSpec(t, tc.script)
		s.Budget = tc.budget
		res, ok := h.RunTransient(context.Background(), s)
		if !ok || res != tc.want {
			t.Errorf("%s: %+v %v\n%s", tc.script, res, ok, log.String())
		}
		for _, line := range strings.Split(strings.TrimSuffix(log.String(), "\n"), "\n") {
			if !strings.HasPrefix(line, "harness: ") {
				t.Errorf("%s: transient log leaked non-harness line %q", tc.script, line)
			}
		}
		if log.String() == "" {
			t.Errorf("%s: transient log is empty", tc.script)
		}
		if tc.want.Summary != "" && strings.Contains(log.String(), tc.want.Summary) {
			t.Errorf("%s: transient log leaked result summary: %q", tc.script, log.String())
		}
		if strings.Contains(log.String(), "Working on it") {
			t.Errorf("%s: transient log rendered assistant text: %q", tc.script, log.String())
		}
		fin := logs.records(t, "onboarding agent finished")
		if len(fin) != 1 || fin[0]["outcome"] != tc.want.Outcome {
			t.Errorf("%s: onboarding agent finished = %v", tc.script, fin)
		}
	}
}

func TestRunTransient_ConnectFailure(t *testing.T) {
	h, logs := newHub(t, fake)
	h.connect = 100 * time.Millisecond
	s, log := transientSpec(t, "silent")
	res, ok := h.RunTransient(context.Background(), s)
	if !ok || res.Outcome != execute.Stuck || res.Summary != "runner did not connect within 100ms" {
		t.Fatalf("result = %+v %v", res, ok)
	}
	if got := log.String(); got != "harness: agent failed\n" {
		t.Errorf("transient log = %q", got)
	}
	w := logs.records(t, "agent failed to connect")
	if len(w) != 1 || w[0]["level"] != "WARN" || w[0]["project"] != "acme/tools" ||
		w[0]["run_id"] != "ob-1" || w[0]["after"] != "100ms" {
		t.Errorf("warn = %v", w)
	}
	if _, hasCard := w[0]["card"]; hasCard {
		t.Errorf("transient connect warning carries card: %v", w[0])
	}
}

func TestRunTransient_Stopped(t *testing.T) {
	h, logs := newHub(t, fake)
	s, log := transientSpec(t, "silent")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool)
	go func() {
		_, ok := h.RunTransient(ctx, s)
		done <- ok
	}()
	for deadline := time.Now().Add(10 * time.Second); len(logs.records(t, "onboarding agent started")) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("transient runner never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if <-done {
		t.Error("a stopped transient run reports nothing")
	}
	if len(logs.records(t, "onboarding agent finished")) != 0 {
		t.Errorf("stopped transient run logged finished: %s", logs.String())
	}
	if log.String() != "" {
		t.Errorf("stopped transient log = %q", log.String())
	}
}

// waitStatus polls until card's status is want.
func waitStatus(t *testing.T, h *Hub, card, want string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); h.Status(card) != want; {
		if time.Now().After(deadline) {
			t.Fatalf("status = %q, want %q", h.Status(card), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRun_Stopped(t *testing.T) {
	stops := []struct {
		name string
		stop func(h *Hub, cancel context.CancelFunc)
	}{
		{"ctx", func(_ *Hub, cancel context.CancelFunc) { cancel() }},
		{"close", func(h *Hub, _ context.CancelFunc) { h.Close() }},
	}
	for _, script := range []string{"silent", "hang"} {
		for _, st := range stops {
			h, logs := newHub(t, fake)
			s := spec(t, script)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan bool)
			go func() {
				_, ok := h.Run(ctx, s)
				done <- ok
			}()
			if script == "hang" {
				waitStatus(t, h, "c1", Running)
			} else {
				waitStatus(t, h, "c1", Starting)
			}
			st.stop(h, cancel)
			if <-done {
				t.Errorf("%s/%s: a stopped run reports nothing", script, st.name)
			}
			if len(logs.records(t, "agent finished")) != 0 {
				t.Errorf("%s/%s: no agent finished for a stopped run", script, st.name)
			}
			h.Close()
			cancel()
		}
	}
}

func TestRender(t *testing.T) {
	var b bytes.Buffer
	r := newRenderer(&b)
	for _, e := range []string{
		`not json`,
		`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"hmm"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hi"}}`,
		`{"type":"message_end","message":{"role":"user"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"429"}}`,
		`{"type":"tool_execution_start","toolName":"read","args":{"path":"a.go"}}`,
		`{"type":"tool_execution_start","toolName":"edit","args":{"old":"x","b":"first"}}`,
		`{"type":"tool_execution_start","toolName":"calc","args":{"n":1}}`,
		`{"type":"tool_execution_end","toolName":"calc","isError":false}`,
		`{"type":"tool_execution_end","toolName":"calc","isError":true}`,
		`{"type":"auto_retry_start","attempt":1,"maxAttempts":3,"errorMessage":"529 overloaded"}`,
		`{"type":"auto_retry_end","success":true}`,
		`{"type":"auto_retry_end","success":false,"finalError":"gave up"}`,
		`{"type":"response","command":"prompt","success":true}`,
		`{"type":"response","command":"prompt","success":false,"error":"no model"}`,
		`{"type":"agent_settled","aborted":true}`,
		`{"type":"agent_end"}`,
	} {
		r.event(json.RawMessage(e))
	}
	want := `assistant: Hi
pi: the model stopped with an error: 429
tool read: a.go
tool edit: first
tool calc: {"n":1}
tool calc failed: 
pi: retrying (attempt 1 of 3): 529 overloaded
pi: retries failed: gave up
pi: prompt refused: no model
pi: settled (aborted)
`
	if b.String() != want {
		t.Errorf("rendered =\n%s\nwant\n%s", b.String(), want)
	}
	long := strings.Repeat("é", ArgWidth+5)
	if got := clip("a\n  b " + long); got != "a b "+string([]rune(long)[:ArgWidth-4])+"…" {
		t.Errorf("clip = %q", got)
	}
}

func TestRunTransient_NoCardState(t *testing.T) {
	h, logs := newHub(t, fake)
	var changes atomic.Int32
	h.SetOnStatus(func() { changes.Add(1) })
	s, log := transientSpec(t, "ok")
	if res, ok := h.RunTransient(context.Background(), s); !ok || res.Outcome != execute.OK {
		t.Fatalf("RunTransient = %+v, %v", res, ok)
	}
	if h.Status("") != "" || h.Status(s.RunID) != "" || changes.Load() != 0 {
		t.Fatalf("transient run changed seat status: %q changes=%d", h.Status(""), changes.Load())
	}
	if len(logs.records(t, "agent started")) != 0 || len(logs.records(t, "agent finished")) != 0 {
		t.Fatalf("transient run wrote card log records: %s", logs.String())
	}
	if strings.Contains(log.String(), "harness: agent finished: ok") == false {
		t.Fatalf("fixed log note missing: %q", log.String())
	}
}

func TestRunTransient_ActivityShowsOnlyToolCalls(t *testing.T) {
	h, logs := newHub(t, fake)
	s, log := transientSpec(t, "activity")
	var activity syncBuffer
	s.Activity = &activity
	res, ok := h.RunTransient(context.Background(), s)
	if !ok || res != (execute.AgentResult{Outcome: execute.OK}) {
		t.Fatalf("result = %+v %v\n%s", res, ok, log.String())
	}
	longArg := strings.Repeat("long-path-", 20)
	want := "tool read: " + string([]rune(longArg)[:ArgWidth]) + "…\ntool bash: go test ./...\n"
	if got := activity.String(); got != want {
		t.Errorf("activity = %q, want %q", got, want)
	}
	for _, leak := range []string{"SECRET-PROSE", "SECRET-TOOL-RESULT", "SECRET-RETRY", "RAW-NOISE", "Working on it", "retrying", "settled"} {
		if strings.Contains(activity.String(), leak) {
			t.Errorf("activity leaked %q: %q", leak, activity.String())
		}
	}
	if got := log.String(); got != "harness: agent finished: ok\n" {
		t.Errorf("transient log = %q, want only fixed harness notes", got)
	}
	if strings.Contains(logs.String(), "SECRET-PROSE") || strings.Contains(logs.String(), "SECRET-TOOL-RESULT") ||
		strings.Contains(logs.String(), "SECRET-RETRY") {
		t.Errorf("server log leaked activity content: %s", logs.String())
	}
	// A nil Activity writer is safe and still leaves only fixed notes in Log.
	sNil, logNil := transientSpec(t, "activity")
	sNil.Activity = nil
	if res, ok := h.RunTransient(context.Background(), sNil); !ok || res.Outcome != execute.OK {
		t.Fatalf("nil activity result = %+v %v", res, ok)
	}
	if got := logNil.String(); got != "harness: agent finished: ok\n" {
		t.Errorf("nil activity transient log = %q", got)
	}
}
