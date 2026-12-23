package sessionws

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

func logger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewJSONHandler(&buf, nil)), &buf
}

type fakeProjects struct {
	spec Spec
	ok   bool
	err  error
	seen []string
}

func (f *fakeProjects) Served(_ context.Context, name string) (Spec, bool, error) {
	f.seen = append(f.seen, name)
	return f.spec, f.ok, f.err
}

type fakeGit struct {
	cloneErr error
	clones   []string
	setup    func(tmp string)
}

func (f *fakeGit) Clone(_ context.Context, remote, dir string) (string, error) {
	f.clones = append(f.clones, remote+" "+dir)
	if f.cloneErr != nil {
		return "", f.cloneErr
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if f.setup != nil {
		f.setup(dir)
	}
	return "c0", nil
}

func TestEnsure_ClonesOnFirstUse(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	ws := filepath.Join(t.TempDir(), "workspaces")
	projects := &fakeProjects{spec: Spec{Name: "acme/tools", Remote: bare}, ok: true}
	m := New(Exec{}, projects, ws, log)

	s, err := m.Ensure(ctx, "acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(ws, "acme", "tools", "session")
	if s.Dir() != wantDir {
		t.Errorf("dir = %q, want %q", s.Dir(), wantDir)
	}
	if len(projects.seen) != 1 || projects.seen[0] != "acme/tools" {
		t.Errorf("lookups = %v", projects.seen)
	}
	if _, err := os.Stat(filepath.Join(wantDir, ".ai-harness", "harness.yaml")); err != nil {
		t.Fatalf("clone missing files: %v", err)
	}
	if _, err := os.Stat(wantDir + ".clone"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("clone leftover: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(wantDir, ".git", "info", "exclude"))
	if strings.Count(string(b), ".harness/") != 1 {
		t.Errorf("exclude = %q", b)
	}
	logs := buf.String()
	for _, want := range []string{`"msg":"session workspace created"`, `"project":"acme/tools"`, `"dir":"` + wantDir + `"`} {
		if !strings.Contains(logs, want) {
			t.Errorf("log missing %q:\n%s", want, logs)
		}
	}
}

func TestEnsure_ReusesWithoutFreshening(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	g := &fakeGit{}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)

	first, err := m.Ensure(ctx, "acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(first.Dir(), "dirty.txt"), "keep\n")
	buf.Reset()

	second, err := m.Ensure(ctx, "acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	if second.Dir() != first.Dir() {
		t.Errorf("dir = %q, want %q", second.Dir(), first.Dir())
	}
	if len(g.clones) != 1 {
		t.Errorf("clones = %v, want one", g.clones)
	}
	if buf.Len() != 0 {
		t.Errorf("reuse logged %s", buf.String())
	}
	if body, _ := os.ReadFile(filepath.Join(second.Dir(), "dirty.txt")); string(body) != "keep\n" {
		t.Errorf("dirty.txt = %q, want the uncommitted work kept", body)
	}
}

func TestEnsure_NotServed(t *testing.T) {
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	g := &fakeGit{}
	m := New(g, &fakeProjects{ok: false}, ws, log)

	_, err := m.Ensure(context.Background(), "acme/gone")
	if !errors.Is(err, ErrNotServed) {
		t.Fatalf("err = %v, want ErrNotServed", err)
	}
	if len(g.clones) != 0 {
		t.Errorf("cloned a not-served project: %v", g.clones)
	}
	if _, err := os.Stat(filepath.Join(ws, "acme", "gone", "session")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("not-served project left a session: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("log = %s", buf.String())
	}
}

func TestEnsure_LookupError(t *testing.T) {
	log, _ := logger()
	m := New(&fakeGit{}, &fakeProjects{err: errors.New("store down")}, t.TempDir(), log)
	if _, err := m.Ensure(context.Background(), "acme/tools"); err == nil || err.Error() != "store down" {
		t.Fatalf("err = %v, want store down", err)
	}
}

func TestEnsure_CloneErrorLeavesNoSession(t *testing.T) {
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	m := New(&fakeGit{cloneErr: errors.New("clone refused")}, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
	if _, err := m.Ensure(context.Background(), "acme/tools"); err == nil || err.Error() != "clone refused" {
		t.Fatalf("err = %v, want clone refused", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "acme", "tools", "session")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed clone left a session: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("failed clone logged %s", buf.String())
	}
}

func TestEnsure_SessionAppearsDuringClone(t *testing.T) {
	log, _ := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	g := &fakeGit{setup: func(tmp string) {
		testgit.Write(t, filepath.Join(strings.TrimSuffix(tmp, ".clone"), "x"), "x")
	}}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
	if _, err := m.Ensure(context.Background(), "acme/tools"); err == nil {
		t.Fatal("expected the rename over an appeared session to fail")
	}
}

func TestEnsure_ExcludeFailureLeavesNoSession(t *testing.T) {
	log, _ := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	g := &fakeGit{setup: func(tmp string) {
		testgit.Write(t, filepath.Join(tmp, ".git"), "not a directory")
	}}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
	if _, err := m.Ensure(context.Background(), "acme/tools"); err == nil {
		t.Fatal("expected exclude to fail when .git is a file")
	}
	if _, err := os.Stat(filepath.Join(ws, "acme", "tools", "session")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed exclude left a session: %v", err)
	}
}

func TestEnsure_ClearsLeftoverClone(t *testing.T) {
	log, _ := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	dir := filepath.Join(ws, "acme", "tools", "session")
	testgit.Write(t, filepath.Join(dir+".clone", "partial"), "x")
	cleared := false
	g := &fakeGit{setup: func(tmp string) {
		if _, err := os.Stat(filepath.Join(tmp, "partial")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("leftover clone was not cleared: %v", err)
		}
		cleared = true
	}}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
	if _, err := m.Ensure(context.Background(), "acme/tools"); err != nil {
		t.Fatal(err)
	}
	if !cleared {
		t.Error("clone was never called")
	}
}

func TestExclude_Idempotent(t *testing.T) {
	dir := t.TempDir()
	if err := exclude(dir); err != nil {
		t.Fatal(err)
	}
	if err := exclude(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if strings.Count(string(b), ".harness/") != 1 {
		t.Errorf("exclude = %q", b)
	}
}

func TestExclude_Failures(t *testing.T) {
	fileGit := t.TempDir()
	testgit.Write(t, filepath.Join(fileGit, ".git"), "x")
	if err := exclude(fileGit); err == nil {
		t.Error("expected exclude to fail when .git is a file")
	}
	dirExclude := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirExclude, ".git", "info", "exclude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exclude(dirExclude); err == nil {
		t.Error("expected exclude to fail when exclude is a directory")
	}
}

func TestExec_Clone(t *testing.T) {
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	commit, err := (Exec{}).Clone(context.Background(), bare, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit) != 40 {
		t.Errorf("commit = %q", commit)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ai-harness", "harness.yaml")); err != nil {
		t.Fatalf("clone missing files: %v", err)
	}
}
