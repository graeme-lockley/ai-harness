package execute

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

// fakeAgents records the spec it is given and plays act in the workspace before answering.
type fakeAgents struct {
	spec AgentSpec
	act  func(spec AgentSpec)
	res  AgentResult
	ok   bool
}

func (f *fakeAgents) Run(_ context.Context, spec AgentSpec) (AgentResult, bool) {
	f.spec = spec
	if f.act != nil {
		f.act(spec)
	}
	return f.res, f.ok
}

func agentJob(t *testing.T) Job {
	j := job(t, "")
	j.Kind, j.PromptPath, j.Appendix, j.Model, j.Slot, j.Timeout = KindAgent, "prompts/implement.md", "## Harness contract\n",
		"litellm/deepseek-v4-flash", 2, 45*time.Minute
	j.Transcript = TranscriptFile(j.Log)
	return j
}

// withPrompt clones a workspace holding the prompt file.
func withPrompt(body string) *fakeGit {
	return &fakeGit{setup: func(dir string) {
		os.MkdirAll(filepath.Join(dir, "prompts"), 0o755)
		os.WriteFile(filepath.Join(dir, "prompts", "implement.md"), []byte(body), 0o644)
	}}
}

// env finds name in a spec's environment.
func env(spec AgentSpec, name string) string {
	for _, kv := range spec.Env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}

func runAgent(t *testing.T, e *Executor, j Job) Result {
	t.Helper()
	var got Result
	e.Run(context.Background(), j, func(r Result) { got = r })
	e.Wait()
	return got
}

func TestRun_Agent(t *testing.T) {
	log, _ := logger()
	e := New(withPrompt("Implement the card.\n\n"), "/sys/home", log)
	agents := &fakeAgents{res: AgentResult{Outcome: OK}, ok: true, act: func(spec AgentSpec) {
		card := env(spec, "HARNESS_CARD")
		b, _ := os.ReadFile(card)
		os.WriteFile(card, append(b, "done\n"...), 0o644)
		os.WriteFile(env(spec, "HARNESS_OUTPUT"), []byte(`{"summary":"made it","facts":{"pr":"7"}}`), 0o644)
		fmt.Fprintln(spec.Log, "assistant: hello")
		WriteEntry(spec.Transcript, api.TranscriptEntry{At: "t", Kind: api.TranscriptEntryKindText, Text: "transcripted"})
	}}
	e.SetAgents(agents)
	j := agentJob(t)
	got := runAgent(t, e, j)

	if got.Outcome != OK || got.ExitCode != -1 || got.Summary != "made it" || got.Facts["pr"] != "7" ||
		!strings.HasSuffix(got.Content, "body\ndone\n") {
		t.Errorf("result = %+v", got)
	}
	s := agents.spec
	if s.RunID != "r1" || s.Project != "acme/tools" || s.Card != "card-1" || s.Slot != 2 || s.Model != "litellm/deepseek-v4-flash" ||
		s.Dir != j.Dir || s.Budget != 45*time.Minute || s.Events != EventsFile(j.Log) {
		t.Errorf("spec = %+v", s)
	}
	if s.Transcript == nil || j.Transcript != TranscriptFile(j.Log) {
		t.Errorf("transcript writer = %v, path = %q", s.Transcript, j.Transcript)
	}
	b, err := os.ReadFile(j.Transcript)
	var entry api.TranscriptEntry
	if err != nil || json.Unmarshal(bytes.TrimSpace(b), &entry) != nil || entry.Kind != api.TranscriptEntryKindText || entry.Text != "transcripted" {
		t.Errorf("transcript file = %q, %v", b, err)
	}
	if s.Prompt != "Implement the card.\n\n## Harness contract\n" {
		t.Errorf("prompt = %q", s.Prompt)
	}
	if env(s, "PROJECT_HOME") != j.Dir || env(s, "SYSTEM_HOME") != "/sys/home" || env(s, "HARNESS_FACTS") != `{"a":"1"}` {
		t.Errorf("env = %v", s.Env)
	}
	for _, kv := range s.Env {
		if strings.HasPrefix(kv, "PATH=") {
			t.Error("the spec carries only the harness variables")
		}
	}
	if !strings.Contains(readLog(t, j), "assistant: hello") {
		t.Errorf("log = %q", readLog(t, j))
	}
}

func TestRun_AgentDeployedSkills(t *testing.T) {
	log, _ := logger()
	home := t.TempDir()
	for _, name := range []string{"zeta", "alpha", "harness-session"} {
		if err := os.MkdirAll(filepath.Join(home, "skills", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "skills", "plain-file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := New(withPrompt("p"), home, log)
	agents := &fakeAgents{res: AgentResult{Outcome: OK}, ok: true}
	e.SetAgents(agents)
	got := runAgent(t, e, agentJob(t))
	if got.Outcome != OK {
		t.Errorf("result = %+v", got)
	}
	want := []string{filepath.Join(home, "skills", "alpha"), filepath.Join(home, "skills", "zeta")}
	if !slices.Equal(agents.spec.DeployedSkills, want) {
		t.Errorf("deployed skills = %v, want %v", agents.spec.DeployedSkills, want)
	}

	// A missing deployed root yields no skills and does not fail the run.
	log, _ = logger()
	e = New(withPrompt("p"), t.TempDir(), log)
	agents = &fakeAgents{res: AgentResult{Outcome: OK}, ok: true}
	e.SetAgents(agents)
	if got := runAgent(t, e, agentJob(t)); got.Outcome != OK {
		t.Errorf("missing root result = %+v", got)
	}
	if len(agents.spec.DeployedSkills) != 0 {
		t.Errorf("missing root deployed skills = %v", agents.spec.DeployedSkills)
	}
}

func TestRun_AgentOutcomes(t *testing.T) {
	cases := []struct {
		name    string
		res     AgentResult
		output  string
		outcome string
		summary string
	}{
		{"output gives up", AgentResult{Outcome: OK}, `{"outcome":"stuck","summary":"cannot see the bug"}`, Stuck, "cannot see the bug"},
		{"runner stuck keeps its summary", AgentResult{Outcome: Stuck, Summary: "budget 45m exceeded"}, `{"summary":"half done"}`, Stuck, "budget 45m exceeded"},
		{"ok without output", AgentResult{Outcome: OK}, "", OK, ""},
	}
	for _, tc := range cases {
		log, _ := logger()
		e := New(withPrompt("p"), "/h", log)
		e.SetAgents(&fakeAgents{res: tc.res, ok: true, act: func(spec AgentSpec) {
			if tc.output != "" {
				os.WriteFile(env(spec, "HARNESS_OUTPUT"), []byte(tc.output), 0o644)
			}
		}})
		if got := runAgent(t, e, agentJob(t)); got.Outcome != tc.outcome || got.Summary != tc.summary {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestRun_AgentPromptPaths(t *testing.T) {
	log, _ := logger()
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "shared.md"), []byte("shared"), 0o644)
	e := New(withPrompt("local"), home, log)
	agents := &fakeAgents{res: AgentResult{Outcome: OK}, ok: true}
	e.SetAgents(agents)
	for path, want := range map[string]string{
		"$SYSTEM_HOME/shared.md":               "shared",
		"${PROJECT_HOME}/prompts/implement.md": "local",
		"prompts/implement.md":                 "local",
	} {
		j := agentJob(t)
		j.PromptPath, j.Appendix = path, "A"
		runAgent(t, e, j)
		if agents.spec.Prompt != want+"\n\nA" {
			t.Errorf("%s: prompt = %q", path, agents.spec.Prompt)
		}
	}
}

func TestRun_AgentStuckBeforeRunning(t *testing.T) {
	log, _ := logger()
	cases := []struct {
		name   string
		job    func(*Job)
		agents Agents
		want   string
	}{
		{"unknown model", func(j *Job) { j.ModelError = `model "x" is not defined in server.yaml` }, &fakeAgents{}, `model "x" is not defined in server.yaml`},
		{"missing prompt", func(j *Job) { j.PromptPath = "$HOME_UNSET/nope.md" }, &fakeAgents{}, "prompt: open "},
		{"no runner", func(*Job) {}, nil, "no agent runner is configured"},
	}
	for _, tc := range cases {
		e := New(withPrompt("p"), "/h", log)
		if tc.agents != nil {
			e.SetAgents(tc.agents)
		}
		j := agentJob(t)
		tc.job(&j)
		got := runAgent(t, e, j)
		if got.Outcome != Stuck || !strings.Contains(got.Summary, tc.want) {
			t.Errorf("%s: %+v", tc.name, got)
		}
		if !strings.Contains(readLog(t, j), "harness: "+got.Summary) {
			t.Errorf("%s: log = %q", tc.name, readLog(t, j))
		}
		b, err := os.ReadFile(j.Transcript)
		var entry api.TranscriptEntry
		if err != nil || json.Unmarshal(bytes.TrimSpace(b), &entry) != nil ||
			entry.Kind != api.TranscriptEntryKindNote || entry.Text != got.Summary || entry.At == "" {
			t.Errorf("%s: transcript = %q, %v", tc.name, b, err)
		}
	}
}

func TestRun_AgentDefaultTranscriptPath(t *testing.T) {
	log, _ := logger()
	e := New(withPrompt("p"), "/h", log)
	agents := &fakeAgents{res: AgentResult{Outcome: OK}, ok: true}
	e.SetAgents(agents)
	j := agentJob(t)
	j.Transcript = ""
	runAgent(t, e, j)
	if agents.spec.Transcript == nil {
		t.Error("the default transcript writer was not passed")
	}
	if _, err := os.Stat(TranscriptFile(j.Log)); err != nil {
		t.Errorf("default transcript file: %v", err)
	}
}

func TestRun_AgentTranscriptUnavailable(t *testing.T) {
	log, _ := logger()
	e := New(withPrompt("p"), "/h", log)
	agents := &fakeAgents{ok: true}
	e.SetAgents(agents)
	j := agentJob(t)
	if err := os.MkdirAll(j.Transcript, 0o755); err != nil {
		t.Fatal(err)
	}
	got := runAgent(t, e, j)
	if got.Outcome != Stuck || !strings.Contains(got.Summary, "is a directory") {
		t.Errorf("result = %+v", got)
	}
	if agents.spec.RunID != "" {
		t.Errorf("the runner was called with %+v", agents.spec)
	}
	if !strings.Contains(readLog(t, j), "harness: transcript: ") {
		t.Errorf("log = %q", readLog(t, j))
	}
}

func TestRun_AgentShutdown(t *testing.T) {
	log, _ := logger()
	e := New(withPrompt("p"), "/h", log)
	e.SetAgents(&fakeAgents{ok: false})
	called := false
	e.Run(context.Background(), agentJob(t), func(Result) { called = true })
	e.Wait()
	if called {
		t.Error("a run the server stopped reports nothing")
	}
}
