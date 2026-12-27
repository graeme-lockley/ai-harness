package project

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

type fixture struct {
	reg      *Registry
	st       *store.Store
	reposDir string
	remotes  map[string]string
	logs     *bytes.Buffer
}

// records returns the captured log records with message msg.
func (f *fixture) records(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(f.logs.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad record %q: %v", line, err)
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

// only asserts exactly one record with msg and returns it.
func (f *fixture) only(t *testing.T, msg string) map[string]any {
	t.Helper()
	recs := f.records(t, msg)
	if len(recs) != 1 {
		t.Fatalf("want one %q record, got %d:\n%s", msg, len(recs), f.logs.String())
	}
	return recs[0]
}

// newFixture maps each owner/repo to a local bare repo.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(root, "harness.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &fixture{st: st, reposDir: filepath.Join(root, "repos"), remotes: map[string]string{}, logs: &bytes.Buffer{}}
	log := slog.New(slog.NewJSONHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f.reg = New(st, gitclient.Exec{}, f.reposDir, func(r githubrepo.Repo) string {
		if p, ok := f.remotes[r.Name()]; ok {
			return p
		}
		return filepath.Join(root, "no-such-remote")
	}, log)
	return f
}

func (f *fixture) remote(t *testing.T, name string) {
	f.remotes[name] = testgit.Bare(t, "main", testgit.HarnessFiles)
}

func names(ps []Project) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

func TestNew_DefaultRemoteIsCanonicalURL(t *testing.T) {
	r := New(nil, gitclient.Exec{}, t.TempDir(), nil, logging.Discard())
	repo, _ := githubrepo.Parse("https://github.com/acme/tools.git")
	if got := r.remoteFor(repo); got != "https://github.com/acme/tools" {
		t.Fatalf("remote = %q", got)
	}
}

func TestRegister_NewThenReuse(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/tools")
	var woken []string
	f.reg.SetNotifier(func(id string) { woken = append(woken, id) })

	p, created, err := f.reg.Register(ctx, "https://github.com/acme/tools")
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if !reflect.DeepEqual(woken, []string{p.ID}) {
		t.Errorf("notified = %v", woken)
	}
	if p.Name != "acme/tools" || p.URL != "https://github.com/acme/tools" || p.ID == "" || p.State != StateServing {
		t.Fatalf("project = %+v", p)
	}
	if !reflect.DeepEqual(p.Boards, []string{"build"}) {
		t.Fatalf("boards = %v", p.Boards)
	}
	if _, err := os.Stat(filepath.Join(f.reposDir, "acme", "tools", ".ai-harness", "harness.yaml")); err != nil {
		t.Fatalf("clone missing: %v", err)
	}

	clone := f.only(t, "clone")
	if clone["level"] != "INFO" || clone["project"] != "acme/tools" || clone["url"] != "https://github.com/acme/tools" ||
		clone["dir"] != filepath.Join(f.reposDir, "acme", "tools") || len(clone["commit"].(string)) != 40 ||
		clone["duration_ms"] == nil {
		t.Errorf("clone record = %v", clone)
	}

	again, created, err := f.reg.Register(ctx, "https://github.com/acme/tools.git/")
	if err != nil || created || again.ID != p.ID {
		t.Fatalf("re-register: created=%v id=%s err=%v", created, again.ID, err)
	}

	pull := f.only(t, "pull")
	if pull["level"] != "INFO" || pull["project"] != "acme/tools" || pull["up_to_date"] != true ||
		pull["from"] != clone["commit"] || pull["to"] != clone["commit"] {
		t.Errorf("pull record = %v", pull)
	}
	regs := f.records(t, "project registered")
	if len(regs) != 2 || regs[0]["created"] != true || regs[1]["created"] != false ||
		regs[0]["project_id"] != p.ID || regs[1]["project"] != "acme/tools" || regs[0]["level"] != "INFO" {
		t.Errorf("project registered records = %v", regs)
	}
}

func TestRegister_SameRepoNameDifferentOwners(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/tools")
	f.remote(t, "other/tools")

	a, _, err := f.reg.Register(ctx, "https://github.com/acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := f.reg.Register(ctx, "https://github.com/other/tools")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || b.Position != 1 {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
}

func TestRegister_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	if _, _, err := f.reg.Register(ctx, "git@github.com:acme/tools.git"); !errors.Is(err, githubrepo.ErrInvalidURL) {
		t.Errorf("ssh url: %v", err)
	}
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/missing"); !errors.Is(err, ErrGit) {
		t.Errorf("missing remote: %v", err)
	}

	f.remotes["acme/trunk"] = testgit.Bare(t, "trunk", testgit.HarnessFiles)
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/trunk"); !errors.Is(err, ErrGit) {
		t.Errorf("no main: %v", err)
	}

	f.remotes["acme/plain"] = testgit.Bare(t, "main", map[string]string{"README.md": "x"})
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/plain"); !errors.Is(err, ErrNotHarnessProject) {
		t.Errorf("no harness.yaml: %v", err)
	}

	if _, _, err := f.reg.Register(ctx, "https://bob:s3cret@github.com/acme/tools"); !errors.Is(err, githubrepo.ErrInvalidURL) {
		t.Errorf("credentials url: %v", err)
	}

	refused := f.records(t, "registration refused")
	if len(refused) != 5 {
		t.Fatalf("want 5 refused records, got %d:\n%s", len(refused), f.logs.String())
	}
	if refused[0]["level"] != "WARN" || refused[0]["url"] != "github.com:acme/tools.git" || refused[0]["project"] != nil {
		t.Errorf("invalid url record = %v", refused[0])
	}
	if refused[1]["project"] != "acme/missing" || refused[1]["url"] != "https://github.com/acme/missing" || refused[1]["err"] == nil {
		t.Errorf("git failure record = %v", refused[1])
	}
	if refused[3]["project"] != "acme/plain" {
		t.Errorf("not harness record = %v", refused[3])
	}
	if strings.Contains(f.logs.String(), "s3cret") || strings.Contains(f.logs.String(), "bob") {
		t.Errorf("credentials logged:\n%s", f.logs.String())
	}
}

func TestRegister_WarnsOfUndefinedModels(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	files := map[string]string{
		".ai-harness/harness.yaml": "integration: branch\nboards:\n  - { id: build, priority: 1 }\n",
		".ai-harness/boards/build.board.yaml": `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: park
  - id: build
    wip: 1
    action: { type: agent, prompt: p.md, escalation: [{ model: cheap }, { model: missing }, { model: gone }] }
  - id: polish
    wip: 1
    action: { type: agent, prompt: p.md }
`,
	}
	f.remotes["acme/tools"] = testgit.Bare(t, "main", files)
	f.reg.SetModels(func(name string) bool { return name == "cheap" })
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/tools"); err != nil {
		t.Fatal(err)
	}
	recs := f.records(t, "board model undefined")
	if len(recs) != 2 || recs[0]["level"] != "WARN" || recs[0]["project"] != "acme/tools" || recs[0]["board"] != "build" ||
		recs[0]["column"] != "build" || recs[0]["model"] != "missing" || recs[1]["model"] != "gone" {
		t.Errorf("board model undefined = %v", recs)
	}

	g := newFixture(t)
	g.remotes["acme/tools"] = f.remotes["acme/tools"]
	g.reg.SetModels(func(string) bool { return true })
	if _, _, err := g.reg.Register(ctx, "https://github.com/acme/tools"); err != nil {
		t.Fatal(err)
	}
	if recs := g.records(t, "board model undefined"); len(recs) != 0 {
		t.Errorf("defined models are not logged: %v", recs)
	}
}

func TestRegister_LoadsBoards(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	files := map[string]string{
		".ai-harness/harness.yaml":            "integration: branch\nboards:\n  - { id: build, priority: 1 }\n  - { id: ideas, priority: 2 }\n",
		".ai-harness/boards/build.board.yaml": testgit.HarnessFiles[".ai-harness/boards/build.board.yaml"],
		".ai-harness/boards/ideas.board.yaml": "id: ideas\nversion: 1\nentry: nope\ncolumns:\n  - id: a\n",
	}
	f.remotes["acme/tools"] = testgit.Bare(t, "main", files)
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Boards, []string{"ideas", "build"}) {
		t.Errorf("boards = %v, want priority order", p.Boards)
	}
	if l := f.only(t, "board loaded"); l["level"] != "INFO" || l["project"] != "acme/tools" || l["board"] != "build" || l["columns"] != float64(1) {
		t.Errorf("board loaded = %v", l)
	}
	inv := f.only(t, "board invalid")
	if inv["level"] != "WARN" || inv["board"] != "ideas" || !strings.Contains(fmt.Sprint(inv["errors"]), `entry "nope"`) {
		t.Errorf("board invalid = %v", inv)
	}

	pbs, err := f.reg.Boards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pbs) != 1 || pbs[0].Project.ID != p.ID || len(pbs[0].Boards) != 2 || pbs[0].Boards[0].Valid() || !pbs[0].Boards[1].Valid() {
		t.Fatalf("boards = %+v", pbs)
	}
}

func TestRegister_InvalidConfigRefused(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remotes["acme/tools"] = testgit.Bare(t, "main", map[string]string{".ai-harness/harness.yaml": "integration: trunk\nboards: []\n"})
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/tools"); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v", err)
	}
	if ps, _ := f.reg.List(ctx); len(ps) != 0 {
		t.Errorf("invalid project was registered: %+v", ps)
	}
	if r := f.only(t, "registration refused"); !strings.Contains(r["err"].(string), "integration") {
		t.Errorf("refused = %v", r)
	}
}

func TestStart_RefreshInvalidConfigRecorded(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	testgit.Commit(t, f.remotes["acme/a"], "main", ".ai-harness/harness.yaml", "integration: trunk\nboards: []\n")
	if err := f.reg.Start(ctx, nil); err != nil {
		t.Fatal(err)
	}
	ps, _ := f.reg.List(ctx)
	if ps[0].State != StateError || !strings.Contains(ps[0].Error, "invalid harness.yaml") || len(ps[0].Boards) != 0 {
		t.Fatalf("project = %+v", ps[0])
	}
	if w := f.only(t, "project config invalid"); w["level"] != "WARN" || w["project"] != "acme/a" {
		t.Errorf("config invalid = %v", w)
	}
}

func TestBoards_StoreError(t *testing.T) {
	f := newFixture(t)
	f.st.Close()
	if _, err := f.reg.Boards(context.Background()); err == nil {
		t.Fatal("expected error on closed store")
	}
}

func TestRegister_LoadsTemplates(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	files := map[string]string{".ai-harness/templates/epic.md": "---\nid: epic\nversion: 3\n---\n"}
	for k, v := range testgit.HarnessFiles {
		files[k] = v
	}
	f.remotes["acme/tools"] = testgit.Bare(t, "main", files)
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/tools"); err != nil {
		t.Fatal(err)
	}
	d, err := f.reg.Definitions(ctx, "", "build")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Templates["story"].Valid() || d.Templates["epic"].Valid() {
		t.Errorf("templates = %+v", d.Templates)
	}
	if rec := f.only(t, "template loaded"); rec["project"] != "acme/tools" || rec["template"] != "story" {
		t.Errorf("template loaded = %v", rec)
	}
	if rec := f.only(t, "template invalid"); rec["template"] != "epic" || rec["level"] != "WARN" || rec["errors"] == nil {
		t.Errorf("template invalid = %v", rec)
	}
}

func TestStart_RefreshLoadsTemplates(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	testgit.Commit(t, f.remotes["acme/a"], "main", ".ai-harness/templates/bug.md", "---\nid: bug\nversion: 1\n---\n")
	if err := f.reg.Start(ctx, nil); err != nil {
		t.Fatal(err)
	}
	d, _ := f.reg.Definitions(ctx, "acme/a", "build")
	if !d.Templates["bug"].Valid() {
		t.Errorf("templates after refresh = %+v", d.Templates)
	}
}

func TestDefinitions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	f.remote(t, "acme/b")
	a, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}

	d, err := f.reg.Definitions(ctx, "", "build")
	if err != nil || d.Project.Name != "acme/a" || d.Board.Ref.ID != "build" {
		t.Fatalf("unique board: %+v %v", d, err)
	}
	if _, err := f.reg.Definitions(ctx, "", "ideas"); !errors.Is(err, ErrUnknownBoard) {
		t.Errorf("unknown board: %v", err)
	}
	if _, err := f.reg.Definitions(ctx, "acme/zzz", "build"); !errors.Is(err, ErrUnknownProject) || !strings.Contains(err.Error(), "acme/zzz is not registered") {
		t.Errorf("unknown project: %v", err)
	}

	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/b"); err != nil {
		t.Fatal(err)
	}
	_, err = f.reg.Definitions(ctx, "", "build")
	if !errors.Is(err, ErrAmbiguousBoard) || !strings.Contains(err.Error(), "acme/a, acme/b") {
		t.Errorf("ambiguous: %v", err)
	}
	if d, err := f.reg.Definitions(ctx, "acme/b", "build"); err != nil || d.Project.Name != "acme/b" {
		t.Errorf("qualified: %+v %v", d, err)
	}

	if d, err := f.reg.Lookup(ctx, a.ID, "build"); err != nil || d.Project.ID != a.ID || d.Templates["story"].Template.ID != "story" || d.Remote == "" {
		t.Errorf("lookup: %+v %v", d, err)
	}
	if _, err := f.reg.Lookup(ctx, a.ID, "ideas"); !errors.Is(err, ErrUnknownBoard) {
		t.Errorf("lookup unknown board: %v", err)
	}

	f.st.Close()
	if _, err := f.reg.Definitions(ctx, "", "build"); err == nil {
		t.Error("Definitions: expected store error")
	}
	if _, err := f.reg.Lookup(ctx, a.ID, "build"); err == nil {
		t.Error("Lookup: expected store error")
	}
}

func TestRegister_InsertFails(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/tools")
	if _, err := f.st.DB().Exec(`CREATE TRIGGER no_insert BEFORE INSERT ON projects BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/tools"); err == nil {
		t.Fatal("expected insert failure")
	}
}

func TestRegister_FindFails(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/tools")
	f.st.Close()
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/tools"); err == nil {
		t.Fatal("expected store failure")
	}
}

func TestStart_OrdersListedFirstAndRefreshesOthers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	for _, n := range []string{"acme/a", "acme/b", "acme/c"} {
		f.remote(t, n)
	}
	for _, n := range []string{"acme/a", "acme/b", "acme/c"} {
		if _, _, err := f.reg.Register(ctx, "https://github.com/"+n); err != nil {
			t.Fatal(err)
		}
	}

	testgit.Commit(t, f.remotes["acme/a"], "main", "NEW.md", "x")
	err := f.reg.Start(ctx, []string{
		"https://github.com/acme/c",
		"https://github.com/acme/b",
		"https://github.com/acme/c.git",
	})
	if err != nil {
		t.Fatal(err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(ps); !reflect.DeepEqual(got, []string{"acme/c", "acme/b", "acme/a"}) {
		t.Fatalf("order = %v", got)
	}
	if _, err := os.Stat(filepath.Join(f.reposDir, "acme", "a", "NEW.md")); err != nil {
		t.Fatalf("unlisted project not pulled: %v", err)
	}

	pulls := map[string]map[string]any{}
	for _, rec := range f.records(t, "pull") {
		pulls[rec["project"].(string)] = rec
	}
	a := pulls["acme/a"]
	if a == nil || a["up_to_date"] != false || a["from"] == a["to"] || len(a["to"].(string)) != 40 {
		t.Errorf("changed pull record = %v", a)
	}
	if c := pulls["acme/c"]; c == nil || c["up_to_date"] != true {
		t.Errorf("unchanged pull record = %v", c)
	}
}

func TestStart_RefreshFailureRecordedThenCleared(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}

	clone := filepath.Join(f.reposDir, "acme", "a")
	testgit.Run(t, clone, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
	if err := f.reg.Start(ctx, nil); err != nil {
		t.Fatal(err)
	}
	ps, _ := f.reg.List(ctx)
	if ps[0].State != StateError || ps[0].Error == "" {
		t.Fatalf("project = %+v, want error state", ps[0])
	}
	failed := f.only(t, "pull failed")
	if failed["level"] != "WARN" || failed["project"] != "acme/a" || failed["project_id"] != ps[0].ID || failed["err"] == nil {
		t.Errorf("pull failed record = %v", failed)
	}

	testgit.Run(t, clone, "remote", "set-url", "origin", f.remotes["acme/a"])
	if err := f.reg.Start(ctx, nil); err != nil {
		t.Fatal(err)
	}
	ps, _ = f.reg.List(ctx)
	if ps[0].State != StateServing || ps[0].Error != "" {
		t.Fatalf("project = %+v, want serving", ps[0])
	}
}

func TestStart_Errors(t *testing.T) {
	ctx := context.Background()

	f := newFixture(t)
	if err := f.reg.Start(ctx, []string{"not a url"}); !errors.Is(err, githubrepo.ErrInvalidURL) {
		t.Errorf("bad url: %v", err)
	}
	if err := f.reg.Start(ctx, []string{"https://github.com/acme/missing"}); !errors.Is(err, ErrGit) {
		t.Errorf("missing remote: %v", err)
	}

	f2 := newFixture(t)
	f2.st.Close()
	if err := f2.reg.Start(ctx, nil); err == nil {
		t.Error("expected rows error on closed store")
	}

	f3 := newFixture(t)
	f3.remote(t, "acme/a")
	if _, _, err := f3.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f3.st.DB().Exec(`CREATE TRIGGER no_move BEFORE UPDATE OF position ON projects BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if err := f3.reg.Start(ctx, nil); err == nil {
		t.Error("expected setOrder failure")
	}
}

func TestByName(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/tools")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.reg.ByName(ctx, p.Name)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != p.ID || got.Name != p.Name || got.State != StateServing ||
		!reflect.DeepEqual(got.Boards, []string{"build"}) || got.Mirror.At.IsZero() {
		t.Errorf("ByName = %+v, want %+v with boards and mirror", got, p)
	}

	if _, err := f.reg.ByName(ctx, "acme/none"); !errors.Is(err, ErrUnknownProject) || !strings.Contains(err.Error(), "acme/none is not registered") {
		t.Errorf("unknown = %v, want ErrUnknownProject", err)
	}

	f.reg.errs[p.ID] = "pull failed"
	got, err = f.reg.ByName(ctx, p.Name)
	if err != nil || got.State != StateError || got.Error != "pull failed" {
		t.Errorf("error state = %+v, %v", got, err)
	}

	f2 := newFixture(t)
	f2.st.Close()
	if _, err := f2.reg.ByName(ctx, "acme/tools"); err == nil || errors.Is(err, ErrUnknownProject) {
		t.Errorf("closed store err = %v, want a database error", err)
	}
}

func TestRegistryInspect(t *testing.T) {
	ctx := context.Background()

	t.Run("addable valid", func(t *testing.T) {
		f := newFixture(t)
		f.remote(t, "acme/tools")
		g := &stubGit{}
		f.reg.git = g
		before, err := os.ReadDir(f.reposDir)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		out, err := f.reg.Inspect(ctx, "https://github.com/acme/tools.git/")
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadDir(f.reposDir)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, after) {
			t.Errorf("reposDir changed: before %v after %v", before, after)
		}
		if out.URL != "https://github.com/acme/tools" || out.Name != "acme/tools" || out.Registered ||
			!out.Main || out.Harness != "valid" || out.Errors == nil || len(out.Errors) != 0 || out.Project != nil {
			t.Errorf("Inspect = %+v", out)
		}
		if g.remoteMainGot != f.remotes["acme/tools"] || g.cloneCalls != 1 {
			t.Errorf("remote=%q clones=%d", g.remoteMainGot, g.cloneCalls)
		}
		if _, err := os.Stat(g.cloneDir); !os.IsNotExist(err) {
			t.Errorf("temp clone %s not removed: %v", g.cloneDir, err)
		}
		if _, err := os.Stat(filepath.Join(f.reposDir, "acme", "tools")); !os.IsNotExist(err) {
			t.Errorf("Inspect wrote definition clone: %v", err)
		}
		if ps, err := f.reg.List(ctx); err != nil || len(ps) != 0 {
			t.Errorf("store changed: %v, %v", ps, err)
		}
	})

	t.Run("missing harness", func(t *testing.T) {
		f := newFixture(t)
		f.remotes["acme/empty"] = testgit.Bare(t, "main", map[string]string{"README.md": "x"})
		g := &stubGit{}
		f.reg.git = g
		out, err := f.reg.Inspect(ctx, "https://github.com/acme/empty")
		if err != nil {
			t.Fatal(err)
		}
		if !out.Main || out.Harness != "missing" || out.Errors == nil || len(out.Errors) != 0 {
			t.Errorf("Inspect = %+v", out)
		}
		if g.cloneCalls != 1 {
			t.Errorf("clones = %d", g.cloneCalls)
		}
		if _, err := os.Stat(g.cloneDir); !os.IsNotExist(err) {
			t.Errorf("temp clone not removed: %v", err)
		}
	})

	t.Run("invalid harness", func(t *testing.T) {
		f := newFixture(t)
		f.remotes["acme/bad"] = testgit.Bare(t, "main", map[string]string{
			".ai-harness/harness.yaml": "integration: nope\nboards:\n  - { id: build, priority: 1 }\n",
		})
		g := &stubGit{}
		f.reg.git = g
		out, err := f.reg.Inspect(ctx, "https://github.com/acme/bad")
		if err != nil {
			t.Fatal(err)
		}
		if out.Harness != "invalid" || len(out.Errors) == 0 || !strings.Contains(out.Errors[0], "harness.yaml") {
			t.Errorf("Inspect = %+v", out)
		}
		if _, err := os.Stat(g.cloneDir); !os.IsNotExist(err) {
			t.Errorf("temp clone not removed: %v", err)
		}
	})

	t.Run("no main never clones", func(t *testing.T) {
		f := newFixture(t)
		f.remotes["acme/trunk"] = testgit.Bare(t, "trunk", testgit.HarnessFiles)
		no := false
		g := &stubGit{main: &no}
		f.reg.git = g
		out, err := f.reg.Inspect(ctx, "https://github.com/acme/trunk")
		if err != nil {
			t.Fatal(err)
		}
		if out.Main || out.Harness != "missing" || out.Errors == nil || len(out.Errors) != 0 || out.Registered {
			t.Errorf("Inspect = %+v", out)
		}
		if g.cloneCalls != 0 {
			t.Errorf("cloned %d times with no main", g.cloneCalls)
		}
	})

	t.Run("registered uses existing clone and reads cached state", func(t *testing.T) {
		f := newFixture(t)
		f.remote(t, "acme/tools")
		p, _, err := f.reg.Register(ctx, "https://github.com/acme/tools")
		if err != nil {
			t.Fatal(err)
		}
		fixed := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
		f.reg.mirrors[p.ID] = MirrorStatus{At: fixed, Error: "mirror says"}
		f.reg.errs[p.ID] = "pull failed"
		g := &stubGit{}
		f.reg.git = g
		out, err := f.reg.Inspect(ctx, "https://github.com/acme/tools")
		if err != nil {
			t.Fatal(err)
		}
		if !out.Registered || !out.Main || out.Harness != "valid" || out.Project == nil {
			t.Fatalf("Inspect = %+v", out)
		}
		got := out.Project
		if got.ID != p.ID || got.Name != p.Name || !reflect.DeepEqual(got.Boards, []string{"build"}) ||
			got.State != StateError || got.Error != "pull failed" || !got.Mirror.At.Equal(fixed) || got.Mirror.Error != "mirror says" {
			t.Errorf("project = %+v", got)
		}
		if g.cloneCalls != 0 {
			t.Errorf("Inspected with existing clone cloned %d times", g.cloneCalls)
		}
		if f.reg.mirrors[p.ID].Error != "mirror says" || f.reg.errs[p.ID] != "pull failed" {
			t.Errorf("Inspect mutated registry state: mirror=%+v errs=%v", f.reg.mirrors[p.ID], f.reg.errs)
		}
	})

	t.Run("registered no main reads existing clone", func(t *testing.T) {
		f := newFixture(t)
		f.remote(t, "acme/tools")
		p, _, err := f.reg.Register(ctx, "https://github.com/acme/tools")
		if err != nil {
			t.Fatal(err)
		}
		no := false
		g := &stubGit{main: &no}
		f.reg.git = g
		out, err := f.reg.Inspect(ctx, "https://github.com/acme/tools")
		if err != nil {
			t.Fatal(err)
		}
		if !out.Registered || out.Main || out.Harness != "valid" || out.Project == nil || out.Project.ID != p.ID {
			t.Errorf("Inspect = %+v", out)
		}
		if g.cloneCalls != 0 {
			t.Errorf("cloned %d times with existing clone", g.cloneCalls)
		}
	})
}

func TestRegistryInspect_Errors(t *testing.T) {
	ctx := context.Background()

	f := newFixture(t)
	if _, err := f.reg.Inspect(ctx, "https://bot:ghp_secret@github.com/acme/tools.git"); !errors.Is(err, githubrepo.ErrInvalidURL) ||
		strings.Contains(err.Error(), "ghp_secret") {
		t.Errorf("invalid url err = %v", err)
	}

	f.remote(t, "acme/tools")
	f.reg.git = &stubGit{remoteMainErr: errors.New("fatal: cannot reach https://bot:ghp_secret@github.com/acme/tools.git")}
	if _, err := f.reg.Inspect(ctx, "https://github.com/acme/tools"); !errors.Is(err, ErrGit) ||
		strings.Contains(err.Error(), "ghp_secret") || !strings.Contains(err.Error(), "github.com/acme/tools.git") {
		t.Errorf("remote main err = %v", err)
	}

	g := &stubGit{cloneErr: errors.New("fatal: https://bot:ghp_secret@github.com/acme/tools.git")}
	f.reg.git = g
	if _, err := f.reg.Inspect(ctx, "https://github.com/acme/tools"); !errors.Is(err, ErrGit) ||
		strings.Contains(err.Error(), "ghp_secret") || !strings.Contains(err.Error(), "github.com/acme/tools.git") {
		t.Errorf("clone err = %v", err)
	}
	if g.cloneCalls != 1 {
		t.Errorf("cloneCalls = %d", g.cloneCalls)
	}
	if _, err := os.Stat(g.cloneDir); !os.IsNotExist(err) {
		t.Errorf("temp clone after clone failure not removed: %v", err)
	}

	origMkdir := mkdirTemp
	mkdirTemp = func(string, string) (string, error) {
		return "", errors.New("temp dir failed for https://bot:ghp_secret@github.com/acme/tools.git")
	}
	t.Cleanup(func() { mkdirTemp = origMkdir })
	f.reg.git = &stubGit{}
	if _, err := f.reg.Inspect(ctx, "https://github.com/acme/tools"); !errors.Is(err, ErrGit) ||
		strings.Contains(err.Error(), "ghp_secret") || !strings.Contains(err.Error(), "github.com/acme/tools.git") {
		t.Errorf("mkdir temp err = %v", err)
	}
	mkdirTemp = origMkdir

	// Existing definition directory with an unreadable harness path (symlink loop).
	loop := filepath.Join(f.reposDir, "acme", "loop")
	testgit.Write(t, filepath.Join(loop, ".git", "HEAD"), "ref: refs/heads/main\n")
	if err := os.MkdirAll(filepath.Join(loop, ".ai-harness"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("harness.yaml", filepath.Join(loop, ".ai-harness", "harness.yaml")); err != nil {
		t.Fatal(err)
	}
	f.remotes["acme/loop"] = testgit.Bare(t, "main", testgit.HarnessFiles)
	f.reg.git = &stubGit{}
	if _, err := f.reg.Inspect(ctx, "https://github.com/acme/loop"); !errors.Is(err, ErrGit) {
		t.Errorf("stat err = %v, want ErrGit", err)
	}

	f2 := newFixture(t)
	f2.st.Close()
	if _, err := f2.reg.Inspect(ctx, "https://github.com/acme/tools"); err == nil || errors.Is(err, ErrGit) || errors.Is(err, githubrepo.ErrInvalidURL) {
		t.Errorf("closed store err = %v", err)
	}
}

func TestRegistry_Served(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/tools")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	spec, ok, err := f.reg.Served(ctx, p.Name)
	if err != nil || !ok || spec.Name != "acme/tools" || spec.Remote != f.remotes["acme/tools"] {
		t.Errorf("Served = %+v, %v, %v", spec, ok, err)
	}
	if _, ok, err := f.reg.Served(ctx, "acme/none"); err != nil || ok {
		t.Errorf("unknown = %v, %v", ok, err)
	}
	f.reg.errs[p.ID] = "pull failed"
	if _, ok, err := f.reg.Served(ctx, p.Name); err != nil || ok {
		t.Errorf("error state = %v, %v", ok, err)
	}
	f2 := newFixture(t)
	f2.st.Close()
	if _, ok, err := f2.reg.Served(ctx, p.Name); err == nil || ok {
		t.Errorf("closed store = %v, %v", ok, err)
	}
}

func TestList_Errors(t *testing.T) {
	ctx := context.Background()

	f := newFixture(t)
	if _, err := f.st.DB().Exec(
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES (NULL, 'x/y', 'https://github.com/x/y', 0, 'serving', 't')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.reg.List(ctx); err == nil {
		t.Error("expected scan error for NULL id")
	}

	f2 := newFixture(t)
	f2.st.Close()
	if _, err := f2.reg.List(ctx); err == nil {
		t.Error("expected error on closed store")
	}
}

// stubGit clones with the real git and runs onPull during Pull, or fails with pullErr. It can
// also stub RemoteMain and Clone for Inspect tests.
type stubGit struct {
	pullErr       error
	onPull        func(dir string) (string, string, error)
	main          *bool
	remoteMainErr error
	remoteMainGot string
	cloneErr      error
	cloneDir      string
	cloneCalls    int
}

func (g *stubGit) Clone(ctx context.Context, remote, dir string) (string, error) {
	g.cloneCalls++
	g.cloneDir = dir
	if g.cloneErr != nil {
		return "", g.cloneErr
	}
	return (gitclient.Exec{}).Clone(ctx, remote, dir)
}

func (g *stubGit) Pull(ctx context.Context, dir string) (string, string, error) {
	if g.onPull != nil {
		return g.onPull(dir)
	}
	if g.pullErr != nil {
		return "", "", g.pullErr
	}
	return (gitclient.Exec{}).Pull(ctx, dir)
}

func (g *stubGit) RemoteMain(ctx context.Context, remote string) (bool, error) {
	g.remoteMainGot = remote
	if g.remoteMainErr != nil {
		return false, g.remoteMainErr
	}
	if g.main != nil {
		return *g.main, nil
	}
	return (gitclient.Exec{}).RemoteMain(ctx, remote)
}

func (g *stubGit) CommitsTouching(ctx context.Context, dir string, from, to time.Time, paths ...string) ([]gitclient.PathCommit, error) {
	return (gitclient.Exec{}).CommitsTouching(ctx, dir, from, to, paths...)
}

// within fails the test if fn does not return within d.
func within(t *testing.T, d time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s blocked", what)
	}
}

func TestRefresh_PullDoesNotBlockList(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	f.reg.git = &stubGit{onPull: func(string) (string, string, error) {
		close(started)
		<-release
		return "c0", "c0", nil
	}}

	type result struct {
		dir string
		err error
	}
	refreshed := make(chan result, 1)
	go func() {
		dir, err := f.reg.Refresh(ctx, "acme/a")
		refreshed <- result{dir, err}
	}()
	<-started
	within(t, time.Second, "List while a pull is in flight", func() {
		if _, err := f.reg.List(ctx); err != nil {
			t.Errorf("List: %v", err)
		}
	})
	within(t, time.Second, "Boards while a pull is in flight", func() {
		if _, err := f.reg.Boards(ctx); err != nil {
			t.Errorf("Boards: %v", err)
		}
	})
	close(release)
	if r := <-refreshed; r.err != nil || r.dir != filepath.Join(f.reposDir, "acme", "a") {
		t.Fatalf("refresh = %+v", r)
	}
}

func TestRefresh_SameProjectPullsSerialize(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	for _, n := range []string{"acme/a", "acme/b"} {
		f.remote(t, n)
		if _, _, err := f.reg.Register(ctx, "https://github.com/"+n); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	inFlight := map[string]int{}
	maxIn := map[string]int{}
	total, maxTotal := 0, 0
	gate := make(chan struct{})
	started := make(chan struct{}, 4)
	f.reg.git = &stubGit{onPull: func(dir string) (string, string, error) {
		mu.Lock()
		inFlight[dir]++
		total++
		if inFlight[dir] > maxIn[dir] {
			maxIn[dir] = inFlight[dir]
		}
		if total > maxTotal {
			maxTotal = total
		}
		mu.Unlock()
		started <- struct{}{}
		<-gate
		mu.Lock()
		inFlight[dir]--
		total--
		mu.Unlock()
		return "c0", "c0", nil
	}}
	a := filepath.Join(f.reposDir, "acme", "a")
	b := filepath.Join(f.reposDir, "acme", "b")
	var wg sync.WaitGroup
	refresh := func(name string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.reg.Refresh(ctx, name); err != nil {
				t.Errorf("Refresh(%s): %v", name, err)
			}
		}()
	}
	refresh("acme/a")
	refresh("acme/a")
	<-started
	select {
	case <-started:
		t.Error("two pulls of one project overlapped")
	case <-time.After(100 * time.Millisecond):
	}
	refresh("acme/b")
	within(t, time.Second, "a second project's pull", func() { <-started })
	close(gate)
	wg.Wait()
	if maxIn[a] != 1 || maxIn[b] != 1 {
		t.Errorf("max concurrent pulls per project = %v, want 1 each", maxIn)
	}
	if maxTotal != 2 {
		t.Errorf("max concurrent pulls across projects = %d, want 2", maxTotal)
	}
}

func TestRefresh(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	var notified []string
	f.reg.SetNotifier(func(id string) { notified = append(notified, id) })

	testgit.Commit(t, f.remotes["acme/a"], "main", "NEW.md", "x")
	dir, err := f.reg.Refresh(ctx, "acme/a")
	if err != nil || dir != filepath.Join(f.reposDir, "acme", "a") {
		t.Fatalf("refresh = %q, %v", dir, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "NEW.md")); err != nil {
		t.Errorf("refresh did not pull: %v", err)
	}
	if !reflect.DeepEqual(notified, []string{p.ID}) {
		t.Errorf("notified = %v", notified)
	}
	if pull := f.records(t, "pull"); len(pull) != 1 || pull[0]["up_to_date"] != false {
		t.Errorf("pull records = %v", pull)
	}

	testgit.Run(t, dir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
	if dir2, err := f.reg.Refresh(ctx, "acme/a"); !errors.Is(err, ErrGit) || dir2 != dir {
		t.Errorf("failed pull = %q, %v", dir2, err)
	}
	if ps, _ := f.reg.List(ctx); ps[0].State != StateServing || ps[0].Error != "" {
		t.Errorf("a failed land-time pull changed the project state: %+v", ps[0])
	}

	if _, err := f.reg.Refresh(ctx, "acme/none"); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("unknown project: %v", err)
	}
	f.st.Close()
	if _, err := f.reg.Refresh(ctx, "acme/a"); err == nil || errors.Is(err, ErrUnknownProject) {
		t.Errorf("closed store: %v", err)
	}
}

func TestRefresh_PullFailureDoesNotMarkProjectError(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	f.reg.git = &stubGit{pullErr: errors.New("offline")}

	if _, err := f.reg.Refresh(ctx, "acme/a"); !errors.Is(err, ErrGit) {
		t.Fatalf("refresh err = %v", err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].State != StateServing || ps[0].Error != "" {
		t.Errorf("project = %+v, want serving", ps[0])
	}
	failed := f.only(t, "pull failed")
	if failed["level"] != "WARN" || failed["project"] != "acme/a" || failed["project_id"] != p.ID || failed["err"] != "git failed: acme/a: offline" {
		t.Errorf("pull failed record = %v", failed)
	}
}

func TestRefresh_InvalidConfigStillRecorded(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	testgit.Commit(t, f.remotes["acme/a"], "main", ".ai-harness/harness.yaml", "integration: trunk\nboards: []\n")
	if _, err := f.reg.Refresh(ctx, "acme/a"); err != nil {
		t.Fatalf("refresh err = %v", err)
	}
	ps, _ := f.reg.List(ctx)
	if ps[0].State != StateError || !strings.Contains(ps[0].Error, "invalid harness.yaml") {
		t.Errorf("project = %+v, want config error", ps[0])
	}
	if w := f.only(t, "project config invalid"); w["level"] != "WARN" || w["project"] != "acme/a" {
		t.Errorf("config invalid = %v", w)
	}
}

func TestPull_ReloadsBoardsWithoutNotify(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	var notified []string
	f.reg.SetNotifier(func(id string) { notified = append(notified, id) })

	testgit.Commit(t, f.remotes["acme/a"], "main", ".ai-harness/boards/build.board.yaml", `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: review
    wip: 1
    action: { type: human }
`)
	boards, err := f.reg.Pull(ctx, p.ID)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if len(boards) != 1 || !boards[0].Valid() || len(boards[0].Board.Columns) != 2 ||
		boards[0].Board.Columns[0].ID != "intake" || boards[0].Board.Columns[1].ID != "review" {
		t.Fatalf("boards = %+v", boards)
	}
	if len(notified) != 0 {
		t.Errorf("Pull notified %v", notified)
	}
}

func TestRefresh_PullFailureRedactsCredentials(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	f.reg.git = &stubGit{pullErr: errors.New("fatal: unable to access 'https://bot:ghp_secret@github.com/acme/a.git/': Could not resolve host: github.com")}

	if _, err := f.reg.Refresh(ctx, "acme/a"); !errors.Is(err, ErrGit) {
		t.Fatalf("refresh err = %v", err)
	}
	failed := f.only(t, "pull failed")
	msg, _ := failed["err"].(string)
	if strings.Contains(msg, "bot") || strings.Contains(msg, "ghp_secret") {
		t.Errorf("pull failed logged credentials: %q", msg)
	}
	if !strings.Contains(msg, "github.com/acme/a.git") {
		t.Errorf("pull failed err = %q, want redacted URL", msg)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].ID != p.ID || ps[0].State != StateServing || ps[0].Error != "" {
		t.Errorf("project = %+v, want serving", ps[0])
	}
	if strings.Contains(ps[0].Mirror.Error, "ghp_secret") || !strings.Contains(ps[0].Mirror.Error, "github.com/acme/a.git") {
		t.Errorf("mirror error = %q", ps[0].Mirror.Error)
	}
}

func TestPull_FailureKeepsProjectServing(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	f.reg.git = &stubGit{pullErr: errors.New("offline")}

	if _, err := f.reg.Pull(ctx, p.ID); !errors.Is(err, ErrGit) {
		t.Fatalf("Pull err = %v", err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].State != StateServing || ps[0].Error != "" {
		t.Errorf("project = %+v, want serving", ps[0])
	}
	failed := f.only(t, "pull failed")
	if failed["level"] != "WARN" || failed["project"] != "acme/a" || failed["project_id"] != p.ID || failed["err"] != "git failed: acme/a: offline" {
		t.Errorf("pull failed record = %v", failed)
	}
}

func TestPull_UnknownProject(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.reg.Pull(ctx, "no-such-id"); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("Pull unknown project: %v", err)
	}
}

func TestPull_ClosedStore(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	f.st.Close()
	if _, err := f.reg.Pull(ctx, p.ID); err == nil || errors.Is(err, ErrUnknownProject) {
		t.Errorf("Pull on closed store: %v", err)
	}
}

func TestList_MirrorStatusAfterSuccessfulPull(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f.reg.now = func() time.Time { return fixed }
	if _, err := f.reg.Refresh(ctx, "acme/a"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Mirror.Error != "" || !ps[0].Mirror.At.Equal(fixed) {
		t.Errorf("mirror = %+v, want ok at %v", ps[0].Mirror, fixed)
	}
}

func TestList_MirrorFailureKeepsProjectServing(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	f.reg.git = &stubGit{pullErr: errors.New("offline")}
	if _, err := f.reg.Refresh(ctx, "acme/a"); !errors.Is(err, ErrGit) {
		t.Fatalf("Refresh err = %v", err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].State != StateServing || ps[0].Error != "" {
		t.Errorf("project = %+v, want serving", ps[0])
	}
	if ps[0].Mirror.Error == "" || ps[0].Mirror.At.IsZero() {
		t.Errorf("mirror = %+v, want failure with time", ps[0].Mirror)
	}
}

func TestList_MirrorFailureClearedByNextSuccessfulPull(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	f.reg.git = &stubGit{pullErr: errors.New("offline")}
	if _, err := f.reg.Refresh(ctx, "acme/a"); !errors.Is(err, ErrGit) {
		t.Fatalf("Refresh err = %v", err)
	}
	f.reg.git = gitclient.Exec{}
	if _, err := f.reg.Refresh(ctx, "acme/a"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Mirror.Error != "" || ps[0].Mirror.At.IsZero() {
		t.Errorf("mirror = %+v, want cleared failure", ps[0].Mirror)
	}
}

func TestPull_RecordsMirrorStatus(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	p, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	var notified []string
	f.reg.SetNotifier(func(id string) { notified = append(notified, id) })
	fixed := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	f.reg.now = func() time.Time { return fixed }
	if _, err := f.reg.Pull(ctx, p.ID); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Mirror.Error != "" || !ps[0].Mirror.At.Equal(fixed) {
		t.Errorf("mirror = %+v, want ok at %v", ps[0].Mirror, fixed)
	}
	if len(notified) != 0 {
		t.Errorf("Pull notified %v", notified)
	}
}

func TestRefresh_SuccessDoesNotClearStartupError(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	testgit.Commit(t, f.remotes["acme/a"], "main", ".ai-harness/harness.yaml", "integration: trunk\nboards: []\n")
	if _, err := f.reg.Refresh(ctx, "acme/a"); err != nil {
		t.Fatalf("invalid refresh err = %v", err)
	}
	testgit.Commit(t, f.remotes["acme/a"], "main", ".ai-harness/harness.yaml", testgit.HarnessFiles[".ai-harness/harness.yaml"])
	if _, err := f.reg.Refresh(ctx, "acme/a"); err != nil {
		t.Fatalf("successful refresh err = %v", err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].State != StateError || !strings.Contains(ps[0].Error, "invalid harness.yaml") {
		t.Errorf("project = %+v, want startup config error", ps[0])
	}
	if ps[0].Mirror.Error != "" || ps[0].Mirror.At.IsZero() {
		t.Errorf("mirror = %+v, want successful pull", ps[0].Mirror)
	}
}

func TestRedactErr(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "nil", err: nil, want: ""},
		{
			name: "url token",
			err:  errors.New("git failed: https://x-token:ghp_abc@github.com/acme/a: offline"),
			want: "git failed: https://github.com/acme/a: offline",
		},
		{
			name: "no url",
			err:  errors.New("git failed: acme/a: offline"),
			want: "git failed: acme/a: offline",
		},
		{
			name: "unparsable token",
			err:  errors.New("git failed: user@host:22"),
			want: "git failed: host:22",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := redactErr(tc.err); got != tc.want {
				t.Errorf("redactErr(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestRegister_RecordsMirrorOK(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remote(t, "acme/a")
	if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
		t.Fatal(err)
	}
	ps, err := f.reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Mirror.Error != "" || ps[0].Mirror.At.IsZero() {
		t.Errorf("mirror = %+v, want ok after registration", ps[0].Mirror)
	}
}

// harnessTree writes files under a fresh directory and returns it.
func harnessTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		testgit.Write(t, filepath.Join(dir, filepath.FromSlash(name)), body)
	}
	return dir
}

func TestCheckLand(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	valid := harnessTree(t, testgit.HarnessFiles)
	if err := f.reg.CheckLand(ctx, valid); err != nil {
		t.Errorf("CheckLand(valid) = %v", err)
	}

	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{
			name:  "missing harness.yaml",
			files: map[string]string{"README.md": "x"},
			want:  "read harness.yaml:",
		},
		{
			name:  "invalid harness.yaml",
			files: map[string]string{".ai-harness/harness.yaml": "integration: trunk\nboards: []\n"},
			want:  "harness.yaml: integration must be branch or main",
		},
		{
			name: "invalid board",
			files: map[string]string{
				".ai-harness/harness.yaml":            testgit.HarnessFiles[".ai-harness/harness.yaml"],
				".ai-harness/boards/build.board.yaml": "id: build\nversion: 1\nentry: nope\ncolumns:\n  - id: a\n",
			},
			want: "boards/build.board.yaml: ",
		},
		{
			name: "invalid template",
			files: map[string]string{
				".ai-harness/harness.yaml":            testgit.HarnessFiles[".ai-harness/harness.yaml"],
				".ai-harness/boards/build.board.yaml": testgit.HarnessFiles[".ai-harness/boards/build.board.yaml"],
				".ai-harness/templates/zebra.md":      "---\nid: zebra\nversion: 3\n---\n",
				".ai-harness/templates/alpha.md":      "---\nid: alpha\nversion: 2\n---\n",
			},
			want: "templates/alpha.md: version must be 1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := f.reg.CheckLand(ctx, harnessTree(t, tc.files))
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("CheckLand = %v, want prefix %q", err, tc.want)
			}
		})
	}
}

type lifecycleSync struct {
	projectID string
	boards    []string
}

type fakeLifecycle struct {
	mu      sync.Mutex
	seeds   [][]boardstate.Key
	syncs   []lifecycleSync
	seedErr error
	syncErr error
}

func (l *fakeLifecycle) Seed(_ context.Context, keys []boardstate.Key) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seeds = append(l.seeds, append([]boardstate.Key(nil), keys...))
	return l.seedErr
}

func (l *fakeLifecycle) Sync(_ context.Context, projectID string, boards []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.syncs = append(l.syncs, lifecycleSync{projectID: projectID, boards: append([]string(nil), boards...)})
	return l.syncErr
}

func (l *fakeLifecycle) snapshot() ([][]boardstate.Key, []lifecycleSync) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]boardstate.Key(nil), l.seeds...), append([]lifecycleSync(nil), l.syncs...)
}

func twoBoardRemote(t *testing.T) string {
	t.Helper()
	return testgit.Bare(t, "main", map[string]string{
		".ai-harness/harness.yaml":            "integration: branch\nboards:\n  - { id: build, priority: 1 }\n  - { id: ideas, priority: 2 }\n",
		".ai-harness/boards/build.board.yaml": testgit.HarnessFiles[".ai-harness/boards/build.board.yaml"],
		".ai-harness/boards/ideas.board.yaml": "id: ideas\nversion: 1\nentry: intake\ncolumns:\n  - id: intake\n    wip: unlimited\n    action: { type: human }\n",
	})
}

func TestRegistryLifecycleSyncsOnLoads(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remotes["acme/a"] = twoBoardRemote(t)
	f.remote(t, "acme/b")
	lc := &fakeLifecycle{}
	f.reg.SetBoardLifecycle(lc)
	a, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := f.reg.Register(ctx, "https://github.com/acme/b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.reg.Refresh(ctx, "acme/a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.reg.Pull(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	_, syncs := lc.snapshot()
	want := []lifecycleSync{
		{projectID: a.ID, boards: []string{"ideas", "build"}},
		{projectID: b.ID, boards: []string{"build"}},
		{projectID: a.ID, boards: []string{"ideas", "build"}},
		{projectID: b.ID, boards: []string{"build"}},
	}
	if !reflect.DeepEqual(syncs, want) {
		t.Fatalf("syncs = %+v, want %+v", syncs, want)
	}
}

func TestRegistryLifecycleSeedsOnStart(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.remotes["acme/a"] = twoBoardRemote(t)
	f.remote(t, "acme/b")
	a, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := f.reg.Register(ctx, "https://github.com/acme/b")
	if err != nil {
		t.Fatal(err)
	}
	lc := &fakeLifecycle{}
	f.reg.SetBoardLifecycle(lc)
	if err := f.reg.Start(ctx, []string{"https://github.com/acme/b", "https://github.com/acme/a"}); err != nil {
		t.Fatal(err)
	}
	seeds, _ := lc.snapshot()
	if len(seeds) != 1 {
		t.Fatalf("seeds = %+v, want one", seeds)
	}
	want := []boardstate.Key{
		{ProjectID: b.ID, Board: "build"},
		{ProjectID: a.ID, Board: "ideas"},
		{ProjectID: a.ID, Board: "build"},
	}
	if !reflect.DeepEqual(seeds[0], want) {
		t.Fatalf("seed keys = %+v, want %+v", seeds[0], want)
	}
}

func TestRegistryLifecycleErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("sync error is logged and does not fail loads", func(t *testing.T) {
		f := newFixture(t)
		f.remote(t, "acme/a")
		lc := &fakeLifecycle{syncErr: errors.New("sync boom")}
		f.reg.SetBoardLifecycle(lc)
		a, _, err := f.reg.Register(ctx, "https://github.com/acme/a")
		if err != nil {
			t.Fatalf("Register failed on sync error: %v", err)
		}
		if _, err := f.reg.Refresh(ctx, "acme/a"); err != nil {
			t.Fatalf("Refresh failed on sync error: %v", err)
		}
		if _, err := f.reg.Pull(ctx, a.ID); err != nil {
			t.Fatalf("Pull failed on sync error: %v", err)
		}
		recs := f.records(t, "board state sync failed")
		if len(recs) != 3 {
			t.Fatalf("sync failure records = %d, want 3: %s", len(recs), f.logs.String())
		}
		for _, rec := range recs {
			if rec["level"] != "WARN" || rec["project"] != "acme/a" || rec["project_id"] != a.ID ||
				!strings.Contains(fmt.Sprint(rec["err"]), "sync boom") {
				t.Errorf("sync failure record = %v", rec)
			}
		}
	})
	t.Run("seed error fails Start", func(t *testing.T) {
		f := newFixture(t)
		f.remote(t, "acme/a")
		if _, _, err := f.reg.Register(ctx, "https://github.com/acme/a"); err != nil {
			t.Fatal(err)
		}
		seedErr := errors.New("seed boom")
		f.reg.SetBoardLifecycle(&fakeLifecycle{seedErr: seedErr})
		if err := f.reg.Start(ctx, nil); !errors.Is(err, seedErr) {
			t.Fatalf("Start error = %v, want %v", err, seedErr)
		}
	})
}
