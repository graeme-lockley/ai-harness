package onboarding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/runner"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

type testPublish struct {
	base gitclient.Exec
	mu   sync.Mutex
	call map[string]int

	fetchFn    func(context.Context, string) error
	checkoutFn func(context.Context, string, string) error
	commitFn   func(context.Context, string, string, ...string) (string, error)
	pushFn     func(context.Context, string, string) error
	refFn      func(context.Context, string, string) (string, bool, error)
	addFn      func(context.Context, string, string, string) error
	removeFn   func(context.Context, string, string) error
	ancestorFn func(context.Context, string, string, string) (bool, error)
}

func (p *testPublish) note(name string) {
	p.mu.Lock()
	if p.call == nil {
		p.call = map[string]int{}
	}
	p.call[name]++
	p.mu.Unlock()
}

func (p *testPublish) count(name string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.call[name]
}

func (p *testPublish) FetchOrigin(ctx context.Context, dir string) error {
	p.note("fetch")
	if p.fetchFn != nil {
		return p.fetchFn(ctx, dir)
	}
	return p.base.FetchOrigin(ctx, dir)
}

func (p *testPublish) CheckoutNewBranch(ctx context.Context, dir, branch string) error {
	p.note("checkout")
	if p.checkoutFn != nil {
		return p.checkoutFn(ctx, dir, branch)
	}
	return p.base.CheckoutNewBranch(ctx, dir, branch)
}

func (p *testPublish) CommitPaths(ctx context.Context, dir, message string, paths ...string) (string, error) {
	p.note("commit")
	if p.commitFn != nil {
		return p.commitFn(ctx, dir, message, paths...)
	}
	return p.base.CommitPaths(ctx, dir, message, paths...)
}

func (p *testPublish) PushBranch(ctx context.Context, dir, branch string) error {
	p.note("push")
	if p.pushFn != nil {
		return p.pushFn(ctx, dir, branch)
	}
	return p.base.PushBranch(ctx, dir, branch)
}

func (p *testPublish) RefCommit(ctx context.Context, dir, ref string) (string, bool, error) {
	p.note("ref")
	if p.refFn != nil {
		return p.refFn(ctx, dir, ref)
	}
	return p.base.RefCommit(ctx, dir, ref)
}

func (p *testPublish) AddWorktree(ctx context.Context, dir, ref, dest string) error {
	p.note("add")
	if p.addFn != nil {
		return p.addFn(ctx, dir, ref, dest)
	}
	return p.base.AddWorktree(ctx, dir, ref, dest)
}

func (p *testPublish) RemoveWorktree(ctx context.Context, dir, dest string) error {
	p.note("remove")
	if p.removeFn != nil {
		return p.removeFn(ctx, dir, dest)
	}
	return p.base.RemoveWorktree(ctx, dir, dest)
}

func (p *testPublish) IsAncestor(ctx context.Context, dir, commit, of string) (bool, error) {
	p.note("ancestor")
	if p.ancestorFn != nil {
		return p.ancestorFn(ctx, dir, commit, of)
	}
	return p.base.IsAncestor(ctx, dir, commit, of)
}

func setGitIdentity(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com",
	} {
		t.Setenv(k, v)
	}
}

type applyFixture struct {
	t       *testing.T
	m       *Manager
	id      string
	bare    string
	repoDir string
	url     string
	buf     *bytes.Buffer
	pub     *testPublish
}

func newApplyFixture(t *testing.T) *applyFixture {
	t.Helper()
	setGitIdentity(t)
	bare := testgit.Bare(t, "main", map[string]string{"README.md": "base\n"})
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	pub := &testPublish{base: gitclient.Exec{Log: log}}
	trans := &fakeTransient{fn: func(_ context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
		commands := []SetupCommand{{Name: "test", Command: "go test ./...", Evidence: "go.mod"}}
		if err := writeProposalRaw(spec.Dir, baseFiles(), manifestFor("build", "branch", commands, []string{"generated"})); err != nil {
			t.Errorf("write proposal: %v", err)
			return execute.AgentResult{Outcome: execute.Stuck}, false
		}
		return execute.AgentResult{Outcome: execute.OK}, true
	}}
	ws := t.TempDir()
	runs := t.TempDir()
	cfg := testConfig(gitclient.Exec{Log: log}, &fakeProjects{}, trans, &fakeModels{}, ws, runs, log)
	cfg.Publish = pub
	cfg.RemoteFor = func(githubrepo.Repo) string { return bare }
	cfg.NewID = func() string { return "sess-1" }
	m := New(cfg)
	url := "https://github.com/acme/tools"
	sess, err := m.Start(context.Background(), StartRequest{URL: url})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitState(t, m, sess.ID, StateReady)
	return &applyFixture{
		t: t, m: m, id: sess.ID, bare: bare, url: url,
		repoDir: filepath.Join(ws, "acme", "tools", "setup", sess.ID, "repo"),
		buf:     &buf, pub: pub,
	}
}

func (f *applyFixture) records() []map[string]any {
	f.t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(f.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			f.t.Fatalf("log line %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

func (f *applyFixture) findRecord(msg string) map[string]any {
	f.t.Helper()
	for _, rec := range f.records() {
		if rec["msg"] == msg {
			return rec
		}
	}
	f.t.Fatalf("no log record %q in %s", msg, f.buf.String())
	return nil
}

func withSeamNow[T any](target *T, replacement T, fn func()) {
	old := *target
	*target = replacement
	defer func() { *target = old }()
	fn()
}

func (f *applyFixture) session() Session {
	f.t.Helper()
	s, ok := f.m.Get(f.id)
	if !ok {
		f.t.Fatalf("session %s missing", f.id)
	}
	return s
}

func revParse(t *testing.T, dir, ref string) string {
	t.Helper()
	return strings.TrimSpace(testgit.Run(t, dir, "rev-parse", ref))
}

func TestOnboardingApplySetupProposal(t *testing.T) {
	ctx := context.Background()

	t.Run("apply publishes only reviewed files and repeat is idempotent", func(t *testing.T) {
		f := newApplyFixture(t)
		before := f.session()
		if before.State != StateReady || before.Branch != "" || before.Commit != "" || before.CompareURL != "" {
			t.Fatalf("before apply session = %+v", before)
		}
		res, err := f.m.Apply(ctx, f.id)
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		wantBranch := "harness-setup-sess-1"
		wantCompare := "https://github.com/acme/tools/compare/main...harness-setup-sess-1?expand=1"
		if res.Branch != wantBranch || len(res.Commit) != 40 || res.CompareURL != wantCompare {
			t.Fatalf("result = %+v", res)
		}
		if got := revParse(t, f.bare, "refs/heads/"+wantBranch); got != res.Commit {
			t.Errorf("remote branch = %s, want %s", got, res.Commit)
		}
		if got := revParse(t, f.bare, "refs/heads/main"); got == res.Commit {
			t.Error("apply moved main")
		}
		if out := testgit.Run(t, f.bare, "show", "--name-only", "--format=%s", res.Commit); !strings.Contains(out, "chore: add ai-harness project setup") {
			t.Errorf("commit message = %q", out)
		}
		tree := testgit.Run(t, f.bare, "ls-tree", "-r", "--name-only", res.Commit)
		for _, want := range []string{".ai-harness/harness.yaml", ".ai-harness/boards/build.board.yaml", ".ai-harness/README.md"} {
			if !strings.Contains(tree, want) {
				t.Errorf("branch tree missing %s: %s", want, tree)
			}
		}
		if strings.Contains(tree, ".harness/") {
			t.Errorf("branch tree includes .harness: %s", tree)
		}
		if out := testgit.Run(t, f.bare, "show", "--name-only", "--format=", revParse(t, f.bare, "refs/heads/main")); strings.Contains(out, ".ai-harness") {
			t.Errorf("main has proposed files: %s", out)
		}
		sess := f.session()
		if sess.State != StateApplied || sess.Branch != res.Branch || sess.Commit != res.Commit || sess.CompareURL != res.CompareURL {
			t.Errorf("applied session = %+v", sess)
		}
		rec := f.findRecord("onboarding applied")
		if rec["level"] != "INFO" || rec["project"] != "acme/tools" || rec["session"] != f.id ||
			rec["branch"] != res.Branch || rec["commit"] != res.Commit {
			t.Errorf("applied log = %v", rec)
		}
		if strings.Contains(f.buf.String(), res.CompareURL) || strings.Contains(f.buf.String(), "Plan carefully") {
			t.Errorf("log leaked compare URL or content: %s", f.buf.String())
		}

		// Remove the remote entirely and assert repeat apply never calls git or logs again.
		if err := os.RemoveAll(f.bare); err != nil {
			t.Fatal(err)
		}
		lines := len(f.records())
		calls := f.pub.count("push")
		again, err := f.m.Apply(ctx, f.id)
		if err != nil || again != res {
			t.Fatalf("repeat Apply = %+v, %v; want %+v", again, err, res)
		}
		if len(f.records()) != lines || f.pub.count("push") != calls {
			t.Error("repeat Apply performed work")
		}
	})

	t.Run("apply requires ready and unknown session", func(t *testing.T) {
		if _, err := newApplyFixture(t).m.Apply(ctx, "missing"); !errors.Is(err, ErrUnknownSetup) {
			t.Errorf("unknown Apply err = %v", err)
		}
		// A failed session is invalid_state.
		f := newApplyFixture(t)
		f.m.mu.Lock()
		rec := f.m.sessions[f.id]
		rec.state = StateFailed
		f.m.mu.Unlock()
		if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrInvalidState) {
			t.Errorf("failed Apply err = %v", err)
		}
		if _, err := f.m.Apply(ctx, "missing"); !errors.Is(err, ErrUnknownSetup) {
			t.Errorf("forgotten Apply err = %v", err)
		}
	})

	t.Run("a session forgotten while waiting for its lock is unknown", func(t *testing.T) {
		f := newApplyFixture(t)
		f.m.mu.Lock()
		rec := f.m.sessions[f.id]
		f.m.mu.Unlock()
		rec.opMu.Lock()
		looked := make(chan struct{})
		releaseLookup := make(chan struct{})
		withSeam(t, &acquireLookupHook, func() {
			close(looked)
			<-releaseLookup
		})
		errc := make(chan error, 1)
		go func() {
			_, err := f.m.Apply(ctx, f.id)
			errc <- err
		}()
		<-looked
		f.m.mu.Lock()
		delete(f.m.sessions, f.id)
		f.m.mu.Unlock()
		close(releaseLookup)
		rec.opMu.Unlock()
		if err := <-errc; !errors.Is(err, ErrUnknownSetup) {
			t.Errorf("stale acquire err = %v", err)
		}
	})

	t.Run("publish unavailable and missing proposal are internal", func(t *testing.T) {
		f := newApplyFixture(t)
		f.m.cfg.Publish = nil
		if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrInternal) {
			t.Errorf("nil publish err = %v", err)
		}
		if rec := f.findRecord("onboarding apply failed"); rec["reason"] != "internal" {
			t.Errorf("log = %v", rec)
		}
		f.m.cfg.Publish = f.pub
		f.m.mu.Lock()
		f.m.sessions[f.id].proposal = nil
		f.m.mu.Unlock()
		if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrInternal) {
			t.Errorf("nil proposal err = %v", err)
		}
	})

	t.Run("main gained harness or proposed path is main_changed", func(t *testing.T) {
		for _, name := range []string{".ai-harness/harness.yaml", ".ai-harness/README.md"} {
			t.Run(name, func(t *testing.T) {
				f := newApplyFixture(t)
				testgit.Commit(t, f.bare, "main", name, "operator change\n")
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrMainChanged) {
					t.Fatalf("Apply err = %v", err)
				}
				if f.session().State != StateReady {
					t.Errorf("state = %q, want ready", f.session().State)
				}
				if out := testgit.Run(t, f.bare, "branch", "--list", "harness-setup-sess-1"); strings.TrimSpace(out) != "" {
					t.Errorf("branch created: %q", out)
				}
				if out := testgit.Run(t, f.repoDir, "branch", "--list", "harness-setup-sess-1"); strings.TrimSpace(out) != "" {
					t.Errorf("local branch created: %q", out)
				}
				if _, err := os.Stat(filepath.Join(filepath.Dir(f.repoDir), applyWorktreeDir)); !os.IsNotExist(err) {
					t.Errorf("worktree not cleaned: %v", err)
				}
				rec := f.findRecord("onboarding apply failed")
				if rec["reason"] != "main_changed" || f.pub.count("push") != 0 || f.pub.count("commit") != 0 {
					t.Errorf("log/push/commit = %v %d %d", rec, f.pub.count("push"), f.pub.count("commit"))
				}
			})
		}
	})

	t.Run("revalidation failure is invalid_proposal and leaves ready", func(t *testing.T) {
		f := newApplyFixture(t)
		f.m.mu.Lock()
		rec := f.m.sessions[f.id]
		rec.proposal.Files = []SetupFile{{Path: ".ai-harness/README.md", Content: "only readme\n"}}
		f.m.mu.Unlock()
		if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrInvalidProposal) {
			t.Fatalf("Apply err = %v", err)
		}
		if f.session().State != StateReady {
			t.Errorf("state = %q", f.session().State)
		}
		if f.pub.count("commit") != 0 || f.pub.count("push") != 0 {
			t.Error("invalid proposal committed or pushed")
		}
		recLog := f.findRecord("onboarding apply failed")
		if recLog["reason"] != "invalid_proposal" || recLog["err"] != ReasonInvalidConfig {
			t.Errorf("log = %v", recLog)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(f.repoDir), applyWorktreeDir)); !os.IsNotExist(err) {
			t.Errorf("worktree not cleaned: %v", err)
		}
	})

	t.Run("git failures leave ready and retry works", func(t *testing.T) {
		boom := errors.New("boom")

		t.Run("fetch", func(t *testing.T) {
			f := newApplyFixture(t)
			f.pub.fetchFn = func(context.Context, string) error { return boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) || !strings.Contains(err.Error(), "boom") {
				t.Fatalf("err = %v", err)
			}
			if f.session().State != StateReady || f.findRecord("onboarding apply failed")["reason"] != "git_failed" {
				t.Error("session/log not safe failure")
			}
		})
		t.Run("add worktree", func(t *testing.T) {
			f := newApplyFixture(t)
			f.pub.addFn = func(context.Context, string, string, string) error { return boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
				t.Fatalf("err = %v", err)
			}
		})
		t.Run("ref commit", func(t *testing.T) {
			f := newApplyFixture(t)
			f.pub.refFn = func(context.Context, string, string) (string, bool, error) { return "", false, boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
				t.Fatalf("err = %v", err)
			}
		})
		t.Run("checkout", func(t *testing.T) {
			f := newApplyFixture(t)
			f.pub.checkoutFn = func(context.Context, string, string) error { return boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
				t.Fatalf("err = %v", err)
			}
		})
		t.Run("commit retry before any commit exists", func(t *testing.T) {
			f := newApplyFixture(t)
			f.pub.commitFn = func(context.Context, string, string, ...string) (string, error) { return "", boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
				t.Fatalf("first err = %v", err)
			}
			if f.session().State != StateReady {
				t.Fatalf("state = %q", f.session().State)
			}
			// The local branch exists at origin/main; the retry rewrites and commits on it.
			f.pub.commitFn = nil
			res, err := f.m.Apply(ctx, f.id)
			if err != nil {
				t.Fatalf("retry: %v", err)
			}
			if res.Branch != "harness-setup-sess-1" || f.pub.count("checkout") != 1 {
				t.Errorf("retry result = %+v, checkouts = %d", res, f.pub.count("checkout"))
			}
			if got := revParse(t, f.bare, "refs/heads/harness-setup-sess-1"); got != res.Commit {
				t.Errorf("remote branch = %s, want %s", got, res.Commit)
			}
		})
		t.Run("is ancestor error", func(t *testing.T) {
			f := newApplyFixture(t)
			testgit.Run(t, f.repoDir, "checkout", "-b", "harness-setup-sess-1")
			f.pub.ancestorFn = func(context.Context, string, string, string) (bool, error) { return false, boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
				t.Fatalf("err = %v", err)
			}
		})
		t.Run("existing branch retry commit error and write error", func(t *testing.T) {
			f := newApplyFixture(t)
			testgit.Run(t, f.repoDir, "checkout", "-b", "harness-setup-sess-1")
			f.pub.commitFn = func(context.Context, string, string, ...string) (string, error) { return "", boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
				t.Fatalf("commit err = %v", err)
			}
			f.pub.commitFn = nil
			withSeamNow(&writeFileFS, func(name string, data []byte, perm os.FileMode) error {
				if strings.Contains(name, "/repo/") {
					return boom
				}
				return os.WriteFile(name, data, perm)
			}, func() {
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
					t.Fatalf("write err = %v", err)
				}
			})
			res, err := f.m.Apply(ctx, f.id)
			if err != nil {
				t.Fatalf("final retry: %v", err)
			}
			if res.Branch != "harness-setup-sess-1" {
				t.Errorf("result = %+v", res)
			}
		})
		t.Run("write error after checkout keeps retry safe", func(t *testing.T) {
			f := newApplyFixture(t)
			withSeamNow(&writeFileFS, func(name string, data []byte, perm os.FileMode) error {
				if strings.Contains(name, "/repo/") {
					return boom
				}
				return os.WriteFile(name, data, perm)
			}, func() {
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
					t.Fatalf("write err = %v", err)
				}
			})
			if f.session().State != StateReady {
				t.Errorf("state = %q", f.session().State)
			}
			res, err := f.m.Apply(ctx, f.id)
			if err != nil || res.Branch != "harness-setup-sess-1" {
				t.Fatalf("retry = %+v, %v", res, err)
			}
		})
		t.Run("push failure stores commit and retries push only, redacted", func(t *testing.T) {
			f := newApplyFixture(t)
			secret := "https://bot:ghp_secret@github.com/acme/tools"
			f.pub.pushFn = func(context.Context, string, string) error {
				return errors.New("push rejected for " + secret)
			}
			_, err := f.m.Apply(ctx, f.id)
			if !errors.Is(err, ErrGit) || strings.Contains(err.Error(), "ghp_secret") || strings.Contains(err.Error(), "bot:") {
				t.Fatalf("push err = %v", err)
			}
			sess := f.session()
			if sess.State != StateReady || sess.Branch != "" || sess.Commit != "" || sess.CompareURL != "" {
				t.Fatalf("failed push session = %+v", sess)
			}
			rec := f.findRecord("onboarding apply failed")
			if rec["reason"] != "git_failed" || strings.Contains(f.buf.String(), "ghp_secret") || strings.Contains(f.buf.String(), "bot:") {
				t.Errorf("log = %v; buf = %s", rec, f.buf.String())
			}
			if f.pub.count("commit") != 1 || f.pub.count("push") != 1 {
				t.Fatalf("calls commit=%d push=%d", f.pub.count("commit"), f.pub.count("push"))
			}
			if out := testgit.Run(t, f.bare, "branch", "--list", "harness-setup-sess-1"); strings.TrimSpace(out) != "" {
				t.Errorf("remote branch present after failed push: %q", out)
			}
			f.pub.pushFn = nil
			res, err := f.m.Apply(ctx, f.id)
			if err != nil {
				t.Fatalf("retry: %v", err)
			}
			if f.pub.count("commit") != 1 || f.pub.count("push") != 2 {
				t.Errorf("retry calls commit=%d push=%d, want 1, 2", f.pub.count("commit"), f.pub.count("push"))
			}
			if got := revParse(t, f.bare, "refs/heads/harness-setup-sess-1"); got != res.Commit {
				t.Errorf("remote branch = %s, want %s", got, res.Commit)
			}
		})
		t.Run("push failure then main moves is main_changed", func(t *testing.T) {
			f := newApplyFixture(t)
			f.pub.pushFn = func(context.Context, string, string) error { return boom }
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
				t.Fatalf("first err = %v", err)
			}
			f.pub.pushFn = nil
			testgit.Commit(t, f.bare, "main", "UPSTREAM.md", "moved\n")
			if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrMainChanged) {
				t.Fatalf("retry err = %v", err)
			}
			if f.pub.count("push") != 1 {
				t.Errorf("push called on main_changed: %d", f.pub.count("push"))
			}
			if f.pub.count("commit") != 1 {
				t.Errorf("commit called on main_changed: %d", f.pub.count("commit"))
			}
		})
	})

	t.Run("seam errors in worktree inspection and validation", func(t *testing.T) {
		boom := errors.New("seam")
		t.Run("lstat harness error", func(t *testing.T) {
			f := newApplyFixture(t)
			withSeamNow(&lstatFS, func(string) (os.FileInfo, error) { return nil, boom }, func() {
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
					t.Fatalf("err = %v", err)
				}
			})
			if f.session().State != StateReady {
				t.Error("state changed")
			}
		})
		t.Run("lstat proposed path error", func(t *testing.T) {
			f := newApplyFixture(t)
			withSeamNow(&lstatFS, func(p string) (os.FileInfo, error) {
				if strings.HasSuffix(p, "harness.yaml") {
					return nil, os.ErrNotExist
				}
				return nil, boom
			}, func() {
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
					t.Fatalf("err = %v", err)
				}
			})
		})
		t.Run("snapshot error", func(t *testing.T) {
			f := newApplyFixture(t)
			withSeamNow(&lstatFS, func(p string) (os.FileInfo, error) {
				if filepath.Base(p) == ".ai-harness" && !strings.Contains(p, "apply-worktree"+string(filepath.Separator)+".ai-harness"+string(filepath.Separator)+"boards") && !strings.Contains(p, ".ai-harness"+string(filepath.Separator)+"README") && !strings.Contains(p, ".ai-harness"+string(filepath.Separator)+"harness") && !strings.Contains(p, ".ai-harness"+string(filepath.Separator)+"boards") && !strings.Contains(p, ".ai-harness"+string(filepath.Separator)+"templates") && !strings.Contains(p, ".ai-harness"+string(filepath.Separator)+"prompts") && !strings.Contains(p, ".ai-harness"+string(filepath.Separator)+"gates") {
					return nil, boom
				}
				return os.Lstat(p)
			}, func() {
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
					t.Fatalf("err = %v", err)
				}
			})
		})
		t.Run("validation mkdir error", func(t *testing.T) {
			f := newApplyFixture(t)
			withSeamNow(&mkdirAllFS, func(string, os.FileMode) error { return boom }, func() {
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
					t.Fatalf("err = %v", err)
				}
			})
		})
		t.Run("validation write error", func(t *testing.T) {
			f := newApplyFixture(t)
			withSeamNow(&writeFileFS, func(string, []byte, os.FileMode) error { return boom }, func() {
				if _, err := f.m.Apply(ctx, f.id); !errors.Is(err, ErrGit) {
					t.Fatalf("err = %v", err)
				}
			})
		})
	})

	t.Run("cancel serializes with apply and never deletes remote branch", func(t *testing.T) {
		f := newApplyFixture(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		f.pub.fetchFn = func(ctx context.Context, dir string) error {
			close(entered)
			<-release
			return f.pub.base.FetchOrigin(ctx, dir)
		}
		type applyRes struct {
			res ApplyResult
			err error
		}
		applyc := make(chan applyRes, 1)
		go func() {
			res, err := f.m.Apply(ctx, f.id)
			applyc <- applyRes{res, err}
		}()
		<-entered
		cancelc := make(chan bool, 1)
		go func() {
			ok, _ := f.m.Cancel(f.id)
			cancelc <- ok
		}()
		select {
		case <-cancelc:
			t.Fatal("Cancel returned while Apply held the session lock")
		case <-time.After(30 * time.Millisecond):
		}
		close(release)
		out := <-applyc
		if out.err != nil {
			t.Fatalf("Apply: %v", out.err)
		}
		if ok := <-cancelc; !ok {
			t.Error("Cancel returned false")
		}
		if _, ok := f.m.Get(f.id); ok {
			t.Error("session not forgotten after cancel")
		}
		if got := revParse(t, f.bare, "refs/heads/"+out.res.Branch); got != out.res.Commit {
			t.Errorf("remote branch = %s, want retained %s", got, out.res.Commit)
		}
		if _, err := os.Stat(filepath.Dir(f.repoDir)); !os.IsNotExist(err) {
			t.Errorf("setup dir not removed: %v", err)
		}
	})

}
