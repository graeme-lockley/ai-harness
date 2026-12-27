package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
)

const testHarnessYAML = `integration: branch
boards:
  - { id: build, priority: 1 }
`

const testBoardYAML = `id: build
version: 1
entry: plan
columns:
  - id: plan
    description: "Plan the card."
    wip: unlimited
    action: { type: human, description: "Plan.", prompt: "Plan." }
  - id: done
    description: "Done."
`

const testTemplateMD = `---
id: story
version: 1
fields: []
sections: []
---
Body.
`

type fakeGit struct {
	mu          sync.Mutex
	hasMain     bool
	hasMainErr  error
	cloneErr    error
	cloneFn     func(ctx context.Context, remote, dir string) (string, error)
	status      gitclient.Status
	statusErr   error
	statusFn    func(ctx context.Context, dir string) (gitclient.Status, error)
	cloneCalls  int
	remoteCalls int
	remotes     []string
	cloneDirs   []string
	cloneRemote string
}

func (g *fakeGit) Clone(ctx context.Context, remote, dir string) (string, error) {
	g.mu.Lock()
	g.cloneCalls++
	g.cloneRemote = remote
	g.cloneDirs = append(g.cloneDirs, dir)
	fn := g.cloneFn
	err := g.cloneErr
	g.mu.Unlock()
	if fn != nil {
		return fn(ctx, remote, dir)
	}
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git", "info"), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		return "", err
	}
	return "abc", nil
}

func (g *fakeGit) Status(ctx context.Context, dir string) (gitclient.Status, error) {
	g.mu.Lock()
	fn := g.statusFn
	st := g.status
	err := g.statusErr
	g.mu.Unlock()
	if fn != nil {
		return fn(ctx, dir)
	}
	return st, err
}

func (g *fakeGit) RemoteHasMain(ctx context.Context, remote string) (bool, error) {
	g.mu.Lock()
	g.remoteCalls++
	g.remotes = append(g.remotes, remote)
	has := g.hasMain
	err := g.hasMainErr
	g.mu.Unlock()
	return has, err
}

func (g *fakeGit) cloneCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cloneCalls
}

func (g *fakeGit) remoteCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.remoteCalls
}

type fakeProjects struct {
	mu   sync.Mutex
	fn   func(ctx context.Context, name string) (project.Project, error)
	err  error
	seen []string
}

func (p *fakeProjects) ByName(ctx context.Context, name string) (project.Project, error) {
	p.mu.Lock()
	p.seen = append(p.seen, name)
	fn := p.fn
	err := p.err
	p.mu.Unlock()
	if fn != nil {
		return fn(ctx, name)
	}
	if err != nil {
		return project.Project{}, err
	}
	return project.Project{}, project.ErrUnknownProject
}

type fakeModels struct {
	mu       sync.Mutex
	defined  bool
	model    string
	modelErr error
	calls    []string
}

func (m *fakeModels) Defines(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, "defines:"+name)
	return m.defined
}

func (m *fakeModels) Model(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, "model:"+name)
	return m.model, m.modelErr
}

type fakeTransient struct {
	mu       sync.Mutex
	spec     runner.TransientSpec
	calls    int
	fn       func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool)
	started  chan struct{}
	startOne sync.Once
}

func (tr *fakeTransient) RunTransient(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
	tr.mu.Lock()
	tr.spec = spec
	tr.calls++
	fn := tr.fn
	tr.mu.Unlock()
	if tr.started != nil {
		tr.startOne.Do(func() { close(tr.started) })
	}
	if fn != nil {
		return fn(ctx, spec)
	}
	return execute.AgentResult{Outcome: execute.OK}, true
}

func (tr *fakeTransient) captured() runner.TransientSpec {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.spec
}

func testConfig(git Git, projects Projects, transient Transient, models Models, ws, runs string, log *slog.Logger) Config {
	var seq atomic.Int64
	cfg := Config{
		Git:           git,
		Projects:      projects,
		Transient:     transient,
		Models:        models,
		WorkspacesDir: ws,
		RunsDir:       runs,
		Log:           log,
		NewID:         func() string { return fmt.Sprintf("setup-%d", seq.Add(1)) },
	}
	if log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return cfg
}

func newTestManager(t *testing.T, git Git, projects Projects, transient Transient, models Models, log *slog.Logger) (*Manager, string, string) {
	t.Helper()
	ws := t.TempDir()
	runs := t.TempDir()
	return New(testConfig(git, projects, transient, models, ws, runs, log)), ws, runs
}

func baseFiles() map[string]string {
	return map[string]string{
		".ai-harness/harness.yaml":            testHarnessYAML,
		".ai-harness/boards/build.board.yaml": testBoardYAML,
		".ai-harness/templates/story.md":      testTemplateMD,
		".ai-harness/prompts/plan.md":         "Plan carefully.\n",
		".ai-harness/gates/check.sh":          "#!/bin/sh\necho ok\n",
		".ai-harness/README.md":               "# Harness\n",
	}
}

func manifestFor(board, integration string, commands []SetupCommand, notes []string) string {
	m := manifest{Board: board, Integration: integration, Commands: commands, Notes: notes}
	b, _ := json.Marshal(m)
	return string(b)
}

func writeFileAt(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeBaseRepo(t *testing.T, repoDir string) map[string]string {
	t.Helper()
	files := baseFiles()
	for rel, content := range files {
		writeFileAt(t, filepath.Join(repoDir, filepath.FromSlash(rel)), content)
	}
	return files
}

func writeProposal(t *testing.T, repoDir string, files map[string]string, manifestJSON string) {
	t.Helper()
	for rel, content := range files {
		writeFileAt(t, filepath.Join(repoDir, filepath.FromSlash(rel)), content)
	}
	writeFileAt(t, filepath.Join(repoDir, ".harness", "setup-proposal.json"), manifestJSON)
}

func writeProposalRaw(dir string, files map[string]string, manifestJSON string) error {
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return err
		}
	}
	p := filepath.Join(dir, ".harness", "setup-proposal.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(manifestJSON), 0o644)
}

func validProposalWritesErr(dir string) error {
	commands := []SetupCommand{
		{Name: "test", Command: "go test ./...", Evidence: "go.mod"},
	}
	return writeProposalRaw(dir, baseFiles(), manifestFor("build", "branch", commands, []string{"generated"}))
}

func waitState(t *testing.T, m *Manager, id, want string) Session {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last Session
	for time.Now().Before(deadline) {
		s, ok := m.Get(id)
		if !ok {
			t.Fatalf("session %s disappeared", id)
		}
		last = s
		if s.State == want {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("session %s state = %q, want %q (%+v)", id, last.State, want, last)
	return Session{}
}

func validateManager(git Git) *Manager {
	return New(Config{Git: git, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

type fakeDirEntry struct {
	name string
	dir  bool
	typ  os.FileMode
	info os.FileInfo
	err  error
}

func (e fakeDirEntry) Name() string               { return e.name }
func (e fakeDirEntry) IsDir() bool                { return e.dir }
func (e fakeDirEntry) Type() os.FileMode          { return e.typ }
func (e fakeDirEntry) Info() (os.FileInfo, error) { return e.info, e.err }

func withSeam[T any](t *testing.T, target *T, replacement T) {
	t.Helper()
	old := *target
	*target = replacement
	t.Cleanup(func() { *target = old })
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func isNotExist(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

func remoteForTest(repo githubrepo.Repo) string { return repo.URL() }

var _ = strings.Contains
