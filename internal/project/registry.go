// Package project is the project registry: the domain resource that owns project rows in the
// store and the `repos/<owner>/<repo>/` definition clones.
package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

var (
	// ErrNotHarnessProject: the repo has no .ai-harness/harness.yaml on main.
	ErrNotHarnessProject = errors.New("not an ai-harness project")
	// ErrGit: cloning or pulling the repo failed.
	ErrGit = errors.New("git failed")
)

const (
	StateServing = "serving"
	StateError   = "error"
)

// Project is a registered project as seen by clients.
type Project struct {
	ID       string
	Name     string
	URL      string
	Position int
	Boards   []string
	State    string
	Error    string
}

// Registry registers projects and keeps their definition clones current.
type Registry struct {
	mu        sync.Mutex
	store     *store.Store
	git       gitclient.Git
	reposDir  string
	remoteFor func(githubrepo.Repo) string
	newID     func() string
	now       func() time.Time
	errs      map[string]string
}

// New builds a registry. remoteFor maps a repo to the git remote to clone; nil means its
// canonical GitHub URL. Tests use it to point at local bare repos.
func New(st *store.Store, git gitclient.Git, reposDir string, remoteFor func(githubrepo.Repo) string) *Registry {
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
		errs:      map[string]string{},
	}
}

// Register registers one project from a GitHub URL. created reports whether it is new.
func (r *Registry) Register(ctx context.Context, rawURL string) (p Project, created bool, err error) {
	repo, err := githubrepo.Parse(rawURL)
	if err != nil {
		return Project{}, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.register(ctx, repo)
}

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
		repo, _ := githubrepo.Parse(p.URL)
		if err := r.ensureClone(ctx, repo); err != nil {
			r.errs[p.ID] = err.Error()
		} else {
			delete(r.errs, p.ID)
		}
		order = append(order, p.ID)
	}
	return r.setOrder(ctx, order)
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
		repo, _ := githubrepo.Parse(ps[i].URL)
		ps[i].Boards = listBoards(r.dir(repo))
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

	p, found, err := r.find(ctx, repo.Name())
	if err != nil {
		return Project{}, false, err
	}
	created := !found
	if created {
		p = Project{ID: r.newID(), Name: repo.Name(), URL: repo.URL(), State: StateServing}
		if _, err := r.store.Mutate(ctx, func(tx *sql.Tx) error {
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
	p.Boards = listBoards(dir)
	return p, created, nil
}

func (r *Registry) ensureClone(ctx context.Context, repo githubrepo.Repo) error {
	dir := r.dir(repo)
	var err error
	if _, statErr := os.Stat(filepath.Join(dir, ".git")); statErr == nil {
		err = r.git.Pull(ctx, dir)
	} else {
		err = r.git.Clone(ctx, r.remoteFor(repo), dir)
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrGit, repo.Name(), err)
	}
	return nil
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
	_, err := r.store.Mutate(ctx, func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE projects SET position = ? WHERE id = ?`, i, id); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

func listBoards(dir string) []string {
	matches, _ := filepath.Glob(filepath.Join(dir, ".ai-harness", "boards", "*.board.yaml"))
	boards := []string{}
	for _, m := range matches {
		boards = append(boards, filepath.Base(m))
	}
	sort.Strings(boards)
	return boards
}
