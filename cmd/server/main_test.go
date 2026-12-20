package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/syshome"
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
		newGit:      func(log *slog.Logger) gitclient.Git { return gitclient.Exec{Log: log} },
		remoteFor: func(r githubrepo.Repo) string {
			if p, ok := remotes[r.Name()]; ok {
				return p
			}
			return "/no/such/remote"
		},
		probePi:  func() api.HealthPi { return api.HealthPi{Available: true, Detail: "/bin/pi"} },
		shutdown: (*http.Server).Shutdown,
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
		strings.NewReader(`{"project":"acme/tools","board":"build","template":"story","submit":true}`))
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
	if s := byMsg(recs, "store opened"); len(s) != 1 || s[0]["from_version"] != float64(0) || s[0]["to_version"] != float64(3) {
		t.Errorf("store opened = %v", s)
	}
	if p := byMsg(recs, "pi probed"); len(p) != 1 || p[0]["found"] != true || p[0]["path"] != "/bin/pi" {
		t.Errorf("pi probed = %v", p)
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
	if s := byMsg(recs2, "store opened"); len(s) != 1 || s[0]["from_version"] != float64(3) || s[0]["to_version"] != float64(3) {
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

	newCard := `{"board":"build","template":"story","submit":true}`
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
	postCard(t, r.addr, "/cards/"+a+"/answer", `{"outcome":"fail","note":"no"}`, http.StatusUnprocessableEntity)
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
		{"bad repos", []string{"-home", t.TempDir(), "-repos", "git@github.com:acme/tools.git"}, nil, 1, `level=ERROR msg="repos failed"`},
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
		d.probePi == nil || d.shutdown == nil || d.remoteFor != nil {
		t.Fatalf("deps = %+v", d)
	}
	log := logging.Discard()
	if g, ok := d.newGit(log).(gitclient.Exec); !ok || g.Log != log {
		t.Fatalf("newGit = %#v", d.newGit(log))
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

type brokenListener struct{}

func (brokenListener) Accept() (net.Conn, error) { return nil, errors.New("accept broken") }
func (brokenListener) Close() error              { return nil }
func (brokenListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
}
