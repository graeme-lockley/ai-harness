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
	"testing"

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

	p, created, err := f.reg.Register(ctx, "https://github.com/acme/tools")
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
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
