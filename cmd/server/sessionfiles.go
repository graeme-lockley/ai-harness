package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/sessionfiles"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
)

// sessionProjectSource is the part of project.Registry the session workspace adapter needs.
type sessionProjectSource interface {
	List(ctx context.Context) ([]project.Project, error)
}

// sessionProjects adapts the served project registry to sessionws.Projects.
type sessionProjects struct {
	reg       sessionProjectSource
	remoteFor func(githubrepo.Repo) string
}

func newSessionProjects(reg sessionProjectSource, remoteFor func(githubrepo.Repo) string) sessionProjects {
	if remoteFor == nil {
		remoteFor = githubrepo.Repo.URL
	}
	return sessionProjects{reg: reg, remoteFor: remoteFor}
}

func (p sessionProjects) Served(ctx context.Context, name string) (sessionws.Spec, bool, error) {
	projects, err := p.reg.List(ctx)
	if err != nil {
		return sessionws.Spec{}, false, err
	}
	for _, proj := range projects {
		if proj.Name != name {
			continue
		}
		repo, err := githubrepo.Parse(proj.URL)
		if err != nil {
			return sessionws.Spec{}, false, err
		}
		return sessionws.Spec{Name: proj.Name, Remote: p.remoteFor(repo)}, true, nil
	}
	return sessionws.Spec{}, false, nil
}

// sessionWorkspaces adapts the landed session workspace to sessionfiles.Workspaces.
type sessionWorkspaces struct {
	sessions *sessionws.Manager
}

func newSessionWorkspaces(sessions *sessionws.Manager) sessionWorkspaces {
	return sessionWorkspaces{sessions: sessions}
}

func (w sessionWorkspaces) session(ctx context.Context, project, board string) (*sessionws.Session, error) {
	var s *sessionws.Session
	var err error
	if board == "" {
		s, err = w.sessions.Ensure(ctx, project)
	} else {
		s, err = w.sessions.EnsureBoard(ctx, project, board)
	}
	if err != nil {
		return nil, sessionfileError(err)
	}
	return s, nil
}

func (w sessionWorkspaces) Resolve(project, board, rel string) (string, error) {
	s, err := w.session(context.Background(), project, board)
	if err != nil {
		return "", err
	}
	path, err := s.Resolve(rel)
	if err != nil {
		return "", sessionfileForbidden(err)
	}
	return path, nil
}

func (w sessionWorkspaces) Path(project, board, rel string) (string, error) {
	s, err := w.session(context.Background(), project, board)
	if err != nil {
		return "", err
	}
	if rel == "" {
		rel = "."
	}
	clean := filepath.Clean(rel)
	_, fullErr := s.Resolve(rel)
	parent, parentErr := s.Resolve(filepath.Dir(clean))
	if err := errors.Join(fullErr, parentErr); err != nil {
		return "", sessionfileForbidden(err)
	}
	return filepath.Join(parent, filepath.Base(clean)), nil
}

func (w sessionWorkspaces) Status(ctx context.Context, project, board string) (sessionfiles.Status, error) {
	s, err := w.session(ctx, project, board)
	if err != nil {
		return sessionfiles.Status{}, err
	}
	st, err := s.Status(ctx)
	if err != nil {
		return sessionfiles.Status{}, err
	}
	entries := make([]sessionfiles.StatusEntry, 0, len(st.Files))
	for _, f := range st.Files {
		entries = append(entries, sessionfiles.StatusEntry{
			Path:        f.Path,
			Codes:       f.XY,
			RenamedFrom: f.RenamedFrom,
		})
	}
	return sessionfiles.Status{Entries: entries}, nil
}

func sessionfileError(err error) error {
	switch {
	case errors.Is(err, sessionws.ErrNotServed):
		return fmt.Errorf("%w: %v", sessionfiles.ErrUnknownProject, err)
	case errors.Is(err, sessionws.ErrInvalidBoard):
		return fmt.Errorf("%w: %v", sessionfiles.ErrForbidden, err)
	default:
		return err
	}
}

func sessionfileForbidden(err error) error {
	return fmt.Errorf("%w: %v", sessionfiles.ErrForbidden, err)
}

// legacySessionFiles adapts the board-keyed file service to the current project-keyed
// httpserver.SessionFiles wire, which operates on the legacy empty-board session workspace
// until the board-aware HTTP API card changes it.
type legacySessionFiles struct {
	svc *sessionfiles.Service
}

func newLegacySessionFiles(svc *sessionfiles.Service) legacySessionFiles {
	return legacySessionFiles{svc: svc}
}

func (l legacySessionFiles) Tree(ctx context.Context, project, path string) ([]sessionfiles.TreeEntry, error) {
	return l.svc.Tree(ctx, project, "", path)
}

func (l legacySessionFiles) Read(ctx context.Context, project, path string) (sessionfiles.File, error) {
	return l.svc.Read(ctx, project, "", path)
}

func (l legacySessionFiles) Open(ctx context.Context, project, path string) (sessionfiles.Opened, error) {
	return l.svc.Open(ctx, project, "", path)
}

func (l legacySessionFiles) Write(ctx context.Context, project, path, content, baseVersion string) (string, error) {
	return l.svc.Write(ctx, project, "", path, content, baseVersion)
}

func (l legacySessionFiles) Status(ctx context.Context, project string) (sessionfiles.Status, error) {
	return l.svc.Status(ctx, project, "")
}

func (l legacySessionFiles) Diff(ctx context.Context, project, path string) (sessionfiles.Diff, error) {
	return l.svc.Diff(ctx, project, "", path)
}
