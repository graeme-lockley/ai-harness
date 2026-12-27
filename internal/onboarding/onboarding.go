package onboarding

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
)

// Errors returned by Start preflight and dependency seams.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrInvalidURL           = githubrepo.ErrInvalidURL
	ErrAlreadyRegistered    = errors.New("already registered")
	ErrNoMain               = errors.New("remote has no main")
	ErrSetupInProgress      = errors.New("setup in progress")
	ErrGit                  = errors.New("git failed")
	ErrStoreUnavailable     = errors.New("store unavailable")
	ErrInternal             = errors.New("internal error")
	ErrUnknownSetup         = errors.New("unknown setup session")
	ErrInvalidState         = errors.New("invalid setup state")
	ErrMainChanged          = errors.New("main changed")
	ErrInvalidProposal      = errors.New("invalid setup proposal")
	ErrNotMerged            = errors.New("setup branch not merged")
	ErrInvalidHarnessConfig = errors.New("invalid harness config")
)

// Session states.
const (
	StateRunning = "running"
	StateReady   = "ready"
	StateFailed  = "failed"
	StateApplied = "applied"
)

// Fixed safe failure reason codes stored on a failed setup session.
const (
	ReasonCloneFailed        = "clone_failed"
	ReasonAgentFailed        = "agent_failed"
	ReasonManifestInvalid    = "manifest_invalid"
	ReasonOutsideAllowlist   = "outside_allowlist"
	ReasonInvalidFile        = "invalid_file"
	ReasonConflictUndeclared = "conflict_undeclared"
	ReasonInvalidConfig      = "invalid_config"
	ReasonBashSyntax         = "bash_syntax"
	ReasonSecretDetected     = "secret_detected"
	ReasonInternal           = "internal"
)

const (
	defaultBoard       = "build"
	defaultIntegration = "branch"
	maxFieldBytes      = 4096
	maxPromptBytes     = 64 << 10
	maxManifestBytes   = 64 << 10
	maxFileBytes       = 256 << 10
	maxTotalBytes      = 1 << 20
	runBudget          = 10 * time.Minute
	manifestRel        = ".harness/setup-proposal.json"
)

var (
	boardIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

	removeAllFS   = os.RemoveAll
	mkdirAllFS    = os.MkdirAll
	writeFileFS   = os.WriteFile
	readFileFS    = os.ReadFile
	openFileFS    = os.OpenFile
	lstatFS       = os.Lstat
	readDirFS     = os.ReadDir
	appendExclude = appendHarnessExclude
)

func appendHarnessExclude(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(".harness/\n")
	return err
}

// Git is the read-only and clone surface the onboarding manager needs.
type Git interface {
	Clone(ctx context.Context, remote, dir string) (string, error)
	Status(ctx context.Context, dir string) (gitclient.Status, error)
	RemoteHasMain(ctx context.Context, remote string) (bool, error)
}

// Projects looks up registered projects without writing them.
type Projects interface {
	ByName(ctx context.Context, name string) (project.Project, error)
}

// Registrar registers a repository through the existing project registry. Registry satisfies
// it alongside Projects.
type Registrar interface {
	Register(ctx context.Context, rawURL string) (project.Project, bool, error)
}

// PublishGit is the narrow publishing surface Apply and Finish use. gitclient.Exec implements
// it; it is deliberately separate from Git so registry/report fakes do not grow it.
type PublishGit interface {
	FetchOrigin(ctx context.Context, dir string) error
	CheckoutNewBranch(ctx context.Context, dir, branch string) error
	CommitPaths(ctx context.Context, dir, message string, paths ...string) (string, error)
	PushBranch(ctx context.Context, dir, branch string) error
	RefCommit(ctx context.Context, dir, ref string) (string, bool, error)
	AddWorktree(ctx context.Context, dir, ref, dest string) error
	RemoveWorktree(ctx context.Context, dir, dest string) error
	IsAncestor(ctx context.Context, dir, commit, of string) (bool, error)
}

// Transient runs one cardless setup agent.
type Transient interface {
	RunTransient(ctx context.Context, spec runner.TransientSpec) (execute.AgentResult, bool)
}

// Models resolves the onboarding model from the configured models.
type Models interface {
	Defines(name string) bool
	Model(name string) (string, error)
}

type noModels struct{}

func (noModels) Defines(string) bool          { return false }
func (noModels) Model(string) (string, error) { return "", nil }

// Config configures the onboarding manager. Nil seams use safe defaults where possible.
type Config struct {
	Git           Git
	Publish       PublishGit
	Projects      Projects
	Register      Registrar
	Transient     Transient
	Models        Models
	RemoteFor     func(githubrepo.Repo) string
	WorkspacesDir string
	RunsDir       string
	Log           *slog.Logger
	NewID         func() string
	CheckScript   func(path string) error
}

// Commands are optional operator command overrides.
type Commands struct {
	Test   string
	Build  string
	Lint   string
	Format string
}

// Preferences are the operator's setup choices.
type Preferences struct {
	Board       string
	Integration string
	Commands    Commands
}

// StartRequest starts one setup proposal for a repository URL.
type StartRequest struct {
	URL         string
	Preferences Preferences
}

// SetupCommand is one inferred command with its static evidence.
type SetupCommand struct {
	Name     string `json:"name"`
	Command  string `json:"command"`
	Evidence string `json:"evidence"`
}

// SetupFile is one full proposed file under .ai-harness/.
type SetupFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Proposal is the validated setup proposal of a ready session.
type Proposal struct {
	Board       string         `json:"board"`
	Integration string         `json:"integration"`
	Commands    []SetupCommand `json:"commands"`
	Files       []SetupFile    `json:"files"`
	Notes       []string       `json:"notes"`
}

// SetupApplyResult is the applied setup branch and its compare URL.
type SetupApplyResult struct {
	Branch     string `json:"branch"`
	Commit     string `json:"commit"`
	CompareURL string `json:"compare_url"`
}

// ApplyResult is returned by Apply and stored on an applied session.
type ApplyResult = SetupApplyResult

// Session is an immutable snapshot of one onboarding session.
type Session struct {
	ID             string          `json:"id"`
	Project        string          `json:"project"`
	URL            string          `json:"url"`
	State          string          `json:"state"`
	Error          string          `json:"error,omitempty"`
	Proposal       *Proposal       `json:"proposal,omitempty"`
	Branch         string          `json:"branch,omitempty"`
	Commit         string          `json:"commit,omitempty"`
	CompareURL     string          `json:"compare_url,omitempty"`
	StartedAt      time.Time       `json:"started_at"`
	LastActivityAt time.Time       `json:"last_activity_at"`
	Phase          string          `json:"phase,omitempty"`
	Activity       []ActivityEntry `json:"activity"`
}

type active struct {
	id            string
	owner         string
	repo          string
	project       string
	url           string
	state         string
	reason        string
	proposal      *Proposal
	prefs         Preferences
	pendingCommit string
	branch        string
	commit        string
	compareURL    string
	phase         string
	activity      *activityCollector
	cancel        context.CancelFunc
	cancelling    bool
	done          chan struct{}
	setupDir      string
	logDir        string
	opMu          sync.Mutex
}

// Manager owns transient setup workspaces and in-memory setup sessions.
type Manager struct {
	cfg       Config
	mu        sync.Mutex
	sessions  map[string]*active
	byProject map[string]string
}

// New builds a manager and fills defaults.
func New(cfg Config) *Manager {
	if cfg.RemoteFor == nil {
		cfg.RemoteFor = githubrepo.Repo.URL
	}
	if cfg.NewID == nil {
		cfg.NewID = uuid.NewString
	}
	if cfg.Publish == nil {
		if p, ok := cfg.Git.(PublishGit); ok {
			cfg.Publish = p
		}
	}
	if cfg.Register == nil {
		if r, ok := cfg.Projects.(Registrar); ok {
			cfg.Register = r
		}
	}
	if cfg.CheckScript == nil {
		cfg.CheckScript = bashSyntax
	}
	if cfg.Models == nil {
		cfg.Models = noModels{}
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Manager{cfg: cfg, sessions: map[string]*active{}, byProject: map[string]string{}}
}

func bashSyntax(path string) error {
	out, err := exec.Command("bash", "-n", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("bash -n: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func invalidRequest(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidRequest, fmt.Sprintf(format, args...))
}

func normalizePreferences(p Preferences) (Preferences, error) {
	board := strings.TrimSpace(p.Board)
	if board == "" {
		board = defaultBoard
	}
	integration := strings.TrimSpace(p.Integration)
	if integration == "" {
		integration = defaultIntegration
	}
	if integration != "branch" && integration != "main" {
		return Preferences{}, invalidRequest("integration")
	}
	if !boardIDRe.MatchString(board) {
		return Preferences{}, invalidRequest("board")
	}
	return Preferences{
		Board:       board,
		Integration: integration,
		Commands: Commands{
			Test:   strings.TrimSpace(p.Commands.Test),
			Build:  strings.TrimSpace(p.Commands.Build),
			Lint:   strings.TrimSpace(p.Commands.Lint),
			Format: strings.TrimSpace(p.Commands.Format),
		},
	}, nil
}

func preferencesTooLarge(p Preferences) bool {
	for _, s := range []string{p.Board, p.Integration, p.Commands.Test, p.Commands.Build, p.Commands.Lint, p.Commands.Format} {
		if len(s) > maxFieldBytes {
			return true
		}
	}
	return false
}

func renderPrompt(repo githubrepo.Repo, p Preferences) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Propose a self-contained .ai-harness setup for %s (%s).\n\n", repo.Name(), repo.URL())
	b.WriteString("Preferences:\n")
	fmt.Fprintf(&b, "- board: %s\n- integration: %s\n", p.Board, p.Integration)
	for _, c := range []struct{ name, value string }{
		{"test", p.Commands.Test}, {"build", p.Commands.Build}, {"lint", p.Commands.Lint}, {"format", p.Commands.Format},
	} {
		if c.value != "" {
			fmt.Fprintf(&b, "- command override %s: %s\n", c.name, c.value)
		}
	}
	b.WriteString("\nManifest path: repo/.harness/setup-proposal.json (write it last; strict JSON, at most 64 KiB, no extra fields).\n")
	b.WriteString("\nAllowed writes: only .ai-harness/** files and repo/.harness/setup-proposal.json. Do not modify any other file.\n")
	b.WriteString("\nRules:\n")
	b.WriteString("- Inspect only. Do not execute repository scripts, task runners, package installs, builds, tests, formatters, linters or GitHub workflows.\n")
	b.WriteString("- Infer commands only from explicit static evidence and record that evidence for each command; never invent a command.\n")
	b.WriteString("- Never copy secret values, tokens, passwords, API keys or environment dumps into generated files, notes or logs.\n")
	b.WriteString("- Follow the harness-onboarding skill and honour the preferences above.\n")
	return b.String()
}

func (m *Manager) reject(ctx context.Context, projectName, session, reason string) {
	m.cfg.Log.WarnContext(ctx, "onboarding rejected", "project", projectName, "session", session, "reason", reason)
}

// Start preflights a setup request, reserves one running session for the project and starts
// the disposable setup workspace job in the background.
func (m *Manager) Start(ctx context.Context, req StartRequest) (Session, error) {
	if len(req.URL) > maxFieldBytes {
		m.reject(ctx, "", "", "invalid_request")
		return Session{}, invalidRequest("url")
	}
	repo, err := githubrepo.Parse(req.URL)
	if err != nil {
		m.reject(ctx, githubrepo.Redact(strings.TrimSpace(req.URL)), "", "invalid_url")
		return Session{}, err
	}
	prefs, err := normalizePreferences(req.Preferences)
	if err != nil {
		m.reject(ctx, repo.Name(), "", "invalid_request")
		return Session{}, err
	}
	prompt := renderPrompt(repo, prefs)
	if len(prompt) > maxPromptBytes {
		m.reject(ctx, repo.Name(), "", "invalid_request")
		return Session{}, invalidRequest("preferences")
	}
	if preferencesTooLarge(req.Preferences) {
		m.reject(ctx, repo.Name(), "", "invalid_request")
		return Session{}, invalidRequest("field too large")
	}

	if _, err := m.cfg.Projects.ByName(ctx, repo.Name()); err == nil {
		m.reject(ctx, repo.Name(), "", "already_registered")
		return Session{}, fmt.Errorf("%w: %s", ErrAlreadyRegistered, repo.Name())
	} else if !errors.Is(err, project.ErrUnknownProject) {
		m.reject(ctx, repo.Name(), "", "store_unavailable")
		return Session{}, fmt.Errorf("%w: %v", ErrStoreUnavailable, err)
	}

	hasMain, err := m.cfg.Git.RemoteHasMain(ctx, m.cfg.RemoteFor(repo))
	if err != nil {
		m.reject(ctx, repo.Name(), "", "git_failed")
		return Session{}, fmt.Errorf("%w: %s", ErrGit, githubrepo.RedactText(err.Error()))
	}
	if !hasMain {
		m.reject(ctx, repo.Name(), "", "no_main")
		return Session{}, fmt.Errorf("%w: %s", ErrNoMain, repo.Name())
	}

	model := ""
	if m.cfg.Models.Defines("fast") {
		model, err = m.cfg.Models.Model("fast")
		if err != nil {
			m.reject(ctx, repo.Name(), "", "internal")
			return Session{}, fmt.Errorf("%w: %v", ErrInternal, err)
		}
	}

	m.mu.Lock()
	if oldID, ok := m.byProject[repo.Name()]; ok {
		if old := m.sessions[oldID]; old != nil && old.state == StateRunning {
			m.mu.Unlock()
			m.reject(ctx, repo.Name(), "", "setup_in_progress")
			return Session{}, fmt.Errorf("%w: %s", ErrSetupInProgress, repo.Name())
		}
		delete(m.sessions, oldID)
	}
	setupRoot := filepath.Join(m.cfg.WorkspacesDir, repo.Owner, repo.Repo, "setup")
	logRoot := filepath.Join(m.cfg.RunsDir, repo.Owner, repo.Repo, "onboarding")
	_ = removeAllFS(setupRoot)
	_ = removeAllFS(logRoot)

	id := m.cfg.NewID()
	setupDir := filepath.Join(setupRoot, id)
	logDir := filepath.Join(logRoot, id)
	runCtx, cancel := context.WithCancel(context.Background())
	rec := &active{
		id: id, owner: repo.Owner, repo: repo.Repo, project: repo.Name(), url: repo.URL(), prefs: prefs,
		state: StateRunning, phase: PhasePreparing, activity: &activityCollector{},
		cancel: cancel, done: make(chan struct{}), setupDir: setupDir, logDir: logDir,
	}
	rec.activity.start()
	m.sessions[id] = rec
	m.byProject[repo.Name()] = id
	initial := snapshot(rec)
	m.mu.Unlock()

	m.cfg.Log.InfoContext(ctx, "onboarding started", "project", rec.project, "session", id, "model", model)
	go m.run(runCtx, rec, repo, prefs, model, prompt)
	return initial, nil
}

func (m *Manager) run(ctx context.Context, rec *active, repo githubrepo.Repo, prefs Preferences, model, prompt string) {
	defer close(rec.done)
	repoDir := filepath.Join(rec.setupDir, "repo")
	skillDir := filepath.Join(rec.setupDir, "skill", "harness-onboarding")

	if err := m.prepareWorkspace(ctx, rec, repo, repoDir, skillDir); err != nil {
		if ctx.Err() != nil {
			return
		}
		m.fail(ctx, rec, reasonFor(err))
		return
	}
	existing, err := snapshotHarness(repoDir)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		m.fail(ctx, rec, ReasonInternal)
		return
	}

	logPath := filepath.Join(rec.logDir, "onboarding.log")
	if err := mkdirAllFS(rec.logDir, 0o755); err != nil {
		if ctx.Err() != nil {
			return
		}
		m.fail(ctx, rec, ReasonInternal)
		return
	}
	logf, err := openFileFS(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		m.fail(ctx, rec, ReasonInternal)
		return
	}

	m.phaseNote(rec, PhaseProposing, "Setup agent started")
	absSkill, _ := filepath.Abs(skillDir)
	res, ok := m.cfg.Transient.RunTransient(ctx, runner.TransientSpec{
		Project:  rec.project,
		RunID:    rec.id,
		Model:    model,
		Prompt:   prompt,
		Dir:      repoDir,
		Skills:   []string{absSkill},
		Events:   filepath.Join(rec.setupDir, "events.jsonl"),
		Log:      logf,
		Activity: rec.activity,
		Budget:   runBudget,
	})
	_ = logf.Close()
	if ctx.Err() != nil {
		return
	}
	if !ok || res.Outcome != execute.OK {
		m.fail(ctx, rec, ReasonAgentFailed)
		return
	}
	m.phaseNote(rec, PhaseValidating, "Validating setup proposal")

	proposal, reason := m.validate(ctx, repoDir, prefs, existing)
	if reason != "" {
		if ctx.Err() != nil {
			return
		}
		m.fail(ctx, rec, reason)
		return
	}
	if ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	current := m.sessions[rec.id] == rec
	if current {
		rec.state = StateReady
		rec.reason = ""
		rec.proposal = proposal
		rec.phase = ""
		rec.activity.note("Setup proposal ready")
		m.cfg.Log.InfoContext(ctx, "onboarding proposal ready", "project", rec.project, "session", rec.id,
			"board", proposal.Board, "files", len(proposal.Files))
	}
	m.mu.Unlock()
}

type reasonError struct{ reason string }

func (e reasonError) Error() string { return e.reason }

func reasonFor(err error) string {
	var re reasonError
	if errors.As(err, &re) {
		return re.reason
	}
	return ReasonInternal
}

func (m *Manager) phaseNote(rec *active, phase, note string) {
	if rec.activity == nil {
		return
	}
	m.mu.Lock()
	rec.phase = phase
	rec.activity.note(note)
	m.mu.Unlock()
}

func (m *Manager) prepareWorkspace(ctx context.Context, rec *active, repo githubrepo.Repo, repoDir, skillDir string) error {
	if err := mkdirAllFS(skillDir, 0o755); err != nil {
		return err
	}
	if err := writeFileFS(filepath.Join(skillDir, "SKILL.md"), []byte(Skill()), 0o644); err != nil {
		return err
	}
	m.phaseNote(rec, PhasePreparing, "Cloning repository")
	if _, err := m.cfg.Git.Clone(ctx, m.cfg.RemoteFor(repo), repoDir); err != nil {
		return reasonError{ReasonCloneFailed}
	}
	if err := appendExclude(filepath.Join(repoDir, ".git", "info", "exclude")); err != nil {
		return reasonError{ReasonCloneFailed}
	}
	return nil
}

func snapshotHarness(repoDir string) (map[string]string, error) {
	existing := map[string]string{}
	root := filepath.Join(repoDir, ".ai-harness")
	info, err := lstatFS(root)
	if err != nil {
		if os.IsNotExist(err) {
			return existing, nil
		}
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return existing, nil
	}
	var walk func(string, string) error
	walk = func(dir, rel string) error {
		entries, err := readDirFS(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			full := filepath.Join(dir, entry.Name())
			childRel := rel + "/" + entry.Name()
			fi, err := lstatFS(full)
			if err != nil {
				return err
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if fi.IsDir() {
				if err := walk(full, childRel); err != nil {
					return err
				}
				continue
			}
			if !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
				continue
			}
			data, err := readFileFS(full)
			if err != nil {
				return err
			}
			existing[childRel] = string(data)
		}
		return nil
	}
	if err := walk(root, ".ai-harness"); err != nil {
		return nil, err
	}
	return existing, nil
}

func (m *Manager) fail(ctx context.Context, rec *active, reason string) {
	m.cleanup(rec)
	m.mu.Lock()
	rec.state = StateFailed
	rec.reason = reason
	rec.proposal = nil
	rec.phase = ""
	rec.activity.note("Setup failed")
	m.cfg.Log.InfoContext(ctx, "onboarding failed", "project", rec.project, "session", rec.id, "reason", reason)
	m.mu.Unlock()
}

func (m *Manager) cleanup(rec *active) {
	_ = removeAllFS(rec.setupDir)
	_ = os.Remove(filepath.Dir(rec.setupDir))
	_ = removeAllFS(rec.logDir)
	_ = os.Remove(filepath.Dir(rec.logDir))
}

// Get returns a deep copy of the session with id, or false when it is unknown.
func (m *Manager) Get(id string) (Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.sessions[id]
	if rec == nil {
		return Session{}, false
	}
	return snapshot(rec), true
}

func snapshot(rec *active) Session {
	s := Session{ID: rec.id, Project: rec.project, URL: rec.url, State: rec.state, Error: rec.reason,
		Phase: rec.phase}
	s.StartedAt, s.LastActivityAt, s.Activity = rec.activity.snapshot()
	if rec.state == StateApplied {
		s.Branch, s.Commit, s.CompareURL = rec.branch, rec.commit, rec.compareURL
	}
	if rec.proposal != nil {
		p := *rec.proposal
		p.Commands = append([]SetupCommand{}, rec.proposal.Commands...)
		p.Files = append([]SetupFile{}, rec.proposal.Files...)
		p.Notes = append([]string{}, rec.proposal.Notes...)
		s.Proposal = &p
	}
	return s
}

// Cancel cancels a session's run, waits for it to exit, cleans its directories and forgets it.
// It returns false when id is unknown.
func (m *Manager) Cancel(id string) (bool, error) {
	m.mu.Lock()
	rec := m.sessions[id]
	if rec == nil {
		m.mu.Unlock()
		return false, nil
	}
	if !rec.cancelling {
		rec.cancelling = true
		rec.cancel()
	}
	m.mu.Unlock()
	<-rec.done
	rec.opMu.Lock()
	defer rec.opMu.Unlock()
	m.mu.Lock()
	removed := false
	if m.sessions[id] == rec {
		delete(m.sessions, id)
		if m.byProject[rec.project] == id {
			delete(m.byProject, rec.project)
		}
		removed = true
	}
	m.mu.Unlock()
	if removed {
		m.cleanup(rec)
		m.cfg.Log.Info("onboarding cancelled", "project", rec.project, "session", id)
	}
	return true, nil
}

// Shutdown cancels every session, waits for each to exit and removes setup and log directories.
// It is idempotent.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_, _ = m.Cancel(id)
	}
}
