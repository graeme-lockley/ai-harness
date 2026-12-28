package sessionws

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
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

	status    Status
	statusErr error
	statuses  []string

	resetCommit string
	resetErr    error
	resets      []resetCall
}

type resetCall struct {
	dir, branch string
}

func (f *fakeGit) Clone(_ context.Context, remote, dir string) (string, error) {
	f.clones = append(f.clones, remote+" "+dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		return "", err
	}
	if f.setup != nil {
		f.setup(dir)
	}
	if f.cloneErr != nil {
		return "", f.cloneErr
	}
	return "c0", nil
}

func (f *fakeGit) Status(_ context.Context, dir string) (Status, error) {
	f.statuses = append(f.statuses, dir)
	return f.status, f.statusErr
}

func (f *fakeGit) Reset(_ context.Context, dir, branch string) (string, error) {
	f.resets = append(f.resets, resetCall{dir: dir, branch: branch})
	return f.resetCommit, f.resetErr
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
		if err := os.RemoveAll(filepath.Join(tmp, ".git")); err != nil {
			t.Fatal(err)
		}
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

func TestEnsure_HealsEmptyDirectory(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		board string
	}{
		{"legacy", ""},
		{"board", "build"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log, buf := logger()
			ws := filepath.Join(t.TempDir(), "workspaces")
			dir := filepath.Join(ws, "acme", "tools", "session")
			if tc.board != "" {
				dir = filepath.Join(dir, tc.board)
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			bare := testgit.Bare(t, "main", testgit.HarnessFiles)
			m := New(Exec{}, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: bare}, ok: true}, ws, log)
			var (
				s   *Session
				err error
			)
			if tc.board != "" {
				s, err = m.EnsureBoard(ctx, "acme/tools", tc.board)
			} else {
				s, err = m.Ensure(ctx, "acme/tools")
			}
			if err != nil {
				t.Fatal(err)
			}
			if s.Dir() != dir {
				t.Errorf("dir = %q, want %q", s.Dir(), dir)
			}
			if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
				t.Errorf("directory was not cloned: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, ".ai-harness", "harness.yaml")); err != nil {
				t.Errorf("clone missing files: %v", err)
			}
			logs := buf.String()
			for _, want := range []string{
				`"msg":"session workspace created"`, `"msg":"session workspace repaired"`,
				`"project":"acme/tools"`, `"dir":"` + dir + `"`,
			} {
				if !strings.Contains(logs, want) {
					t.Errorf("log missing %q:\n%s", want, logs)
				}
			}
			if tc.board != "" && !strings.Contains(logs, `"board":"build"`) {
				t.Errorf("log missing board:\n%s", logs)
			}
		})
	}
}

func TestEnsure_RejectsNonEmptyNonCloneDirectory(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	dir := filepath.Join(ws, "acme", "tools", "session", "build")
	testgit.Write(t, filepath.Join(dir, "notes.txt"), "keep\n")
	g := &fakeGit{}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
	_, err := m.EnsureBoard(ctx, "acme/tools", "build")
	if !errors.Is(err, ErrNotClone) {
		t.Fatalf("err = %v, want ErrNotClone", err)
	}
	for _, want := range []string{dir, "move it aside"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err %q missing %q", err, want)
		}
	}
	if len(g.clones) != 0 {
		t.Errorf("cloned over a non-empty non-clone: %v", g.clones)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "notes.txt")); err != nil || string(body) != "keep\n" {
		t.Errorf("preserved file = %q, %v", body, err)
	}
	if buf.Len() != 0 {
		t.Errorf("rejection logged %s", buf.String())
	}
}

func TestEnsure_RejectsNonDirectory(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	dir := filepath.Join(ws, "acme", "tools", "session")
	testgit.Write(t, dir, "not a dir\n")
	g := &fakeGit{}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
	_, err := m.Ensure(ctx, "acme/tools")
	if !errors.Is(err, ErrNotClone) {
		t.Fatalf("err = %v, want ErrNotClone", err)
	}
	for _, want := range []string{dir, "not a directory"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err %q missing %q", err, want)
		}
	}
	if len(g.clones) != 0 {
		t.Errorf("cloned over a regular file: %v", g.clones)
	}
	if body, err := os.ReadFile(dir); err != nil || string(body) != "not a dir\n" {
		t.Errorf("preserved file = %q, %v", body, err)
	}
	if buf.Len() != 0 {
		t.Errorf("rejection logged %s", buf.String())
	}
}

func TestEnsure_InspectionErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("stat error", func(t *testing.T) {
		log, _ := logger()
		ws := filepath.Join(t.TempDir(), "workspaces")
		g := &fakeGit{}
		old := statDir
		statDir = func(string) (os.FileInfo, error) { return nil, errors.New("stat denied") }
		t.Cleanup(func() { statDir = old })
		m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
		if _, err := m.Ensure(ctx, "acme/tools"); err == nil || err.Error() != "stat denied" {
			t.Fatalf("err = %v, want stat denied", err)
		}
		if len(g.clones) != 0 {
			t.Errorf("cloned after stat error: %v", g.clones)
		}
	})
	t.Run("read dir error", func(t *testing.T) {
		log, _ := logger()
		ws := filepath.Join(t.TempDir(), "workspaces")
		dir := filepath.Join(ws, "acme", "tools", "session")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		g := &fakeGit{}
		old := readDir
		readDir = func(string) ([]os.DirEntry, error) { return nil, errors.New("read denied") }
		t.Cleanup(func() { readDir = old })
		m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
		if _, err := m.Ensure(ctx, "acme/tools"); err == nil || err.Error() != "read denied" {
			t.Fatalf("err = %v, want read denied", err)
		}
		if len(g.clones) != 0 {
			t.Errorf("cloned after read error: %v", g.clones)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("empty dir removed after read error: %v", err)
		}
	})
	t.Run("remove error", func(t *testing.T) {
		log, _ := logger()
		ws := filepath.Join(t.TempDir(), "workspaces")
		dir := filepath.Join(ws, "acme", "tools", "session")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		g := &fakeGit{}
		old := removeDir
		removeDir = func(string) error { return errors.New("remove denied") }
		t.Cleanup(func() { removeDir = old })
		m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
		if _, err := m.Ensure(ctx, "acme/tools"); err == nil || err.Error() != "remove denied" {
			t.Fatalf("err = %v, want remove denied", err)
		}
		if len(g.clones) != 0 {
			t.Errorf("cloned after remove error: %v", g.clones)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("empty dir removed despite remove error: %v", err)
		}
	})
}

func TestEnsure_NilLogger(t *testing.T) {
	ctx := context.Background()
	ws := filepath.Join(t.TempDir(), "workspaces")
	g := &fakeGit{}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, nil)
	if _, err := m.Ensure(ctx, "acme/tools"); err != nil {
		t.Fatal(err)
	}
	if len(g.clones) != 1 {
		t.Errorf("clones = %v, want one", g.clones)
	}
}

func TestEnsureBoard_ClonesAtBoardPathAndLeavesLegacyState(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	legacy := filepath.Join(ws, "acme", "tools", "session")
	testgit.Write(t, filepath.Join(legacy, "keep.txt"), "legacy\n")
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	projects := &fakeProjects{spec: Spec{Name: "acme/tools", Remote: bare}, ok: true}
	m := New(Exec{}, projects, ws, log)

	s, err := m.EnsureBoard(ctx, "acme/tools", "build")
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(ws, "acme", "tools", "session", "build")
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
	if body, err := os.ReadFile(filepath.Join(legacy, "keep.txt")); err != nil || string(body) != "legacy\n" {
		t.Errorf("legacy state changed: %q, %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(legacy, ".ai-harness", "harness.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("board clone touched legacy session: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(wantDir, ".git", "info", "exclude"))
	if strings.Count(string(b), ".harness/") != 1 {
		t.Errorf("exclude = %q", b)
	}
	logs := buf.String()
	for _, want := range []string{
		`"msg":"session workspace created"`, `"project":"acme/tools"`,
		`"board":"build"`, `"dir":"` + wantDir + `"`,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("log missing %q:\n%s", want, logs)
		}
	}
}

func TestEnsureBoard_ReusesWithoutFreshening(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	g := &fakeGit{}
	m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)

	first, err := m.EnsureBoard(ctx, "acme/tools", "build")
	if err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(first.Dir(), "dirty.txt"), "keep\n")
	buf.Reset()

	second, err := m.EnsureBoard(ctx, "acme/tools", "build")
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

func TestEnsureBoard_RejectsInvalidBoard(t *testing.T) {
	ctx := context.Background()
	for _, board := range []string{"", ".", "..", "../x", "a/b", "a\\b", "a\x00b"} {
		t.Run(board, func(t *testing.T) {
			log, buf := logger()
			ws := filepath.Join(t.TempDir(), "workspaces")
			g := &fakeGit{}
			projects := &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}
			m := New(g, projects, ws, log)
			if _, err := m.EnsureBoard(ctx, "acme/tools", board); !errors.Is(err, ErrInvalidBoard) {
				t.Fatalf("err = %v, want ErrInvalidBoard", err)
			}
			if len(projects.seen) != 0 {
				t.Errorf("invalid board looked up a project: %v", projects.seen)
			}
			if len(g.clones) != 0 {
				t.Errorf("invalid board cloned: %v", g.clones)
			}
			if _, err := os.Stat(filepath.Join(ws, "acme")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("invalid board created a path: %v", err)
			}
			if buf.Len() != 0 {
				t.Errorf("invalid board logged %s", buf.String())
			}
		})
	}
}

func TestEnsureBoard_NotServed(t *testing.T) {
	log, buf := logger()
	ws := filepath.Join(t.TempDir(), "workspaces")
	g := &fakeGit{}
	m := New(g, &fakeProjects{ok: false}, ws, log)

	_, err := m.EnsureBoard(context.Background(), "acme/gone", "build")
	if !errors.Is(err, ErrNotServed) {
		t.Fatalf("err = %v, want ErrNotServed", err)
	}
	if len(g.clones) != 0 {
		t.Errorf("cloned a not-served project: %v", g.clones)
	}
	if _, err := os.Stat(filepath.Join(ws, "acme", "gone", "session", "build")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("not-served project left a board session: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("log = %s", buf.String())
	}
}

func TestEnsureBoard_FailuresLeaveNoBoard(t *testing.T) {
	ctx := context.Background()
	t.Run("lookup error", func(t *testing.T) {
		log, buf := logger()
		m := New(&fakeGit{}, &fakeProjects{err: errors.New("store down")}, t.TempDir(), log)
		if _, err := m.EnsureBoard(ctx, "acme/tools", "build"); err == nil || err.Error() != "store down" {
			t.Fatalf("err = %v, want store down", err)
		}
		if buf.Len() != 0 {
			t.Errorf("lookup failure logged %s", buf.String())
		}
	})
	t.Run("clone failure", func(t *testing.T) {
		log, buf := logger()
		ws := filepath.Join(t.TempDir(), "workspaces")
		g := &fakeGit{cloneErr: errors.New("clone refused"), setup: func(tmp string) {
			testgit.Write(t, filepath.Join(tmp, "partial"), "x")
		}}
		m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
		if _, err := m.EnsureBoard(ctx, "acme/tools", "build"); err == nil || err.Error() != "clone refused" {
			t.Fatalf("err = %v, want clone refused", err)
		}
		dir := filepath.Join(ws, "acme", "tools", "session", "build")
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("failed clone left a board: %v", err)
		}
		if _, err := os.Stat(dir + ".clone"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("failed clone left a temp clone: %v", err)
		}
		if buf.Len() != 0 {
			t.Errorf("failed clone logged %s", buf.String())
		}
	})
	t.Run("rename failure", func(t *testing.T) {
		log, buf := logger()
		ws := filepath.Join(t.TempDir(), "workspaces")
		g := &fakeGit{}
		m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
		old := renameDir
		renameDir = func(string, string) error { return errors.New("rename refused") }
		t.Cleanup(func() { renameDir = old })
		if _, err := m.EnsureBoard(ctx, "acme/tools", "build"); err == nil || err.Error() != "rename refused" {
			t.Fatalf("err = %v, want rename refused", err)
		}
		dir := filepath.Join(ws, "acme", "tools", "session", "build")
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("failed rename left a board: %v", err)
		}
		if _, err := os.Stat(dir + ".clone"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("failed rename left a temp clone: %v", err)
		}
		if buf.Len() != 0 {
			t.Errorf("failed rename logged %s", buf.String())
		}
	})
	t.Run("exclude failure", func(t *testing.T) {
		log, buf := logger()
		ws := filepath.Join(t.TempDir(), "workspaces")
		g := &fakeGit{setup: func(tmp string) {
			if err := os.RemoveAll(filepath.Join(tmp, ".git")); err != nil {
				t.Fatal(err)
			}
			testgit.Write(t, filepath.Join(tmp, ".git"), "not a directory")
		}}
		m := New(g, &fakeProjects{spec: Spec{Name: "acme/tools", Remote: "remote"}, ok: true}, ws, log)
		if _, err := m.EnsureBoard(ctx, "acme/tools", "build"); err == nil {
			t.Fatal("expected exclude to fail when .git is a file")
		}
		dir := filepath.Join(ws, "acme", "tools", "session", "build")
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("failed exclude left a board: %v", err)
		}
		if _, err := os.Stat(dir + ".clone"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("failed exclude left a temp clone: %v", err)
		}
		if buf.Len() != 0 {
			t.Errorf("failed exclude logged %s", buf.String())
		}
	})
}

func TestSession_ResetLogsBoard(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	g := &fakeGit{resetCommit: "c2", status: Status{Branch: "main", Commit: "c2"}}
	s := &Session{dir: "/ws/session/build", spec: Spec{Name: "acme/tools"}, git: g, log: log, board: "build"}
	if _, err := s.Reset(ctx, ""); err != nil {
		t.Fatal(err)
	}
	logs := buf.String()
	for _, want := range []string{
		`"msg":"session workspace reset"`, `"project":"acme/tools"`, `"board":"build"`,
		`"branch":"main"`, `"commit":"c2"`,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("log missing %q:\n%s", want, logs)
		}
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

func TestSession_Status(t *testing.T) {
	want := Status{
		Branch: "main", Commit: "c1", Upstream: "origin/main", Ahead: 1, Behind: 2,
		Files: []File{{Path: "a.txt", XY: ".M"}, {Path: "b.txt", XY: "R.", RenamedFrom: "c.txt"}},
	}
	g := &fakeGit{status: want}
	s := &Session{dir: "/ws/session", git: g, spec: Spec{Name: "acme/tools"}}
	got, err := s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	if len(g.statuses) != 1 || g.statuses[0] != "/ws/session" {
		t.Errorf("status calls = %v", g.statuses)
	}
}

func TestSession_StatusError(t *testing.T) {
	s := &Session{dir: "/ws/session", git: &fakeGit{statusErr: errors.New("status failed")}}
	if _, err := s.Status(context.Background()); err == nil || err.Error() != "status failed" {
		t.Fatalf("err = %v, want status failed", err)
	}
}

func TestExec_Status(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", map[string]string{"a.txt": "a\n", "ren.txt": "r\n"})
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Commit(t, bare, "main", "REMOTE.md", "r\n")
	testgit.Run(t, dir, "fetch", "origin")
	testgit.Write(t, filepath.Join(dir, "LOCAL.md"), "l\n")
	testgit.Run(t, dir, "add", "LOCAL.md")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "local")
	testgit.Write(t, filepath.Join(dir, "a.txt"), "changed\n")
	testgit.Run(t, dir, "mv", "ren.txt", "renamed.txt")
	testgit.Write(t, filepath.Join(dir, "new.txt"), "new\n")

	got, err := (Exec{}).Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := Status{
		Branch: "main", Commit: rev(t, dir, "HEAD"), Upstream: "origin/main", Ahead: 1, Behind: 1,
		Files: []File{
			{Path: "a.txt", XY: ".M"},
			{Path: "renamed.txt", XY: "R.", RenamedFrom: "ren.txt"},
			{Path: "new.txt", XY: "??"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("status = %+v, want %+v", got, want)
	}
}

func TestExec_StatusError(t *testing.T) {
	if _, err := (Exec{}).Status(context.Background(), t.TempDir()); err == nil {
		t.Fatal("expected status outside a repo to fail")
	}
}

func rev(t *testing.T, dir, ref string) string {
	t.Helper()
	return strings.TrimSpace(testgit.Run(t, dir, "rev-parse", ref))
}

func TestSession_ResetDefaultsToMain(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	g := &fakeGit{resetCommit: "c2", status: Status{Branch: "main", Commit: "c2"}}
	s := &Session{dir: "/ws/session", spec: Spec{Name: "acme/tools"}, git: g, log: log}

	st, err := s.Reset(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g.resets, []resetCall{{dir: "/ws/session", branch: "main"}}) {
		t.Errorf("resets = %+v, want main", g.resets)
	}
	if !reflect.DeepEqual(st, Status{Branch: "main", Commit: "c2"}) {
		t.Errorf("status = %+v, want the fresh status from after the reset", st)
	}
	logs := buf.String()
	for _, want := range []string{
		`"msg":"session workspace reset"`, `"project":"acme/tools"`, `"branch":"main"`, `"commit":"c2"`,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("log missing %q:\n%s", want, logs)
		}
	}
}

func TestSession_ResetExplicitBranch(t *testing.T) {
	ctx := context.Background()
	log, buf := logger()
	g := &fakeGit{resetCommit: "c3", status: Status{Branch: "feature", Commit: "c3"}}
	s := &Session{dir: "/ws/session", spec: Spec{Name: "acme/tools"}, git: g, log: log}

	st, err := s.Reset(ctx, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g.resets, []resetCall{{dir: "/ws/session", branch: "feature"}}) {
		t.Errorf("resets = %+v, want feature", g.resets)
	}
	if st.Branch != "feature" || st.Commit != "c3" {
		t.Errorf("status = %+v", st)
	}
	if !strings.Contains(buf.String(), `"branch":"feature"`) {
		t.Errorf("log = %s", buf.String())
	}
}

func TestSession_ResetGitErrorLogsNothing(t *testing.T) {
	log, buf := logger()
	g := &fakeGit{resetErr: errors.New("reset failed")}
	s := &Session{dir: "/ws/session", spec: Spec{Name: "acme/tools"}, git: g, log: log}
	if _, err := s.Reset(context.Background(), "main"); err == nil || err.Error() != "reset failed" {
		t.Fatalf("err = %v, want reset failed", err)
	}
	if buf.Len() != 0 {
		t.Errorf("failed reset logged %s", buf.String())
	}
	if len(g.statuses) != 0 {
		t.Errorf("failed reset read status: %v", g.statuses)
	}
}

func TestSession_ResetStatusErrorLogsNothing(t *testing.T) {
	log, buf := logger()
	g := &fakeGit{resetCommit: "c2", statusErr: errors.New("status failed")}
	s := &Session{dir: "/ws/session", spec: Spec{Name: "acme/tools"}, git: g, log: log}
	if _, err := s.Reset(context.Background(), "main"); err == nil || err.Error() != "status failed" {
		t.Fatalf("err = %v, want status failed", err)
	}
	if buf.Len() != 0 {
		t.Errorf("reset with unreadable status logged %s", buf.String())
	}
}

func TestExec_Reset(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(dir, "scratch.txt"), "x\n")
	testgit.Write(t, filepath.Join(dir, ".ai-harness", "harness.yaml"), "dirty\n")
	testgit.Commit(t, bare, "main", "REMOTE.md", "r\n")

	commit, err := (Exec{}).Reset(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := rev(t, bare, "main"); commit != want {
		t.Errorf("reset commit = %q, want %q", commit, want)
	}
	if rev(t, dir, "HEAD") != commit {
		t.Errorf("HEAD = %q, want %q", rev(t, dir, "HEAD"), commit)
	}
	if _, err := os.Stat(filepath.Join(dir, "scratch.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("untracked file survived reset: %v", err)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, ".ai-harness", "harness.yaml")); strings.Contains(string(body), "dirty") {
		t.Errorf("local change survived reset: %q", body)
	}
	if _, err := os.Stat(filepath.Join(dir, "REMOTE.md")); err != nil {
		t.Errorf("reset did not take origin's main: %v", err)
	}
}

func resolved(t *testing.T, path string) string {
	t.Helper()
	out, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestResolve_RelativeAndRoot(t *testing.T) {
	dir := t.TempDir()
	testgit.Write(t, filepath.Join(dir, "sub", "file.txt"), "x\n")
	s := &Session{dir: dir}

	got, err := s.Resolve("sub/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved(t, dir), "sub", "file.txt"); got != want {
		t.Errorf("resolved = %q, want %q", got, want)
	}
	root, err := s.Resolve(".")
	if err != nil {
		t.Fatal(err)
	}
	if root != resolved(t, dir) {
		t.Errorf("resolved . = %q, want %q", root, resolved(t, dir))
	}
}

func TestResolve_Refusals(t *testing.T) {
	s := &Session{dir: t.TempDir()}
	for _, rel := range []string{
		"",
		"/etc/passwd",
		"..",
		"../x",
		"a/../../x",
		".git",
		".git/config",
		"a/.git/x",
	} {
		if got, err := s.Resolve(rel); err == nil {
			t.Errorf("Resolve(%q) = %q, want an error", rel, got)
		}
	}
}

func TestResolve_Symlinks(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "session")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(outside, "secret.txt"), "secret\n")
	testgit.Write(t, filepath.Join(dir, "a.txt"), "a\n")
	for link, target := range map[string]string{
		"escape":   filepath.Join(outside, "secret.txt"),
		"escape2":  filepath.Join(outside, "secret.txt"),
		"chain":    "escape2",
		"linkdir":  outside,
		"dangling": filepath.Join(outside, "missing.txt"),
		"inside":   "a.txt",
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	s := &Session{dir: dir}

	for _, rel := range []string{
		"escape",
		"chain",
		"linkdir/secret.txt",
		"linkdir/new.txt",
		"dangling",
	} {
		if got, err := s.Resolve(rel); err == nil {
			t.Errorf("Resolve(%q) = %q, want an error", rel, got)
		}
	}
	got, err := s.Resolve("inside")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved(t, dir), "a.txt"); got != want {
		t.Errorf("resolved inside = %q, want %q", got, want)
	}
}

func TestResolve_SymlinkedCloneRoot(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(real, "a.txt"), "a\n")
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	s := &Session{dir: link}
	got, err := s.Resolve("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved(t, real), "a.txt"); got != want {
		t.Errorf("resolved = %q, want %q", got, want)
	}
}

func TestResolve_MissingClone(t *testing.T) {
	s := &Session{dir: filepath.Join(t.TempDir(), "missing")}
	if _, err := s.Resolve("a.txt"); err == nil {
		t.Fatal("expected Resolve on a missing clone to fail")
	}
}
