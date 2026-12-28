// Package session is the board session resource: at most one persistent session per served
// project board, owning the session workspace, the live Pi runner, the idle timer and the
// transcript replay. It is not an agent pool slot; N, WIP and PUT /agents never see it.
package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
)

// DefaultIdle is how long a live Pi is kept after its last message or event before it is ended.
const DefaultIdle = 15 * time.Minute

// Key identifies one board session on one project.
type Key struct {
	Project string
	Board   string
}

var (
	// ErrUnknownProject: no registered project has that name.
	ErrUnknownProject = errors.New("unknown project")
	// ErrUnknownBoard: the board is unknown, unserved or not a clean path segment.
	ErrUnknownBoard = errors.New("unknown board")
	// ErrProjectRemoved: the project exists but is no longer served.
	ErrProjectRemoved = errors.New("project removed")
	// ErrInvalidRequest: the request body or one of its fields is invalid.
	ErrInvalidRequest = errors.New("invalid request")
	// ErrUnknownModel: server.yaml does not define that model name.
	ErrUnknownModel = errors.New("unknown model")
	// ErrUnknownBranch: origin does not have that branch.
	ErrUnknownBranch = errors.New("unknown branch")
)

// Message delivery modes, matching the runner protocol.
const (
	ModePrompt   = "prompt"
	ModeSteer    = "steer"
	ModeFollowUp = "follow_up"
)

// Projects resolves a project name through the registry.
type Projects interface {
	ByName(ctx context.Context, name string) (project.Project, error)
}

// Workspace is one project's persistent session workspace.
type Workspace interface {
	Dir() string
	Status(ctx context.Context) (sessionws.Status, error)
	Reset(ctx context.Context, branch string) (sessionws.Status, error)
}

// Workspaces ensures a project's session workspace exists.
type Workspaces interface {
	Ensure(ctx context.Context, project, board string) (Workspace, error)
}

// Session is the live runner session handle the resource drives.
type Session interface {
	Prompt(runner.PromptMessage) error
	Abort() error
	Command(name string, args map[string]any) (runner.CommandResult, error)
	End()
	Done() <-chan struct{}
	Events() <-chan runner.SessionEvent
}

// Runner starts a live runner session on the dedicated session seat.
type Runner interface {
	Session(ctx context.Context, spec runner.SessionSpec) (Session, error)
}

// Models resolves server-defined model names.
type Models interface {
	Model(name string) (string, error)
	Defines(name string) bool
}

// Cards resolves a card reference for a message preamble.
type Cards interface {
	Get(ctx context.Context, ref string) (cards.Card, error)
}

// ManagerWorkspaces adapts a sessionws.Manager to the Workspaces seam.
func ManagerWorkspaces(m *sessionws.Manager) Workspaces { return workspacesAdapter{m: m} }

type workspacesAdapter struct{ m *sessionws.Manager }

func (w workspacesAdapter) Ensure(ctx context.Context, project, board string) (Workspace, error) {
	return w.m.EnsureBoard(ctx, project, board)
}

// HubRunner adapts a runner.Hub to the Runner seam.
func HubRunner(h *runner.Hub) Runner { return runnerAdapter{h: h} }

type runnerAdapter struct{ h *runner.Hub }

func (r runnerAdapter) Session(ctx context.Context, spec runner.SessionSpec) (Session, error) {
	return r.h.Session(ctx, spec)
}

// MessageContext is the short context preamble a message may carry.
type MessageContext struct {
	Card string
	File string
}

// MessageRequest is one message sent to a project session.
type MessageRequest struct {
	Text    string
	Mode    string
	Context *MessageContext
}

// Config is what a Service needs to run. Projects, Workspaces and Runner are required.
type Config struct {
	Projects   Projects
	Workspaces Workspaces
	Runner     Runner
	Models     Models
	Cards      Cards
	RunsDir    string
	Idle       time.Duration
	Log        *slog.Logger
	// CLIDir is the directory holding the harness CLI; Pi finds `harness` there first.
	CLIDir string
}

// Service holds the lazily-created session entries, at most one per served project.
type Service struct {
	projects   Projects
	workspaces Workspaces
	runner     Runner
	models     Models
	cards      Cards
	runsDir    string
	idle       time.Duration
	log        *slog.Logger
	cliDir     string

	defaultModel string

	mu      sync.Mutex
	entries map[Key]*entry
	wg      sync.WaitGroup
	subs    map[Key]map[*subscriber]struct{}
}

// entry is the per-board state. Its mutex serializes lifecycle changes and state reads.
type entry struct {
	mu        sync.Mutex
	key       Key
	projectID string
	project   string
	model     string
	removed   bool
	workspace Workspace
	live      *liveSession
	busy      bool

	startedAt    time.Time
	lastActivity time.Time
	idleTimer    timer

	transcriptLoaded bool
	transcriptOffset int64
	replay           replay
}

// New builds a session Service. A non-positive Idle uses DefaultIdle.
func New(cfg Config) *Service {
	idle := cfg.Idle
	if idle <= 0 {
		idle = DefaultIdle
	}
	models := cfg.Models
	if models == nil {
		models = noModels{}
	}
	modelsCfg := cfg.Log
	if modelsCfg == nil {
		modelsCfg = slog.New(slog.DiscardHandler)
	}
	s := &Service{
		projects:   cfg.Projects,
		workspaces: cfg.Workspaces,
		runner:     cfg.Runner,
		models:     models,
		cards:      cfg.Cards,
		runsDir:    cfg.RunsDir,
		idle:       idle,
		log:        modelsCfg,
		cliDir:     cfg.CLIDir,
		entries:    map[Key]*entry{},
		subs:       map[Key]map[*subscriber]struct{}{},
	}
	if models.Defines("fast") {
		s.defaultModel = "fast"
	}
	return s
}

// noModels is the Models implementation when none was supplied: Pi's default only.
type noModels struct{}

func (noModels) Defines(string) bool { return false }
func (noModels) Model(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	return "", fmt.Errorf("model %q is not defined", name)
}

// lookup validates the project and board through the registry: unknown project names are
// ErrUnknownProject, projects that are not serving are ErrProjectRemoved, and a board that is
// unserved or not a single clean path segment is ErrUnknownBoard.
func (s *Service) lookup(ctx context.Context, projectName, board string) (project.Project, error) {
	p, err := s.projects.ByName(ctx, projectName)
	if errors.Is(err, project.ErrUnknownProject) {
		return p, fmt.Errorf("%w: %s", ErrUnknownProject, projectName)
	}
	if err != nil {
		return p, err
	}
	if p.State != project.StateServing {
		return p, fmt.Errorf("%w: %s", ErrProjectRemoved, projectName)
	}
	if !safeBoardSegment(board) || !slices.Contains(p.Boards, board) {
		return p, fmt.Errorf("%w: %s", ErrUnknownBoard, board)
	}
	return p, nil
}

func safeBoardSegment(board string) bool {
	if board == "" || board == "." || board == ".." {
		return false
	}
	if strings.ContainsAny(board, `/\`) {
		return false
	}
	return filepath.Base(board) == board && filepath.Clean(board) == board
}

func (s *Service) entry(key Key, projectID string) *entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.entries[key]; e != nil {
		return e
	}
	e := &entry{key: key, projectID: projectID, project: key.Project, model: s.defaultModel}
	s.entries[key] = e
	return e
}

func (s *Service) existingEntry(key Key) *entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[key]
}

// checkRemoved reports ErrUnknownBoard for an entry reconciled while an operation had already
// resolved it. It requires e.mu held.
func (e *entry) checkRemoved() error {
	if e.removed {
		return fmt.Errorf("%w: %s", ErrUnknownBoard, e.key.Board)
	}
	return nil
}

func neverUsedStatus(projectName, board, model string) api.ProjectSessionStatus {
	return api.ProjectSessionStatus{
		Project: projectName,
		Board:   board,
		Model:   model,
		Files:   []api.ProjectSessionFile{},
	}
}

// Status returns the board's session status. A never-used board reports live false, empty
// git fields and no context without cloning its workspace.
func (s *Service) Status(ctx context.Context, projectName, board string) (api.ProjectSessionStatus, error) {
	if _, err := s.lookup(ctx, projectName, board); err != nil {
		return api.ProjectSessionStatus{}, err
	}
	e := s.existingEntry(Key{Project: projectName, Board: board})
	if e == nil {
		return neverUsedStatus(projectName, board, s.defaultModel), nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkRemoved(); err != nil {
		return api.ProjectSessionStatus{}, err
	}
	return s.statusLocked(ctx, e)
}

// statusLocked composes the status from the workspace, lifecycle and live usage. It requires
// e.mu held.
func (s *Service) statusLocked(ctx context.Context, e *entry) (api.ProjectSessionStatus, error) {
	var st sessionws.Status
	if e.workspace != nil {
		var err error
		st, err = e.workspace.Status(ctx)
		if err != nil {
			return api.ProjectSessionStatus{}, err
		}
	}
	return s.statusFromLocked(e, st), nil
}

func (s *Service) freshStatusLocked(ctx context.Context, e *entry) api.ProjectSessionStatus {
	status, err := s.statusLocked(ctx, e)
	if err != nil {
		s.log.WarnContext(ctx, "session workspace status failed", "project", e.project, "board", e.key.Board, "err", err)
		return s.statusFromLocked(e, sessionws.Status{})
	}
	return status
}

func (s *Service) statusFromLocked(e *entry, st sessionws.Status) api.ProjectSessionStatus {
	status := api.ProjectSessionStatus{
		Project: e.project,
		Board:   e.key.Board,
		Model:   e.model,
		Branch:  st.Branch,
		Commit:  st.Commit,
		Ahead:   st.Ahead,
		Behind:  st.Behind,
		Files:   make([]api.ProjectSessionFile, 0, len(st.Files)),
	}
	for _, f := range st.Files {
		status.Files = append(status.Files, api.ProjectSessionFile{Path: f.Path, Xy: f.XY, RenamedFrom: f.RenamedFrom})
	}
	status.Dirty = len(st.Files)
	if e.live != nil {
		status.Live = true
		status.Busy = e.busy
		if !e.startedAt.IsZero() {
			status.StartedAt = formatTime(e.startedAt)
		}
		status.Context = e.contextLocked()
	}
	if !e.lastActivity.IsZero() {
		status.LastActivity = formatTime(e.lastActivity)
	}
	return status
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func (s *Service) publishStatusLocked(ctx context.Context, e *entry) {
	status := s.freshStatusLocked(ctx, e)
	s.publish(e.key, Update{Status: &status})
}

// Health lists live board sessions sorted by project then board, without message content.
func (s *Service) Health() []api.HealthSession {
	s.mu.Lock()
	entries := make([]*entry, 0, len(s.entries))
	for _, e := range s.entries {
		entries = append(entries, e)
	}
	s.mu.Unlock()
	out := []api.HealthSession{}
	for _, e := range entries {
		e.mu.Lock()
		if !e.removed && e.live != nil {
			out = append(out, api.HealthSession{
				Project:      e.project,
				Board:        e.key.Board,
				Model:        e.model,
				Busy:         e.busy,
				StartedAt:    e.startedAt,
				LastActivity: e.lastActivity,
			})
		}
		e.mu.Unlock()
	}
	slices.SortFunc(out, func(a, b api.HealthSession) int {
		if c := strings.Compare(a.Project, b.Project); c != 0 {
			return c
		}
		return strings.Compare(a.Board, b.Board)
	})
	return out
}

// Reconcile stops and forgets session entries whose projectID matches and whose board is no
// longer in boardIDs. Transcripts, Pi dirs, logs, events and workspaces stay on disk.
func (s *Service) Reconcile(ctx context.Context, projectID string, boardIDs []string) {
	s.mu.Lock()
	removed := make([]*entry, 0)
	keys := make([]Key, 0)
	for key, e := range s.entries {
		if e.projectID != projectID || slices.Contains(boardIDs, key.Board) {
			continue
		}
		delete(s.entries, key)
		removed = append(removed, e)
		keys = append(keys, key)
		for sub := range s.subs[key] {
			close(sub.ch)
		}
		delete(s.subs, key)
	}
	s.mu.Unlock()
	for _, e := range removed {
		e.mu.Lock()
		e.removed = true
		model := e.model
		if e.idleTimer != nil {
			e.idleTimer.Stop()
			e.idleTimer = nil
		}
		if live := e.live; live != nil {
			e.live = nil
			e.busy = false
			e.startedAt = time.Time{}
			model = live.resolvedModel
			live.sess.End()
			live.closeFiles()
		}
		s.log.InfoContext(ctx, "session ended", "project", e.project, "board", e.key.Board, "model", model)
		e.mu.Unlock()
	}
	// A Watch that resolved the entry before removal can add its subscriber while Reconcile
	// waits on entry.mu; remove and close those trailing subscribers as well.
	if len(keys) == 0 {
		return
	}
	s.mu.Lock()
	trailing := make([]*subscriber, 0)
	for _, key := range keys {
		for sub := range s.subs[key] {
			trailing = append(trailing, sub)
		}
		delete(s.subs, key)
	}
	s.mu.Unlock()
	for _, sub := range trailing {
		close(sub.ch)
	}
}

// EndAll ends every live session Pi, leaving transcripts, Pi session dirs and workspaces in
// place. Used by stop and terminate.
func (s *Service) EndAll() {
	s.mu.Lock()
	entries := make([]*entry, 0, len(s.entries))
	for _, e := range s.entries {
		entries = append(entries, e)
	}
	s.mu.Unlock()
	for _, e := range entries {
		e.mu.Lock()
		if live := e.live; live != nil {
			s.stopLiveLocked(e, live, true)
			live.sess.End()
		}
		e.mu.Unlock()
	}
}

// OS seams, overridden in tests to exercise error paths.
var (
	mkdirAll  = os.MkdirAll
	openFile  = os.OpenFile
	readFile  = os.ReadFile
	readDir   = os.ReadDir
	removeAll = os.RemoveAll
	statPath  = os.Stat
)

var (
	now       = time.Now
	afterFunc = func(d time.Duration, f func()) timer { return time.AfterFunc(d, f) }
)

type timer interface {
	Stop() bool
}

func (s *Service) sessionDir(key Key) string {
	return filepath.Join(s.runsDir, filepath.FromSlash(key.Project), "boards", key.Board, "session")
}

func (s *Service) transcriptPath(key Key) string {
	return filepath.Join(s.sessionDir(key), "session.transcript.jsonl")
}

// hasConversation reports whether the Pi session directory has any saved conversation.
func hasConversation(dir string) bool {
	entries, err := readDir(dir)
	return err == nil && len(entries) > 0
}

// appendPrompt returns the board's session prompt path, falling back to the shared session
// prompt, when the workspace has a regular file. It never falls back to another board's prompt.
func appendPrompt(workspaceDir, board string) string {
	for _, path := range []string{
		filepath.Join(workspaceDir, ".ai-harness", "prompts", "session", board+".md"),
		filepath.Join(workspaceDir, ".ai-harness", "prompts", "session.md"),
	} {
		info, err := statPath(path)
		if err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// sessionEnv is what Pi's environment adds for a board session: HARNESS_PROJECT and
// HARNESS_BOARD, which the harness CLI takes as its default --project and --board, and cliDir
// ahead of PATH when it is known.
func sessionEnv(project, board, cliDir string) []string {
	env := []string{"HARNESS_PROJECT=" + project, "HARNESS_BOARD=" + board}
	if cliDir != "" {
		env = append(env, "PATH="+cliDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	return env
}

// clearTranscript empties the board transcript file, creating parent directories and the file
// when absent.
func (s *Service) clearTranscript(key Key) error {
	dir := s.sessionDir(key)
	if err := mkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := openFile(s.transcriptPath(key), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}
