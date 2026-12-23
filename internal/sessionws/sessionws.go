// Package sessionws keeps one persistent working copy per served project for project sessions.
// It owns the clone and the git operations on it; it adds no HTTP paths, Pi wiring or store
// writes. The clone is not a row in the card workspace pool, so no card start, dispatch or
// freshen can bind it.
package sessionws

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNotServed is returned by Ensure for a project that is no longer served.
var ErrNotServed = errors.New("project is not served")

// Spec is what a session workspace needs to know about a served project.
type Spec struct {
	Name   string // owner/repo
	Remote string // clone URL
}

// Git is the git subset the session workspace uses.
type Git interface {
	Clone(ctx context.Context, remote, dir string) (commit string, err error)
	Status(ctx context.Context, dir string) (Status, error)
	Reset(ctx context.Context, dir, branch string) (commit string, err error)
}

// Projects looks a served project up by name.
type Projects interface {
	// Served reports the project's spec; ok is false when the project is not served.
	Served(ctx context.Context, name string) (spec Spec, ok bool, err error)
}

// Manager creates and returns the persistent session workspace of a served project.
type Manager struct {
	git           Git
	projects      Projects
	workspacesDir string
	log           *slog.Logger
}

// New builds a Manager. workspacesDir is $SYSTEM_HOME/workspaces, under which each project's
// session lives at <owner>/<repo>/session.
func New(git Git, projects Projects, workspacesDir string, log *slog.Logger) *Manager {
	return &Manager{git: git, projects: projects, workspacesDir: workspacesDir, log: log}
}

// Session is one project's persistent session workspace.
type Session struct {
	dir  string
	spec Spec
	git  Git
	log  *slog.Logger
}

// File is one dirty path of the session clone, in git's porcelain v2 order.
type File struct {
	Path        string
	XY          string // index/worktree code: ".M", "M.", "R.", "??" for untracked, …
	RenamedFrom string // the original path of a rename or copy; empty otherwise
}

// Status is the session clone's checked-out branch (or detached HEAD), commit, upstream and
// ahead/behind counts, and dirty set.
type Status struct {
	Branch   string
	Detached bool // Branch is empty exactly when Detached
	Commit   string
	Upstream string // empty when the branch has no upstream
	Ahead    int    // 0 when there is no upstream
	Behind   int    // 0 when there is no upstream
	Files    []File
}

// Dir is the session clone's directory.
func (s *Session) Dir() string { return s.dir }

// Status reads the session clone's branch, commit, upstream and dirty set. It is read-only and
// cheap enough to call after every Pi tool call.
func (s *Session) Status(ctx context.Context) (Status, error) {
	return s.git.Status(ctx, s.dir)
}

// Reset discards all local work in the session clone and takes origin's branch as it is now,
// returning the fresh status. An empty branch means main.
func (s *Session) Reset(ctx context.Context, branch string) (Status, error) {
	if branch == "" {
		branch = "main"
	}
	commit, err := s.git.Reset(ctx, s.dir, branch)
	if err != nil {
		return Status{}, err
	}
	st, err := s.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	if s.log != nil {
		s.log.InfoContext(ctx, "session workspace reset", "project", s.spec.Name, "branch", branch, "commit", commit)
	}
	return st, nil
}

// Ensure returns the served project's session workspace, cloning it on first use. Later calls
// reuse the clone exactly as it is: nothing is fetched, reset or logged.
func (m *Manager) Ensure(ctx context.Context, name string) (*Session, error) {
	spec, ok, err := m.projects.Served(ctx, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotServed, name)
	}
	dir := filepath.Join(m.workspacesDir, filepath.FromSlash(spec.Name), "session")
	s := &Session{dir: dir, spec: spec, git: m.git, log: m.log}
	if _, err := os.Stat(dir); err == nil {
		return s, nil
	}
	// Cloned aside and moved into place, so a clone cut short never passes for a session.
	tmp := dir + ".clone"
	os.RemoveAll(tmp)
	if _, err := m.git.Clone(ctx, spec.Remote, tmp); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	if err := exclude(dir); err != nil {
		// The clone was not made ready, so it must not be reused as a ready session.
		os.RemoveAll(dir)
		return nil, err
	}
	if m.log != nil {
		m.log.InfoContext(ctx, "session workspace created", "project", spec.Name, "dir", dir)
	}
	return s, nil
}

// exclude keeps `.harness/` out of git in a clone, adding it to `.git/info/exclude` unless it
// is already there.
func exclude(dir string) error {
	info := filepath.Join(dir, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		return err
	}
	path := filepath.Join(info, "exclude")
	old, _ := os.ReadFile(path)
	line := ".harness/"
	if slices.Contains(strings.Split(string(old), "\n"), line) {
		return nil
	}
	return os.WriteFile(path, append(old, "\n"+line+"\n"...), 0o644)
}
