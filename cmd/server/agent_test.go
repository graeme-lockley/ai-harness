package main

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

var (
	fakeOnce sync.Once
	fakePath string
	fakeErr  error
)

// fakeRunner builds the fake Pi runner (internal/runner/testdata/fakerunner) once.
func fakeRunner(t *testing.T) string {
	t.Helper()
	fakeOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fakerunner")
		if err != nil {
			fakeErr = err
			return
		}
		fakePath = filepath.Join(dir, "fakerunner")
		out, err := exec.Command("go", "build", "-o", fakePath,
			"github.com/graeme-lockley/ai-harness/internal/runner/testdata/fakerunner").CombinedOutput()
		if err != nil {
			fakeErr = &exec.ExitError{Stderr: out}
		}
	})
	if fakeErr != nil {
		t.Fatal(fakeErr)
	}
	return fakePath
}

// agentBoard is intake (human) then build: an agent action, tried twice, with a card gate on
// Scope and a command gate that needs the agent's card edit.
const agentBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: build
    wip: unlimited
    action:
      type: agent
      prompt: prompts/implement.md
      escalation: [{ model: cheap, attempts: 2 }]
    gates:
      - { id: shape, type: card, require: { sections: [Scope] } }
      - { id: unit, type: command, run: 'grep -q "Edited by the agent" "$HARNESS_CARD"' }
`

// agentServer serves a repository with agentBoard and the fake runner playing script, with
// cheap defined in server.yaml.
func agentServer(t *testing.T, script string, agents string) (*running, string) {
	t.Helper()
	return agentServerWith(t, script, agents, agentBoard, "models:\n  cheap: litellm/deepseek-v4-flash\n")
}

// agentServerWith serves a repository with board and the fake runner playing script, with
// serverYAML as server.yaml.
func agentServerWith(t *testing.T, script, agents, board, serverYAML string) (*running, string) {
	t.Helper()
	r, home, _ := agentHome(t, script, board, serverYAML, "-agents", agents)
	return r, home
}

// agentHome serves a repository with board and the fake runner playing script, with
// serverYAML as server.yaml and extra server arguments. restart starts another server on the
// same home and repository.
func agentHome(t *testing.T, script, board, serverYAML string, extra ...string) (r *running, home string, restart func(extra ...string) *running) {
	t.Helper()
	t.Setenv("FAKE_RUNNER", script)
	files := map[string]string{"prompts/implement.md": "Implement the card.\n"}
	for k, v := range testgit.HarnessFiles {
		files[k] = v
	}
	files[".ai-harness/boards/build.board.yaml"] = board
	home = homeWith(t, "server.yaml", serverYAML)
	remote := testgit.Bare(t, "main", files)
	restart = func(extra ...string) *running {
		t.Helper()
		d, addrs := testDeps(map[string]string{"acme/tools": remote})
		return start(t, append([]string{"-home", home, "-log-format", "json", "-runner", fakeRunner(t),
			"-repos", "https://github.com/acme/tools"}, extra...), d, addrs)
	}
	return restart(extra...), home, restart
}

// submitAgentCard submits a card with a Scope and passes intake.
func submitAgentCard(t *testing.T, addr string) string {
	t.Helper()
	id := postCard(t, addr, "/cards", `{"board":"build","template":"story","submit":true,"content":"---\ntitle: t\n---\n## Scope\n\nDo it.\n"}`, http.StatusCreated).Id
	waitCard(t, addr, id, func(c api.Card) bool { return c.Awaiting == "action" })
	postCard(t, addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"go"}`, http.StatusOK)
	return id
}

func workspacePrompt(t *testing.T, home string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "workspaces", "acme", "tools", "ws1", ".harness", "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRun_AgentColumn(t *testing.T) {
	r, home := agentServer(t, "ok", "1")
	defer r.stop(t)
	id := submitAgentCard(t, r.addr)
	c := waitCard(t, r.addr, id, closed)
	if !strings.Contains(c.Body, "Edited by the agent.") || c.Facts["agent"] != "yes" {
		t.Errorf("the agent's edit and facts were not taken back: %+v\n%s", c.Facts, c.Body)
	}
	if c.LastRun == nil || c.LastRun.Step != "unit" || c.LastRun.Outcome != "ok" {
		t.Errorf("last run = %+v", c.LastRun)
	}
	prompt := workspacePrompt(t, home)
	for _, want := range []string{"Implement the card.\n\n## Card requirements", "### Gate shape", "## Harness contract"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	r.stop(t)

	recs := jsonRecords(t, r.stderr.String())
	started := byMsg(recs, "agent started")
	if len(started) != 1 || started[0]["card"] != id || started[0]["slot"] != float64(0) || started[0]["model"] != "litellm/deepseek-v4-flash" {
		t.Fatalf("agent started = %v", started)
	}
	if f := byMsg(recs, "agent finished"); len(f) != 1 || f[0]["outcome"] != "ok" {
		t.Errorf("agent finished = %v", f)
	}
	if p := byMsg(recs, "runner probed"); len(p) != 1 || p[0]["found"] != true {
		t.Errorf("runner probed = %v", p)
	}
	if len(byMsg(recs, "slot taken")) != 1 || len(byMsg(recs, "slot released")) != 1 {
		t.Errorf("slot records missing")
	}
	runID := started[0]["run_id"].(string)
	logPath := filepath.Join(home, "runs", "acme", "tools", id, runID+".log")
	if log, _ := os.ReadFile(logPath); !strings.Contains(string(log), "assistant: Working on it.\ntool bash: go test ./...") {
		t.Errorf("run log = %q", log)
	}
	if events, err := os.ReadFile(strings.TrimSuffix(logPath, ".log") + ".events.jsonl"); err != nil || !strings.Contains(string(events), "agent_settled") {
		t.Errorf("events = %q %v", events, err)
	}
}

func TestRun_AgentSlotLimit(t *testing.T) {
	t.Setenv("FAKE_RUNNER_DELAY", "1500ms")
	r, _ := agentServer(t, "slow", "1")
	defer r.stop(t)
	a := submitAgentCard(t, r.addr)
	var slot api.HealthAgentRun
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		_, h := health(t, r.addr)
		if len(h.Agents.Running) == 1 && h.Agents.Running[0].PiStatus == "running" {
			if h.Agents.Held != 1 {
				t.Errorf("held = %d", h.Agents.Held)
			}
			slot = h.Agents.Running[0]
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no running slot: %+v", h.Agents)
		}
	}
	if slot.Slot != 0 || slot.CardId != a || slot.Project != "acme/tools" || !strings.HasSuffix(slot.LogUrl, ".log") {
		t.Errorf("slot = %+v", slot)
	}
	b := submitAgentCard(t, r.addr)
	waitBoards(t, r.addr, func(s api.BoardsSnapshot) bool {
		return containsCard(s.Projects[0].Boards[0].Columns[1].Ready, b)
	})
	if c := getCard(t, r.addr, a); c.Position.Column != "build" || c.Position.SubColumn == nil || *c.Position.SubColumn != "doing" {
		t.Errorf("a = %+v", c.Position)
	}
	waitCard(t, r.addr, a, closed)
	waitCard(t, r.addr, b, closed)
}

func TestRun_FreedSlotWakesTheOtherProject(t *testing.T) {
	t.Setenv("FAKE_RUNNER", "slow")
	t.Setenv("FAKE_RUNNER_DELAY", "2500ms")
	files := map[string]string{"prompts/implement.md": "Implement the card.\n"}
	for k, v := range testgit.HarnessFiles {
		files[k] = v
	}
	files[".ai-harness/boards/build.board.yaml"] = agentBoard
	home := homeWith(t, "server.yaml", "models:\n  cheap: litellm/deepseek-v4-flash\n")
	remotes := map[string]string{
		"acme/tools":  testgit.Bare(t, "main", files),
		"other/tools": testgit.Bare(t, "main", files),
	}
	d, addrs := testDeps(remotes)
	r := start(t, []string{"-home", home, "-agents", "1", "-log-format", "json", "-runner", fakeRunner(t),
		"-repos", "https://github.com/other/tools, https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	submit := func(project string) string {
		id := postCard(t, r.addr, "/cards", `{"project":"`+project+`","board":"build","template":"story","submit":true,"content":"---\ntitle: t\n---\n## Scope\n\nDo it.\n"}`, http.StatusCreated).Id
		waitCard(t, r.addr, id, func(c api.Card) bool { return c.Awaiting == "action" })
		postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"go"}`, http.StatusOK)
		return id
	}

	first := submit("acme/tools")
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, h := health(t, r.addr)
		if h.Agents.Held == 1 && len(h.Agents.Running) == 1 && h.Agents.Running[0].CardId == first {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("first project never took the slot: %+v", h.Agents)
		}
		time.Sleep(20 * time.Millisecond)
	}
	second := submit("other/tools")
	waitBoards(t, r.addr, func(s api.BoardsSnapshot) bool {
		return containsCard(s.Projects[0].Boards[0].Columns[1].Ready, second)
	})
	waitCard(t, r.addr, first, closed)
	waitCard(t, r.addr, second, closed)
	r.stop(t)

	recs := jsonRecords(t, r.stderr.String())
	released := byMsg(recs, "slot released")
	taken := byMsg(recs, "slot taken")
	var at, bt time.Time
	for _, rec := range released {
		if rec["card"] == first {
			at, _ = time.Parse(time.RFC3339Nano, rec["time"].(string))
		}
	}
	for _, rec := range taken {
		if rec["card"] == second {
			bt, _ = time.Parse(time.RFC3339Nano, rec["time"].(string))
		}
	}
	if at.IsZero() || bt.IsZero() {
		t.Fatalf("slot records missing: released %v taken %v", released, taken)
	}
	if gap := bt.Sub(at); gap < 0 || gap > time.Second {
		t.Errorf("second project took the slot %v after the first released it, want within 1s", gap)
	}
}

func TestRun_AgentRetryCarriesEvidence(t *testing.T) {
	t.Setenv("FAKE_RUNNER_STATE", filepath.Join(t.TempDir(), "count"))
	r, home := agentServer(t, "stuck,ok", "1")
	defer r.stop(t)
	id := submitAgentCard(t, r.addr)
	c := waitCard(t, r.addr, id, closed)
	if !strings.Contains(c.Body, "Edited by the agent.") {
		t.Errorf("body = %q", c.Body)
	}
	prompt := workspacePrompt(t, home)
	for _, want := range []string{"## Previous attempt\n\nThe action run was stuck: the model fell over\n", "The end of its log:", "assistant: Working on it."} {
		if !strings.Contains(prompt, want) {
			t.Errorf("retry prompt lacks %q:\n%s", want, prompt)
		}
	}
	r.stop(t)
	if f := byMsg(jsonRecords(t, r.stderr.String()), "agent finished"); len(f) != 2 || f[0]["outcome"] != "stuck" || f[1]["outcome"] != "ok" {
		t.Errorf("agent finished = %v", f)
	}
}

// ladderBoard climbs from cheap to strong in its build column.
var ladderBoard = strings.Replace(agentBoard, "escalation: [{ model: cheap, attempts: 2 }]",
	"escalation: [{ model: cheap, attempts: 1 }, { model: strong, attempts: 1 }]", 1)

func TestRun_AgentEscalation(t *testing.T) {
	t.Setenv("FAKE_RUNNER_STATE", filepath.Join(t.TempDir(), "count"))
	r, _ := agentServerWith(t, "stuck,ok", "1", ladderBoard, "models:\n  cheap: litellm/auto\n  strong: litellm/smart\n")
	defer r.stop(t)
	id := submitAgentCard(t, r.addr)
	c := waitCard(t, r.addr, id, closed)
	if c.LastRun == nil || c.LastRun.Step != "unit" || c.LastRun.Model != "" {
		t.Errorf("last run = %+v", c.LastRun)
	}
	r.stop(t)
	recs := jsonRecords(t, r.stderr.String())
	started := byMsg(recs, "agent started")
	if len(started) != 2 || started[0]["model"] != "litellm/auto" || started[1]["model"] != "litellm/smart" {
		t.Errorf("agent started = %v", started)
	}
	if len(byMsg(recs, "board model undefined")) != 0 || len(byMsg(recs, "card failed")) != 0 {
		t.Error("a defined ladder that succeeds on its second rung warns of nothing")
	}
}

func TestRun_AgentLadderExhausted(t *testing.T) {
	r, _ := agentServerWith(t, "stuck", "1", ladderBoard, "models:\n  strong: litellm/smart\n")
	defer r.stop(t)
	id := submitAgentCard(t, r.addr)
	c := waitCard(t, r.addr, id, func(c api.Card) bool { return c.Failed })
	if c.Attempts != 2 || c.LastRun == nil || c.LastRun.Attempt != 2 || c.LastRun.Model != "litellm/smart" {
		t.Errorf("failed card = attempts %d last run %+v", c.Attempts, c.LastRun)
	}
	r.stop(t)
	recs := jsonRecords(t, r.stderr.String())
	w, loads := byMsg(recs, "board model undefined"), byMsg(recs, "board loaded")
	if len(w) == 0 || len(w) != len(loads) {
		t.Errorf("board model undefined = %v (board loads = %v)", w, loads)
	}
	for _, rec := range w {
		if rec["level"] != "WARN" || rec["column"] != "build" || rec["model"] != "cheap" {
			t.Errorf("board model undefined = %v", rec)
		}
	}
	if started := byMsg(recs, "agent started"); len(started) != 1 || started[0]["model"] != "litellm/smart" {
		t.Errorf("only the defined rung starts an agent: %v", started)
	}
}
