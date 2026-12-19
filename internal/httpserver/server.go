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
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// ProjectRegistrar registers projects. Nil when the store is unavailable.
type ProjectRegistrar interface {
	Register(ctx context.Context, rawURL string) (project.Project, bool, error)
}

// Server is the HTTP surface for the harness process.
type Server struct {
	Snapshot *runtime.Snapshot
	projects ProjectRegistrar
	mux      *http.ServeMux
	log      *slog.Logger
}

// New builds a server. projects may be nil when the store did not open.
func New(snap *runtime.Snapshot, projects ProjectRegistrar, log *slog.Logger) *Server {
	s := &Server{Snapshot: snap, projects: projects, mux: http.NewServeMux(), log: log}
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /projects", s.handleAddProject)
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
	if h.Status != api.StatusOK {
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
	p, created, err := s.projects.Register(r.Context(), req.URL)
	switch {
	case errors.Is(err, githubrepo.ErrInvalidURL):
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
	case errors.Is(err, project.ErrNotHarnessProject):
		writeError(w, http.StatusUnprocessableEntity, "not_a_harness_project", err.Error())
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
			ID: p.ID, Name: p.Name, URL: p.URL, Position: p.Position, State: p.State, Boards: p.Boards,
		})
	}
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
