// Package httpserver serves the sync HTTP API.
package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// ProjectRegistrar registers projects. Nil when the store is unavailable.
type ProjectRegistrar interface {
	Register(ctx context.Context, rawURL string) (project.Project, bool, error)
}

// BoardLister lists served boards per project. Nil when the store is unavailable.
type BoardLister interface {
	Boards(ctx context.Context) ([]project.ProjectBoards, error)
}

// Server is the HTTP surface for the harness process.
type Server struct {
	Snapshot *runtime.Snapshot
	projects ProjectRegistrar
	boards   BoardLister
	mux      *http.ServeMux
	log      *slog.Logger
}

// New builds a server. projects and boards are nil when the store did not open.
func New(snap *runtime.Snapshot, projects ProjectRegistrar, boards BoardLister, log *slog.Logger) *Server {
	s := &Server{Snapshot: snap, projects: projects, boards: boards, mux: http.NewServeMux(), log: log}
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /projects", s.handleAddProject)
	s.mux.HandleFunc("GET /boards", s.handleBoards)
	return s
}

// Handler returns the root HTTP handler. Every request is logged: reads at DEBUG,
// anything else at INFO.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		s.mux.ServeHTTP(sw, r)
		level := slog.LevelInfo
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			level = slog.LevelDebug
		}
		s.log.Log(r.Context(), level, "request", "method", r.Method, "path", r.URL.Path,
			"status", sw.status, "duration_ms", time.Since(start).Milliseconds())
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	h := s.Snapshot.Health(r.Context())
	status := http.StatusOK
	if h.Status != api.HealthStatusOk {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, h)
}

func (s *Server) handleAddProject(w http.ResponseWriter, r *http.Request) {
	if s.projects == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.ProjectAddRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"url\": \"...\"}")
		return
	}
	p, created, err := s.projects.Register(r.Context(), req.Url)
	switch {
	case errors.Is(err, githubrepo.ErrInvalidURL):
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
	case errors.Is(err, project.ErrNotHarnessProject):
		writeError(w, http.StatusUnprocessableEntity, "not_a_harness_project", err.Error())
	case errors.Is(err, project.ErrInvalidConfig):
		writeError(w, http.StatusUnprocessableEntity, "invalid_harness_config", err.Error())
	case errors.Is(err, project.ErrGit):
		writeError(w, http.StatusBadGateway, "git_failed", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	default:
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(w, status, api.Project{
			Id: api.ID(p.ID), Name: p.Name, Url: p.URL, Position: p.Position, State: api.ProjectState(p.State), Boards: p.Boards,
		})
	}
}

func (s *Server) handleBoards(w http.ResponseWriter, r *http.Request) {
	if s.boards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	pbs, err := s.boards.Boards(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toSnapshot(pbs))
}

func toSnapshot(pbs []project.ProjectBoards) api.BoardsSnapshot {
	out := api.BoardsSnapshot{Projects: []api.ProjectBoards{}}
	for _, pb := range pbs {
		p := api.ProjectBoards{Id: api.ID(pb.Project.ID), Name: pb.Project.Name, Boards: []api.Board{}}
		for _, l := range pb.Boards {
			p.Boards = append(p.Boards, toBoard(l))
		}
		out.Projects = append(out.Projects, p)
	}
	return out
}

func toBoard(l board.Loaded) api.Board {
	b := api.Board{
		Id: l.Ref.ID, Priority: l.Ref.Priority, State: api.BoardStateValid, Errors: []string{},
		Columns: []api.Column{}, Closed: []api.CardRef{}, Stranded: []api.CardRef{},
	}
	if !l.Valid() {
		b.State = api.BoardStateInvalid
		b.Errors = l.Errors
		return b
	}
	b.Entry = l.Board.Entry
	for _, c := range l.Board.Columns {
		b.Columns = append(b.Columns, toColumn(c))
	}
	return b
}

func toColumn(c board.Column) api.Column {
	col := api.Column{
		Id: c.ID, Gates: []string{},
		Ready: []api.CardRef{}, Doing: []api.CardRef{}, Done: []api.CardRef{}, Published: []api.CardRef{},
	}
	if c.WIP != nil && !c.WIP.Unlimited {
		limit := c.WIP.Limit
		col.Wip = &limit
	}
	if c.Action != nil {
		col.Action = api.ColumnAction(c.Action.Type)
	}
	for _, g := range c.Gates {
		col.Gates = append(col.Gates, g.ID)
	}
	if c.Publish != nil {
		col.Publish = api.ColumnPublish(c.Publish.Type)
	}
	return col
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, api.Error{Error: api.ErrorBody{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
