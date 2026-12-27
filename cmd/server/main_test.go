package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/onboarding"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
	"github.com/graeme-lockley/ai-harness/internal/skills"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/syshome"
	"github.com/graeme-lockley/ai-harness/internal/systemrestart"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

// syncBuffer lets the test read stderr while run writes it from another goroutine.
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

// testDeps uses a real loopback listener and maps GitHub repos to local bare repos.
func testDeps(remotes map[string]string) (deps, chan string) {
	addrs := make(chan string, 1)
	d := deps{
		listen: func(network, address string) (net.Listener, error) {
			ln, err := net.Listen(network, "127.0.0.1:0")
			if err == nil {
				addrs <- ln.Addr().String()
			}
			return ln, err
		},
		getenv:      func(string) string { return "" },
		resolveHome: syshome.Resolve,
		openStore:   store.Open,
		openLog:     logging.OpenFile,
		newGit:      func(log *slog.Logger) git { return execute.ExecGit{Exec: gitclient.Exec{Log: log}} },
		remoteFor: func(r githubrepo.Repo) string {
			if p, ok := remotes[r.Name()]; ok {
				return p
			}
			return "/no/such/remote"
		},
		probePi:    func() api.HealthPi { return api.HealthPi{Available: true, Detail: "/bin/pi"} },
		shutdown:   (*http.Server).Shutdown,
		executable: func() (string, error) { return "/opt/harness/bin/harness-server", nil },
		environ:    func() []string { return []string{"HARNESS_ENV=test"} },
		newRestart: func(cfg systemrestart.Config, log *slog.Logger) httpserver.SystemRestart {
			return systemrestart.NewService(cfg, log)
		},
		newOnboarding: func(cfg onboarding.Config) httpserver.Onboarder { return onboarding.New(cfg) },
		runUpdater:    func(string) int { return 1 },
		syncSkills:    skills.Reconcile,
	}
	return d, addrs
}

// jsonRecords parses JSON-format log output, one object per line.
func jsonRecords(t *testing.T, out string) []map[string]any {
	t.Helper()
	var recs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("line %q is not one JSON object: %v", line, err)
		}
		recs = append(recs, rec)
	}
	return recs
}

func byMsg(recs []map[string]any, msg string) []map[string]any {
	var out []map[string]any
	for _, r := range recs {
		if r["msg"] == msg {
			out = append(out, r)
		}
	}
	return out
}

type running struct {
	addr   string
	cancel context.CancelFunc
	done   chan int
	stderr *syncBuffer
	// stopped is set by the first stop; later ones do nothing.
	stopped bool
}

func start(t *testing.T, args []string, d deps, addrs chan string) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{cancel: cancel, done: make(chan int, 1), stderr: &syncBuffer{}}
	go func() { r.done <- run(ctx, args, r.stderr, d) }()
	select {
	case r.addr = <-addrs:
	case code := <-r.done:
		cancel()
		t.Fatalf("run exited early with %d: %s", code, r.stderr.String())
	case <-time.After(30 * time.Second):
		cancel()
		t.Fatal("server did not start")
	}
	return r
}

func (r *running) stop(t *testing.T) {
	t.Helper()
	if r.stopped {
		return
	}
	r.stopped = true
	r.cancel()
	select {
	case code := <-r.done:
		if code != 0 {
			t.Fatalf("exit code = %d: %s", code, r.stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func health(t *testing.T, addr string) (int, api.Health) {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var h api.Health
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, h
}

func TestRun_ReposRegisteredAndServed(t *testing.T) {
	home := t.TempDir()
	remotes := map[string]string{
		"acme/tools":  testgit.Bare(t, "main", testgit.HarnessFiles),
		"other/tools": testgit.Bare(t, "main", testgit.HarnessFiles),
	}
	d, addrs := testDeps(remotes)
	r := start(t, []string{
		"-home", home, "-agents", "2", "-log-format", "json", "-log-level", "debug",
		"-repos", "https://github.com/other/tools, https://github.com/acme/tools",
	}, d, addrs)

	code, h := health(t, r.addr)
	if code != http.StatusOK || h.Status != api.HealthStatusOk {
		t.Fatalf("health %d %+v", code, h)
	}
	if h.Store.Path != filepath.Join(home, "store", "harness.db") {
		t.Errorf("store path = %q", h.Store.Path)
	}
	if h.Logs.Root == nil || *h.Logs.Root != filepath.Join(home, "runs") {
		t.Errorf("logs root = %v", h.Logs.Root)
	}
	serverLog := filepath.Join(home, "logs", "server.log")
	if h.Logs.Server != serverLog {
		t.Errorf("logs server = %q", h.Logs.Server)
	}
	var got []string
	for _, p := range h.Projects {
		got = append(got, p.Name)
	}
	if !reflect.DeepEqual(got, []string{"other/tools", "acme/tools"}) {
		t.Fatalf("projects = %v", got)
	}
	if len(h.Models) != 0 {
		t.Errorf("health models = %v, want empty", h.Models)
	}

	bresp, err := http.Get("http://" + r.addr + "/boards")
	if err != nil {
		t.Fatal(err)
	}
	var snap api.BoardsSnapshot
	if err := json.NewDecoder(bresp.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	bresp.Body.Close()
	if bresp.StatusCode != http.StatusOK || len(snap.Projects) != 2 || snap.Projects[0].Name != "other/tools" ||
		len(snap.Projects[0].Boards) != 1 || snap.Projects[0].Boards[0].Id != "build" || snap.Projects[0].Boards[0].State != api.BoardStateValid {
		t.Fatalf("GET /boards %d %+v", bresp.StatusCode, snap)
	}

	resp, err := http.Post("http://"+r.addr+"/projects", "application/json",
		strings.NewReader(`{"url":"https://github.com/acme/tools.git"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /projects existing = %d", resp.StatusCode)
	}

	resp, err = http.Post("http://"+r.addr+"/cards", "application/json",
		strings.NewReader(`{"project":"acme/tools","board":"build","template":"story","submit":true,"content":"---\ntitle: Card\n---\n## Scope\n\n"}`))
	if err != nil {
		t.Fatal(err)
	}
	var created api.Card
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || created.Position.Column != "intake" || created.Body != "## Scope\n\n" {
		t.Fatalf("POST /cards = %d %+v", resp.StatusCode, created)
	}
	cresp, err := http.Get("http://" + r.addr + "/cards/" + created.Id[:8])
	if err != nil {
		t.Fatal(err)
	}
	cresp.Body.Close()
	if cresp.StatusCode != http.StatusOK {
		t.Fatalf("GET /cards/{prefix} = %d", cresp.StatusCode)
	}
	waitBoards(t, r.addr, func(s api.BoardsSnapshot) bool {
		doing := s.Projects[1].Boards[0].Columns[0].Doing
		return len(doing) == 1 && doing[0].Id == created.Id
	})
	r.stop(t)

	first := r.stderr.String()
	recs := jsonRecords(t, first)
	if clones := byMsg(recs, "clone"); len(clones) != 2 || clones[0]["project"] != "other/tools" ||
		clones[0]["dir"] != filepath.Join(home, "repos", "other", "tools") || clones[0]["level"] != "INFO" {
		t.Errorf("clone records = %v", clones)
	}
	if s := byMsg(recs, "store opened"); len(s) != 1 || s[0]["from_version"] != float64(0) || s[0]["to_version"] != float64(12) {
		t.Errorf("store opened = %v", s)
	}
	if p := byMsg(recs, "pi probed"); len(p) != 1 || p[0]["found"] != true || p[0]["path"] != "/bin/pi" {
		t.Errorf("pi probed = %v", p)
	}
	if p := byMsg(recs, "runner probed"); len(p) != 1 || p[0]["found"] != false || p[0]["path"] != "/opt/harness/bin/harness-runner" {
		t.Errorf("runner probed = %v", p)
	}
	if c := byMsg(recs, "server config loaded"); len(c) != 1 || c[0]["path"] != filepath.Join(home, "server.yaml") {
		t.Errorf("server config loaded = %v", c)
	}
	if s := byMsg(recs, "server started"); len(s) != 1 || s[0]["listen"] != r.addr || s[0]["home"] != home ||
		s[0]["agents"] != float64(2) || s[0]["log_level"] != "debug" {
		t.Errorf("server started = %v", s)
	}
	if len(byMsg(recs, "git")) == 0 {
		t.Error("debug level should log git command lines")
	}
	if len(byMsg(recs, "server stopping")) != 1 || len(byMsg(recs, "server stopped")) != 1 {
		t.Errorf("missing stop records:\n%s", first)
	}
	if len(byMsg(recs, "coordinator started")) != 1 || len(byMsg(recs, "coordinator stopped")) != 1 ||
		strings.Index(first, `"coordinator stopped"`) > strings.Index(first, `"server stopped"`) {
		t.Errorf("the coordinator must stop before the server reports it has:\n%s", first)
	}
	if moved := byMsg(recs, "card moved"); len(moved) != 1 || moved[0]["to"] != "intake/doing" {
		t.Errorf("card moved = %v", moved)
	}
	file, err := os.ReadFile(serverLog)
	if err != nil {
		t.Fatal(err)
	}
	if string(file) != first {
		t.Errorf("server.log differs from stderr:\nfile:\n%s\nstderr:\n%s", file, first)
	}

	// Restart without --repos at the default level: projects keep their ids and each is pulled.
	testgit.Commit(t, remotes["acme/tools"], "main", "NEW.md", "x")
	d2, addrs2 := testDeps(remotes)
	r2 := start(t, []string{"-home", home, "-log-format", "json"}, d2, addrs2)
	_, h2 := health(t, r2.addr)
	if len(h2.Projects) != 2 || h2.Projects[0].Id != h.Projects[0].Id {
		t.Fatalf("after restart projects = %+v", h2.Projects)
	}
	r2.stop(t)

	recs2 := jsonRecords(t, r2.stderr.String())
	pulls := map[string]map[string]any{}
	for _, p := range byMsg(recs2, "pull") {
		pulls[p["project"].(string)] = p
	}
	if p := pulls["acme/tools"]; p == nil || p["up_to_date"] != false || p["from"] == p["to"] {
		t.Errorf("changed pull = %v", p)
	}
	if p := pulls["other/tools"]; p == nil || p["up_to_date"] != true {
		t.Errorf("unchanged pull = %v", p)
	}
	if len(byMsg(recs2, "git")) != 0 {
		t.Error("info level must not log git command lines")
	}
	if s := byMsg(recs2, "store opened"); len(s) != 1 || s[0]["from_version"] != float64(12) || s[0]["to_version"] != float64(12) {
		t.Errorf("store opened on restart = %v", s)
	}
	file, _ = os.ReadFile(serverLog)
	if string(file) != first+r2.stderr.String() {
		t.Error("server.log should append across restarts")
	}
}

// waitBoards polls GET /boards until ok accepts the snapshot.
func waitBoards(t *testing.T, addr string, ok func(api.BoardsSnapshot) bool) api.BoardsSnapshot {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/boards")
		if err != nil {
			t.Fatal(err)
		}
		var snap api.BoardsSnapshot
		err = json.NewDecoder(resp.Body).Decode(&snap)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if ok(snap) {
			return snap
		}
		if time.Now().After(deadline) {
			t.Fatalf("boards never matched: %+v", snap)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// postCard sends body to path and decodes the card it returns, failing unless status matches.
func postCard(t *testing.T, addr, path, body string, status int) api.Card {
	t.Helper()
	resp, err := http.Post("http://"+addr+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var c api.Card
	_ = json.NewDecoder(resp.Body).Decode(&c)
	if resp.StatusCode != status {
		t.Fatalf("POST %s = %d, want %d", path, resp.StatusCode, status)
	}
	return c
}

func TestRun_HumanColumnsAnsweredToClosed(t *testing.T) {
	files := map[string]string{}
	for k, v := range testgit.HarnessFiles {
		files[k] = v
	}
	files[".ai-harness/boards/build.board.yaml"] = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    gates:
      - { id: review, type: human }
  - id: approve
    wip: 1
    action: { type: human }
`
	d, addrs := testDeps(map[string]string{"acme/tools": testgit.Bare(t, "main", files)})
	r := start(t, []string{"-home", t.TempDir(), "-log-format", "json", "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	newCard := `{"board":"build","template":"story","submit":true,"content":"---\ntitle: Card\n---\n"}`
	a := postCard(t, r.addr, "/cards", newCard, http.StatusCreated).Id
	b := postCard(t, r.addr, "/cards", newCard, http.StatusCreated).Id
	answer := func(id string) api.Card {
		return postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"fine"}`, http.StatusOK)
	}
	inSub := func(id, column, sub string) func(api.BoardsSnapshot) bool {
		return func(s api.BoardsSnapshot) bool {
			b := s.Projects[0].Boards[0]
			if column == "closed" {
				return containsCard(b.Closed, id)
			}
			for _, c := range b.Columns {
				if c.Id == column {
					return containsCard(map[string][]api.CardRef{"ready": c.Ready, "doing": c.Doing, "done": c.Done, "published": c.Published}[sub], id)
				}
			}
			return false
		}
	}

	waitBoards(t, r.addr, inSub(b, "intake", "doing"))
	if c := answer(a); c.Awaiting != "review" {
		t.Fatalf("after the action answer, awaiting = %q", c.Awaiting)
	}
	answer(a)
	waitBoards(t, r.addr, inSub(a, "approve", "doing"))

	answer(b)
	answer(b)
	waitBoards(t, r.addr, inSub(b, "intake", "published"))

	answer(a)
	waitBoards(t, r.addr, inSub(a, "closed", ""))
	waitBoards(t, r.addr, inSub(b, "approve", "doing"))
	answer(b)
	waitBoards(t, r.addr, inSub(b, "closed", ""))
	postCard(t, r.addr, "/cards/"+b+"/answer", `{"outcome":"pass","note":"again"}`, http.StatusConflict)
}

// commandBoard is intake (human) then check: a command action that records a fact and a command
// gate that fails any card whose file says fail-me, with two attempts.
const commandBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: check
    wip: unlimited
    action:
      type: command
      attempts: 2
      run: |
        echo '{"summary":"checked","facts":{"checked":"yes"}}' > "$HARNESS_OUTPUT"
        echo '- [x] checked' >> "$HARNESS_CARD"
    gates:
      - id: verify
        type: command
        run: |
          if grep -q fail-me "$HARNESS_CARD"; then echo failing; exit 1; fi
    publish:
      type: command
      run: |
        echo '{"summary":"shipped"}' > "$HARNESS_OUTPUT"
`

func commandRepo(t *testing.T, boardYAML string) map[string]string {
	files := map[string]string{}
	for k, v := range testgit.HarnessFiles {
		files[k] = v
	}
	files[".ai-harness/boards/build.board.yaml"] = boardYAML
	return map[string]string{"acme/tools": testgit.Bare(t, "main", files)}
}

func getCard(t *testing.T, addr, id string) api.Card {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/cards/" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var c api.Card
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

// waitCard polls GET /cards/{id} until ok accepts the card.
func waitCard(t *testing.T, addr, id string, ok func(api.Card) bool) api.Card {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		c := getCard(t, addr, id)
		if ok(c) {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("card never matched: %+v\nlast run: %+v", c, c.LastRun)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func closed(c api.Card) bool { return c.Position.Column == "closed" }

func TestRun_CommandColumn(t *testing.T) {
	home := t.TempDir()
	d, addrs := testDeps(commandRepo(t, commandBoard))
	r := start(t, []string{"-home", home, "-agents", "1", "-log-format", "json", "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	submit := func(body string) string {
		content, _ := json.Marshal("---\ntitle: t\n---\n" + body + "\n")
		id := postCard(t, r.addr, "/cards", `{"board":"build","template":"story","submit":true,"content":`+string(content)+`}`, http.StatusCreated).Id
		waitCard(t, r.addr, id, func(c api.Card) bool { return c.Awaiting == "action" })
		postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"go"}`, http.StatusOK)
		return id
	}

	a := submit("fine")
	c := waitCard(t, r.addr, a, closed)
	if c.Facts["checked"] != "yes" || c.LastRun == nil || c.LastRun.Step != "publish" || c.LastRun.Outcome != "ok" || c.LastRun.Summary != "shipped" {
		t.Fatalf("passing card = %+v %+v", c.Facts, c.LastRun)
	}
	if !strings.HasSuffix(c.Body, "fine\n- [x] checked\n") || c.Revision != 2 {
		t.Errorf("the action's card edit was not taken back: revision %d\n%s", c.Revision, c.Body)
	}
	if _, err := os.Stat(c.LastRun.Log); err != nil {
		t.Errorf("run log: %v", err)
	}

	b := submit("fail-me")
	c = waitCard(t, r.addr, b, func(c api.Card) bool { return c.Failed })
	if c.Attempts != 2 || c.Position.Column != "check" || c.LastRun.Outcome != "stuck" || c.LastRun.ExitCode == nil || *c.LastRun.ExitCode != 1 {
		t.Fatalf("failing card = %+v %+v", c, c.LastRun)
	}
	if log, _ := os.ReadFile(c.LastRun.Log); string(log) != "failing\n" {
		t.Errorf("failing log = %q", log)
	}

	// The failed card holds the only workspace, so the next card waits in ready until it is
	// restarted.
	next := submit("fine")
	waitBoards(t, r.addr, func(s api.BoardsSnapshot) bool {
		return containsCard(s.Projects[0].Boards[0].Columns[1].Ready, next)
	})
	postCard(t, r.addr, "/cards/"+next+"/restart", "", http.StatusConflict)
	if c := postCard(t, r.addr, "/cards/"+b[:8]+"/restart", "", http.StatusOK); c.Failed || c.Attempts != 0 {
		t.Errorf("restarted = %+v", c)
	}
	waitCard(t, r.addr, next, closed)
	waitCard(t, r.addr, b, func(c api.Card) bool { return c.Failed })
	order := func(msg, card string) int {
		for i, rec := range jsonRecords(t, r.stderr.String()) {
			if rec["msg"] == msg && rec["card"] == card {
				return i
			}
		}
		return -1
	}
	if restarted, bound := order("card restarted", b), order("workspace bound", next); restarted < 0 || bound < restarted {
		t.Errorf("a card started past the workspace cap: restarted at %d, bound at %d", restarted, bound)
	}

	entries, err := os.ReadDir(filepath.Join(home, "workspaces", "acme", "tools"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "ws1" {
		t.Errorf("workspaces = %v %v", entries, err)
	}
	recs := jsonRecords(t, r.stderr.String())
	if f := byMsg(recs, "card failed"); len(f) != 2 || f[0]["card"] != b {
		t.Errorf("card failed = %v", f)
	}
	if len(byMsg(recs, "workspace created")) != 1 || len(byMsg(recs, "card restarted")) != 1 {
		t.Errorf("workspace and restart records missing")
	}
}

// cardGateBoard is intake (a human action with a card gate on estimate) then fix: a command
// action, tried twice, whose card gate needs a Scope. The action keeps each requirements file and
// card it is given under $SYSTEM_HOME, and fills in Scope only when told what is unmet.
const cardGateBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    gates:
      - { id: shape, type: card, require: { fields: [estimate] } }
  - id: fix
    wip: unlimited
    action:
      type: command
      attempts: 2
      run: |
        n=1; [ -e "$SYSTEM_HOME/seen-1.json" ] && n=2
        cp "$HARNESS_REQUIREMENTS" "$SYSTEM_HOME/seen-$n.json"
        cp "$HARNESS_CARD" "$SYSTEM_HOME/seen-$n.md"
        if grep -q '"unmet"' "$HARNESS_REQUIREMENTS"; then printf 'Fixed.\n' >> "$HARNESS_CARD"; fi
    gates:
      - { id: done, type: card, require: { sections: [Scope] } }
`

func TestRun_CardGates(t *testing.T) {
	home := t.TempDir()
	d, addrs := testDeps(commandRepo(t, cardGateBoard))
	r := start(t, []string{"-home", home, "-log-format", "json", "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	id := postCard(t, r.addr, "/cards", `{"board":"build","template":"story","submit":true,"content":"---\ntitle: Card\n---\n## Scope\n\n"}`, http.StatusCreated).Id
	waitCard(t, r.addr, id, func(c api.Card) bool { return c.Awaiting == "action" })
	postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"go"}`, http.StatusOK)
	c := waitCard(t, r.addr, id, func(c api.Card) bool { return c.Awaiting == "action" && c.LastRun != nil })
	if c.Attempts != 0 || c.LastRun.Kind != "gate" || c.LastRun.Step != "shape" || c.LastRun.Outcome != "stuck" ||
		c.LastRun.Summary != `field "estimate" is missing` || c.LastRun.Log != "" || c.LastRun.ExitCode != nil {
		t.Fatalf("after the failed human check: attempts %d last run %+v", c.Attempts, c.LastRun)
	}

	req, _ := http.NewRequest(http.MethodPut, "http://"+r.addr+"/cards/"+id+"/content",
		strings.NewReader(`{"content":"---\nestimate: m\n---\n## Scope\n\n"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("edit in the flow = %d", resp.StatusCode)
	}
	postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"estimated"}`, http.StatusOK)

	c = waitCard(t, r.addr, id, closed)
	if c.Attempts != 0 || !strings.HasSuffix(c.Body, "## Scope\n\nFixed.\n") || c.LastRun.Step != "done" || c.LastRun.Outcome != "ok" {
		t.Errorf("closed card = attempts %d body %q last run %+v", c.Attempts, c.Body, c.LastRun)
	}

	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(home, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var first, retry requirements.Requirements
	if err := json.Unmarshal(read("seen-1.json"), &first); err != nil || first.Unmet != nil || len(first.Gates) != 1 || first.Gates[0].ID != "done" {
		t.Errorf("first requirements = %s %v", read("seen-1.json"), err)
	}
	if err := json.Unmarshal(read("seen-2.json"), &retry); err != nil {
		t.Fatal(err)
	}
	front, body, err := cardfile.Parse(read("seen-2.md"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{`done: section "Scope" is empty`}; !reflect.DeepEqual(retry.Unmet, want) || !reflect.DeepEqual(retry.CheckAll(front.Fields(), body, front.Title()), want) {
		t.Errorf("retry unmet = %v, card check = %v", retry.Unmet, retry.CheckAll(front.Fields(), body, front.Title()))
	}

	checked := byMsg(jsonRecords(t, r.stderr.String()), "card checked")
	var outcomes []string
	for _, rec := range checked {
		outcomes = append(outcomes, fmt.Sprint(rec["column"], " ", rec["outcome"]))
	}
	if want := []string{"intake stuck", "intake ok", "fix stuck", "fix ok"}; !reflect.DeepEqual(outcomes, want) {
		t.Errorf("card checked = %v", outcomes)
	}
}

func TestRun_RestartRequeuesInterruptedRun(t *testing.T) {
	home := t.TempDir()
	slow := strings.Replace(commandBoard, `echo '{"summary":"checked","facts":{"checked":"yes"}}' > "$HARNESS_OUTPUT"`, "sleep 30", 1)
	remotes := commandRepo(t, slow)
	args := []string{"-home", home, "-log-format", "json", "-repos", "https://github.com/acme/tools"}
	d, addrs := testDeps(remotes)
	r := start(t, args, d, addrs)
	id := postCard(t, r.addr, "/cards", `{"board":"build","template":"story","submit":true,"content":"---\ntitle: Card\n---\n"}`, http.StatusCreated).Id
	waitCard(t, r.addr, id, func(c api.Card) bool { return c.Awaiting == "action" })
	postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"go"}`, http.StatusOK)
	run := waitCard(t, r.addr, id, func(c api.Card) bool { return c.Running == "action" }).LastRun.Id
	began := time.Now()
	r.stop(t)
	if time.Since(began) > 10*time.Second {
		t.Error("stopping did not kill the run")
	}

	d2, addrs2 := testDeps(remotes)
	r2 := start(t, args, d2, addrs2)
	defer r2.stop(t)
	c := waitCard(t, r2.addr, id, func(c api.Card) bool { return c.Running == "action" && c.LastRun.Id != run })
	if c.Position.Column != "check" {
		t.Errorf("requeued card = %+v", c.Position)
	}
	recs := jsonRecords(t, r2.stderr.String())
	if i := byMsg(recs, "run interrupted"); len(i) != 1 || i[0]["run_id"] != run {
		t.Errorf("run interrupted = %v", i)
	}
	if w := byMsg(recs, "workspace released"); len(w) != 1 || w[0]["card"] != id || w[0]["workspace"] != "ws1" {
		t.Errorf("workspace released = %v", w)
	}
	if w := byMsg(recs, "workspace bound"); len(w) != 1 || w[0]["workspace"] != "ws1" {
		t.Errorf("the requeued card did not get its workspace back: %v", w)
	}
}

func containsCard(refs []api.CardRef, id string) bool {
	for _, r := range refs {
		if r.Id == id {
			return true
		}
	}
	return false
}

func TestRun_PullFailureWarnsAndKeepsServing(t *testing.T) {
	home := t.TempDir()
	remotes := map[string]string{"acme/tools": testgit.Bare(t, "main", testgit.HarnessFiles)}
	d, addrs := testDeps(remotes)
	r := start(t, []string{"-home", home, "-repos", "https://github.com/acme/tools"}, d, addrs)
	r.stop(t)

	os.RemoveAll(remotes["acme/tools"])
	d2, addrs2 := testDeps(remotes)
	d2.probePi = func() api.HealthPi { return api.HealthPi{Available: false, Detail: "pi not found on PATH"} }
	d2.executable = func() (string, error) { return "", errors.New("no /proc") }
	r2 := start(t, []string{"-home", home, "-log-format", "json"}, d2, addrs2)
	code, h := health(t, r2.addr)
	r2.stop(t)
	if code != http.StatusOK || h.Projects[0].State != "error" {
		t.Fatalf("health %d %+v", code, h)
	}
	recs := jsonRecords(t, r2.stderr.String())
	if w := byMsg(recs, "pull failed"); len(w) != 1 || w[0]["level"] != "WARN" || w[0]["project"] != "acme/tools" {
		t.Errorf("pull failed = %v", w)
	}
	if p := byMsg(recs, "pi probed"); len(p) != 1 || p[0]["found"] != false || p[0]["path"] != "" {
		t.Errorf("pi probed = %v", p)
	}
	if p := byMsg(recs, "runner probed"); len(p) != 1 || p[0]["path"] != "harness-runner" {
		t.Errorf("runner probed = %v", p)
	}
}

func TestRun_SessionIdlePrecedenceAndHealthSessions(t *testing.T) {
	cases := []struct {
		name       string
		config     string
		args       []string
		want       string
		wantModels []string
	}{
		{"default", "", nil, "15m0s", []string{}},
		{"config", "session_idle: 30m\nmodels:\n  fast: litellm/haiku\n", nil, "30m0s", []string{"fast"}},
		{"flag overrides config", "session_idle: 30m\n", []string{"-session-idle", "5m"}, "5m0s", []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			if tc.config != "" {
				if err := os.WriteFile(filepath.Join(home, "server.yaml"), []byte(tc.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			d, addrs := testDeps(map[string]string{})
			args := append([]string{"-home", home, "-log-format", "json"}, tc.args...)
			r := start(t, args, d, addrs)
			code, h := health(t, r.addr)
			if code != http.StatusOK || h.Sessions == nil || len(h.Sessions) != 0 {
				t.Errorf("health = %d sessions=%v, want 200 empty non-nil", code, h.Sessions)
			}
			if len(h.Models) != len(tc.wantModels) || (len(tc.wantModels) > 0 && !reflect.DeepEqual(h.Models, tc.wantModels)) {
				t.Errorf("health models = %v, want %v", h.Models, tc.wantModels)
			}
			r.stop(t)
			recs := jsonRecords(t, r.stderr.String())
			started := byMsg(recs, "server started")
			if len(started) != 1 || started[0]["session_idle"] != tc.want {
				t.Errorf("server started = %v, want session_idle=%s", started, tc.want)
			}
		})
	}
}

func TestRun_ShutdownFailureWarns(t *testing.T) {
	d, addrs := testDeps(nil)
	d.shutdown = func(*http.Server, context.Context) error { return errors.New("stuck") }
	r := start(t, []string{"-home", t.TempDir()}, d, addrs)
	r.stop(t)
	out := r.stderr.String()
	if !strings.Contains(out, "level=WARN msg=\"shutdown failed\" err=stuck") || !strings.Contains(out, "msg=\"server stopped\"") {
		t.Errorf("stderr = %s", out)
	}
}

func TestRun_ReconcilesSkillsOnStart(t *testing.T) {
	home := t.TempDir()
	skillsDir := filepath.Join(home, "skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	unmanagedPath := filepath.Join(skillsDir, "operator.txt")
	if err := os.WriteFile(unmanagedPath, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, addrs := testDeps(map[string]string{})
	r := start(t, []string{"-home", home, "-log-format", "json"}, d, addrs)
	r.stop(t)

	recs := jsonRecords(t, r.stderr.String())
	synced := byMsg(recs, "skills synced")
	if len(synced) != 1 || synced[0]["level"] != "INFO" || synced[0]["dir"] != skillsDir ||
		synced[0]["installed"] != float64(6) || synced[0]["updated"] != float64(0) ||
		synced[0]["unchanged"] != float64(0) || synced[0]["removed"] != float64(0) ||
		synced[0]["unmanaged"] != float64(1) {
		t.Errorf("skills synced = %v", synced)
	}
	warns := byMsg(recs, "skills unmanaged file")
	if len(warns) != 1 || warns[0]["level"] != "WARN" || warns[0]["path"] != unmanagedPath {
		t.Errorf("unmanaged warning = %v", warns)
	}
	if data, err := os.ReadFile(unmanagedPath); err != nil || string(data) != "keep me" {
		t.Errorf("unmanaged file = %q, %v", data, err)
	}
	manifestPath := filepath.Join(skillsDir, "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	var m struct {
		Version int      `json:"version"`
		Files   []string `json:"files"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("manifest JSON: %v", err)
	}
	if m.Version != 1 || len(m.Files) != 6 {
		t.Errorf("manifest = %+v", m)
	}
	for _, name := range skills.Names() {
		path := filepath.Join(skillsDir, name, "SKILL.md")
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			t.Errorf("shipped skill %s: %v, %v", path, info, err)
		}
	}
}

func TestRun_StoreUnavailableStillServesHealth(t *testing.T) {
	d, addrs := testDeps(nil)
	d.openStore = func(context.Context, string) (*store.Store, error) { return nil, errors.New("disk on fire") }
	r := start(t, []string{"-home", t.TempDir()}, d, addrs)

	code, h := health(t, r.addr)
	if code != http.StatusServiceUnavailable || h.Store.Error != "disk on fire" {
		t.Fatalf("health %d %+v", code, h)
	}
	resp, err := http.Post("http://"+r.addr+"/projects", "application/json", strings.NewReader(`{"url":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("POST /projects = %d, want 503", resp.StatusCode)
	}
	bresp, err := http.Get("http://" + r.addr + "/boards")
	if err != nil {
		t.Fatal(err)
	}
	bresp.Body.Close()
	if bresp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("GET /boards = %d, want 503", bresp.StatusCode)
	}
	r.stop(t)
	if !strings.Contains(r.stderr.String(), `level=ERROR msg="store will not open"`) ||
		!strings.Contains(r.stderr.String(), `err="disk on fire"`) {
		t.Errorf("stderr = %q", r.stderr.String())
	}
}

func TestRun_Errors(t *testing.T) {
	ctx := context.Background()
	d, _ := testDeps(nil)

	cases := []struct {
		name string
		args []string
		d    func() deps
		code int
		msg  string
	}{
		{"bad flag", []string{"-not-a-flag"}, nil, 2, ""},
		{"negative agents", []string{"-agents", "-1"}, nil, 2, "--agents must be >= 0"},
		{"non-positive session idle", []string{"-session-idle", "0s"}, nil, 2, "--session-idle must be > 0"},
		{"bad log level", []string{"-log-level", "loud"}, nil, 2, "--log-level"},
		{"bad log format", []string{"-log-format", "xml"}, nil, 2, "--log-format"},
		{"log file fails", []string{"-home", t.TempDir()}, func() deps {
			dd := d
			dd.openLog = func(string) (*os.File, error) { return nil, errors.New("read-only") }
			return dd
		}, 1, "open server log: read-only"},
		{"home unresolved", nil, func() deps {
			dd := d
			dd.resolveHome = func(string, func(string) string) (string, error) { return "", errors.New("no home") }
			return dd
		}, 1, "no home"},
		{"layout fails", []string{"-home", filepath.Join(fileIn(t), "sub")}, nil, 1, "create"},
		{"skills sync fails", []string{"-home", t.TempDir()}, func() deps {
			dd := d
			dd.syncSkills = func(context.Context, string, *slog.Logger) error { return errors.New("disk full") }
			return dd
		}, 1, `level=ERROR msg="skills sync failed"`},
		{"bad server config", []string{"-home", homeWith(t, "server.yaml", "agents: -1\n")}, nil, 1, `level=ERROR msg="server config invalid"`},
		{"bad repos", []string{"-home", t.TempDir(), "-repos", "git@github.com:acme/tools.git"}, nil, 1, `level=ERROR msg="repos failed"`},
		{"requeue fails", []string{"-home", t.TempDir()}, func() deps {
			dd := d
			dd.openStore = func(ctx context.Context, path string) (*store.Store, error) {
				st, err := store.Open(ctx, path)
				if err == nil {
					_, err = st.DB().Exec(`DROP TABLE runs`)
				}
				return st, err
			}
			return dd
		}, 1, `level=ERROR msg="requeue failed"`},
		{"listen fails", []string{"-home", t.TempDir()}, func() deps {
			dd := d
			dd.listen = func(string, string) (net.Listener, error) { return nil, errors.New("bind failed") }
			return dd
		}, 1, `level=ERROR msg="listen failed"`},
		{"serve fails", []string{"-home", t.TempDir()}, func() deps {
			dd := d
			dd.listen = func(string, string) (net.Listener, error) { return brokenListener{}, nil }
			return dd
		}, 1, `level=ERROR msg="serve failed"`},
	}
	for _, tc := range cases {
		dd := d
		if tc.d != nil {
			dd = tc.d()
		}
		var stderr bytes.Buffer
		code := run(ctx, tc.args, &stderr, dd)
		if code != tc.code || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, stderr.String())
		}
	}
}

func TestServerRefusesForeignHost(t *testing.T) {
	home := t.TempDir()
	d, addrs := testDeps(map[string]string{})
	r := start(t, []string{"-home", home, "-log-format", "json"}, d, addrs)

	if code, _ := health(t, r.addr); code != http.StatusOK {
		t.Fatalf("health = %d, want 200", code)
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+r.addr+"/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var e api.Error
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || e.Error.Code != "forbidden_origin" {
		t.Fatalf("foreign Host = %d %+v, want 403 forbidden_origin", resp.StatusCode, e)
	}
	r.stop(t)

	recs := jsonRecords(t, r.stderr.String())
	refused := byMsg(recs, "request refused")
	if len(refused) != 1 || refused[0]["level"] != "WARN" || refused[0]["reason"] != "bad_host" ||
		refused[0]["method"] != "GET" || refused[0]["path"] != "/health" || refused[0]["status"] != float64(403) {
		t.Errorf("refusal = %v", refused)
	}
	if strings.Contains(r.stderr.String(), "evil.example") {
		t.Errorf("log carries the Host value:\n%s", r.stderr.String())
	}
}

func TestUIOriginFlag(t *testing.T) {
	home := t.TempDir()
	d, addrs := testDeps(map[string]string{})
	r := start(t, []string{"-home", home, "-log-format", "json",
		"-ui-origin", " http://127.0.0.1:9000 , , http://localhost:9000 "}, d, addrs)
	status := func(origin string) int {
		req, err := http.NewRequest(http.MethodGet, "http://"+r.addr+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, origin := range []string{"", "http://127.0.0.1:9000", "http://localhost:9000"} {
		if got := status(origin); got != http.StatusOK {
			t.Errorf("Origin %q: status = %d, want 200", origin, got)
		}
	}
	if got := status("http://127.0.0.1:8742"); got != http.StatusForbidden {
		t.Errorf("default UI origin with --ui-origin set: status = %d, want 403", got)
	}
	r.stop(t)
	recs := jsonRecords(t, r.stderr.String())
	refused := byMsg(recs, "request refused")
	if len(refused) != 1 || refused[0]["reason"] != "bad_origin" {
		t.Errorf("refusal = %v", refused)
	}
}

func TestSplitOrigins(t *testing.T) {
	if got := splitOrigins(""); got != nil {
		t.Errorf("empty = %v", got)
	}
	if got := splitOrigins(" a , ,b "); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestSplitRepos(t *testing.T) {
	if got := splitRepos(""); got != nil {
		t.Errorf("empty = %v", got)
	}
	if got := splitRepos(" a , ,b "); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestDefaultDeps(t *testing.T) {
	d := defaultDeps()
	if d.listen == nil || d.getenv == nil || d.resolveHome == nil || d.openStore == nil || d.openLog == nil ||
		d.probePi == nil || d.shutdown == nil || d.remoteFor != nil || d.newOnboarding == nil || d.syncSkills == nil {
		t.Fatalf("deps = %+v", d)
	}
	log := logging.Discard()
	if g, ok := d.newGit(log).(execute.ExecGit); !ok || g.Exec.Log != log {
		t.Fatalf("newGit = %#v", d.newGit(log))
	}
	if len(d.environ()) == 0 {
		t.Fatal("environ returned empty environment")
	}
	if d.newRestart(systemrestart.Config{}, log) == nil {
		t.Fatal("newRestart returned nil")
	}
	if d.newOnboarding(onboarding.Config{Log: log}) == nil {
		t.Fatal("newOnboarding returned nil")
	}
}

func TestMain_CoversEntrypoint(t *testing.T) {
	oldExit := osExit
	oldArgs := os.Args
	t.Cleanup(func() {
		osExit = oldExit
		os.Args = oldArgs
	})
	var code int
	osExit = func(c int) { code = c }
	os.Args = []string{"server", "-agents", "-1"}
	main()
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
}

// fileIn returns the path of a regular file, so creating directories beneath it fails.
func fileIn(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// homeWith is a fresh $SYSTEM_HOME holding one file.
func homeWith(t *testing.T, name, body string) string {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

type brokenListener struct{}

func (brokenListener) Accept() (net.Conn, error) { return nil, errors.New("accept broken") }
func (brokenListener) Close() error              { return nil }
func (brokenListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
}

func TestExecutableDir(t *testing.T) {
	if got := executableDir(func() (string, error) { return "/opt/harness/bin/harness-server", nil }); got != "/opt/harness/bin" {
		t.Errorf("dir = %q", got)
	}
	if got := executableDir(func() (string, error) { return "", errors.New("no /proc") }); got != "" {
		t.Errorf("dir = %q, want empty when the executable is unknown", got)
	}
}

// commitFilesAt writes files in dir and commits them with a fixed committer and author date.
func commitFilesAt(t *testing.T, dir string, at time.Time, subject string, files map[string]string) string {
	t.Helper()
	for name, body := range files {
		testgit.Write(t, filepath.Join(dir, name), body)
	}
	testgit.Run(t, dir, "add", "-A")
	cmd := exec.Command("git", "-c", "commit.gpgsign=false", "commit", "-m", subject)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_AUTHOR_DATE="+at.Format(time.RFC3339), "GIT_COMMITTER_DATE="+at.Format(time.RFC3339))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("commit %q: %v: %s", subject, err, out)
	}
	return strings.TrimSpace(testgit.Run(t, dir, "rev-parse", "HEAD"))
}

func TestRun_ReportIncludesInstructionMarkers(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	testgit.Run(t, root, "init", "-b", "main", work)
	for name, body := range testgit.HarnessFiles {
		testgit.Write(t, filepath.Join(work, name), body)
	}
	testgit.Run(t, work, "add", "-A")
	testgit.Run(t, work, "-c", "commit.gpgsign=false", "commit", "-m", "init")
	from := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	inside := from.Add(time.Hour)

	commitFilesAt(t, work, from.Add(-time.Second), "before window", map[string]string{".ai-harness/old.yaml": "old\n"})
	shaFrom := commitFilesAt(t, work, from, "at from", map[string]string{"AGENTS.md": "agents\n"})
	shaInside := commitFilesAt(t, work, inside, "inside all", map[string]string{
		"AGENTS.md": "agents2\n", ".ai-harness/marker.yaml": "marker\n",
		".pi/skills/demo/SKILL.md": "skill\n",
	})
	commitFilesAt(t, work, from.Add(2*time.Hour), "unrelated", map[string]string{"docs/note.md": "note\n"})
	commitFilesAt(t, work, to, "at to", map[string]string{"AGENTS.md": "agents3\n"})
	commitFilesAt(t, work, to.Add(time.Second), "after window", map[string]string{".ai-harness/late.yaml": "late\n"})
	bare := filepath.Join(root, "remote.git")
	testgit.Run(t, root, "clone", "--bare", work, bare)

	home := t.TempDir()
	d, addrs := testDeps(map[string]string{"acme/tools": bare})
	r := start(t, []string{"-home", home, "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	url := fmt.Sprintf("http://%s/report?project=acme/tools&board=build&from=%s&to=%s",
		r.addr, from.Format(time.RFC3339), to.Format(time.RFC3339))
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got api.Report
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /report = %d %+v", resp.StatusCode, got)
	}
	if got.MarkersError != "" {
		t.Errorf("markers_error = %q, want empty", got.MarkersError)
	}
	want := []api.ReportMarker{
		{Sha: shaFrom, At: from, Subject: "at from", Paths: []api.ReportMarkerPaths{"AGENTS.md"}},
		{Sha: shaInside, At: inside, Subject: "inside all",
			Paths: []api.ReportMarkerPaths{".ai-harness", ".pi/skills", "AGENTS.md"}},
	}
	if len(got.Markers) != len(want) {
		t.Fatalf("markers = %+v, want %+v", got.Markers, want)
	}
	for i := range want {
		g, w := got.Markers[i], want[i]
		if g.Sha != w.Sha || !g.At.Equal(w.At) || g.Subject != w.Subject || !reflect.DeepEqual(g.Paths, w.Paths) {
			t.Errorf("marker[%d] = %+v, want %+v", i, g, w)
		}
	}
}

type stubSystemRestart struct {
	mu      sync.Mutex
	logPath string
	err     error
	calls   int
	got     systemrestart.Handshake
}

func (s *stubSystemRestart) Accept(h systemrestart.Handshake) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.got = h
	return s.logPath, s.err
}

func TestRun_SystemRestartAcceptedShutsDownGracefully(t *testing.T) {
	home := t.TempDir()
	d, addrs := testDeps(map[string]string{})
	svc := &stubSystemRestart{logPath: filepath.Join(home, "logs", "restart.log")}
	d.newRestart = func(cfg systemrestart.Config, log *slog.Logger) httpserver.SystemRestart {
		return svc
	}
	r := start(t, []string{"-home", home, "-log-format", "json"}, d, addrs)
	req, err := http.NewRequest(http.MethodPost, "http://"+r.addr+"/system/restart", strings.NewReader(`{"path":"/etc/passwd"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Harness-UI-PID", fmt.Sprint(os.Getpid()))
	req.Header.Set("X-Harness-UI-Port", "8742")
	req.Header.Set("X-Harness-UI-Addr", "127.0.0.1:8741")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var body api.SystemRestart
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || body.Status != api.SystemRestartStatusRestarting ||
		body.Log != filepath.Join(home, "logs", "restart.log") {
		t.Fatalf("POST /system/restart = %d %+v", resp.StatusCode, body)
	}
	var code int
	select {
	case code = <-r.done:
		r.stopped = true
	case <-time.After(10 * time.Second):
		r.cancel()
		t.Fatal("server did not shut down after accepted restart")
	}
	if code != 0 {
		t.Fatalf("exit code = %d: %s", code, r.stderr.String())
	}
	svc.mu.Lock()
	calls, got := svc.calls, svc.got
	svc.mu.Unlock()
	if calls != 1 || got.UIPID != os.Getpid() || got.UIPort != 8742 || got.UIAddr != "127.0.0.1:8741" {
		t.Fatalf("restart calls=%d handshake=%+v", calls, got)
	}
	out := r.stderr.String()
	recs := jsonRecords(t, out)
	if len(byMsg(recs, "server restarting")) != 1 || len(byMsg(recs, "server stopped")) != 1 {
		t.Fatalf("missing restart shutdown records:\n%s", out)
	}
	if strings.Index(out, `"server restarting"`) > strings.Index(out, `"server stopped"`) {
		t.Fatalf("restarting must log before stopped:\n%s", out)
	}
	if len(byMsg(recs, "serve failed")) != 0 {
		t.Fatalf("unexpected serve failure:\n%s", out)
	}
}

func TestRun_SystemRestartWiresConfigFromRunningServer(t *testing.T) {
	home := t.TempDir()
	d, addrs := testDeps(map[string]string{})
	d.environ = func() []string { return []string{"HARNESS_ENV=test", "SECRET=not-logged"} }
	cfgCh := make(chan systemrestart.Config, 1)
	d.newRestart = func(cfg systemrestart.Config, log *slog.Logger) httpserver.SystemRestart {
		cfgCh <- cfg
		return &stubSystemRestart{logPath: cfg.LogPath}
	}
	args := []string{"-home", home, "-agents", "1", "-session-idle", "2m", "-log-format", "json"}
	r := start(t, args, d, addrs)
	var cfg systemrestart.Config
	select {
	case cfg = <-cfgCh:
	case <-time.After(10 * time.Second):
		r.cancel()
		t.Fatal("newRestart was not called")
	}
	if cfg.Executable != "/opt/harness/bin/harness-server" {
		t.Fatalf("Executable = %q", cfg.Executable)
	}
	if !reflect.DeepEqual(cfg.Args, args) {
		t.Fatalf("Args = %#v, want %#v", cfg.Args, args)
	}
	if cfg.ServerPID != os.Getpid() {
		t.Fatalf("ServerPID = %d, want %d", cfg.ServerPID, os.Getpid())
	}
	if cfg.Listen != r.addr {
		t.Fatalf("Listen = %q, want %q", cfg.Listen, r.addr)
	}
	if cfg.LogPath != filepath.Join(home, "logs", "restart.log") {
		t.Fatalf("LogPath = %q", cfg.LogPath)
	}
	if cfg.LogsDir != filepath.Join(home, "logs") {
		t.Fatalf("LogsDir = %q", cfg.LogsDir)
	}
	if !reflect.DeepEqual(cfg.Env, []string{"HARNESS_ENV=test", "SECRET=not-logged"}) {
		t.Fatalf("Env = %#v", cfg.Env)
	}
	if _, err := os.Stat(cfg.LogsDir); err != nil {
		t.Fatalf("logs dir missing: %v", err)
	}
	r.stop(t)
	if strings.Contains(r.stderr.String(), "SECRET") {
		t.Fatalf("restart env logged:\n%s", r.stderr.String())
	}
}

func TestRunMain_RestartUpdaterUsage(t *testing.T) {
	d := defaultDeps()
	d.runUpdater = func(string) int {
		t.Fatal("runUpdater called for bad usage")
		return 0
	}
	for _, args := range [][]string{
		{"__restart-updater"},
		{"__restart-updater", "one", "two"},
	} {
		var stderr bytes.Buffer
		if code := runMain(context.Background(), args, &stderr, d); code != 2 {
			t.Fatalf("args %v: code = %d, want 2", args, code)
		}
		if !strings.Contains(stderr.String(), "__restart-updater") {
			t.Fatalf("args %v: stderr = %q", args, stderr.String())
		}
	}
}

func TestRunMain_RestartUpdaterPropagatesExitCode(t *testing.T) {
	d := defaultDeps()
	var got string
	d.runUpdater = func(path string) int {
		got = path
		return 7
	}
	if code := runMain(context.Background(), []string{"__restart-updater", "/tmp/spec.json"}, &bytes.Buffer{}, d); code != 7 {
		t.Fatalf("code = %d, want 7", code)
	}
	if got != "/tmp/spec.json" {
		t.Fatalf("spec path = %q", got)
	}
	if code := updaterMode(filepath.Join(t.TempDir(), "missing.json")); code != 1 {
		t.Fatalf("updaterMode missing spec code = %d, want 1", code)
	}
	// The default updater body returns 1 before touching any process when the log cannot open.
	if code := runUpdaterSpec(systemrestart.Spec{LogPath: filepath.Join(t.TempDir(), "missing", "restart.log")}); code != 1 {
		t.Fatalf("default runUpdaterSpec code = %d, want 1", code)
	}
	old := runUpdaterSpec
	t.Cleanup(func() { runUpdaterSpec = old })
	var loaded systemrestart.Spec
	runUpdaterSpec = func(spec systemrestart.Spec) int {
		loaded = spec
		return 9
	}
	specPath := filepath.Join(t.TempDir(), "spec.json")
	mustWriteSpec(t, specPath, `{"root":"/src","server_pid":11,"ui_pid":22,"log_path":"/src/logs/restart.log"}`)
	if code := updaterMode(specPath); code != 9 {
		t.Fatalf("updaterMode code = %d, want 9", code)
	}
	if loaded.Root != "/src" || loaded.ServerPID != 11 || loaded.UIPID != 22 {
		t.Fatalf("loaded spec = %+v", loaded)
	}
	if _, err := os.Stat(specPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("spec not removed: %v", err)
	}
}

func mustWriteSpec(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
