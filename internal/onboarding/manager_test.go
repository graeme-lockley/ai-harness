package onboarding

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
)

func TestNew_Defaults(t *testing.T) {
	m := New(Config{Git: &fakeGit{}, Projects: &fakeProjects{}})
	repo := githubrepo.Repo{Owner: "o", Repo: "r"}
	if got := m.cfg.RemoteFor(repo); got != repo.URL() {
		t.Fatalf("RemoteFor = %q, want %q", got, repo.URL())
	}
	if id := m.cfg.NewID(); id == "" {
		t.Fatal("NewID returned empty")
	}
	if m.cfg.Models.Defines("fast") {
		t.Fatal("default Models should not define fast")
	}
	if model, err := m.cfg.Models.Model("fast"); err != nil || model != "" {
		t.Fatalf("default Model = %q, %v", model, err)
	}
	valid := filepath.Join(t.TempDir(), "ok.sh")
	writeFileAt(t, valid, "echo ok\n")
	if err := m.cfg.CheckScript(valid); err != nil {
		t.Fatalf("CheckScript valid: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "bad.sh")
	writeFileAt(t, bad, "if then\n")
	if err := m.cfg.CheckScript(bad); err == nil {
		t.Fatal("CheckScript accepted invalid syntax")
	}
	if m.cfg.Log == nil {
		t.Fatal("default Log is nil")
	}
}

func TestStart_RejectsInvalidURL(t *testing.T) {
	git := &fakeGit{hasMain: true}
	m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
	cases := []struct {
		name string
		url  string
		want error
	}{
		{"empty", "", ErrInvalidURL},
		{"wrong host", "https://gitlab.com/o/r", ErrInvalidURL},
		{"credentials", "https://user:pass@github.com/o/r", ErrInvalidURL},
		{"too long", "https://github.com/o/" + strings.Repeat("r", maxFieldBytes), ErrInvalidRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := m.Start(context.Background(), StartRequest{URL: tc.url})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	if git.remoteCount() != 0 {
		t.Fatalf("remote probed %d times", git.remoteCount())
	}
}

func TestStart_RejectsInvalidPreferences(t *testing.T) {
	git := &fakeGit{hasMain: true}
	m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
	cases := []struct {
		name  string
		prefs Preferences
	}{
		{"bad integration", Preferences{Integration: "trunk"}},
		{"bad board", Preferences{Board: "Bad Board"}},
		{"board field too large", Preferences{Board: strings.Repeat(" ", maxFieldBytes+1)}},
		{"command field too large", Preferences{Commands: Commands{Test: strings.Repeat("x", maxFieldBytes+1)}}},
		{"prompt too large", Preferences{Commands: Commands{Test: strings.Repeat("x", maxPromptBytes+1)}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r", Preferences: tc.prefs})
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("err = %v, want ErrInvalidRequest", err)
			}
		})
	}
	if git.remoteCount() != 0 {
		t.Fatalf("remote probed %d times", git.remoteCount())
	}
}

func TestStart_RejectsRegisteredProject(t *testing.T) {
	git := &fakeGit{hasMain: true}
	trans := &fakeTransient{}
	projects := &fakeProjects{err: nil}
	// A nil error means the project is registered.
	projects.fn = func(context.Context, string) (project.Project, error) { return project.Project{}, nil }
	m, _, _ := newTestManager(t, git, projects, trans, &fakeModels{}, nil)
	_, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if !errors.Is(err, ErrAlreadyRegistered) {
		t.Fatalf("err = %v, want ErrAlreadyRegistered", err)
	}
	if git.remoteCount() != 0 || git.cloneCount() != 0 {
		t.Fatal("git called after registered rejection")
	}
}

func TestStart_LookupErrorIsStoreUnavailable(t *testing.T) {
	git := &fakeGit{hasMain: true}
	projects := &fakeProjects{err: errors.New("database offline")}
	m, _, _ := newTestManager(t, git, projects, &fakeTransient{}, &fakeModels{}, nil)
	_, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if !errors.Is(err, ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
}

func TestStart_RejectsNoMainWithoutCloning(t *testing.T) {
	git := &fakeGit{hasMain: false}
	m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
	_, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if !errors.Is(err, ErrNoMain) {
		t.Fatalf("err = %v, want ErrNoMain", err)
	}
	if git.cloneCount() != 0 {
		t.Fatalf("clone called %d times", git.cloneCount())
	}
	if git.remoteCount() != 1 || git.remotes[0] != "https://github.com/o/r" {
		t.Fatalf("remote calls = %v", git.remotes)
	}
}

func TestStart_RemoteProbeErrorIsGitFailedWithRedactedText(t *testing.T) {
	git := &fakeGit{hasMainErr: errors.New("fatal https://user:password@github.com/o/r network failed")}
	m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
	_, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if !errors.Is(err, ErrGit) {
		t.Fatalf("err = %v, want ErrGit", err)
	}
	if strings.Contains(err.Error(), "password") || strings.Contains(err.Error(), "user:") {
		t.Fatalf("error leaked credentials: %v", err)
	}
	if git.cloneCount() != 0 {
		t.Fatal("clone called after remote probe error")
	}
}

func TestStart_ModelErrorIsInternal(t *testing.T) {
	git := &fakeGit{hasMain: true}
	models := &fakeModels{defined: true, modelErr: errors.New("no model")}
	m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, models, nil)
	_, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if !errors.Is(err, ErrInternal) {
		t.Fatalf("err = %v, want ErrInternal", err)
	}
	if git.cloneCount() != 0 {
		t.Fatal("clone called after model error")
	}
}

func TestStart_TransientSpec(t *testing.T) {
	t.Run("fast model and preferences", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			if err := validProposalWritesErr(spec.Dir); err != nil {
				return execute.AgentResult{Outcome: execute.Stuck}, true
			}
			return execute.AgentResult{Outcome: execute.OK}, true
		}}
		models := &fakeModels{defined: true, model: "litellm/fast"}
		var logBuf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&logBuf, nil))
		m, ws, runs := newTestManager(t, git, &fakeProjects{}, trans, models, log)
		req := StartRequest{
			URL: "https://github.com/Owner/Repo.git",
			Preferences: Preferences{
				Board:       "  build ",
				Integration: "",
				Commands:    Commands{Test: "  go test ./...  "},
			},
		}
		started, err := m.Start(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if started.State != StateRunning || started.ID == "" {
			t.Fatalf("started = %+v", started)
		}
		session := waitState(t, m, started.ID, StateReady)
		if session.Project != "Owner/Repo" || session.URL != "https://github.com/Owner/Repo" {
			t.Fatalf("session = %+v", session)
		}
		if session.Proposal == nil || session.Proposal.Board != "build" || session.Proposal.Integration != "branch" {
			t.Fatalf("proposal = %+v", session.Proposal)
		}
		if len(session.Proposal.Commands) != 1 || session.Proposal.Commands[0].Command != "go test ./..." {
			t.Fatalf("commands = %+v", session.Proposal.Commands)
		}
		spec := trans.captured()
		if spec.Project != "Owner/Repo" || spec.RunID != started.ID || spec.Model != "litellm/fast" {
			t.Fatalf("spec = %+v", spec)
		}
		if spec.Budget != 10*time.Minute {
			t.Fatalf("budget = %v", spec.Budget)
		}
		setupDir := filepath.Join(ws, "Owner", "Repo", "setup", started.ID)
		wantRepo := filepath.Join(setupDir, "repo")
		wantSkill := filepath.Join(setupDir, "skill", "harness-onboarding")
		if spec.Dir != wantRepo {
			t.Fatalf("Dir = %q, want %q", spec.Dir, wantRepo)
		}
		if len(spec.Skills) != 1 || spec.Skills[0] != wantSkill {
			t.Fatalf("Skills = %v, want [%s]", spec.Skills, wantSkill)
		}
		if strings.HasPrefix(spec.Skills[0], wantRepo+string(filepath.Separator)) {
			t.Fatal("skill is inside clone")
		}
		if spec.Events != filepath.Join(setupDir, "events.jsonl") {
			t.Fatalf("Events = %q", spec.Events)
		}
		logFile, ok := spec.Log.(*os.File)
		if !ok {
			t.Fatalf("Log = %T, want *os.File", spec.Log)
		}
		wantLog := filepath.Join(runs, "Owner", "Repo", "onboarding", started.ID, "onboarding.log")
		if logFile.Name() != wantLog {
			t.Fatalf("log path = %q, want %q", logFile.Name(), wantLog)
		}
		skillData, err := os.ReadFile(filepath.Join(wantSkill, "SKILL.md"))
		if err != nil || string(skillData) != Skill() {
			t.Fatalf("skill file = %q, %v", skillData, err)
		}
		exclude, err := os.ReadFile(filepath.Join(wantRepo, ".git", "info", "exclude"))
		if err != nil || !strings.Contains(string(exclude), ".harness/") {
			t.Fatalf("exclude = %q, %v", exclude, err)
		}
		if _, err := os.Stat(filepath.Join(wantRepo, "README.md")); err != nil {
			t.Fatalf("clone did not land in repo/: %v", err)
		}
		if len(spec.Prompt) > maxPromptBytes {
			t.Fatalf("prompt length %d over bound", len(spec.Prompt))
		}
		for _, want := range []string{
			"https://github.com/Owner/Repo", "- board: build", "- integration: branch",
			"go test ./...", ".harness/setup-proposal.json", ".ai-harness/**", "Never copy secret",
			"Do not execute", "never invent a command",
		} {
			if !strings.Contains(spec.Prompt, want) {
				t.Errorf("prompt missing %q", want)
			}
		}
		if len(git.cloneDirs) != 1 || git.cloneRemote != "https://github.com/Owner/Repo" {
			t.Fatalf("clone remote/dirs = %q %v", git.cloneRemote, git.cloneDirs)
		}
		if !strings.Contains(logBuf.String(), `"msg":"onboarding started"`) ||
			!strings.Contains(logBuf.String(), `"msg":"onboarding proposal ready"`) {
			t.Fatalf("logs = %s", logBuf.String())
		}
		if _, err := m.Cancel(started.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("fallback model empty", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			if err := validProposalWritesErr(spec.Dir); err != nil {
				return execute.AgentResult{Outcome: execute.Stuck}, true
			}
			return execute.AgentResult{Outcome: execute.OK}, true
		}}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{defined: false}, nil)
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		waitState(t, m, started.ID, StateReady)
		if spec := trans.captured(); spec.Model != "" {
			t.Fatalf("fallback model = %q, want empty", spec.Model)
		}
		m.Shutdown()
	})
}

func TestStart_RejectsConcurrentSetup(t *testing.T) {
	git := &fakeGit{hasMain: true}
	started := make(chan struct{})
	trans := &fakeTransient{
		started: started,
		fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			<-ctx.Done()
			return execute.AgentResult{}, false
		},
	}
	m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
	first, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("transient did not start")
	}
	_, err = m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if !errors.Is(err, ErrSetupInProgress) {
		t.Fatalf("err = %v, want ErrSetupInProgress", err)
	}
	ok, err := m.Cancel(first.ID)
	if err != nil || !ok {
		t.Fatalf("Cancel = %v, %v", ok, err)
	}
	if _, ok := m.Get(first.ID); ok {
		t.Fatal("session still present after cancel")
	}
	if git.cloneCount() != 1 {
		t.Fatalf("clones = %d, want 1", git.cloneCount())
	}
}

func TestStart_RemovesStaleSetupDirectoryAndPreviousSession(t *testing.T) {
	git := &fakeGit{hasMain: true}
	trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
		if err := validProposalWritesErr(spec.Dir); err != nil {
			return execute.AgentResult{Outcome: execute.Stuck}, true
		}
		return execute.AgentResult{Outcome: execute.OK}, true
	}}
	m, ws, runs := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
	first, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, first.ID, StateReady)
	staleSetup := filepath.Join(ws, "o", "r", "setup", "stale")
	staleLog := filepath.Join(runs, "o", "r", "onboarding", "stale")
	writeFileAt(t, filepath.Join(staleSetup, "old.txt"), "old")
	writeFileAt(t, filepath.Join(staleLog, "old.log"), "old")
	second, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID {
		t.Fatal("reused session id")
	}
	waitState(t, m, second.ID, StateReady)
	if _, ok := m.Get(first.ID); ok {
		t.Fatal("previous session was not forgotten")
	}
	if !isNotExist(staleSetup) {
		t.Fatalf("stale setup dir still exists: %s", staleSetup)
	}
	if !isNotExist(staleLog) {
		t.Fatalf("stale log dir still exists: %s", staleLog)
	}
	if !isNotExist(filepath.Join(ws, "o", "r", "setup", first.ID)) {
		t.Fatal("previous setup dir still exists")
	}
	m.Shutdown()
}

func TestStart_CloneFailureCleansWorkspace(t *testing.T) {
	git := &fakeGit{hasMain: true, cloneErr: errors.New("full clone https://u:p@github.com/o/r failed")}
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	m, ws, runs := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, log)
	started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if err != nil {
		t.Fatal(err)
	}
	session := waitState(t, m, started.ID, StateFailed)
	if session.Error != ReasonCloneFailed || session.Proposal != nil {
		t.Fatalf("session = %+v", session)
	}
	if !isNotExist(filepath.Join(ws, "o", "r", "setup", started.ID)) {
		t.Fatal("setup dir not removed")
	}
	if !isNotExist(filepath.Join(runs, "o", "r", "onboarding", started.ID)) {
		t.Fatal("log dir not removed")
	}
	if strings.Contains(buf.String(), "u:p") || strings.Contains(buf.String(), "clone https") {
		t.Fatalf("log leaked git error: %s", buf.String())
	}
	if !strings.Contains(buf.String(), `"msg":"onboarding failed"`) {
		t.Fatalf("missing failure log: %s", buf.String())
	}
}

func TestStart_FailureSetsSafeReasonAndCleansWorkspace(t *testing.T) {
	cases := []struct {
		name string
		fn   func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool)
		want string
	}{
		{
			name: "manifest invalid",
			fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
				_ = writeProposalRaw(spec.Dir, baseFiles(), `{"board":"build","integration":"branch","extra":true}`)
				return execute.AgentResult{Outcome: execute.OK}, true
			},
			want: ReasonManifestInvalid,
		},
		{
			name: "transient not ok",
			fn: func(context.Context, runner.TransientSpec) (execute.AgentResult, bool) {
				return execute.AgentResult{Outcome: execute.Stuck}, true
			},
			want: ReasonAgentFailed,
		},
		{
			name: "transient false",
			fn: func(context.Context, runner.TransientSpec) (execute.AgentResult, bool) {
				return execute.AgentResult{}, false
			},
			want: ReasonAgentFailed,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			git := &fakeGit{hasMain: true}
			trans := &fakeTransient{fn: tc.fn}
			m, ws, runs := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
			started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
			if err != nil {
				t.Fatal(err)
			}
			session := waitState(t, m, started.ID, StateFailed)
			if session.Error != tc.want || session.Proposal != nil {
				t.Fatalf("session = %+v, want error %q", session, tc.want)
			}
			if !isNotExist(filepath.Join(ws, "o", "r", "setup", started.ID)) {
				t.Fatal("setup dir not removed")
			}
			if !isNotExist(filepath.Join(runs, "o", "r", "onboarding", started.ID)) {
				t.Fatal("log dir not removed")
			}
			if ok, err := m.Cancel(started.ID); err != nil || !ok {
				t.Fatalf("Cancel failed session = %v, %v", ok, err)
			}
		})
	}
}

func TestStart_InternalFailuresCleanWorkspace(t *testing.T) {
	t.Run("snapshot lstat failure", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		m, ws, runs := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
		orig := lstatFS
		withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
			if strings.HasSuffix(filepath.ToSlash(path), "/repo/.ai-harness") {
				return nil, errors.New("lstat failed")
			}
			return orig(path)
		})
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		session := waitState(t, m, started.ID, StateFailed)
		if session.Error != ReasonInternal {
			t.Fatalf("error = %q", session.Error)
		}
		if !isNotExist(filepath.Join(ws, "o", "r", "setup", started.ID)) ||
			!isNotExist(filepath.Join(runs, "o", "r", "onboarding", started.ID)) {
			t.Fatal("workspace not cleaned")
		}
	})

	t.Run("log mkdir failure", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		ws := t.TempDir()
		runsDir := filepath.Join(t.TempDir(), "runs-file")
		writeFileAt(t, runsDir, "not a directory")
		m := New(testConfig(git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, ws, runsDir, nil))
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		session := waitState(t, m, started.ID, StateFailed)
		if session.Error != ReasonInternal {
			t.Fatalf("error = %q", session.Error)
		}
	})

	t.Run("log open failure", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
		orig := openFileFS
		withSeam(t, &openFileFS, func(name string, flag int, perm os.FileMode) (*os.File, error) {
			if strings.HasSuffix(filepath.ToSlash(name), "/onboarding.log") {
				return nil, errors.New("open failed")
			}
			return orig(name, flag, perm)
		})
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		session := waitState(t, m, started.ID, StateFailed)
		if session.Error != ReasonInternal {
			t.Fatalf("error = %q", session.Error)
		}
	})
}

func TestPrepareWorkspace_ErrorBranches(t *testing.T) {
	ctx := context.Background()
	repo := githubrepo.Repo{Owner: "o", Repo: "r"}
	makeManager := func(git Git) *Manager {
		return New(Config{Git: git, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	}

	t.Run("skill mkdir", func(t *testing.T) {
		m := makeManager(&fakeGit{cloneErr: errors.New("must not clone")})
		orig := mkdirAllFS
		withSeam(t, &mkdirAllFS, func(string, os.FileMode) error { return errors.New("mkdir failed") })
		err := m.prepareWorkspace(ctx, &active{}, repo, filepath.Join(t.TempDir(), "repo"), filepath.Join(t.TempDir(), "skill"))
		if err == nil || !strings.Contains(err.Error(), "mkdir failed") {
			t.Fatalf("err = %v", err)
		}
		_ = orig
	})
	t.Run("skill write", func(t *testing.T) {
		m := makeManager(&fakeGit{cloneErr: errors.New("must not clone")})
		orig := writeFileFS
		withSeam(t, &writeFileFS, func(string, []byte, os.FileMode) error { return errors.New("write failed") })
		err := m.prepareWorkspace(ctx, &active{}, repo, filepath.Join(t.TempDir(), "repo"), filepath.Join(t.TempDir(), "skill"))
		if err == nil || !strings.Contains(err.Error(), "write failed") {
			t.Fatalf("err = %v", err)
		}
		_ = orig
	})
	t.Run("clone", func(t *testing.T) {
		m := makeManager(&fakeGit{cloneErr: errors.New("clone failed")})
		err := m.prepareWorkspace(ctx, &active{}, repo, filepath.Join(t.TempDir(), "repo"), filepath.Join(t.TempDir(), "skill"))
		if reasonFor(err) != ReasonCloneFailed {
			t.Fatalf("reason = %q err=%v", reasonFor(err), err)
		}
	})
	t.Run("exclude open failure", func(t *testing.T) {
		git := &fakeGit{cloneFn: func(ctx context.Context, remote, dir string) (string, error) {
			return "", os.MkdirAll(dir, 0o755)
		}}
		m := makeManager(git)
		err := m.prepareWorkspace(ctx, &active{}, repo, filepath.Join(t.TempDir(), "repo"), filepath.Join(t.TempDir(), "skill"))
		if reasonFor(err) != ReasonCloneFailed {
			t.Fatalf("reason = %q err=%v", reasonFor(err), err)
		}
	})
	t.Run("exclude append seam", func(t *testing.T) {
		m := makeManager(&fakeGit{hasMain: true})
		withSeam(t, &appendExclude, func(string) error { return errors.New("append failed") })
		err := m.prepareWorkspace(ctx, &active{}, repo, filepath.Join(t.TempDir(), "repo"), filepath.Join(t.TempDir(), "skill"))
		if reasonFor(err) != ReasonCloneFailed {
			t.Fatalf("reason = %q err=%v", reasonFor(err), err)
		}
	})
	t.Run("success", func(t *testing.T) {
		m := makeManager(&fakeGit{hasMain: true})
		repoDir := filepath.Join(t.TempDir(), "repo")
		skillDir := filepath.Join(t.TempDir(), "skill")
		if err := m.prepareWorkspace(ctx, &active{}, repo, repoDir, skillDir); err != nil {
			t.Fatalf("prepareWorkspace: %v", err)
		}
		if data, err := os.ReadFile(filepath.Join(repoDir, ".git", "info", "exclude")); err != nil || string(data) != ".harness/\n" {
			t.Fatalf("exclude = %q, %v", data, err)
		}
	})
}

func TestReasonFor(t *testing.T) {
	if got := (reasonError{ReasonCloneFailed}).Error(); got != ReasonCloneFailed {
		t.Fatalf("Error = %q", got)
	}
	if got := reasonFor(reasonError{ReasonAgentFailed}); got != ReasonAgentFailed {
		t.Fatalf("reasonFor reasonError = %q", got)
	}
	if got := reasonFor(errors.New("boom")); got != ReasonInternal {
		t.Fatalf("reasonFor plain = %q", got)
	}
}

func TestSnapshotHarness(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		got, err := snapshotHarness(t.TempDir())
		if err != nil || len(got) != 0 {
			t.Fatalf("got = %v, err = %v", got, err)
		}
	})
	t.Run("root symlink and regular file", func(t *testing.T) {
		base := t.TempDir()
		repo := filepath.Join(base, "repo")
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(base, filepath.Join(repo, ".ai-harness")); err != nil {
			t.Fatal(err)
		}
		if got, err := snapshotHarness(repo); err != nil || len(got) != 0 {
			t.Fatalf("symlink got = %v err=%v", got, err)
		}
		if err := os.Remove(filepath.Join(repo, ".ai-harness")); err != nil {
			t.Fatal(err)
		}
		writeFileAt(t, filepath.Join(repo, ".ai-harness"), "file")
		if got, err := snapshotHarness(repo); err != nil || len(got) != 0 {
			t.Fatalf("file got = %v err=%v", got, err)
		}
	})
	t.Run("lstat root error", func(t *testing.T) {
		orig := lstatFS
		withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
			if strings.HasSuffix(filepath.ToSlash(path), ".ai-harness") {
				return nil, errors.New("lstat failed")
			}
			return orig(path)
		})
		if _, err := snapshotHarness(t.TempDir()); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("walk contents and skips", func(t *testing.T) {
		repo := t.TempDir()
		root := filepath.Join(repo, ".ai-harness")
		writeFileAt(t, filepath.Join(root, "a.yaml"), "old")
		writeFileAt(t, filepath.Join(root, "sub", "b.md"), "nested")
		if err := os.Symlink("/etc/hosts", filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
		fifo := filepath.Join(root, "pipe")
		if err := syscall.Mkfifo(fifo, 0o644); err == nil {
			// Exercise the non-regular skip when the platform supports FIFOs.
			defer os.Remove(fifo)
		}
		big := strings.Repeat("x", maxFileBytes+1)
		writeFileAt(t, filepath.Join(root, "big.txt"), big)
		got, err := snapshotHarness(repo)
		if err != nil {
			t.Fatal(err)
		}
		if got[".ai-harness/a.yaml"] != "old" || got[".ai-harness/sub/b.md"] != "nested" {
			t.Fatalf("snapshot = %v", got)
		}
		if _, ok := got[".ai-harness/big.txt"]; ok {
			t.Fatal("oversized file was snapshotted")
		}
	})
	t.Run("walk errors", func(t *testing.T) {
		repo := t.TempDir()
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "a"), "a")
		origReadDir := readDirFS
		withSeam(t, &readDirFS, func(dir string) ([]os.DirEntry, error) {
			if strings.HasSuffix(filepath.ToSlash(dir), ".ai-harness") {
				return nil, errors.New("readdir failed")
			}
			return origReadDir(dir)
		})
		if _, err := snapshotHarness(repo); err == nil {
			t.Fatal("expected readdir error")
		}
		readDirFS = origReadDir

		writeFileAt(t, filepath.Join(repo, ".ai-harness", "sub", "b.md"), "b")
		readDirFS = func(dir string) ([]os.DirEntry, error) {
			if strings.HasSuffix(filepath.ToSlash(dir), ".ai-harness/sub") {
				return nil, errors.New("nested readdir failed")
			}
			return origReadDir(dir)
		}
		if _, err := snapshotHarness(repo); err == nil {
			t.Fatal("expected nested readdir error")
		}
		readDirFS = origReadDir

		origLstat := lstatFS
		withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
			if strings.HasSuffix(filepath.ToSlash(path), ".ai-harness/a") {
				return nil, errors.New("lstat child failed")
			}
			return origLstat(path)
		})
		if _, err := snapshotHarness(repo); err == nil {
			t.Fatal("expected child lstat error")
		}
		lstatFS = origLstat

		origReadFile := readFileFS
		withSeam(t, &readFileFS, func(path string) ([]byte, error) {
			if strings.HasSuffix(filepath.ToSlash(path), ".ai-harness/a") {
				return nil, errors.New("read failed")
			}
			return origReadFile(path)
		})
		if _, err := snapshotHarness(repo); err == nil {
			t.Fatal("expected read file error")
		}
	})
}

func TestCancel_KillsRunRemovesDirectoryAndForgetsSession(t *testing.T) {
	git := &fakeGit{hasMain: true}
	started := make(chan struct{})
	trans := &fakeTransient{
		started: started,
		fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			<-ctx.Done()
			return execute.AgentResult{}, false
		},
	}
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	m, ws, runs := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, log)
	startedSession, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("transient did not start")
	}
	setupDir := filepath.Join(ws, "o", "r", "setup", startedSession.ID)
	logDir := filepath.Join(runs, "o", "r", "onboarding", startedSession.ID)
	if _, err := os.Stat(setupDir); err != nil {
		t.Fatalf("setup dir missing before cancel: %v", err)
	}
	ok, err := m.Cancel(startedSession.ID)
	if err != nil || !ok {
		t.Fatalf("Cancel = %v, %v", ok, err)
	}
	if _, ok := m.Get(startedSession.ID); ok {
		t.Fatal("session still present")
	}
	if !isNotExist(setupDir) || !isNotExist(logDir) {
		t.Fatal("directories not removed")
	}
	if !strings.Contains(buf.String(), `"msg":"onboarding cancelled"`) {
		t.Fatalf("missing cancel log: %s", buf.String())
	}
	ok, err = m.Cancel(startedSession.ID)
	if err != nil || ok {
		t.Fatalf("Cancel unknown = %v, %v", ok, err)
	}
}

func TestCancel_DuringPrepareWorkspace(t *testing.T) {
	cloneStarted := make(chan struct{})
	git := &fakeGit{hasMain: true, cloneFn: func(ctx context.Context, remote, dir string) (string, error) {
		close(cloneStarted)
		<-ctx.Done()
		return "", ctx.Err()
	}}
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	m, ws, runs := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, log)
	started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-cloneStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("clone did not start")
	}
	if ok, err := m.Cancel(started.ID); err != nil || !ok {
		t.Fatalf("Cancel = %v, %v", ok, err)
	}
	if !isNotExist(filepath.Join(ws, "o", "r", "setup", started.ID)) ||
		!isNotExist(filepath.Join(runs, "o", "r", "onboarding", started.ID)) {
		t.Fatal("workspace not cleaned on cancel")
	}
	if strings.Contains(buf.String(), `"msg":"onboarding failed"`) {
		t.Fatalf("cancel during prepare should not log failed: %s", buf.String())
	}
}

func TestShutdown_CleansAllSessionsAndDirectories(t *testing.T) {
	git := &fakeGit{hasMain: true}
	var mu sync.Mutex
	started := map[string]chan struct{}{}
	trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
		mu.Lock()
		ch, ok := started[spec.Project]
		mu.Unlock()
		if ok {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
		<-ctx.Done()
		return execute.AgentResult{}, false
	}}
	m, ws, runs := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
	for _, name := range []string{"https://github.com/o/one", "https://github.com/o/two"} {
		repo, _ := githubrepo.Parse(name)
		ch := make(chan struct{})
		mu.Lock()
		started[repo.Name()] = ch
		mu.Unlock()
		id, err := m.Start(context.Background(), StartRequest{URL: name})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("session %s did not start", id.ID)
		}
	}
	m.Shutdown()
	m.Shutdown()
	for _, id := range []string{"setup-1", "setup-2"} {
		if _, ok := m.Get(id); ok {
			t.Fatalf("session %s still present", id)
		}
	}
	for _, repo := range []string{"one", "two"} {
		if !isNotExist(filepath.Join(ws, "o", repo, "setup", "setup-1")) ||
			!isNotExist(filepath.Join(ws, "o", repo, "setup", "setup-2")) {
			t.Fatalf("workspace for %s not cleaned", repo)
		}
		if !isNotExist(filepath.Join(runs, "o", repo, "onboarding", "setup-1")) ||
			!isNotExist(filepath.Join(runs, "o", repo, "onboarding", "setup-2")) {
			t.Fatalf("log dir for %s not cleaned", repo)
		}
	}
}

func TestOnboardingLogs(t *testing.T) {
	t.Run("records and safe content", func(t *testing.T) {
		var buf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&buf, nil))
		git := &fakeGit{hasMain: true}
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			_ = writeProposalRaw(spec.Dir, baseFiles(), manifestFor("build", "branch", nil, []string{"note-marker"}))
			return execute.AgentResult{Outcome: execute.OK}, true
		}}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{defined: true, model: "fast-model"}, log)
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		waitState(t, m, started.ID, StateReady)
		if _, err := m.Cancel(started.ID); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, want := range []string{
			`"msg":"onboarding started"`, `"project":"o/r"`, `"session":"setup-1"`, `"model":"fast-model"`,
			`"msg":"onboarding proposal ready"`, `"msg":"onboarding cancelled"`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("logs missing %s: %s", want, out)
			}
		}
		for _, blocked := range []string{"Propose a self-contained", "Plan carefully.", "# Harness", "note-marker"} {
			if strings.Contains(out, blocked) {
				t.Errorf("logs leaked %q: %s", blocked, out)
			}
		}
	})

	t.Run("rejections and redaction", func(t *testing.T) {
		var buf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&buf, nil))
		git := &fakeGit{hasMain: true, hasMainErr: errors.New("bad https://user:password@github.com/o/r")}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, log)
		if _, err := m.Start(context.Background(), StartRequest{URL: "https://user:password@github.com/o/r"}); err == nil {
			t.Fatal("expected invalid url")
		}
		if _, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"}); err == nil {
			t.Fatal("expected git error")
		}
		out := buf.String()
		if !strings.Contains(out, `"msg":"onboarding rejected"`) || !strings.Contains(out, `"reason":"invalid_url"`) ||
			!strings.Contains(out, `"reason":"git_failed"`) {
			t.Fatalf("missing rejection logs: %s", out)
		}
		if strings.Contains(out, "password") {
			t.Fatalf("logs leaked password: %s", out)
		}
	})

	t.Run("secret failure never logs candidate", func(t *testing.T) {
		var buf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&buf, nil))
		git := &fakeGit{hasMain: true}
		secret := "supersecret12345"
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			_ = os.MkdirAll(filepath.Join(spec.Dir, ".github", "workflows"), 0o755)
			_ = os.WriteFile(filepath.Join(spec.Dir, ".github", "workflows", "ci.yml"),
				[]byte("env:\n  API_TOKEN: "+secret+"\n"), 0o644)
			files := baseFiles()
			files[".ai-harness/leak.txt"] = "token=" + secret
			_ = writeProposalRaw(spec.Dir, files, manifestFor("build", "branch", nil, nil))
			return execute.AgentResult{Outcome: execute.OK}, true
		}}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, log)
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		session := waitState(t, m, started.ID, StateFailed)
		if session.Error != ReasonSecretDetected {
			t.Fatalf("error = %q, want secret_detected", session.Error)
		}
		if strings.Contains(buf.String(), secret) || strings.Contains(buf.String(), "token=") {
			t.Fatalf("logs leaked secret: %s", buf.String())
		}
		if !strings.Contains(buf.String(), `"reason":"secret_detected"`) {
			t.Fatalf("missing secret log: %s", buf.String())
		}
	})
}

func waitCancelling(t *testing.T, m *Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		rec := m.sessions[id]
		cancelling := rec != nil && rec.cancelling
		m.mu.Unlock()
		if cancelling {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("cancel did not start")
}

func TestRun_CancellationDuringStages(t *testing.T) {
	t.Run("snapshot error after cancel", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
		release := make(chan struct{})
		started := make(chan struct{})
		var once sync.Once
		orig := lstatFS
		withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
			if strings.HasSuffix(filepath.ToSlash(path), "/repo/.ai-harness") {
				once.Do(func() { close(started) })
				<-release
				return nil, errors.New("snapshot failed")
			}
			return orig(path)
		})
		startedSession, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		<-started
		cancelled := make(chan struct{})
		go func() {
			_, _ = m.Cancel(startedSession.ID)
			close(cancelled)
		}()
		waitCancelling(t, m, startedSession.ID)
		close(release)
		<-cancelled
		if _, ok := m.Get(startedSession.ID); ok {
			t.Fatal("session still present")
		}
	})

	t.Run("log mkdir error after cancel", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
		release := make(chan struct{})
		started := make(chan struct{})
		var once sync.Once
		orig := mkdirAllFS
		withSeam(t, &mkdirAllFS, func(path string, perm os.FileMode) error {
			if strings.Contains(filepath.ToSlash(path), "/onboarding/setup-") {
				once.Do(func() { close(started) })
				<-release
				return errors.New("mkdir log failed")
			}
			return orig(path, perm)
		})
		startedSession, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		<-started
		cancelled := make(chan struct{})
		go func() {
			_, _ = m.Cancel(startedSession.ID)
			close(cancelled)
		}()
		waitCancelling(t, m, startedSession.ID)
		close(release)
		<-cancelled
		if _, ok := m.Get(startedSession.ID); ok {
			t.Fatal("session still present")
		}
	})

	t.Run("log open error after cancel", func(t *testing.T) {
		git := &fakeGit{hasMain: true}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
		release := make(chan struct{})
		started := make(chan struct{})
		var once sync.Once
		orig := openFileFS
		withSeam(t, &openFileFS, func(name string, flag int, perm os.FileMode) (*os.File, error) {
			if strings.HasSuffix(filepath.ToSlash(name), "/onboarding.log") {
				once.Do(func() { close(started) })
				<-release
				return nil, errors.New("open log failed")
			}
			return orig(name, flag, perm)
		})
		startedSession, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		<-started
		cancelled := make(chan struct{})
		go func() {
			_, _ = m.Cancel(startedSession.ID)
			close(cancelled)
		}()
		waitCancelling(t, m, startedSession.ID)
		close(release)
		<-cancelled
		if _, ok := m.Get(startedSession.ID); ok {
			t.Fatal("session still present")
		}
	})

	t.Run("validation failure after cancel", func(t *testing.T) {
		statusStarted := make(chan struct{})
		git := &fakeGit{hasMain: true, statusFn: func(ctx context.Context, dir string) (gitclient.Status, error) {
			close(statusStarted)
			<-ctx.Done()
			return gitclient.Status{}, errors.New("canceled")
		}}
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			_ = writeProposalRaw(spec.Dir, baseFiles(), `{"board":"build","integration":"branch","extra":true}`)
			return execute.AgentResult{Outcome: execute.OK}, true
		}}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		<-statusStarted
		if ok, err := m.Cancel(started.ID); err != nil || !ok {
			t.Fatalf("Cancel = %v, %v", ok, err)
		}
	})

	t.Run("validation success after cancel", func(t *testing.T) {
		statusStarted := make(chan struct{})
		git := &fakeGit{hasMain: true, statusFn: func(ctx context.Context, dir string) (gitclient.Status, error) {
			close(statusStarted)
			<-ctx.Done()
			return gitclient.Status{}, nil
		}}
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			_ = validProposalWritesErr(spec.Dir)
			return execute.AgentResult{Outcome: execute.OK}, true
		}}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		<-statusStarted
		if ok, err := m.Cancel(started.ID); err != nil || !ok {
			t.Fatalf("Cancel = %v, %v", ok, err)
		}
	})
}

func TestStart_RedactsGitErrorAndCreatesWorkspaceLayout(t *testing.T) {
	git := &fakeGit{hasMain: true}
	trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
		_ = validProposalWritesErr(spec.Dir)
		return execute.AgentResult{Outcome: execute.OK}, true
	}}
	m, ws, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
	started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/Owner/Repo"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, started.ID, StateReady)
	spec := trans.captured()
	setupDir := filepath.Join(ws, "Owner", "Repo", "setup", started.ID)
	repoDir := filepath.Join(setupDir, "repo")
	skillDir := filepath.Join(setupDir, "skill", "harness-onboarding")
	if spec.Dir != repoDir {
		t.Fatalf("cwd = %q, want %q", spec.Dir, repoDir)
	}
	if len(spec.Skills) != 1 || spec.Skills[0] != skillDir || !filepath.IsAbs(spec.Skills[0]) {
		t.Fatalf("skills = %v, want [%s]", spec.Skills, skillDir)
	}
	if strings.HasPrefix(spec.Skills[0], repoDir) {
		t.Fatalf("skill %q is inside clone %q", spec.Skills[0], repoDir)
	}
	if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err != nil {
		t.Fatalf("skill file missing: %v", err)
	}
	exclude, err := os.ReadFile(filepath.Join(repoDir, ".git", "info", "exclude"))
	if err != nil || !strings.Contains(string(exclude), ".harness/") {
		t.Fatalf("exclude = %q, %v", exclude, err)
	}
	m.Shutdown()

	redactGit := &fakeGit{hasMainErr: errors.New("fatal: unable to access 'https://bot:ghp_secret@github.com/Owner/Repo/': auth")}
	m2, _, _ := newTestManager(t, redactGit, &fakeProjects{}, &fakeTransient{}, &fakeModels{}, nil)
	_, err = m2.Start(context.Background(), StartRequest{URL: "https://github.com/Owner/Repo"})
	if err == nil || strings.Contains(err.Error(), "ghp_secret") || !strings.Contains(err.Error(), "github.com/Owner/Repo/") {
		t.Fatalf("error = %v, want redacted remote URL", err)
	}
	if len(redactGit.cloneDirs) != 0 {
		t.Fatalf("cloned on probe failure: %v", redactGit.cloneDirs)
	}
}

func TestStart_DoesNotCloneWhenPreflightFails(t *testing.T) {
	cases := []struct {
		name  string
		git   *fakeGit
		proj  *fakeProjects
		url   string
		model *fakeModels
	}{
		{"invalid url", &fakeGit{hasMain: true}, &fakeProjects{}, "http://github.com/o/r", &fakeModels{}},
		{"registered", &fakeGit{hasMain: true}, &fakeProjects{fn: func(ctx context.Context, name string) (project.Project, error) { return project.Project{}, nil }}, "https://github.com/o/r", &fakeModels{}},
		{"lookup error", &fakeGit{hasMain: true}, &fakeProjects{err: errors.New("db")}, "https://github.com/o/r", &fakeModels{}},
		{"no main", &fakeGit{hasMain: false}, &fakeProjects{}, "https://github.com/o/r", &fakeModels{}},
		{"probe error", &fakeGit{hasMain: true, hasMainErr: errors.New("network")}, &fakeProjects{}, "https://github.com/o/r", &fakeModels{}},
		{"model error", &fakeGit{hasMain: true}, &fakeProjects{}, "https://github.com/o/r", &fakeModels{defined: true, modelErr: errors.New("bad model")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := newTestManager(t, tc.git, tc.proj, &fakeTransient{}, tc.model, nil)
			if _, err := m.Start(context.Background(), StartRequest{URL: tc.url}); err == nil {
				t.Fatal("Start succeeded")
			}
			if len(tc.git.cloneDirs) != 0 {
				t.Fatalf("cloned after failed preflight: %v", tc.git.cloneDirs)
			}
		})
	}
}

func TestStart_TransitionsRunningToReadyWithSortedProposal(t *testing.T) {
	git := &fakeGit{hasMain: true}
	trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
		files := baseFiles()
		files[".ai-harness/z.md"] = "z"
		files[".ai-harness/a.md"] = "a"
		if err := writeProposalRaw(spec.Dir, files, manifestFor("build", "branch",
			[]SetupCommand{{Name: "test", Command: "go test ./...", Evidence: "go.mod"}},
			[]string{"first note", "second note"})); err != nil {
			return execute.AgentResult{Outcome: execute.Stuck}, true
		}
		return execute.AgentResult{Outcome: execute.OK}, true
	}}
	m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
	started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
	if err != nil {
		t.Fatal(err)
	}
	if started.State != StateRunning {
		t.Fatalf("immediate state = %q, want running", started.State)
	}
	session := waitState(t, m, started.ID, StateReady)
	if session.Proposal == nil {
		t.Fatal("ready session missing proposal")
	}
	var paths []string
	for _, f := range session.Proposal.Files {
		paths = append(paths, f.Path)
	}
	want := []string{
		".ai-harness/README.md", ".ai-harness/a.md", ".ai-harness/boards/build.board.yaml",
		".ai-harness/gates/check.sh", ".ai-harness/harness.yaml", ".ai-harness/prompts/plan.md",
		".ai-harness/templates/story.md", ".ai-harness/z.md",
	}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("files order = %v, want %v", paths, want)
	}
	if strings.Join(session.Proposal.Notes, ",") != "first note,second note" {
		t.Fatalf("notes = %v", session.Proposal.Notes)
	}
	if len(session.Proposal.Commands) != 1 || session.Proposal.Commands[0].Evidence != "go.mod" {
		t.Fatalf("commands = %+v", session.Proposal.Commands)
	}
	m.Shutdown()
}

func TestManager_SetupActivityPhasesAndFailureTail(t *testing.T) {
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	t.Run("success phases and independent snapshots", func(t *testing.T) {
		clock := &seamClock{t: base}
		withSeam(t, &activityNow, func() time.Time { return clock.Now() })
		git := &fakeGit{hasMain: true}
		var m *Manager
		var started Session
		var callbackPhase string
		var callbackTexts []string
		var callbackLast, afterLineLast time.Time
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			if _, ok := spec.Activity.(*activityCollector); !ok {
				t.Errorf("TransientSpec.Activity = %T, want *activityCollector", spec.Activity)
				return execute.AgentResult{Outcome: execute.Stuck}, true
			}
			during, ok := m.Get(started.ID)
			if !ok {
				t.Error("session disappeared while proposing")
				return execute.AgentResult{Outcome: execute.Stuck}, true
			}
			callbackPhase = during.Phase
			callbackTexts = entryTexts(during.Activity)
			callbackLast = during.LastActivityAt
			clock.Advance(2 * time.Second)
			if _, err := spec.Activity.Write([]byte("tool read: go.mod\n")); err != nil {
				t.Errorf("write activity: %v", err)
			}
			after, ok := m.Get(started.ID)
			if !ok {
				t.Error("session disappeared after activity")
				return execute.AgentResult{Outcome: execute.Stuck}, true
			}
			afterLineLast = after.LastActivityAt
			if err := validProposalWritesErr(spec.Dir); err != nil {
				t.Errorf("write proposal: %v", err)
				return execute.AgentResult{Outcome: execute.Stuck}, true
			}
			return execute.AgentResult{Outcome: execute.OK}, true
		}}
		m, _, _ = newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
		var err error
		started, err = m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		if started.State != StateRunning || started.Phase != PhasePreparing {
			t.Fatalf("started = %+v", started)
		}
		if !started.StartedAt.Equal(base) || !started.LastActivityAt.Equal(base) || started.StartedAt.Location() != time.UTC {
			t.Fatalf("started timestamps = %v / %v, want %v UTC", started.StartedAt, started.LastActivityAt, base)
		}
		if len(started.Activity) != 1 || started.Activity[0].Text != "Starting setup" || !started.Activity[0].At.Equal(base) {
			t.Fatalf("started activity = %+v", started.Activity)
		}
		ready := waitState(t, m, started.ID, StateReady)
		if callbackPhase != PhaseProposing {
			t.Fatalf("phase during transient = %q, want proposing", callbackPhase)
		}
		if strings.Join(callbackTexts, "|") != "Starting setup|Cloning repository|Setup agent started" {
			t.Fatalf("activity during transient = %v", callbackTexts)
		}
		if !callbackLast.Equal(base) || !afterLineLast.Equal(base.Add(2*time.Second)) {
			t.Fatalf("last activity before/after line = %v / %v", callbackLast, afterLineLast)
		}
		if ready.Phase != "" {
			t.Fatalf("ready phase = %q, want empty", ready.Phase)
		}
		want := []string{"Starting setup", "Cloning repository", "Setup agent started", "tool read: go.mod", "Validating setup proposal", "Setup proposal ready"}
		if got := entryTexts(ready.Activity); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("ready activity = %v, want %v", got, want)
		}
		if !ready.StartedAt.Equal(base) || !ready.LastActivityAt.Equal(base.Add(2*time.Second)) {
			t.Fatalf("ready timestamps = %v / %v", ready.StartedAt, ready.LastActivityAt)
		}
		if !ready.Activity[3].At.Equal(base.Add(2 * time.Second)) {
			t.Fatalf("line timestamp = %v", ready.Activity[3].At)
		}
		ready.Activity[0].Text = "mutated"
		fresh, ok := m.Get(started.ID)
		if !ok || fresh.Activity[0].Text != "Starting setup" {
			t.Fatalf("Get shared activity slice: %+v", fresh.Activity)
		}
		m.Shutdown()
	})

	t.Run("failure retains activity tail and clears phase", func(t *testing.T) {
		clock := &seamClock{t: base}
		withSeam(t, &activityNow, func() time.Time { return clock.Now() })
		git := &fakeGit{hasMain: true}
		trans := &fakeTransient{fn: func(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool) {
			clock.Advance(3 * time.Second)
			if _, err := spec.Activity.Write([]byte("tool bash: go test ./...\n")); err != nil {
				t.Errorf("write activity: %v", err)
				return execute.AgentResult{Outcome: execute.Stuck}, true
			}
			return execute.AgentResult{Outcome: execute.Stuck}, true
		}}
		m, _, _ := newTestManager(t, git, &fakeProjects{}, trans, &fakeModels{}, nil)
		started, err := m.Start(context.Background(), StartRequest{URL: "https://github.com/o/r"})
		if err != nil {
			t.Fatal(err)
		}
		failed := waitState(t, m, started.ID, StateFailed)
		if failed.Phase != "" || failed.Error != ReasonAgentFailed {
			t.Fatalf("failed = %+v", failed)
		}
		want := []string{"Starting setup", "Cloning repository", "Setup agent started", "tool bash: go test ./...", "Setup failed"}
		if got := entryTexts(failed.Activity); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("failed activity = %v, want %v", got, want)
		}
		if !failed.LastActivityAt.Equal(base.Add(3*time.Second)) || failed.StartedAt.Equal(failed.LastActivityAt) {
			t.Fatalf("failed timestamps = %v / %v", failed.StartedAt, failed.LastActivityAt)
		}
		m.Shutdown()
	})
}
