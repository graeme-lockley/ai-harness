// Package execute runs command steps in card workspaces, off the coordinator loop and outside
// the card lock. Each run reports once through its done callback, unless the server is
// shutting down.
package execute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Outcomes of a run.
const (
	OK    = "ok"
	Stuck = "stuck"
)

// Paths inside a workspace; `.harness/` is excluded from git in every workspace.
const (
	HarnessDir = ".harness"
	CardFile   = "card.md"
	OutputFile = "output.json"
	// RequirementsFile holds Job.Requirements; it is absent when the column has no card gates.
	RequirementsFile = "requirements.json"
)

// Git is what a workspace needs from git.
type Git interface {
	Clone(ctx context.Context, remote, dir string) (commit string, err error)
	Freshen(ctx context.Context, dir, branch string) (commit string, err error)
}

// Job is one command step to run for a card.
type Job struct {
	RunID   string
	Project string
	Card    string
	Step    string
	// Run is the shell command, run with `sh -c` in the workspace.
	Run     string
	Timeout time.Duration
	// Workspace names the clone in Dir; it is cloned from Remote when Dir is missing.
	Workspace string
	Dir       string
	Remote    string
	// Freshen resets the workspace to origin's Branch before the run.
	Freshen bool
	Branch  string
	// Content is the card file written to `$HARNESS_CARD`; Facts are passed as `$HARNESS_FACTS`.
	Content string
	Facts   map[string]any
	// Requirements is the column's card requirements as JSON, written to `$HARNESS_REQUIREMENTS`;
	// "" when the column has no card gates.
	Requirements string
	// Log receives the command's stdout and stderr and the harness's notes.
	Log string
}

// Result is what a run reports. ExitCode is -1 when the command did not run or did not exit.
// Content is the card file as the command left it. Freshened is set once a job asking for a
// freshen has had one, so the next run need not.
type Result struct {
	RunID     string
	Outcome   string
	ExitCode  int
	Summary   string
	Facts     map[string]any
	Content   string
	Freshened bool
}

// Executor runs jobs in background goroutines.
type Executor struct {
	git   Git
	home  string
	log   *slog.Logger
	shell string
	wg    sync.WaitGroup
}

// New builds an executor; home is `$SYSTEM_HOME`.
func New(git Git, home string, log *slog.Logger) *Executor {
	return &Executor{git: git, home: home, log: log, shell: "sh"}
}

// Run starts job and returns at once. done is called with the result from the run's goroutine,
// and not at all when ctx is cancelled first.
func (e *Executor) Run(ctx context.Context, job Job, done func(Result)) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		if res, ok := e.run(ctx, job); ok {
			done(res)
		}
	}()
}

// Wait blocks until every started run has returned.
func (e *Executor) Wait() { e.wg.Wait() }

func (e *Executor) run(ctx context.Context, job Job) (Result, bool) {
	res := Result{RunID: job.RunID, Outcome: Stuck, ExitCode: -1}
	logf, err := openLog(job.Log)
	if err != nil {
		e.log.WarnContext(ctx, "run log unavailable", "project", job.Project, "card", job.Card, "run_id", job.RunID, "err", err)
		res.Summary = err.Error()
		return res, true
	}
	defer logf.Close()

	res.Freshened, err = e.prepare(ctx, job)
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, false
		}
		fmt.Fprintf(logf, "harness: %v\n", err)
		res.Summary = err.Error()
		return res, true
	}

	dir := filepath.Join(job.Dir, HarnessDir)
	tctx, cancel := context.WithTimeout(ctx, job.Timeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, e.shell, "-c", job.Run)
	cmd.Dir = job.Dir
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.Env = append(os.Environ(),
		"PROJECT_HOME="+job.Dir,
		"SYSTEM_HOME="+e.home,
		"HARNESS_CARD="+filepath.Join(dir, CardFile),
		"HARNESS_FACTS="+facts(job.Facts),
		"HARNESS_OUTPUT="+filepath.Join(dir, OutputFile),
	)
	if job.Requirements != "" {
		cmd.Env = append(cmd.Env, "HARNESS_REQUIREMENTS="+filepath.Join(dir, RequirementsFile))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err = cmd.Run()
	if cmd.Process != nil {
		// Whatever the command left running in the background goes with it.
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	var exit *exec.ExitError
	switch {
	case err == nil:
		res.Outcome, res.ExitCode = OK, 0
	case ctx.Err() != nil:
		return Result{}, false
	case tctx.Err() != nil:
		res.Summary = fmt.Sprintf("timed out after %s", job.Timeout)
		fmt.Fprintf(logf, "harness: %s\n", res.Summary)
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
	default:
		res.Summary = err.Error()
		fmt.Fprintf(logf, "harness: %v\n", err)
	}

	if data, err := os.ReadFile(filepath.Join(dir, OutputFile)); err == nil {
		var out struct {
			Summary string         `json:"summary"`
			Facts   map[string]any `json:"facts"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			fmt.Fprintf(logf, "harness: ignoring %s: %v\n", OutputFile, err)
		} else {
			if out.Summary != "" {
				res.Summary = out.Summary
			}
			res.Facts = out.Facts
		}
	}
	content, _ := os.ReadFile(filepath.Join(dir, CardFile))
	res.Content = string(content)
	return res, true
}

// prepare makes the workspace ready for the command: cloned, `.harness/` excluded from git,
// freshened when asked, with the card and its requirements written and no output or
// requirements left from an earlier step. It reports whether the workspace was freshened.
func (e *Executor) prepare(ctx context.Context, job Job) (freshened bool, err error) {
	if _, err := os.Stat(job.Dir); errors.Is(err, fs.ErrNotExist) {
		// Cloned aside and moved into place, so a clone cut short never passes for a workspace.
		tmp := job.Dir + ".clone"
		os.RemoveAll(tmp)
		if _, err := e.git.Clone(ctx, job.Remote, tmp); err != nil {
			return false, err
		}
		if err := os.Rename(tmp, job.Dir); err != nil {
			return false, err
		}
		e.log.InfoContext(ctx, "workspace created", "project", job.Project, "card", job.Card,
			"workspace", job.Workspace, "dir", job.Dir)
	}
	if err := exclude(job.Dir); err != nil {
		return false, err
	}
	if job.Freshen {
		commit, err := e.git.Freshen(ctx, job.Dir, job.Branch)
		if err != nil {
			return false, err
		}
		freshened = true
		e.log.InfoContext(ctx, "workspace freshened", "project", job.Project, "card", job.Card,
			"workspace", job.Workspace, "branch", job.Branch, "commit", commit)
	}
	dir := filepath.Join(job.Dir, HarnessDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return freshened, err
	}
	for _, name := range []string{OutputFile, RequirementsFile} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return freshened, err
		}
	}
	files := [][2]string{{CardFile, job.Content}}
	if job.Requirements != "" {
		files = append(files, [2]string{RequirementsFile, job.Requirements})
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f[0]), []byte(f[1]), 0o644); err != nil {
			return freshened, err
		}
	}
	return freshened, nil
}

// exclude keeps `.harness/` out of git in a clone, adding it to `.git/info/exclude` unless it
// is already there.
func exclude(workspace string) error {
	info := filepath.Join(workspace, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		return err
	}
	path := filepath.Join(info, "exclude")
	old, _ := os.ReadFile(path)
	line := HarnessDir + "/"
	if slices.Contains(strings.Split(string(old), "\n"), line) {
		return nil
	}
	return os.WriteFile(path, append(old, "\n"+line+"\n"...), 0o644)
}

func openLog(path string) (io.WriteCloser, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.Create(path)
}

// facts encodes card facts, which came from JSON and always encode.
func facts(m map[string]any) string {
	if m == nil {
		m = map[string]any{}
	}
	b, _ := json.Marshal(m)
	return string(b)
}
