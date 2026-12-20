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
)

// Git is what a workspace needs from git.
type Git interface {
	Clone(ctx context.Context, remote, dir string) (commit string, err error)
	Freshen(ctx context.Context, dir, branch string) (commit string, err error)
}

// Job is one command step to run for a card.
type Job struct {
	RunID string
	Card  string
	Step  string
	// Run is the shell command, run with `sh -c` in the workspace.
	Run     string
	Timeout time.Duration
	// Workspace is the clone's directory; it is cloned from Remote when missing.
	Workspace string
	Remote    string
	// Freshen resets the workspace to origin's Branch before the run.
	Freshen bool
	Branch  string
	// Content is the card file written to `$HARNESS_CARD`; Facts are passed as `$HARNESS_FACTS`.
	Content string
	Facts   map[string]any
	// Log receives the command's stdout and stderr and the harness's notes.
	Log string
}

// Result is what a run reports. ExitCode is -1 when the command did not run or did not exit.
// Content is the card file as the command left it.
type Result struct {
	RunID    string
	Outcome  string
	ExitCode int
	Summary  string
	Facts    map[string]any
	Content  string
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
		e.log.WarnContext(ctx, "run log unavailable", "card", job.Card, "run_id", job.RunID, "err", err)
		res.Summary = err.Error()
		return res, true
	}
	defer logf.Close()

	if err := e.prepare(ctx, job); err != nil {
		if ctx.Err() != nil {
			return Result{}, false
		}
		fmt.Fprintf(logf, "harness: %v\n", err)
		res.Summary = err.Error()
		return res, true
	}

	dir := filepath.Join(job.Workspace, HarnessDir)
	tctx, cancel := context.WithTimeout(ctx, job.Timeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, e.shell, "-c", job.Run)
	cmd.Dir = job.Workspace
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.Env = append(os.Environ(),
		"PROJECT_HOME="+job.Workspace,
		"SYSTEM_HOME="+e.home,
		"HARNESS_CARD="+filepath.Join(dir, CardFile),
		"HARNESS_FACTS="+facts(job.Facts),
		"HARNESS_OUTPUT="+filepath.Join(dir, OutputFile),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err = cmd.Run()

	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return Result{}, false
	case tctx.Err() != nil:
		res.Summary = fmt.Sprintf("timed out after %s", job.Timeout)
		fmt.Fprintf(logf, "harness: %s\n", res.Summary)
	case err == nil:
		res.Outcome, res.ExitCode = OK, 0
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

// prepare makes the workspace ready for the command: cloned, freshened when asked, with the
// card written and no output left from an earlier step.
func (e *Executor) prepare(ctx context.Context, job Job) error {
	if _, err := os.Stat(job.Workspace); errors.Is(err, fs.ErrNotExist) {
		if _, err := e.git.Clone(ctx, job.Remote, job.Workspace); err != nil {
			return err
		}
		if err := exclude(job.Workspace); err != nil {
			return err
		}
		e.log.InfoContext(ctx, "workspace created", "card", job.Card, "workspace", job.Workspace)
	}
	if job.Freshen {
		commit, err := e.git.Freshen(ctx, job.Workspace, job.Branch)
		if err != nil {
			return err
		}
		e.log.InfoContext(ctx, "workspace freshened", "card", job.Card, "workspace", job.Workspace,
			"branch", job.Branch, "commit", commit)
	}
	dir := filepath.Join(job.Workspace, HarnessDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, OutputFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(filepath.Join(dir, CardFile), []byte(job.Content), 0o644)
}

// exclude keeps `.harness/` out of git in a new clone.
func exclude(workspace string) error {
	info := filepath.Join(workspace, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		return err
	}
	path := filepath.Join(info, "exclude")
	old, _ := os.ReadFile(path)
	return os.WriteFile(path, append(old, "\n"+HarnessDir+"/\n"...), 0o644)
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
