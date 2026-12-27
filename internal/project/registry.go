// Package project is the project registry: the domain resource that owns project rows in the
// store and the `repos/<owner>/<repo>/` definition clones.
package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

var (
	// ErrNotHarnessProject: the repo has no .ai-harness/harness.yaml on main.
	ErrNotHarnessProject = errors.New("not an ai-harness project")
	// ErrGit: cloning or pulling the repo failed.
	ErrGit = errors.New("git failed")
	// ErrInvalidConfig: .ai-harness/harness.yaml is present but invalid.
	ErrInvalidConfig = errors.New("invalid harness.yaml")
	// ErrUnknownProject: no registered project has that name.
	ErrUnknownProject = errors.New("unknown project")
	// ErrUnknownBoard: no served project serves that board.
	ErrUnknownBoard = errors.New("unknown board")
	// ErrAmbiguousBoard: more than one served project has a board with that id.
	ErrAmbiguousBoard = errors.New("ambiguous board")
)

const (
	StateServing = "serving"
	StateError   = "error"
)

// MirrorStatus is the outcome of the last pull or clone of a project's definition clone.
// Zero value means this process has not pulled the clone yet.
type MirrorStatus struct {
	At    time.Time // zero => unknown
	Error string    // empty => the last pull succeeded
}

// ProjectInspect is the read-only preflight result for a GitHub repository: whether it is
// registered, whether its remote has main, and whether its harness.yaml is valid, missing or
// invalid. Project is populated only when Registered.
type ProjectInspect struct {
	URL        string
	Name       string
	Registered bool
	Main       bool
	Harness    string
	Errors     []string
	Project    *Project
}

// Project is a registered project as seen by clients.
type Project struct {
	ID       string
	Name     string
	URL      string
	Position int
	Boards   []string
	State    string
	Error    string
	Mirror   MirrorStatus
}

// BoardLifecycle records board first-seen and disappearance for the registry's served boards.
type BoardLifecycle interface {
	Seed(context.Context, []boardstate.Key) error
	Sync(context.Context, string, []string) error
}

// Registry registers projects and keeps their definition clones current.
type Registry struct {
	mu sync.Mutex
	// pulls serializes git work per project, so two Refresh calls never pull the same clone at
	// once, without holding r.mu (which every read of the caches takes).
	pulls     map[string]*sync.Mutex
	store     *store.Store
	git       gitclient.Git
	reposDir  string
	remoteFor func(githubrepo.Repo) string
	newID     func() string
	now       func() time.Time
	errs      map[string]string
	mirrors   map[string]MirrorStatus
	boards    map[string][]board.Loaded
	templates map[string]map[string]template.Loaded
	log       *slog.Logger
	notify    func(projectID string)
	// defined reports whether a board's model name is defined; nil skips the check.
	defined func(name string) bool
	// lifecycle persists per-board freeze state; nil skips persistence.
	lifecycle BoardLifecycle
}

// Definitions is what a card on one board needs from its project's definitions.
type Definitions struct {
	Project   Project
	Board     board.Loaded
	Templates map[string]template.Loaded
	// Remote is the git remote a workspace of the project clones.
	Remote string
}

// ProjectBoards is a project and the boards it serves, in priority order.
type ProjectBoards struct {
	Project Project
	Boards  []board.Loaded
}

// New builds a registry. remoteFor maps a repo to the git remote to clone; nil means its
// canonical GitHub URL. Tests use it to point at local bare repos.
func New(st *store.Store, git gitclient.Git, reposDir string, remoteFor func(githubrepo.Repo) string, log *slog.Logger) *Registry {
	if remoteFor == nil {
		remoteFor = githubrepo.Repo.URL
	}
	return &Registry{
		store:     st,
		git:       git,
		reposDir:  reposDir,
		remoteFor: remoteFor,
		newID:     uuid.NewString,
		now:       time.Now,
		pulls:     map[string]*sync.Mutex{},
		errs:      map[string]string{},
		mirrors:   map[string]MirrorStatus{},
		boards:    map[string][]board.Loaded{},
		templates: map[string]map[string]template.Loaded{},
		log:       log,
		notify:    func(string) {},
	}
}

// mkdirTemp and removeAll are host seams around the temporary clone Inspect reads config from.
var (
	mkdirTemp = os.MkdirTemp
	removeAll = os.RemoveAll
)

// Inspect reports a repository's registration, main branch and harness config without writing
// the store, a mirror or a cache. It reads an existing definition clone when one is present,
// otherwise clones main into a temporary directory that is removed on every return.
func (r *Registry) Inspect(ctx context.Context, rawURL string) (ProjectInspect, error) {
	repo, err := githubrepo.Parse(rawURL)
	if err != nil {
		return ProjectInspect{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, found, err := r.find(ctx, repo.Name())
	if err != nil {
		return ProjectInspect{}, err
	}
	out := ProjectInspect{URL: repo.URL(), Name: repo.Name(), Registered: found, Errors: []string{}}
	main, err := r.git.RemoteMain(ctx, r.remoteFor(repo))
	if err != nil {
		return ProjectInspect{}, fmt.Errorf("%w: %s: %s", ErrGit, repo.Name(), redactErr(err))
	}
	out.Main = main
	dir := r.dir(repo)
	_, cloneErr := os.Stat(filepath.Join(dir, ".git"))
	haveClone := cloneErr == nil
	if !haveClone && !main {
		out.Harness = "missing"
	} else {
		if !haveClone {
			tmp, err := mkdirTemp("", "harness-inspect-*")
			if err != nil {
				return ProjectInspect{}, fmt.Errorf("%w: %s: %s", ErrGit, repo.Name(), redactErr(err))
			}
			defer removeAll(tmp)
			if _, err := r.git.Clone(ctx, r.remoteFor(repo), tmp); err != nil {
				return ProjectInspect{}, fmt.Errorf("%w: %s: %s", ErrGit, repo.Name(), redactErr(err))
			}
			dir = tmp
		}
		harness, errs, err := readInspectHarness(dir)
		if err != nil {
			return ProjectInspect{}, fmt.Errorf("%w: %s: %s", ErrGit, repo.Name(), redactErr(err))
		}
		out.Harness, out.Errors = harness, errs
	}
	if found {
		p.Boards = r.boardIDs(p.ID)
		p.Mirror = r.mirrors[p.ID]
		if msg, ok := r.errs[p.ID]; ok {
			p.State = StateError
			p.Error = msg
		}
		out.Project = &p
	}
	return out, nil
}

// readInspectHarness reports whether dir has a harness config and whether it loads.
func readInspectHarness(dir string) (string, []string, error) {
	path := filepath.Join(dir, ".ai-harness", "harness.yaml")
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return "missing", []string{}, nil
		}
		return "", nil, err
	}
	if _, _, err := board.LoadProject(dir); err != nil {
		return "invalid", []string{err.Error()}, nil
	}
	return "valid", []string{}, nil
}

// Register registers one project from a GitHub URL. created reports whether it is new.
func (r *Registry) Register(ctx context.Context, rawURL string) (p Project, created bool, err error) {
	repo, err := githubrepo.Parse(rawURL)
	if err != nil {
		r.log.WarnContext(ctx, "registration refused", "url", githubrepo.Redact(rawURL), "err", err)
		return Project{}, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, created, err = r.register(ctx, repo)
	if err != nil {
		r.log.WarnContext(ctx, "registration refused", "project", repo.Name(), "url", repo.URL(), "err", err)
		return p, created, err
	}
	r.notify(p.ID)
	return p, created, nil
}

// SetNotifier registers fn to be told which project was registered or refreshed through
// Register, so its boards are worked at once.
func (r *Registry) SetNotifier(fn func(projectID string)) { r.notify = fn }

// SetModels sets how boards' escalation model names are checked when boards are loaded; a
// name it does not define is logged.
func (r *Registry) SetModels(defined func(name string) bool) { r.defined = defined }

// SetBoardLifecycle sets the board-state lifecycle called when boards are loaded and seeded at
// startup; nil skips persistence.
func (r *Registry) SetBoardLifecycle(lifecycle BoardLifecycle) { r.lifecycle = lifecycle }

// Start registers urls in order, serves them first in that order, and refreshes every other
// registered project. Refresh failures are recorded per project, not returned.
func (r *Registry) Start(ctx context.Context, urls []string) error {
	var repos []githubrepo.Repo
	for _, u := range urls {
		repo, err := githubrepo.Parse(u)
		if err != nil {
			return err
		}
		repos = append(repos, repo)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	listed := map[string]bool{}
	var order []string
	for _, repo := range repos {
		if listed[repo.Name()] {
			continue
		}
		p, _, err := r.register(ctx, repo)
		if err != nil {
			return err
		}
		listed[repo.Name()] = true
		order = append(order, p.ID)
	}

	all, err := r.rows(ctx)
	if err != nil {
		return err
	}
	for _, p := range all {
		if listed[p.Name] {
			continue
		}
		r.refresh(ctx, p)
		order = append(order, p.ID)
	}
	if err := r.setOrder(ctx, order); err != nil {
		return err
	}
	if r.lifecycle != nil {
		var keys []boardstate.Key
		for _, id := range order {
			for _, b := range r.boards[id] {
				keys = append(keys, boardstate.Key{ProjectID: id, Board: b.Ref.ID})
			}
		}
		if err := r.lifecycle.Seed(ctx, keys); err != nil {
			return err
		}
	}
	return nil
}

// Refresh pulls the named project's definition clone and reloads its boards and templates as
// Start does, then tells the notifier. It returns the clone's directory and the pull's error.
// A pull failure is reported to the caller only: it does not mark the project in error.
func (r *Registry) Refresh(ctx context.Context, projectName string) (string, error) {
	r.mu.Lock()
	p, found, err := r.find(ctx, projectName)
	r.mu.Unlock()
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("%w: %s is not registered", ErrUnknownProject, projectName)
	}
	_, pullErr := r.pullAndReload(ctx, p)
	r.notify(p.ID)
	repo, _ := githubrepo.Parse(p.URL)
	return r.dir(repo), pullErr
}

// Pull refreshes the project's definition clone by id and returns its boards in priority
// order as reloaded. A pull failure is returned to the caller only: the project stays
// serving. It does not notify, so a coordinator-driven pull cannot wake the loop it runs in.
func (r *Registry) Pull(ctx context.Context, projectID string) ([]board.Loaded, error) {
	r.mu.Lock()
	p, found, err := r.findByID(ctx, projectID)
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%w: %s is not registered", ErrUnknownProject, projectID)
	}
	return r.pullAndReload(ctx, p)
}

// pullAndReload holds the project's pull lock for the clone and pull, then reloads its boards
// and templates under r.mu as Refresh does, returning the reloaded boards and the pull's error.
func (r *Registry) pullAndReload(ctx context.Context, p Project) ([]board.Loaded, error) {
	repo, _ := githubrepo.Parse(p.URL)
	pull := r.pullLock(p.ID)
	pull.Lock()
	pullErr := r.ensureClone(ctx, repo)
	pull.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reload(ctx, p, repo, pullErr, false)
	return r.boards[p.ID], pullErr
}

// pullLock returns the mutex that serializes git work for the project with id. It takes r.mu
// and must never be called with r.mu held.
func (r *Registry) pullLock(id string) *sync.Mutex {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pulls[id] == nil {
		r.pulls[id] = &sync.Mutex{}
	}
	return r.pulls[id]
}

// refresh pulls a registered project's clone, reloads its definitions and records whether it
// is in error. It assumes r.mu is held. It returns the clone's directory and the pull's error.
func (r *Registry) refresh(ctx context.Context, p Project) (string, error) {
	repo, _ := githubrepo.Parse(p.URL)
	pullErr := r.ensureClone(ctx, repo)
	return r.reload(ctx, p, repo, pullErr, true), pullErr
}

// reload loads the project's boards and templates into the caches and records cfgErr/pullErr
// per recordPull: a land-time reload reports a pull failure to the land run only, while an
// invalid config is always recorded. It assumes r.mu is held. It returns the clone's directory.
func (r *Registry) reload(ctx context.Context, p Project, repo githubrepo.Repo, pullErr error, recordPull bool) string {
	if pullErr != nil {
		r.log.WarnContext(ctx, "pull failed", "project", p.Name, "project_id", p.ID, "err", redactErr(pullErr))
	}
	loaded, cfgErr := loadBoards(r.dir(repo))
	if cfgErr != nil {
		r.log.WarnContext(ctx, "project config invalid", "project", p.Name, "project_id", p.ID, "err", cfgErr)
	}
	r.cacheBoards(ctx, p, loaded)
	r.cacheTemplates(ctx, p, template.LoadDir(r.dir(repo)))
	// The mirror status is recorded on both forks, deliberately outside the switch below:
	// a land-time pull failure must stay visible on /health without driving r.errs, which
	// would mark the project state: error and undo the recordPull=false rule.
	r.mirrors[p.ID] = MirrorStatus{At: r.now().UTC(), Error: redactErr(pullErr)}
	switch {
	case cfgErr != nil:
		r.errs[p.ID] = cfgErr.Error()
	case !recordPull:
	case pullErr != nil:
		r.errs[p.ID] = pullErr.Error()
	default:
		delete(r.errs, p.ID)
	}
	return r.dir(repo)
}

// redactErr renders err with credentials stripped from every whitespace-separated token that
// looks like a URL or contains an @. Git errors echo remote URLs from combined output.
func redactErr(err error) string {
	if err == nil {
		return ""
	}
	return githubrepo.RedactText(err.Error())
}

// Boards returns registered projects in serving order, each with its boards in priority order
// as last loaded from its definition clone.
func (r *Registry) Boards(ctx context.Context) ([]ProjectBoards, error) {
	ps, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ProjectBoards, 0, len(ps))
	for _, p := range ps {
		out = append(out, ProjectBoards{Project: p, Boards: r.boards[p.ID]})
	}
	return out, nil
}

// CheckLand loads dir's `.ai-harness/` with the loaders the registry serves from and returns the
// first problem it would refuse to serve: a harness.yaml error as-is, an invalid board as
// `boards/<id>.board.yaml: <errors>`, or an invalid template as `templates/<id>.md: <errors>`.
func (r *Registry) CheckLand(_ context.Context, dir string) error {
	_, loaded, err := board.LoadProject(dir)
	if err != nil {
		return err
	}
	for _, l := range loaded {
		if !l.Valid() {
			return fmt.Errorf("boards/%s.board.yaml: %s", l.Ref.ID, strings.Join(l.Errors, "; "))
		}
	}
	templates := template.LoadDir(dir)
	ids := make([]string, 0, len(templates))
	for id := range templates {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if l := templates[id]; !l.Valid() {
			return fmt.Errorf("templates/%s.md: %s", id, strings.Join(l.Errors, "; "))
		}
	}
	return nil
}

// loadBoards reads a definition clone's harness.yaml and boards. A bad board is reported on its
// board.Loaded; the error is for a missing or invalid harness.yaml.
func loadBoards(dir string) ([]board.Loaded, error) {
	_, loaded, err := board.LoadProject(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	return loaded, nil
}

// checkModels logs each escalation model of a loaded board that server.yaml does not define;
// an attempt on it is stuck when it runs.
func (r *Registry) checkModels(ctx context.Context, p Project, l board.Loaded) {
	if r.defined == nil {
		return
	}
	for _, c := range l.Board.Columns {
		if c.Action == nil || c.Action.Type != board.Agent {
			continue
		}
		for _, e := range c.Action.Escalation {
			if !r.defined(e.Model) {
				r.log.WarnContext(ctx, "board model undefined", "project", p.Name, "board", l.Ref.ID, "column", c.ID, "model", e.Model)
			}
		}
	}
}

func (r *Registry) cacheBoards(ctx context.Context, p Project, loaded []board.Loaded) {
	r.boards[p.ID] = loaded
	for _, l := range loaded {
		if l.Valid() {
			r.log.InfoContext(ctx, "board loaded", "project", p.Name, "board", l.Ref.ID, "columns", len(l.Board.Columns))
			r.checkModels(ctx, p, l)
		} else {
			r.log.WarnContext(ctx, "board invalid", "project", p.Name, "board", l.Ref.ID, "errors", l.Errors)
		}
	}
	if r.lifecycle != nil {
		if err := r.lifecycle.Sync(ctx, p.ID, r.boardIDs(p.ID)); err != nil {
			r.log.WarnContext(ctx, "board state sync failed", "project", p.Name, "project_id", p.ID, "err", redactErr(err))
		}
	}
}

func (r *Registry) cacheTemplates(ctx context.Context, p Project, loaded map[string]template.Loaded) {
	r.templates[p.ID] = loaded
	for id, l := range loaded {
		if l.Valid() {
			r.log.InfoContext(ctx, "template loaded", "project", p.Name, "template", id)
		} else {
			r.log.WarnContext(ctx, "template invalid", "project", p.Name, "template", id, "errors", l.Errors)
		}
	}
}

// Definitions finds the board a new card is for. projectName may be empty, in which case the
// board id must be served by exactly one project.
func (r *Registry) Definitions(ctx context.Context, projectName, boardID string) (Definitions, error) {
	ps, err := r.List(ctx)
	if err != nil {
		return Definitions{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	known := projectName == ""
	var found []Definitions
	var names []string
	for _, p := range ps {
		if projectName != "" && p.Name != projectName {
			continue
		}
		known = true
		for _, l := range r.boards[p.ID] {
			if l.Ref.ID == boardID {
				found = append(found, Definitions{Project: p, Board: l, Templates: r.templates[p.ID], Remote: r.remote(p)})
				names = append(names, p.Name)
			}
		}
	}
	switch {
	case !known:
		return Definitions{}, fmt.Errorf("%w: %s is not registered", ErrUnknownProject, projectName)
	case len(found) == 0:
		return Definitions{}, fmt.Errorf("%w: no served project has board %q", ErrUnknownBoard, boardID)
	case len(found) > 1:
		return Definitions{}, fmt.Errorf("%w: board %q is served by %s; name the project", ErrAmbiguousBoard, boardID, strings.Join(names, ", "))
	}
	return found[0], nil
}

// Lookup finds a board of a registered project by the project's id.
func (r *Registry) Lookup(ctx context.Context, projectID, boardID string) (Definitions, error) {
	ps, err := r.List(ctx)
	if err != nil {
		return Definitions{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range ps {
		if p.ID != projectID {
			continue
		}
		for _, l := range r.boards[p.ID] {
			if l.Ref.ID == boardID {
				return Definitions{Project: p, Board: l, Templates: r.templates[p.ID], Remote: r.remote(p)}, nil
			}
		}
	}
	return Definitions{}, fmt.Errorf("%w: board %q is no longer served", ErrUnknownBoard, boardID)
}

func (r *Registry) boardIDs(id string) []string {
	ids := []string{}
	for _, l := range r.boards[id] {
		ids = append(ids, l.Ref.ID)
	}
	return ids
}

// ByName returns one registered project as List would report it. A name that is not
// registered is ErrUnknownProject.
func (r *Registry) ByName(ctx context.Context, name string) (Project, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, found, err := r.find(ctx, name)
	if err != nil {
		return Project{}, err
	}
	if !found {
		return Project{}, fmt.Errorf("%w: %s is not registered", ErrUnknownProject, name)
	}
	p.Boards = r.boardIDs(p.ID)
	p.Mirror = r.mirrors[p.ID]
	if msg, ok := r.errs[p.ID]; ok {
		p.State = StateError
		p.Error = msg
	}
	return p, nil
}

// Served returns the spec for a project that is currently serving. It implements
// sessionws.Projects: an unknown or non-serving project reports ok false.
func (r *Registry) Served(ctx context.Context, name string) (sessionws.Spec, bool, error) {
	p, err := r.ByName(ctx, name)
	if errors.Is(err, ErrUnknownProject) {
		return sessionws.Spec{}, false, nil
	}
	if err != nil {
		return sessionws.Spec{}, false, err
	}
	if p.State != StateServing {
		return sessionws.Spec{}, false, nil
	}
	repo, _ := githubrepo.Parse(p.URL)
	return sessionws.Spec{Name: p.Name, Remote: r.remoteFor(repo)}, true, nil
}

// List returns registered projects in serving order.
func (r *Registry) List(ctx context.Context) ([]Project, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ps, err := r.rows(ctx)
	if err != nil {
		return nil, err
	}
	for i := range ps {
		ps[i].Boards = r.boardIDs(ps[i].ID)
		ps[i].Mirror = r.mirrors[ps[i].ID]
		if msg, ok := r.errs[ps[i].ID]; ok {
			ps[i].State = StateError
			ps[i].Error = msg
		}
	}
	return ps, nil
}

func (r *Registry) register(ctx context.Context, repo githubrepo.Repo) (Project, bool, error) {
	if err := r.ensureClone(ctx, repo); err != nil {
		return Project{}, false, err
	}
	dir := r.dir(repo)
	if _, err := os.Stat(filepath.Join(dir, ".ai-harness", "harness.yaml")); err != nil {
		return Project{}, false, fmt.Errorf("%w: %s has no .ai-harness/harness.yaml on main", ErrNotHarnessProject, repo.Name())
	}
	loaded, err := loadBoards(dir)
	if err != nil {
		return Project{}, false, err
	}

	p, found, err := r.find(ctx, repo.Name())
	if err != nil {
		return Project{}, false, err
	}
	created := !found
	if created {
		p = Project{ID: r.newID(), Name: repo.Name(), URL: repo.URL(), State: StateServing}
		if _, err := r.store.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
			return tx.QueryRowContext(ctx,
				`INSERT INTO projects (id, name, url, position, state, created_at)
				 VALUES (?, ?, ?, (SELECT COALESCE(MAX(position) + 1, 0) FROM projects), ?, ?)
				 RETURNING position`,
				p.ID, p.Name, p.URL, p.State, r.now().UTC().Format(time.RFC3339)).Scan(&p.Position)
		}); err != nil {
			return Project{}, false, err
		}
	}
	delete(r.errs, p.ID)
	r.mirrors[p.ID] = MirrorStatus{At: r.now().UTC()}
	r.cacheBoards(ctx, p, loaded)
	r.cacheTemplates(ctx, p, template.LoadDir(dir))
	p.Boards = r.boardIDs(p.ID)
	r.log.InfoContext(ctx, "project registered", "project", p.Name, "project_id", p.ID, "created", created)
	return p, created, nil
}

func (r *Registry) ensureClone(ctx context.Context, repo githubrepo.Repo) error {
	dir := r.dir(repo)
	start := r.now()
	if _, statErr := os.Stat(filepath.Join(dir, ".git")); statErr == nil {
		from, to, err := r.git.Pull(ctx, dir)
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrGit, repo.Name(), err)
		}
		r.log.InfoContext(ctx, "pull", "project", repo.Name(), "dir", dir, "from", from, "to", to,
			"up_to_date", from == to, "duration_ms", r.now().Sub(start).Milliseconds())
		return nil
	}
	commit, err := r.git.Clone(ctx, r.remoteFor(repo), dir)
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrGit, repo.Name(), err)
	}
	r.log.InfoContext(ctx, "clone", "project", repo.Name(), "url", repo.URL(), "dir", dir, "commit", commit,
		"duration_ms", r.now().Sub(start).Milliseconds())
	return nil
}

// remote is where a project is cloned from; its stored URL is always a parsable GitHub URL.
func (r *Registry) remote(p Project) string {
	repo, _ := githubrepo.Parse(p.URL)
	return r.remoteFor(repo)
}

func (r *Registry) dir(repo githubrepo.Repo) string {
	return filepath.Join(r.reposDir, repo.Owner, repo.Repo)
}

func (r *Registry) find(ctx context.Context, name string) (Project, bool, error) {
	var p Project
	err := r.store.DB().QueryRowContext(ctx,
		`SELECT id, name, url, position, state FROM projects WHERE name = ?`, name).
		Scan(&p.ID, &p.Name, &p.URL, &p.Position, &p.State)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, false, nil
	}
	if err != nil {
		return Project{}, false, err
	}
	return p, true, nil
}

func (r *Registry) findByID(ctx context.Context, id string) (Project, bool, error) {
	var p Project
	err := r.store.DB().QueryRowContext(ctx,
		`SELECT id, name, url, position, state FROM projects WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.URL, &p.Position, &p.State)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, false, nil
	}
	if err != nil {
		return Project{}, false, err
	}
	return p, true, nil
}

func (r *Registry) rows(ctx context.Context) ([]Project, error) {
	rows, err := r.store.DB().QueryContext(ctx,
		`SELECT id, name, url, position, state FROM projects ORDER BY position, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.URL, &p.Position, &p.State); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Registry) setOrder(ctx context.Context, ids []string) error {
	_, err := r.store.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE projects SET position = ? WHERE id = ?`, i, id); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}
