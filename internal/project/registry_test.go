package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

type fixture struct {
	reg      *Registry
	st       *store.Store
	reposDir string
	remotes  map[string]string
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
	f := &fixture{st: st, reposDir: filepath.Join(root, "repos"), remotes: map[string]string{}}
	f.reg = New(st, gitclient.Exec{}, f.reposDir, func(r githubrepo.Repo) string {
		if p, ok := f.remotes[r.Name()]; ok {
			return p
		}
		return filepath.Join(root, "no-such-remote")
	})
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
	r := New(nil, gitclient.Exec{}, t.TempDir(), nil)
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
	if !reflect.DeepEqual(p.Boards, []string{"build.board.yaml"}) {
		t.Fatalf("boards = %v", p.Boards)
	}
	if _, err := os.Stat(filepath.Join(f.reposDir, "acme", "tools", ".ai-harness", "harness.yaml")); err != nil {
		t.Fatalf("clone missing: %v", err)
	}

	again, created, err := f.reg.Register(ctx, "https://github.com/acme/tools.git/")
	if err != nil || created || again.ID != p.ID {
		t.Fatalf("re-register: created=%v id=%s err=%v", created, again.ID, err)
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
