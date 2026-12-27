package onboarding

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

const finishWorktreeDir = "finish-worktree"

func (m *Manager) logNotMerged(ctx context.Context, rec *active, reason, errText string) {
	attrs := []any{"project", rec.project, "session", rec.id, "reason", reason}
	if errText != "" {
		attrs = append(attrs, "err", errText)
	}
	m.cfg.Log.WarnContext(ctx, "onboarding not merged", attrs...)
}

func (m *Manager) logFinishFailed(ctx context.Context, rec *active, err error) {
	m.cfg.Log.WarnContext(ctx, "onboarding finish failed", "project", rec.project, "session", rec.id,
		"reason", "git_failed", "err", redactErrText(err))
}

func inspectMergedHarness(worktree string) (reason, errText string) {
	info, err := lstatFS(filepath.Join(worktree, filepath.FromSlash(setupHarnessRel)))
	if err != nil {
		if os.IsNotExist(err) {
			return "missing_harness", ""
		}
		return "invalid_harness", redactErrText(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "invalid_harness", "harness.yaml is not a regular file"
	}
	_, loaded, lerr := board.LoadProject(worktree)
	if lerr != nil || len(loaded) == 0 {
		msg := "no boards loaded"
		if lerr != nil {
			msg = redactErrText(lerr)
		}
		return "invalid_harness", msg
	}
	for _, lb := range loaded {
		if !lb.Valid() {
			return "invalid_harness", fmt.Sprintf("board %s is invalid", lb.Ref.ID)
		}
	}
	for id, lt := range template.LoadDir(worktree) {
		if !lt.Valid() {
			return "invalid_harness", fmt.Sprintf("template %s is invalid", id)
		}
	}
	return "", ""
}

func registerFailure(err error) (error, string) {
	text := redactErrText(err)
	switch {
	case errors.Is(err, githubrepo.ErrInvalidURL), errors.Is(err, ErrInvalidURL):
		return fmt.Errorf("%w: %s", ErrInvalidURL, text), "invalid_url"
	case errors.Is(err, project.ErrNotHarnessProject):
		return fmt.Errorf("%w: %s", project.ErrNotHarnessProject, text), "not_a_harness_project"
	case errors.Is(err, project.ErrInvalidConfig), errors.Is(err, ErrInvalidHarnessConfig):
		return fmt.Errorf("%w: %s", ErrInvalidHarnessConfig, text), "invalid_harness_config"
	case errors.Is(err, project.ErrGit), errors.Is(err, ErrGit):
		return fmt.Errorf("%w: %s", ErrGit, text), "git_failed"
	case errors.Is(err, ErrStoreUnavailable):
		return fmt.Errorf("%w: %s", ErrStoreUnavailable, text), "store_unavailable"
	default:
		return fmt.Errorf("%w: %s", ErrInternal, text), "internal"
	}
}

// Finish checks that latest origin/main is a valid harness project, registers it through the
// existing registry, cleans the setup session and forgets it. It never writes main or merges.
func (m *Manager) Finish(ctx context.Context, id string) (project.Project, error) {
	rec, err := m.acquireSession(id)
	if err != nil {
		return project.Project{}, err
	}
	defer rec.opMu.Unlock()
	return m.finishLocked(ctx, rec)
}

func (m *Manager) finishLocked(ctx context.Context, rec *active) (project.Project, error) {
	m.mu.Lock()
	if rec.state != StateApplied {
		state := rec.state
		m.mu.Unlock()
		return project.Project{}, fmt.Errorf("%w: %s", ErrInvalidState, state)
	}
	repoDir := filepath.Join(rec.setupDir, "repo")
	url := rec.url
	m.mu.Unlock()

	pub := m.cfg.Publish
	if pub == nil {
		m.cfg.Log.WarnContext(ctx, "onboarding finish failed", "project", rec.project, "session", rec.id,
			"reason", "internal", "err", ErrInternal.Error())
		return project.Project{}, fmt.Errorf("%w: publishing unavailable", ErrInternal)
	}
	if err := pub.FetchOrigin(ctx, repoDir); err != nil {
		m.logFinishFailed(ctx, rec, err)
		return project.Project{}, gitFailed(err)
	}
	worktree := filepath.Join(rec.setupDir, finishWorktreeDir)
	if err := pub.AddWorktree(ctx, repoDir, "origin/main", worktree); err != nil {
		m.logFinishFailed(ctx, rec, err)
		return project.Project{}, gitFailed(err)
	}
	reason, errText := inspectMergedHarness(worktree)
	removeWorktreeBestEffort(pub, repoDir, worktree)
	switch reason {
	case "missing_harness":
		m.logNotMerged(ctx, rec, reason, "")
		return project.Project{}, fmt.Errorf("%w: main has no .ai-harness/harness.yaml", ErrNotMerged)
	case "invalid_harness":
		m.logNotMerged(ctx, rec, reason, errText)
		return project.Project{}, fmt.Errorf("%w: %s", ErrInvalidHarnessConfig, errText)
	}

	register := m.cfg.Register
	if register == nil {
		err := fmt.Errorf("%w: no project registry configured", ErrStoreUnavailable)
		m.cfg.Log.WarnContext(ctx, "onboarding register failed", "project", rec.project, "session", rec.id,
			"reason", "store_unavailable", "err", redactErrText(err))
		return project.Project{}, err
	}
	p, _, err := register.Register(ctx, url)
	if err != nil {
		wrapped, reason := registerFailure(err)
		m.cfg.Log.WarnContext(ctx, "onboarding register failed", "project", rec.project, "session", rec.id,
			"reason", reason, "err", redactErrText(wrapped))
		return project.Project{}, wrapped
	}

	if err := removeAllFS(rec.setupDir); err != nil {
		m.cfg.Log.WarnContext(ctx, "onboarding cleanup failed", "project", rec.project, "session", rec.id,
			"err", redactErrText(err))
	}
	_ = os.Remove(filepath.Dir(rec.setupDir))
	_ = removeAllFS(rec.logDir)
	_ = os.Remove(filepath.Dir(rec.logDir))
	m.mu.Lock()
	delete(m.sessions, rec.id)
	if m.byProject[rec.project] == rec.id {
		delete(m.byProject, rec.project)
	}
	m.mu.Unlock()
	m.cfg.Log.InfoContext(ctx, "onboarding registered", "project", rec.project, "session", rec.id,
		"boards", len(p.Boards))
	return p, nil
}
