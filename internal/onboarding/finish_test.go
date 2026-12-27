package onboarding

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

type fakeRegistrar struct {
	mu      sync.Mutex
	calls   int
	urls    []string
	project project.Project
	err     error
}

func (r *fakeRegistrar) Register(_ context.Context, url string) (project.Project, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.urls = append(r.urls, url)
	if r.err != nil {
		return project.Project{}, false, r.err
	}
	return r.project, true, nil
}

func (r *fakeRegistrar) snapshot() (int, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls, append([]string{}, r.urls...)
}

type registrarProjects struct {
	fakeProjects
}

func (p *registrarProjects) Register(context.Context, string) (project.Project, bool, error) {
	return project.Project{}, false, nil
}

func TestNewSeamDefaults(t *testing.T) {
	projects := &registrarProjects{}
	m := New(Config{Git: gitclient.Exec{}, Projects: projects})
	if m.cfg.Publish == nil {
		t.Error("Exec Git did not become Publish")
	}
	if m.cfg.Register != projects {
		t.Error("Projects registrar was not adopted")
	}
}

func appliedFixture(t *testing.T) (*applyFixture, ApplyResult) {
	t.Helper()
	f := newApplyFixture(t)
	res, err := f.m.Apply(context.Background(), f.id)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return f, res
}

func mergeSetupToMain(t *testing.T, bare, branch string) string {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "merge")
	testgit.Run(t, root, "clone", "--branch", "main", bare, work)
	testgit.Run(t, work, "fetch", "origin", "refs/heads/"+branch)
	testgit.Run(t, work, "merge", "--squash", "FETCH_HEAD")
	testgit.Run(t, work, "-c", "commit.gpgsign=false", "commit", "-m", "merge setup branch")
	testgit.Run(t, work, "push", "origin", "main")
	return strings.TrimSpace(testgit.Run(t, work, "rev-parse", "HEAD"))
}

func (f *applyFixture) lastRecord(msg string) map[string]any {
	f.t.Helper()
	recs := f.records()
	for i := len(recs) - 1; i >= 0; i-- {
		if recs[i]["msg"] == msg {
			return recs[i]
		}
	}
	f.t.Fatalf("no log record %q in %s", msg, f.buf.String())
	return nil
}

func TestOnboardingFinishRegistration(t *testing.T) {
	ctx := context.Background()

	t.Run("finish requires applied and forgets after cancel", func(t *testing.T) {
		f := newApplyFixture(t)
		if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrInvalidState) {
			t.Fatalf("ready Finish err = %v", err)
		}
		if _, err := f.m.Finish(ctx, "missing"); !errors.Is(err, ErrUnknownSetup) {
			t.Errorf("unknown Finish err = %v", err)
		}
		res, err := f.m.Apply(ctx, f.id)
		if err != nil {
			t.Fatal(err)
		}
		if ok, _ := f.m.Cancel(f.id); !ok {
			t.Fatal("Cancel applied returned false")
		}
		if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrUnknownSetup) {
			t.Errorf("cancelled Finish err = %v", err)
		}
		if got := revParse(t, f.bare, "refs/heads/"+res.Branch); got != res.Commit {
			t.Errorf("remote branch = %s, want retained %s", got, res.Commit)
		}
	})

	t.Run("missing harness is not_merged and stays applied", func(t *testing.T) {
		f, res := appliedFixture(t)
		reg := &fakeRegistrar{}
		f.m.cfg.Register = reg
		_, err := f.m.Finish(ctx, f.id)
		if !errors.Is(err, ErrNotMerged) {
			t.Fatalf("Finish err = %v", err)
		}
		if strings.Contains(err.Error(), "ghp_") {
			t.Errorf("unsafe error %v", err)
		}
		sess := f.session()
		if sess.State != StateApplied || sess.Branch != res.Branch || sess.Commit != res.Commit || sess.CompareURL != res.CompareURL {
			t.Errorf("session = %+v", sess)
		}
		if calls, _ := reg.snapshot(); calls != 0 {
			t.Errorf("Register calls = %d", calls)
		}
		rec := f.lastRecord("onboarding not merged")
		if rec["level"] != "WARN" || rec["project"] != "acme/tools" || rec["session"] != f.id || rec["reason"] != "missing_harness" {
			t.Errorf("log = %v", rec)
		}
		if _, ok := rec["err"]; ok {
			t.Errorf("missing harness log has err: %v", rec)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(f.repoDir), finishWorktreeDir)); !os.IsNotExist(err) {
			t.Errorf("finish worktree not removed: %v", err)
		}
		if _, err := os.Stat(filepath.Dir(f.repoDir)); err != nil {
			t.Errorf("setup dir removed on not_merged: %v", err)
		}
	})

	t.Run("invalid harness stays applied with redacted log", func(t *testing.T) {
		t.Run("invalid yaml", func(t *testing.T) {
			f, _ := appliedFixture(t)
			reg := &fakeRegistrar{}
			f.m.cfg.Register = reg
			testgit.Commit(t, f.bare, "main", ".ai-harness/harness.yaml",
				"integration: https://bot:ghp_secret@github.com/acme/tools\nboards: []\n")
			_, err := f.m.Finish(ctx, f.id)
			if !errors.Is(err, ErrInvalidHarnessConfig) {
				t.Fatalf("Finish err = %v", err)
			}
			if strings.Contains(err.Error(), "ghp_secret") || strings.Contains(err.Error(), "bot:") {
				t.Errorf("error leaked credentials: %v", err)
			}
			if f.session().State != StateApplied {
				t.Error("session left applied")
			}
			rec := f.lastRecord("onboarding not merged")
			if rec["reason"] != "invalid_harness" || rec["err"] == "" {
				t.Errorf("log = %v", rec)
			}
			if strings.Contains(f.buf.String(), "ghp_secret") || strings.Contains(f.buf.String(), "bot:") {
				t.Errorf("log leaked credentials: %s", f.buf.String())
			}
			if calls, _ := reg.snapshot(); calls != 0 {
				t.Errorf("Register calls = %d", calls)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(f.repoDir), finishWorktreeDir)); !os.IsNotExist(err) {
				t.Errorf("worktree not removed: %v", err)
			}
		})
		t.Run("invalid board", func(t *testing.T) {
			f, res := appliedFixture(t)
			f.m.cfg.Register = &fakeRegistrar{}
			mergeSetupToMain(t, f.bare, res.Branch)
			testgit.Commit(t, f.bare, "main", ".ai-harness/boards/build.board.yaml", "id: [\n")
			_, err := f.m.Finish(ctx, f.id)
			if !errors.Is(err, ErrInvalidHarnessConfig) {
				t.Fatalf("Finish err = %v", err)
			}
			rec := f.lastRecord("onboarding not merged")
			if rec["reason"] != "invalid_harness" || !strings.Contains(fmt.Sprint(rec["err"]), "board build") {
				t.Errorf("log = %v", rec)
			}
		})
		t.Run("invalid template", func(t *testing.T) {
			f, res := appliedFixture(t)
			f.m.cfg.Register = &fakeRegistrar{}
			mergeSetupToMain(t, f.bare, res.Branch)
			testgit.Commit(t, f.bare, "main", ".ai-harness/templates/story.md", "no frontmatter\n")
			_, err := f.m.Finish(ctx, f.id)
			if !errors.Is(err, ErrInvalidHarnessConfig) {
				t.Fatalf("Finish err = %v", err)
			}
			rec := f.lastRecord("onboarding not merged")
			if rec["reason"] != "invalid_harness" || !strings.Contains(fmt.Sprint(rec["err"]), "template story") {
				t.Errorf("log = %v", rec)
			}
		})
		t.Run("nonregular harness", func(t *testing.T) {
			f, _ := appliedFixture(t)
			f.m.cfg.Register = &fakeRegistrar{}
			dirInfo, err := os.Lstat(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			withSeamNow(&lstatFS, func(p string) (os.FileInfo, error) {
				if filepath.Base(p) == "harness.yaml" {
					return dirInfo, nil
				}
				return os.Lstat(p)
			}, func() {
				if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrInvalidHarnessConfig) {
					t.Fatalf("Finish err = %v", err)
				}
			})
			rec := f.lastRecord("onboarding not merged")
			if rec["reason"] != "invalid_harness" || rec["err"] != "harness.yaml is not a regular file" {
				t.Errorf("log = %v", rec)
			}
		})
		t.Run("lstat error", func(t *testing.T) {
			f, _ := appliedFixture(t)
			f.m.cfg.Register = &fakeRegistrar{}
			withSeamNow(&lstatFS, func(p string) (os.FileInfo, error) {
				if filepath.Base(p) == "harness.yaml" {
					return nil, errors.New("lstat boom")
				}
				return os.Lstat(p)
			}, func() {
				if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrInvalidHarnessConfig) {
					t.Fatalf("Finish err = %v", err)
				}
			})
			rec := f.lastRecord("onboarding not merged")
			if rec["reason"] != "invalid_harness" || !strings.Contains(fmt.Sprint(rec["err"]), "lstat boom") {
				t.Errorf("log = %v", rec)
			}
		})
	})

	t.Run("git failures and missing publish keep applied", func(t *testing.T) {
		f, _ := appliedFixture(t)
		f.m.cfg.Register = &fakeRegistrar{}
		f.m.cfg.Publish = nil
		if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrInternal) {
			t.Fatalf("nil publish err = %v", err)
		}
		rec := f.lastRecord("onboarding finish failed")
		if rec["reason"] != "internal" {
			t.Errorf("log = %v", rec)
		}
		f.m.cfg.Publish = f.pub
		boom := errors.New("git boom https://bot:ghp_secret@github.com/acme/tools")
		f.pub.fetchFn = func(context.Context, string) error { return boom }
		_, err := f.m.Finish(ctx, f.id)
		if !errors.Is(err, ErrGit) || strings.Contains(err.Error(), "ghp_secret") {
			t.Fatalf("fetch err = %v", err)
		}
		rec = f.lastRecord("onboarding finish failed")
		if rec["reason"] != "git_failed" || strings.Contains(f.buf.String(), "ghp_secret") {
			t.Errorf("log = %v", rec)
		}
		f.pub.fetchFn = nil
		f.pub.addFn = func(context.Context, string, string, string) error { return errors.New("add boom") }
		if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrGit) {
			t.Fatalf("add err = %v", err)
		}
		if f.session().State != StateApplied {
			t.Error("state changed on git failure")
		}
	})

	t.Run("squash merge registers, cleans and forgets", func(t *testing.T) {
		f, res := appliedFixture(t)
		reg := &fakeRegistrar{project: project.Project{
			ID: "p1", Name: "acme/tools", URL: f.url, Boards: []string{"build"},
		}}
		f.m.cfg.Register = reg
		merged := mergeSetupToMain(t, f.bare, res.Branch)
		if merged == res.Commit {
			t.Fatal("squash merge did not rewrite commit")
		}
		p, err := f.m.Finish(ctx, f.id)
		if err != nil {
			t.Fatalf("Finish: %v", err)
		}
		if p.ID != "p1" || len(p.Boards) != 1 || p.Boards[0] != "build" {
			t.Errorf("project = %+v", p)
		}
		calls, urls := reg.snapshot()
		if calls != 1 || len(urls) != 1 || urls[0] != f.url {
			t.Errorf("Register calls=%d urls=%v", calls, urls)
		}
		if _, ok := f.m.Get(f.id); ok {
			t.Error("session not forgotten")
		}
		if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrUnknownSetup) {
			t.Errorf("finished Finish err = %v", err)
		}
		if _, err := os.Stat(filepath.Dir(f.repoDir)); !os.IsNotExist(err) {
			t.Errorf("setup dir not removed: %v", err)
		}
		rec := f.lastRecord("onboarding registered")
		if rec["level"] != "INFO" || rec["project"] != "acme/tools" || rec["session"] != f.id || rec["boards"] != float64(1) {
			t.Errorf("log = %v", rec)
		}
		if strings.Contains(f.buf.String(), res.CompareURL) || strings.Contains(f.buf.String(), "Plan carefully") {
			t.Errorf("log leaked compare URL or content: %s", f.buf.String())
		}
		if got := revParse(t, f.bare, "refs/heads/"+res.Branch); got != res.Commit {
			t.Errorf("remote branch = %s, want retained %s", got, res.Commit)
		}
	})

	t.Run("register failures map safely and retry succeeds", func(t *testing.T) {
		f, res := appliedFixture(t)
		merged := mergeSetupToMain(t, f.bare, res.Branch)
		if merged == res.Commit {
			t.Fatal("expected merge commit")
		}
		f.m.cfg.Register = nil
		if _, err := f.m.Finish(ctx, f.id); !errors.Is(err, ErrStoreUnavailable) {
			t.Fatalf("nil register err = %v", err)
		}
		if rec := f.lastRecord("onboarding register failed"); rec["reason"] != "store_unavailable" {
			t.Errorf("log = %v", rec)
		}
		reg := &fakeRegistrar{project: project.Project{ID: "p1", Name: "acme/tools", URL: f.url, Boards: []string{"build"}}}
		f.m.cfg.Register = reg
		cases := []struct {
			name       string
			err        error
			is         error
			reason     string
			checkCreds bool
		}{
			{"invalid url", githubrepo.ErrInvalidURL, ErrInvalidURL, "invalid_url", false},
			{"not harness", fmt.Errorf("%w: acme/tools", project.ErrNotHarnessProject), project.ErrNotHarnessProject, "not_a_harness_project", false},
			{"invalid config", fmt.Errorf("%w: bad", project.ErrInvalidConfig), ErrInvalidHarnessConfig, "invalid_harness_config", false},
			{"git", fmt.Errorf("%w: https://bot:ghp_secret@github.com/acme/tools", project.ErrGit), ErrGit, "git_failed", true},
			{"store", fmt.Errorf("%w: db", ErrStoreUnavailable), ErrStoreUnavailable, "store_unavailable", false},
			{"internal", errors.New("boom https://bot:ghp_secret@github.com/acme/tools"), ErrInternal, "internal", true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				reg.err = tc.err
				_, err := f.m.Finish(ctx, f.id)
				if !errors.Is(err, tc.is) {
					t.Fatalf("Finish err = %v, want %v", err, tc.is)
				}
				if tc.checkCreds && (strings.Contains(err.Error(), "ghp_secret") || strings.Contains(err.Error(), "bot:")) {
					t.Errorf("error leaked credentials: %v", err)
				}
				if f.session().State != StateApplied {
					t.Error("session left applied")
				}
				rec := f.lastRecord("onboarding register failed")
				if rec["reason"] != tc.reason || rec["project"] != "acme/tools" || rec["session"] != f.id {
					t.Errorf("log = %v", rec)
				}
				if tc.checkCreds && strings.Contains(f.buf.String(), "ghp_secret") {
					t.Errorf("log leaked credentials: %s", f.buf.String())
				}
				if _, err := os.Stat(filepath.Dir(f.repoDir)); err != nil {
					t.Errorf("setup dir removed on failure: %v", err)
				}
			})
		}
		reg.err = nil
		if _, err := f.m.Finish(ctx, f.id); err != nil {
			t.Fatalf("final Finish: %v", err)
		}
		calls, urls := reg.snapshot()
		if calls != len(cases)+1 {
			t.Errorf("calls = %d, want %d", calls, len(cases)+1)
		}
		for _, u := range urls {
			if u != f.url {
				t.Errorf("Register url = %q", u)
			}
		}
		if _, ok := f.m.Get(f.id); ok {
			t.Error("session not forgotten after retry success")
		}
		if f.lastRecord("onboarding registered")["boards"] != float64(1) {
			t.Errorf("registered log = %v", f.lastRecord("onboarding registered"))
		}
	})

	t.Run("cleanup failure logs and still forgets", func(t *testing.T) {
		f, res := appliedFixture(t)
		reg := &fakeRegistrar{project: project.Project{ID: "p1", Name: "acme/tools", URL: f.url, Boards: []string{"build"}}}
		f.m.cfg.Register = reg
		mergeSetupToMain(t, f.bare, res.Branch)
		withSeamNow(&removeAllFS, func(name string) error {
			if filepath.Base(name) == f.id {
				return errors.New("cleanup boom")
			}
			return os.RemoveAll(name)
		}, func() {
			p, err := f.m.Finish(ctx, f.id)
			if err != nil {
				t.Fatalf("Finish: %v", err)
			}
			if p.ID != "p1" {
				t.Errorf("project = %+v", p)
			}
		})
		if _, ok := f.m.Get(f.id); ok {
			t.Error("session not forgotten after cleanup failure")
		}
		rec := f.lastRecord("onboarding cleanup failed")
		if rec["level"] != "WARN" || rec["project"] != "acme/tools" || rec["session"] != f.id ||
			!strings.Contains(fmt.Sprint(rec["err"]), "cleanup boom") {
			t.Errorf("log = %v", rec)
		}
		if _, err := os.Stat(filepath.Dir(f.repoDir)); err != nil {
			t.Errorf("setup dir removed despite seam: %v", err)
		}
	})
}
