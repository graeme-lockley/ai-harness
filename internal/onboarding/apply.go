package onboarding

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
)

const (
	setupHarnessRel  = ".ai-harness/harness.yaml"
	applyCommitMsg   = "chore: add ai-harness project setup"
	setupBranchPref  = "harness-setup-"
	applyWorktreeDir = "apply-worktree"
)

// acquireSession returns the active session with its operation lock held. The caller must
// unlock rec.opMu. Cancel and Finish take the same lock after waiting for the run to exit.
var acquireLookupHook = func() {}

func (m *Manager) acquireSession(id string) (*active, error) {
	m.mu.Lock()
	rec := m.sessions[id]
	m.mu.Unlock()
	if rec == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownSetup, id)
	}
	acquireLookupHook()
	rec.opMu.Lock()
	m.mu.Lock()
	live := m.sessions[id] == rec
	m.mu.Unlock()
	if !live {
		rec.opMu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrUnknownSetup, id)
	}
	return rec, nil
}

func redactErrText(err error) string {
	return githubrepo.RedactText(err.Error())
}

func gitFailed(err error) error {
	return fmt.Errorf("%w: %s", ErrGit, redactErrText(err))
}

func setupCompareURL(projectURL, branch string) string {
	repo, _ := githubrepo.Parse(projectURL)
	return repo.URL() + "/compare/main..." + branch + "?expand=1"
}

func (m *Manager) logApplyFailed(ctx context.Context, rec *active, reason, errText string) {
	m.cfg.Log.WarnContext(ctx, "onboarding apply failed", "project", rec.project, "session", rec.id,
		"reason", reason, "err", errText)
}

func mainChangedIn(workdir string, proposal *Proposal) (bool, error) {
	check := func(rel string) (bool, error) {
		_, err := lstatFS(filepath.Join(workdir, filepath.FromSlash(rel)))
		if err == nil {
			return true, nil
		}
		if !os.IsNotExist(err) {
			return false, err
		}
		return false, nil
	}
	if changed, err := check(setupHarnessRel); err != nil || changed {
		return changed, err
	}
	for _, f := range proposal.Files {
		if changed, err := check(f.Path); err != nil || changed {
			return changed, err
		}
	}
	return false, nil
}

func writeSetupFiles(dir string, files []SetupFile) error {
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := mkdirAllFS(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := writeFileFS(p, []byte(f.Content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func validationFiles(proposal *Proposal) []SetupFile {
	files := append([]SetupFile{}, proposal.Files...)
	b, _ := json.Marshal(manifest{
		Board: proposal.Board, Integration: proposal.Integration,
		Commands: proposal.Commands, Notes: proposal.Notes,
	})
	return append(files, SetupFile{Path: manifestRel, Content: string(b)})
}

func proposalPaths(proposal *Proposal) []string {
	paths := make([]string, 0, len(proposal.Files))
	for _, f := range proposal.Files {
		paths = append(paths, f.Path)
	}
	return paths
}

func removeWorktreeBestEffort(pub PublishGit, repoDir, dest string) {
	_ = pub.RemoveWorktree(context.Background(), repoDir, dest)
}

// Apply publishes a ready proposal to a unique setup branch in the target repository. It
// returns the stored result on repeated calls after success.
func (m *Manager) Apply(ctx context.Context, id string) (ApplyResult, error) {
	rec, err := m.acquireSession(id)
	if err != nil {
		return ApplyResult{}, err
	}
	defer rec.opMu.Unlock()
	return m.applyLocked(ctx, rec)
}

func (m *Manager) applyLocked(ctx context.Context, rec *active) (ApplyResult, error) {
	m.mu.Lock()
	if rec.state == StateApplied {
		result := ApplyResult{Branch: rec.branch, Commit: rec.commit, CompareURL: rec.compareURL}
		m.mu.Unlock()
		return result, nil
	}
	if rec.state != StateReady {
		state := rec.state
		m.mu.Unlock()
		return ApplyResult{}, fmt.Errorf("%w: %s", ErrInvalidState, state)
	}
	proposal := rec.proposal
	prefs := rec.prefs
	repoDir := filepath.Join(rec.setupDir, "repo")
	pendingCommit := rec.pendingCommit
	url := rec.url
	m.mu.Unlock()

	pub := m.cfg.Publish
	if pub == nil || proposal == nil {
		m.logApplyFailed(ctx, rec, "internal", ErrInternal.Error())
		return ApplyResult{}, fmt.Errorf("%w: publishing unavailable", ErrInternal)
	}

	if err := pub.FetchOrigin(ctx, repoDir); err != nil {
		m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
		return ApplyResult{}, gitFailed(err)
	}
	worktree := filepath.Join(rec.setupDir, applyWorktreeDir)
	if err := pub.AddWorktree(ctx, repoDir, "origin/main", worktree); err != nil {
		m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
		return ApplyResult{}, gitFailed(err)
	}
	worktreeLive := true
	defer func() {
		if worktreeLive {
			removeWorktreeBestEffort(pub, repoDir, worktree)
		}
	}()

	changed, err := mainChangedIn(worktree, proposal)
	if err != nil {
		m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
		return ApplyResult{}, gitFailed(err)
	}
	if changed {
		m.logApplyFailed(ctx, rec, "main_changed", ErrMainChanged.Error())
		return ApplyResult{}, fmt.Errorf("%w: main has .ai-harness files from another change", ErrMainChanged)
	}
	existing, err := snapshotHarness(worktree)
	if err != nil {
		m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
		return ApplyResult{}, gitFailed(err)
	}
	if err := writeSetupFiles(worktree, validationFiles(proposal)); err != nil {
		m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
		return ApplyResult{}, gitFailed(err)
	}
	if _, reason := m.validate(ctx, worktree, prefs, existing); reason != "" {
		m.logApplyFailed(ctx, rec, "invalid_proposal", reason)
		return ApplyResult{}, fmt.Errorf("%w: %s", ErrInvalidProposal, reason)
	}
	removeWorktreeBestEffort(pub, repoDir, worktree)
	worktreeLive = false

	branch := setupBranchPref + rec.id
	refName := "refs/heads/" + branch
	tip, exists, err := pub.RefCommit(ctx, repoDir, refName)
	if err != nil {
		m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
		return ApplyResult{}, gitFailed(err)
	}
	var commit string
	if !exists {
		if err := pub.CheckoutNewBranch(ctx, repoDir, branch); err != nil {
			m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
			return ApplyResult{}, gitFailed(err)
		}
		if err := writeSetupFiles(repoDir, proposal.Files); err != nil {
			m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
			return ApplyResult{}, gitFailed(err)
		}
		commit, err = pub.CommitPaths(ctx, repoDir, applyCommitMsg, proposalPaths(proposal)...)
		if err != nil {
			m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
			return ApplyResult{}, gitFailed(err)
		}
		m.mu.Lock()
		rec.pendingCommit = commit
		m.mu.Unlock()
	} else {
		ok, err := pub.IsAncestor(ctx, repoDir, "origin/main", tip)
		if err != nil {
			m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
			return ApplyResult{}, gitFailed(err)
		}
		if !ok {
			m.logApplyFailed(ctx, rec, "main_changed", ErrMainChanged.Error())
			return ApplyResult{}, fmt.Errorf("%w: setup branch is not based on latest origin/main", ErrMainChanged)
		}
		if pendingCommit != "" && pendingCommit == tip {
			commit = pendingCommit
		} else {
			if err := writeSetupFiles(repoDir, proposal.Files); err != nil {
				m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
				return ApplyResult{}, gitFailed(err)
			}
			commit, err = pub.CommitPaths(ctx, repoDir, applyCommitMsg, proposalPaths(proposal)...)
			if err != nil {
				m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
				return ApplyResult{}, gitFailed(err)
			}
			m.mu.Lock()
			rec.pendingCommit = commit
			m.mu.Unlock()
		}
	}

	compareURL := setupCompareURL(url, branch)
	if err := pub.PushBranch(ctx, repoDir, branch); err != nil {
		m.logApplyFailed(ctx, rec, "git_failed", redactErrText(err))
		return ApplyResult{}, gitFailed(err)
	}
	result := ApplyResult{Branch: branch, Commit: commit, CompareURL: compareURL}
	m.mu.Lock()
	rec.state = StateApplied
	rec.branch = branch
	rec.commit = commit
	rec.compareURL = compareURL
	m.cfg.Log.InfoContext(ctx, "onboarding applied", "project", rec.project, "session", rec.id,
		"branch", branch, "commit", commit)
	m.mu.Unlock()
	return result, nil
}
