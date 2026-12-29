// Package execute runs command and agent steps in card workspaces, off the coordinator loop and
// outside the card lock. Each run reports once through its done callback, unless the server is
// shutting down.
package execute

import (
	"cmp"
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

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/syshome"
)

// Outcomes of a run.
const (
	OK          = "ok"
	Stuck       = "stuck"
	Unavailable = "unavailable"
)

// Paths inside a workspace; `.harness/` is excluded from git in every workspace.
const (
	HarnessDir = ".harness"
	CardFile   = "card.md"
	OutputFile = "output.json"
	// RequirementsFile holds Job.Requirements; it is absent when the column has no card gates.
	RequirementsFile = "requirements.json"
	// DiffFile holds a review job's branch diff against origin/main.
	DiffFile = "diff.patch"
	// CommitsFile holds a review job's commit log with stat lines.
	CommitsFile = "commits.txt"
)

// Landing is what a land did: the branch tip now on main, whether it was already there, and
// how many pushes it took.
type Landing struct {
	Commit  string
	Already bool
	Tries   int
}

// Git is what a workspace needs from git.
type Git interface {
	Clone(ctx context.Context, remote, dir string) (commit string, err error)
	Freshen(ctx context.Context, dir, branch string) (commit string, err error)
	Land(ctx context.Context, dir, branch string, out io.Writer) (Landing, error)
	IsAncestor(ctx context.Context, dir, commit, of string) (bool, error)
	Review(ctx context.Context, dir string) (diff, commits string, err error)
}

// Mirror keeps the server's `repos/<project>/` clones; Refresh pulls one and returns its
// directory. CheckLand validates a workspace tree's harness config with the server's loaders.
type Mirror interface {
	Refresh(ctx context.Context, project string) (dir string, err error)
	CheckLand(ctx context.Context, dir string) error
}

// Kinds of job.
const (
	KindCommand = "command"
	KindAgent   = "agent"
	KindLand    = "land"
)

// Job is one command or agent step to run for a card.
type Job struct {
	RunID   string
	Project string
	Card    string
	Step    string
	// Kind is KindCommand, KindAgent for an agent step, or KindLand to land Branch onto main.
	Kind string
	// Run is a command's shell command, run with `sh -c` in the workspace.
	Run string
	// Timeout is a command's timeout or an agent's budget.
	Timeout time.Duration
	// PromptPath is an agent's prompt file, relative to the workspace, with `$PROJECT_HOME` and
	// `$SYSTEM_HOME` expanded; Appendix follows it in the prompt. Model is the Pi model
	// (provider/id, "" for Pi's default); ModelError, when set, says why the step's model name
	// could not be resolved, and the run is stuck with it as the summary.
	PromptPath string
	Appendix   string
	Model      string
	ModelError string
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
	// ReviewArtifacts writes the branch's diff and commit log under `.harness/` before the run.
	ReviewArtifacts bool
	// Log receives the command's stdout and stderr, or the agent's rendered events, and the
	// harness's notes. An agent's raw events go beside it, in EventsFile(Log), and its
	// transcript in TranscriptFile(Log) (or Transcript when set).
	Log string
	// Transcript is the agent run's transcript path; empty for a command or land.
	Transcript string
	// Slot is the agent slot the card holds; -1 for a command.
	Slot int
}

// EventsFile is where an agent run whose log is log keeps its raw events.
func EventsFile(log string) string { return strings.TrimSuffix(log, ".log") + ".events.jsonl" }

// TranscriptFile is where an agent run whose log is log keeps its transcript.
func TranscriptFile(log string) string { return strings.TrimSuffix(log, ".log") + ".transcript.jsonl" }

// WriteEntry writes one transcript entry as a JSON line.
func WriteEntry(w io.Writer, e api.TranscriptEntry) { _ = json.NewEncoder(w).Encode(e) }

// AgentSpec is one agent run: Prompt goes to Pi, running with Model in Dir, with Env (the
// workspace's PROJECT_HOME, SYSTEM_HOME and HARNESS_* variables) and at most Budget.
type AgentSpec struct {
	RunID   string
	Project string
	Card    string
	Slot    int
	Model   string
	Prompt  string
	Dir     string
	Env     []string
	Budget  time.Duration
	// DeployedSkills are the server-deployed generic skill directories, sorted by name, with
	// harness-session excluded.
	DeployedSkills []string
	// Log receives the rendered events and the harness's notes; Events is the raw events file
	// and Transcript the structured transcript writer.
	Log        io.Writer
	Events     string
	Transcript io.Writer
}

// AgentResult is how an agent run ended: OK, Stuck or Unavailable, with why it is not ok.
type AgentResult struct {
	Outcome string
	Summary string
}

// Agents runs agents. Run reports false, and nothing else, when ctx ends first.
type Agents interface {
	Run(ctx context.Context, spec AgentSpec) (AgentResult, bool)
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
	git    Git
	agents Agents
	mirror Mirror
	home   string
	log    *slog.Logger
	shell  string
	wg     sync.WaitGroup
}

// New builds an executor; home is `$SYSTEM_HOME`.
func New(git Git, home string, log *slog.Logger) *Executor {
	return &Executor{git: git, home: home, log: log, shell: "sh"}
}

// SetAgents gives the executor its agent runner; until it is called every agent run is stuck.
func (e *Executor) SetAgents(a Agents) { e.agents = a }

// SetMirror gives the executor the `repos/` clones a land is confirmed in; until it is called
// every land is stuck after its push.
func (e *Executor) SetMirror(m Mirror) { e.mirror = m }

// ErrLandConfig marks a branch whose harness config the running server cannot load.
var ErrLandConfig = errors.New("branch harness config unloadable")

// CheckLandConfig freshens the workspace to branch and checks its harness config with the
// server's loaders. A freshen error is returned unchanged; an unloadable config wraps
// ErrLandConfig with the file, the error and the rebuild and restart recovery.
func (e *Executor) CheckLandConfig(ctx context.Context, dir, branch string) error {
	if _, err := e.git.Freshen(ctx, dir, branch); err != nil {
		return err
	}
	if e.mirror == nil {
		return nil
	}
	if err := e.mirror.CheckLand(ctx, dir); err != nil {
		return fmt.Errorf("%w: %v; rebuild and restart the server with the new code from branch %s", ErrLandConfig, err, branch)
	}
	return nil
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

	var env []string
	if job.Kind != KindLand {
		if err := e.stage(ctx, job); err != nil {
			if ctx.Err() != nil {
				return Result{}, false
			}
			fmt.Fprintf(logf, "harness: %v\n", err)
			res.Summary = err.Error()
			return res, true
		}
		env = e.env(job)
	}
	switch job.Kind {
	case KindAgent:
		if !e.runAgent(ctx, job, logf, env, &res) {
			return Result{}, false
		}
	case KindLand:
		if !e.runLand(ctx, job, logf, &res) {
			return Result{}, false
		}
	default:
		if !e.runCommand(ctx, job, logf, env, &res) {
			return Result{}, false
		}
	}

	if job.Kind != KindLand {
		if data, err := os.ReadFile(filepath.Join(job.Dir, HarnessDir, OutputFile)); err == nil {
			var out struct {
				Outcome string         `json:"outcome"`
				Summary string         `json:"summary"`
				Facts   map[string]any `json:"facts"`
			}
			if err := json.Unmarshal(data, &out); err != nil {
				fmt.Fprintf(logf, "harness: ignoring %s: %v\n", OutputFile, err)
			} else {
				// An agent's own account of a stuck run (budget, crash) is kept over its output.
				if out.Summary != "" && (job.Kind != KindAgent || res.Outcome == OK) {
					res.Summary = out.Summary
				}
				if job.Kind == KindAgent && res.Outcome == OK && out.Outcome == Stuck {
					res.Outcome = Stuck
				}
				res.Facts = out.Facts
			}
		}
		content, _ := os.ReadFile(filepath.Join(job.Dir, HarnessDir, CardFile))
		res.Content = string(content)
	}
	return res, true
}

// env is the environment a command or agent run sets for its child.
func (e *Executor) env(job Job) []string {
	dir := filepath.Join(job.Dir, HarnessDir)
	env := []string{
		"PROJECT_HOME=" + job.Dir,
		"SYSTEM_HOME=" + e.home,
		"HARNESS_CARD=" + filepath.Join(dir, CardFile),
		"HARNESS_FACTS=" + facts(job.Facts),
		"HARNESS_OUTPUT=" + filepath.Join(dir, OutputFile),
	}
	if job.Requirements != "" {
		env = append(env, "HARNESS_REQUIREMENTS="+filepath.Join(dir, RequirementsFile))
	}
	return env
}

// runAgent runs an agent job through the agent runner, reporting false when ctx ended first.
// A model that could not be resolved or a prompt that cannot be read makes the run stuck.
func (e *Executor) runAgent(ctx context.Context, job Job, logf io.Writer, env []string, res *Result) bool {
	tf, err := openLog(cmp.Or(job.Transcript, TranscriptFile(job.Log)))
	if err != nil {
		fmt.Fprintf(logf, "harness: transcript: %v\n", err)
		res.Summary = err.Error()
		return true
	}
	defer tf.Close()
	note := func(s string) {
		fmt.Fprintf(logf, "harness: %s\n", s)
		WriteEntry(tf, api.TranscriptEntry{At: time.Now().UTC().Format(time.RFC3339Nano), Kind: api.TranscriptEntryKindNote, Text: s})
	}
	prompt, err := e.prompt(job)
	switch {
	case job.ModelError != "":
		res.Summary = job.ModelError
	case err != nil:
		res.Summary = err.Error()
	case e.agents == nil:
		res.Summary = "no agent runner is configured"
	default:
		out, ok := e.agents.Run(ctx, AgentSpec{
			RunID: job.RunID, Project: job.Project, Card: job.Card, Slot: job.Slot, Model: job.Model, Prompt: prompt,
			Dir: job.Dir, Env: env, Budget: job.Timeout, DeployedSkills: e.deployedSkills(),
			Log: logf, Events: EventsFile(job.Log), Transcript: tf,
		})
		res.Outcome, res.Summary = out.Outcome, out.Summary
		return ok
	}
	note(res.Summary)
	return true
}

// deployedSkills lists the server-deployed generic skill directories under $SYSTEM_HOME/skills,
// sorted by name and omitting harness-session. A missing or unreadable root yields none.
func (e *Executor) deployedSkills() []string {
	root := syshome.Layout{Root: e.home}.SkillsDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "harness-session" {
			out = append(out, filepath.Join(root, entry.Name()))
		}
	}
	return out
}

// prompt is the agent's prompt file followed by its appendix. The file's path may use
// $PROJECT_HOME and $SYSTEM_HOME, and is otherwise relative to the workspace.
func (e *Executor) prompt(job Job) (string, error) {
	path := os.Expand(job.PromptPath, func(name string) string {
		switch name {
		case "PROJECT_HOME":
			return job.Dir
		case "SYSTEM_HOME":
			return e.home
		}
		return "$" + name
	})
	if !filepath.IsAbs(path) {
		path = filepath.Join(job.Dir, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("prompt: %w", err)
	}
	return strings.TrimRight(string(data), "\n") + "\n\n" + job.Appendix, nil
}

// MirrorPullTimeout bounds the land's pull of repos/<project>/, which runs after the push has
// already succeeded and so must not share the land's remaining budget.
const MirrorPullTimeout = 2 * time.Minute

// runLand lands the card's branch from the workspace onto origin's main, then pulls the
// project's `repos/` clone and confirms the landed commit is on main there too. Every step and
// the evidence go to the run log; any failure makes the run stuck with it as the summary. It
// reports false when ctx ended first.
func (e *Executor) runLand(ctx context.Context, job Job, logf io.Writer, res *Result) bool {
	tctx, cancel := context.WithTimeout(ctx, job.Timeout)
	defer cancel()
	landing, err := e.land(ctx, tctx, job, logf)
	var pe pushError
	switch {
	case ctx.Err() != nil:
		return false
	case err != nil && tctx.Err() != nil && errors.As(err, &pe):
		res.Summary = fmt.Sprintf("timed out after %s", job.Timeout)
		fmt.Fprintf(logf, "harness: %s\n", res.Summary)
		e.log.WarnContext(ctx, "land failed", "project", job.Project, "card", job.Card, "run_id", job.RunID,
			"branch", job.Branch, "err", err)
		return true
	case err != nil:
		res.Summary = err.Error()
		fmt.Fprintf(logf, "harness: land failed: %s\n", res.Summary)
		e.log.WarnContext(ctx, "land failed", "project", job.Project, "card", job.Card, "run_id", job.RunID,
			"branch", job.Branch, "err", err)
		return true
	}
	res.Outcome, res.ExitCode = OK, 0
	res.Facts = map[string]any{"sha": landing.Commit}
	res.Summary = fmt.Sprintf("landed %s at %s", job.Branch, landing.Commit)
	if landing.Already {
		res.Summary = fmt.Sprintf("%s was already on main at %s", job.Branch, landing.Commit)
	}
	e.log.InfoContext(ctx, "card landed", "project", job.Project, "card", job.Card, "run_id", job.RunID,
		"branch", job.Branch, "commit", landing.Commit, "tries", landing.Tries, "already", landing.Already,
		"marker", "refs/harness/landed/"+job.Branch)
	return true
}

// pushError marks an error from the git land step, the only step bounded by the land's
// timeout. Its message is the underlying error's, so summaries are unchanged.
type pushError struct{ err error }

func (e pushError) Error() string { return e.err.Error() }

// land does runLand's git work and checks its evidence. tctx bounds the push; ctx, with its
// own MirrorPullTimeout, bounds the pull and the ancestry check that follow the push.
func (e *Executor) land(ctx, tctx context.Context, job Job, logf io.Writer) (Landing, error) {
	if e.mirror != nil {
		if err := e.mirror.CheckLand(tctx, job.Dir); err != nil {
			e.log.WarnContext(ctx, "land refused", "project", job.Project, "card", job.Card, "run_id", job.RunID,
				"branch", job.Branch, "reason", "config_unloadable", "err", err)
			return Landing{}, fmt.Errorf("refusing to land: this server cannot load the branch head's harness config: %v; main is untouched — rebuild and restart the server with the new code from branch %s, then retry `harness restart %s`", err, job.Branch, job.Card)
		}
	}
	landing, err := e.git.Land(tctx, job.Dir, job.Branch, logf)
	if err != nil {
		return landing, pushError{err}
	}
	if e.mirror == nil {
		return landing, errors.New("no project mirror is configured to confirm the land")
	}
	ectx, cancel := context.WithTimeout(ctx, MirrorPullTimeout)
	defer cancel()
	dir, err := e.mirror.Refresh(ectx, job.Project)
	if err != nil {
		return landing, fmt.Errorf("pull repos/%s: %w", job.Project, err)
	}
	on, err := e.git.IsAncestor(ectx, dir, landing.Commit, "HEAD")
	if err != nil {
		return landing, err
	}
	if !on {
		return landing, fmt.Errorf("%s is not on main in %s after the pull", landing.Commit, dir)
	}
	fmt.Fprintf(logf, "harness: evidence: %s is on origin/main and on main in %s\n", landing.Commit, dir)
	return landing, nil
}

// RunVars are the environment variables a run sets for its child. They are removed from the
// inherited environment before the run's own are appended, so a child never sees the server's
// own (the server may itself be running under a harness).
var RunVars = []string{"PROJECT_HOME", "SYSTEM_HOME", "HARNESS_CARD", "HARNESS_FACTS",
	"HARNESS_OUTPUT", "HARNESS_REQUIREMENTS"}

// ChildEnv is the environment for a run's child: the process environment with every RunVars
// entry removed, then env appended.
func ChildEnv(env []string) []string {
	kept := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(RunVars, name)
	})
	return append(kept, env...)
}

// summaryLines is how many trailing log lines a failed command reports as its summary.
const summaryLines = 15

// runCommand runs a command job with `sh -c`, reporting false when ctx ended first.
func (e *Executor) runCommand(ctx context.Context, job Job, logf io.Writer, env []string, res *Result) bool {
	tctx, cancel := context.WithTimeout(ctx, job.Timeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, e.shell, "-c", job.Run)
	cmd.Dir = job.Dir
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.Env = ChildEnv(env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err := cmd.Run()
	if cmd.Process != nil {
		// Whatever the command left running in the background goes with it.
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	var exit *exec.ExitError
	switch {
	case err == nil:
		res.Outcome, res.ExitCode = OK, 0
	case ctx.Err() != nil:
		return false
	case tctx.Err() != nil:
		res.Summary = fmt.Sprintf("timed out after %s", job.Timeout)
		fmt.Fprintf(logf, "harness: %s\n", res.Summary)
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
		res.Summary = lastLines(job.Log, summaryLines)
	default:
		res.Summary = err.Error()
		fmt.Fprintf(logf, "harness: %v\n", err)
	}
	return true
}

// lastLines returns the last n trimmed non-empty lines of the file at path, joined with newlines,
// or "" when the file has none or cannot be read.
func lastLines(path string, n int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// prepare makes the workspace ready for a run: cloned, `.harness/` excluded from git and
// freshened when asked. It reports whether the workspace was freshened.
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
	return freshened, nil
}

// stage makes `.harness/`, clears any output, requirements and review artifacts from an
// earlier step, writes the card and its requirements, and for a review job writes the branch's
// diff and commit log.
func (e *Executor) stage(ctx context.Context, job Job) error {
	dir := filepath.Join(job.Dir, HarnessDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{OutputFile, RequirementsFile, DiffFile, CommitsFile} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	files := [][2]string{{CardFile, job.Content}}
	if job.Requirements != "" {
		files = append(files, [2]string{RequirementsFile, job.Requirements})
	}
	if job.ReviewArtifacts {
		diff, commits, err := e.git.Review(ctx, job.Dir)
		if err != nil {
			return err
		}
		files = append(files, [2]string{DiffFile, diff}, [2]string{CommitsFile, commits})
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f[0]), []byte(f[1]), 0o644); err != nil {
			return err
		}
	}
	if job.ReviewArtifacts {
		e.log.InfoContext(ctx, "review artifacts written", "project", job.Project, "card", job.Card,
			"run_id", job.RunID, "dir", job.Dir)
	}
	return nil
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
