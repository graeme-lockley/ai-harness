package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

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

func (p sessionProjects) find(ctx context.Context, name string) (project.Project, bool, error) {
	projects, err := p.reg.List(ctx)
	if err != nil {
		return project.Project{}, false, err
	}
	for _, proj := range projects {
		if proj.Name == name {
			return proj, true, nil
		}
	}
	return project.Project{}, false, nil
}

func (p sessionProjects) Served(ctx context.Context, name string) (sessionws.Spec, bool, error) {
	proj, ok, err := p.find(ctx, name)
	if err != nil || !ok {
		return sessionws.Spec{}, ok, err
	}
	repo, err := githubrepo.Parse(proj.URL)
	if err != nil {
		return sessionws.Spec{}, false, err
	}
	return sessionws.Spec{Name: proj.Name, Remote: p.remoteFor(repo)}, true, nil
}

// Boards reports the loaded board ids of one served project. It is the membership lookup the
// session-files adapter uses before creating a board workspace.
func (p sessionProjects) Boards(ctx context.Context, name string) ([]string, bool, error) {
	proj, ok, err := p.find(ctx, name)
	if err != nil || !ok {
		return nil, ok, err
	}
	return slices.Clone(proj.Boards), true, nil
}

// sessionBoardSource is the part of sessionProjects the session-files adapter needs to reject
// unknown boards before touching a workspace.
type sessionBoardSource interface {
	Boards(ctx context.Context, name string) ([]string, bool, error)
}

// sessionWorkspaces adapts the landed session workspace to sessionfiles.Workspaces.
type sessionWorkspaces struct {
	sessions *sessionws.Manager
	boards   sessionBoardSource
}

func newSessionWorkspaces(sessions *sessionws.Manager, boards sessionBoardSource) sessionWorkspaces {
	return sessionWorkspaces{sessions: sessions, boards: boards}
}

// validBoard mirrors sessionws's one-path-component board rule, so an invalid board is refused
// as forbidden before membership lookup or workspace creation.
func validBoard(board string) bool {
	if board == "" || board == "." || board == ".." {
		return false
	}
	return !strings.ContainsAny(board, "/\\\x00")
}

func (w sessionWorkspaces) session(ctx context.Context, project, board string) (*sessionws.Session, error) {
	if board == "" {
		s, err := w.sessions.Ensure(ctx, project)
		if err != nil {
			return nil, sessionfileError(err)
		}
		return s, nil
	}
	if !validBoard(board) {
		return nil, sessionfileError(fmt.Errorf("%w: %q", sessionws.ErrInvalidBoard, board))
	}
	boards, served, err := w.boards.Boards(ctx, project)
	if err != nil {
		return nil, err
	}
	if !served {
		return nil, fmt.Errorf("%w: project %s is not served", sessionfiles.ErrUnknownProject, project)
	}
	if !slices.Contains(boards, board) {
		return nil, fmt.Errorf("%w: board %s is not served", sessionfiles.ErrUnknownBoard, board)
	}
	s, err := w.sessions.EnsureBoard(ctx, project, board)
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
