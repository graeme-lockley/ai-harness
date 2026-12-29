// Package httpserver serves the sync HTTP API.
package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/onboarding"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// ProjectRegistrar registers projects. Nil when the store is unavailable.
type ProjectRegistrar interface {
	Register(ctx context.Context, rawURL string) (project.Project, bool, error)
	Refresh(ctx context.Context, projectName string) (string, error)
}

// ProjectInspector runs a read-only preflight of a repository before it is registered. Nil
// when the store is unavailable.
type ProjectInspector interface {
	Inspect(ctx context.Context, rawURL string) (project.ProjectInspect, error)
}

// Onboarder starts, applies, finishes, reads and cancels onboarding setup sessions. Nil when
// the store is unavailable.
type Onboarder interface {
	Start(ctx context.Context, req onboarding.StartRequest) (onboarding.Session, error)
	Apply(ctx context.Context, id string) (onboarding.ApplyResult, error)
	Finish(ctx context.Context, id string) (project.Project, error)
	Get(id string) (onboarding.Session, bool)
	Cancel(id string) (bool, error)
	Shutdown()
}

// BoardLister lists served boards per project. Nil when the store is unavailable.
type BoardLister interface {
	Boards(ctx context.Context) ([]project.ProjectBoards, error)
}

// CardService creates, reads and moves cards. Nil when the store is unavailable.
type CardService interface {
	New(ctx context.Context, req cards.NewRequest) (cards.Card, error)
	Get(ctx context.Context, ref string) (cards.Card, error)
	Edit(ctx context.Context, ref string, req cards.EditRequest) (cards.Card, error)
	Submit(ctx context.Context, ref string) (cards.Card, error)
	Delete(ctx context.Context, ref string) error
	Answer(ctx context.Context, ref string, req cards.AnswerRequest) (cards.Card, error)
	Reorder(ctx context.Context, ref, dir string) (cards.Card, error)
	Move(ctx context.Context, ref, column string) (cards.Card, error)
	Restart(ctx context.Context, ref string, req cards.RestartRequest) (cards.Card, error)
	SetParent(ctx context.Context, ref, parent string) (cards.Card, error)
	Runs(ctx context.Context, ref string) ([]cards.RunItem, error)
	Positions(ctx context.Context, projectID, boardID string) (cards.Positions, error)
	Seq(ctx context.Context) (int64, error)
}

// Server is the HTTP surface for the harness process.
type Server struct {
	Snapshot     *runtime.Snapshot
	projects     ProjectRegistrar
	inspector    ProjectInspector
	onboarder    Onboarder
	boards       BoardLister
	freezer      BoardFreezer
	cards        CardService
	hub          *boardstream.Hub
	agents       AgentPool
	logs         RunLogs
	report       Reporter
	overview     Overview
	sessionFiles SessionFiles
	sessions     SessionService
	mux          *http.ServeMux
	log          *slog.Logger
	guard        Guard

	systemRestart    SystemRestart
	restartRequested chan struct{}
	restartOnce      sync.Once
}

// SetGuard makes Handler refuse requests the guard does not allow; the zero guard allows all.
func (s *Server) SetGuard(g Guard) { s.guard = g }

// SetProjectInspector sets the read-only project preflight service; nil means the store is
// unavailable.
func (s *Server) SetProjectInspector(p ProjectInspector) { s.inspector = p }

// SetOnboarder sets the onboarding setup service; nil means the store is unavailable.
func (s *Server) SetOnboarder(o Onboarder) { s.onboarder = o }

// New builds a server. projects, boards and cards are nil when the store did not open.
func New(snap *runtime.Snapshot, projects ProjectRegistrar, boards BoardLister, cards CardService, log *slog.Logger) *Server {
	s := &Server{Snapshot: snap, projects: projects, boards: boards, cards: cards, mux: http.NewServeMux(), log: log, restartRequested: make(chan struct{})}
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /projects", s.handleAddProject)
	s.mux.HandleFunc("POST /projects/inspect", s.handleInspectProject)
	s.mux.HandleFunc("POST /projects/setup", s.handleStartSetup)
	s.mux.HandleFunc("POST /projects/setup/{id}/apply", s.handleApplySetup)
	s.mux.HandleFunc("POST /projects/setup/{id}/finish", s.handleFinishSetup)
	s.mux.HandleFunc("GET /projects/setup/{id}", s.handleGetSetup)
	s.mux.HandleFunc("DELETE /projects/setup/{id}", s.handleCancelSetup)
	s.mux.HandleFunc("POST /projects/refresh", s.handleRefreshProject)
	s.mux.HandleFunc("GET /boards", s.handleBoards)
	s.mux.HandleFunc("POST /boards/freeze", s.handleFreezeBoards)
	s.mux.HandleFunc("POST /boards/resume", s.handleResumeBoards)
	s.mux.HandleFunc("GET /report", s.handleReport)
	s.mux.HandleFunc("GET /overview", s.handleOverview)
	s.mux.HandleFunc("GET /ws/overview", s.handleOverviewStream)
	s.mux.HandleFunc("GET /ws/board", s.handleBoardStream)
	s.mux.HandleFunc("POST /cards", s.handleNewCard)
	s.mux.HandleFunc("GET /cards/{ref}", s.handleGetCard)
	s.mux.HandleFunc("GET /cards/{ref}/runs", s.handleGetCardRuns)
	s.mux.HandleFunc("DELETE /cards/{ref}", s.handleDeleteCard)
	s.mux.HandleFunc("PUT /cards/{ref}/content", s.handleEditCard)
	s.mux.HandleFunc("PUT /cards/{ref}/parent", s.handleSetCardParent)
	s.mux.HandleFunc("POST /cards/{ref}/submit", s.handleSubmitCard)
	s.mux.HandleFunc("POST /cards/{ref}/answer", s.handleAnswerCard)
	s.mux.HandleFunc("POST /cards/{ref}/reorder", s.handleReorderCard)
	s.mux.HandleFunc("POST /cards/{ref}/move", s.handleMoveCard)
	s.mux.HandleFunc("POST /cards/{ref}/restart", s.handleRestartCard)
	s.mux.HandleFunc("GET /agents", s.handleGetAgents)
	s.mux.HandleFunc("PUT /agents", s.handleSetAgents)
	s.mux.HandleFunc("GET /ws/agents", s.handleAgentsStream)
	s.mux.HandleFunc("GET /logs", s.handleReadLog)
	s.mux.HandleFunc("GET /ws/logs", s.handleLogStream)
	s.mux.HandleFunc("GET /session", s.handleGetSession)
	s.mux.HandleFunc("POST /session/messages", s.handleSessionMessage)
	s.mux.HandleFunc("POST /session/abort", s.handleSessionAbort)
	s.mux.HandleFunc("POST /session/new", s.handleSessionNew)
	s.mux.HandleFunc("POST /session/reset", s.handleSessionReset)
	s.mux.HandleFunc("PUT /session/model", s.handleSessionModel)
	s.mux.HandleFunc("POST /session/compact", s.handleSessionCompact)
	s.mux.HandleFunc("POST /system/restart", s.handleSystemRestart)
	s.mux.HandleFunc("GET /ws/session", s.handleSessionStream)
	s.mux.HandleFunc("GET /session/tree", s.handleSessionTree)
	s.mux.HandleFunc("GET /session/file", s.handleSessionFile)
	s.mux.HandleFunc("PUT /session/file", s.handleSessionFileWrite)
	s.mux.HandleFunc("GET /session/status", s.handleSessionStatus)
	s.mux.HandleFunc("GET /session/diff", s.handleSessionDiff)
	return s
}

// Handler returns the root HTTP handler. Every request is logged: reads at DEBUG,
// anything else at INFO.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ok, reason := s.guard.Allow(r); !ok {
			s.log.Log(r.Context(), slog.LevelWarn, "request refused", "method", r.Method, "path", r.URL.Path,
				"reason", reason, "status", http.StatusForbidden)
			writeError(w, http.StatusForbidden, "forbidden_origin", "the request's Host or Origin is not allowed")
			return
		}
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

// Unwrap lets a WebSocket upgrade reach the connection to hijack it.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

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
		writeJSON(w, status, toAPIProject(p))
	}
}

func (s *Server) handleInspectProject(w http.ResponseWriter, r *http.Request) {
	var req api.ProjectInspectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"url\": \"...\"}")
		return
	}
	raw := strings.TrimSpace(req.Url)
	if raw == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "url is required")
		return
	}
	if s.inspector == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	out, err := s.inspector.Inspect(r.Context(), raw)
	if err != nil {
		detail := githubrepo.RedactText(err.Error())
		if repo, perr := githubrepo.Parse(raw); perr == nil {
			s.log.WarnContext(r.Context(), "project inspection failed", "project", repo.Name(), "err", detail)
		} else {
			s.log.WarnContext(r.Context(), "project inspection failed", "url", githubrepo.Redact(raw), "err", detail)
		}
		switch {
		case errors.Is(err, githubrepo.ErrInvalidURL):
			writeError(w, http.StatusBadRequest, "invalid_url", detail)
		case errors.Is(err, project.ErrGit):
			writeError(w, http.StatusBadGateway, "git_failed", detail)
		default:
			writeError(w, http.StatusInternalServerError, "internal", detail)
		}
		return
	}
	s.log.InfoContext(r.Context(), "project inspected", "project", out.Name, "registered", out.Registered,
		"main", out.Main, "harness", out.Harness)
	res := api.ProjectInspect{
		Url: out.URL, Name: out.Name, Registered: out.Registered, Main: out.Main,
		Harness: api.ProjectInspectHarness(out.Harness), Errors: out.Errors,
	}
	if res.Errors == nil {
		res.Errors = []string{}
	}
	if out.Project != nil {
		p := toAPIProject(*out.Project)
		res.Project = &p
	}
	writeJSON(w, http.StatusOK, res)
}

const maxSetupBody = 64 << 10

func decodeStrictSetup(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxSetupBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON value")
	}
	return nil
}

func (s *Server) handleStartSetup(w http.ResponseWriter, r *http.Request) {
	if s.onboarder == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.SetupStartRequest
	if err := decodeStrictSetup(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"url\": \"...\"}")
		return
	}
	sess, err := s.onboarder.Start(r.Context(), onboarding.StartRequest{
		URL: req.Url,
		Preferences: onboarding.Preferences{
			Board:       req.Preferences.Board,
			Integration: string(req.Preferences.Integration),
			Commands: onboarding.Commands{
				Test:   req.Preferences.Commands.Test,
				Build:  req.Preferences.Commands.Build,
				Lint:   req.Preferences.Commands.Lint,
				Format: req.Preferences.Commands.Format,
			},
		},
	})
	if err != nil {
		detail := githubrepo.RedactText(err.Error())
		switch {
		case errors.Is(err, onboarding.ErrInvalidRequest):
			writeError(w, http.StatusBadRequest, "invalid_request", detail)
		case errors.Is(err, onboarding.ErrInvalidURL):
			writeError(w, http.StatusBadRequest, "invalid_url", detail)
		case errors.Is(err, onboarding.ErrAlreadyRegistered):
			writeError(w, http.StatusConflict, "already_registered", detail)
		case errors.Is(err, onboarding.ErrNoMain):
			writeError(w, http.StatusConflict, "no_main", detail)
		case errors.Is(err, onboarding.ErrSetupInProgress):
			writeError(w, http.StatusConflict, "setup_in_progress", detail)
		case errors.Is(err, onboarding.ErrGit):
			writeError(w, http.StatusBadGateway, "git_failed", detail)
		case errors.Is(err, onboarding.ErrStoreUnavailable):
			writeError(w, http.StatusServiceUnavailable, "store_unavailable", detail)
		default:
			writeError(w, http.StatusInternalServerError, "internal", detail)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, toAPISetupSession(sess))
}

func (s *Server) handleApplySetup(w http.ResponseWriter, r *http.Request) {
	if s.onboarder == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	res, err := s.onboarder.Apply(r.Context(), r.PathValue("id"))
	if err != nil {
		detail := githubrepo.RedactText(err.Error())
		switch {
		case errors.Is(err, onboarding.ErrUnknownSetup):
			writeError(w, http.StatusNotFound, "unknown_setup", "no setup session has that id")
		case errors.Is(err, onboarding.ErrInvalidState):
			writeError(w, http.StatusConflict, "invalid_state", detail)
		case errors.Is(err, onboarding.ErrMainChanged):
			writeError(w, http.StatusConflict, "main_changed", detail)
		case errors.Is(err, onboarding.ErrInvalidProposal):
			writeError(w, http.StatusUnprocessableEntity, "invalid_proposal", detail)
		case errors.Is(err, onboarding.ErrGit):
			writeError(w, http.StatusBadGateway, "git_failed", detail)
		case errors.Is(err, onboarding.ErrStoreUnavailable):
			writeError(w, http.StatusServiceUnavailable, "store_unavailable", detail)
		default:
			writeError(w, http.StatusInternalServerError, "internal", detail)
		}
		return
	}
	writeJSON(w, http.StatusOK, api.SetupApplyResult{
		Branch: res.Branch, Commit: res.Commit, CompareUrl: res.CompareURL,
	})
}

func (s *Server) handleFinishSetup(w http.ResponseWriter, r *http.Request) {
	if s.onboarder == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	p, err := s.onboarder.Finish(r.Context(), r.PathValue("id"))
	if err != nil {
		detail := githubrepo.RedactText(err.Error())
		switch {
		case errors.Is(err, onboarding.ErrUnknownSetup):
			writeError(w, http.StatusNotFound, "unknown_setup", "no setup session has that id")
		case errors.Is(err, onboarding.ErrInvalidState):
			writeError(w, http.StatusConflict, "invalid_state", detail)
		case errors.Is(err, onboarding.ErrNotMerged):
			writeError(w, http.StatusConflict, "not_merged", detail)
		case errors.Is(err, onboarding.ErrInvalidURL):
			writeError(w, http.StatusBadRequest, "invalid_url", detail)
		case errors.Is(err, project.ErrNotHarnessProject):
			writeError(w, http.StatusUnprocessableEntity, "not_a_harness_project", detail)
		case errors.Is(err, onboarding.ErrInvalidHarnessConfig), errors.Is(err, project.ErrInvalidConfig):
			writeError(w, http.StatusUnprocessableEntity, "invalid_harness_config", detail)
		case errors.Is(err, onboarding.ErrGit):
			writeError(w, http.StatusBadGateway, "git_failed", detail)
		case errors.Is(err, onboarding.ErrStoreUnavailable):
			writeError(w, http.StatusServiceUnavailable, "store_unavailable", detail)
		default:
			writeError(w, http.StatusInternalServerError, "internal", detail)
		}
		return
	}
	writeJSON(w, http.StatusOK, toAPIProject(p))
}

func (s *Server) handleGetSetup(w http.ResponseWriter, r *http.Request) {
	if s.onboarder == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	sess, ok := s.onboarder.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "unknown_setup", "no setup session has that id")
		return
	}
	writeJSON(w, http.StatusOK, toAPISetupSession(sess))
}

func (s *Server) handleCancelSetup(w http.ResponseWriter, r *http.Request) {
	if s.onboarder == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	ok, err := s.onboarder.Cancel(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", githubrepo.RedactText(err.Error()))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "unknown_setup", "no setup session has that id")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func toAPISetupSession(s onboarding.Session) api.SetupSession {
	out := api.SetupSession{
		Id: s.ID, Project: s.Project, Url: s.URL, State: api.SetupSessionState(s.State), Error: s.Error,
		Branch: s.Branch, Commit: s.Commit, CompareUrl: s.CompareURL,
		StartedAt: s.StartedAt.UTC(), LastActivityAt: s.LastActivityAt.UTC(),
		Activity: make([]api.SetupActivityEntry, 0, len(s.Activity)),
	}
	if s.Phase != "" {
		out.Phase = api.SetupPhase(s.Phase)
	}
	for _, e := range s.Activity {
		out.Activity = append(out.Activity, api.SetupActivityEntry{At: e.At.UTC(), Text: e.Text})
	}
	if s.Proposal != nil {
		p := &api.SetupProposal{
			Board: s.Proposal.Board, Integration: s.Proposal.Integration,
			Commands: make([]api.SetupCommand, 0, len(s.Proposal.Commands)),
			Files:    make([]api.SetupFile, 0, len(s.Proposal.Files)),
			Notes:    append([]string{}, s.Proposal.Notes...),
		}
		for _, c := range s.Proposal.Commands {
			p.Commands = append(p.Commands, api.SetupCommand{Name: api.SetupCommandName(c.Name), Command: c.Command, Evidence: c.Evidence})
		}
		for _, f := range s.Proposal.Files {
			p.Files = append(p.Files, api.SetupFile{Path: f.Path, Content: f.Content})
		}
		out.Proposal = p
	}
	return out
}

// toAPIProject maps a project row to the wire Project.
func toAPIProject(p project.Project) api.Project {
	boards := p.Boards
	if boards == nil {
		boards = []string{}
	}
	return api.Project{
		Id: api.ID(p.ID), Name: p.Name, Url: p.URL, Position: p.Position, State: api.ProjectState(p.State), Boards: boards,
	}
}

func (s *Server) handleRefreshProject(w http.ResponseWriter, r *http.Request) {
	if s.projects == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("project"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "project query parameter is required")
		return
	}
	if _, err := s.projects.Refresh(r.Context(), name); err != nil {
		switch {
		case errors.Is(err, project.ErrUnknownProject):
			writeError(w, http.StatusNotFound, "unknown_project", err.Error())
		case errors.Is(err, project.ErrGit):
			writeError(w, http.StatusBadGateway, "git_failed", githubrepo.RedactText(err.Error()))
		default:
			writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleNewCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.CardNewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Board == "" || req.Template == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with board and template")
		return
	}
	c, err := s.cards.New(r.Context(), cards.NewRequest{
		Project: req.Project, Board: req.Board, Template: req.Template, Content: req.Content,
		Parent: req.Parent, Submit: req.Submit,
	})
	writeCard(w, http.StatusCreated, c, err)
}

func (s *Server) handleGetCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	c, err := s.cards.Get(r.Context(), r.PathValue("ref"))
	writeCard(w, http.StatusOK, c, err)
}

func (s *Server) handleGetCardRuns(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	runs, err := s.cards.Runs(r.Context(), r.PathValue("ref"))
	if cardError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, toCardRuns(runs))
}

func (s *Server) handleEditCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.CardContentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"content\": \"...\"}")
		return
	}
	c, err := s.cards.Edit(r.Context(), r.PathValue("ref"), cards.EditRequest{Content: req.Content, Revision: req.Revision})
	writeCard(w, http.StatusOK, c, err)
}

func (s *Server) handleSetCardParent(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"parent\": \"...\"}")
		return
	}
	value, ok := raw["parent"]
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"parent\": \"...\"}")
		return
	}
	parent := ""
	if string(value) != "null" {
		if err := json.Unmarshal(value, &parent); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"parent\": \"...\"}")
			return
		}
	}
	c, err := s.cards.SetParent(r.Context(), r.PathValue("ref"), parent)
	writeCard(w, http.StatusOK, c, err)
}

func (s *Server) handleSubmitCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	c, err := s.cards.Submit(r.Context(), r.PathValue("ref"))
	writeCard(w, http.StatusOK, c, err)
}

func (s *Server) handleDeleteCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	if cardError(w, s.cards.Delete(r.Context(), r.PathValue("ref"))) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAnswerCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.CardAnswerRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	valid := req.Outcome == api.CardAnswerRequestOutcomePass || req.Outcome == api.CardAnswerRequestOutcomeFail
	if err != nil || !valid || strings.TrimSpace(req.Note) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with outcome pass or fail and a note")
		return
	}
	c, err := s.cards.Answer(r.Context(), r.PathValue("ref"), cards.AnswerRequest{
		Pass: req.Outcome == api.CardAnswerRequestOutcomePass, Note: req.Note, Facts: req.Facts,
	})
	writeCard(w, http.StatusOK, c, err)
}

func (s *Server) handleReorderCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.CardReorderRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil || req.To != api.CardReorderRequestToTop && req.To != api.CardReorderRequestToUp && req.To != api.CardReorderRequestToDown {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with to: top, up or down")
		return
	}
	c, err := s.cards.Reorder(r.Context(), r.PathValue("ref"), string(req.To))
	writeCard(w, http.StatusOK, c, err)
}

func (s *Server) handleMoveCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.CardMoveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Column) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with column")
		return
	}
	c, err := s.cards.Move(r.Context(), r.PathValue("ref"), req.Column)
	writeCard(w, http.StatusOK, c, err)
}

func (s *Server) handleRestartCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	var req api.CardRestartRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with optional to: action or publish and facts")
		return
	}
	if req.To != "" && req.To != api.CardRestartRequestToAction && req.To != api.CardRestartRequestToPublish {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with optional to: action or publish and facts")
		return
	}
	c, err := s.cards.Restart(r.Context(), r.PathValue("ref"), cards.RestartRequest{
		ToAction: req.To == api.CardRestartRequestToAction, Facts: req.Facts,
	})
	writeCard(w, http.StatusOK, c, err)
}

// writeCard writes c with status, or maps err to its error response.
func writeCard(w http.ResponseWriter, status int, c cards.Card, err error) {
	if cardError(w, err) {
		return
	}
	writeJSON(w, status, toCard(c))
}

// cardError writes the error response for a card verb and reports whether err was one.
func cardError(w http.ResponseWriter, err error) bool {
	var syntax *cardfile.SyntaxError
	switch {
	case errors.As(err, &syntax):
		writeError(w, http.StatusUnprocessableEntity, "invalid_frontmatter", err.Error())
	case errors.Is(err, cards.ErrMissingTitle):
		writeError(w, http.StatusUnprocessableEntity, "missing_title", err.Error())
	case errors.Is(err, project.ErrUnknownProject):
		writeError(w, http.StatusNotFound, "unknown_project", err.Error())
	case errors.Is(err, project.ErrUnknownBoard):
		writeError(w, http.StatusNotFound, "unknown_board", err.Error())
	case errors.Is(err, cards.ErrCardNotFound):
		writeError(w, http.StatusNotFound, "card_not_found", err.Error())
	case errors.Is(err, cards.ErrParentNotFound):
		writeError(w, http.StatusNotFound, "parent_not_found", err.Error())
	case errors.Is(err, cards.ErrUnknownColumn):
		writeError(w, http.StatusNotFound, "unknown_column", err.Error())
	case errors.Is(err, project.ErrAmbiguousBoard):
		writeError(w, http.StatusConflict, "ambiguous_board", err.Error())
	case errors.Is(err, cards.ErrAmbiguousCard):
		writeError(w, http.StatusConflict, "ambiguous_card", err.Error())
	case errors.Is(err, cards.ErrAmbiguousParent):
		writeError(w, http.StatusConflict, "ambiguous_parent", err.Error())
	case errors.Is(err, cards.ErrParentProject):
		writeError(w, http.StatusConflict, "parent_other_project", err.Error())
	case errors.Is(err, cards.ErrParentSelf):
		writeError(w, http.StatusConflict, "parent_self", err.Error())
	case errors.Is(err, cards.ErrParentCycle):
		writeError(w, http.StatusConflict, "parent_cycle", err.Error())
	case errors.Is(err, cards.ErrCardExists):
		writeError(w, http.StatusConflict, "card_exists", err.Error())
	case errors.Is(err, cards.ErrNotDraft):
		writeError(w, http.StatusConflict, "not_draft", err.Error())
	case errors.Is(err, cards.ErrDependedOn):
		writeError(w, http.StatusConflict, "depended_on", err.Error())
	case errors.Is(err, cards.ErrRunning):
		writeError(w, http.StatusConflict, "running", err.Error())
	case errors.Is(err, cards.ErrLanded):
		writeError(w, http.StatusConflict, "landed", err.Error())
	case errors.Is(err, cards.ErrStaleRevision):
		writeError(w, http.StatusConflict, "stale_revision", err.Error())
	case errors.Is(err, cards.ErrInvalidBoard):
		writeError(w, http.StatusConflict, "invalid_board", err.Error())
	case errors.Is(err, cards.ErrColumnFull):
		writeError(w, http.StatusConflict, "column_full", err.Error())
	case errors.Is(err, cards.ErrNotAwaitingAnswer):
		writeError(w, http.StatusConflict, "not_awaiting_answer", err.Error())
	case errors.Is(err, cards.ErrNotFailed):
		writeError(w, http.StatusConflict, "not_failed", err.Error())
	case errors.Is(err, cards.ErrNotStranded):
		writeError(w, http.StatusConflict, "not_stranded", err.Error())
	case errors.Is(err, cards.ErrFrozen):
		writeError(w, http.StatusConflict, "board_frozen", err.Error())
	case errors.Is(err, cards.ErrWrongPosition):
		writeError(w, http.StatusConflict, "wrong_position", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	default:
		return false
	}
	return true
}

func toCard(c cards.Card) api.Card {
	out := api.Card{
		Id: c.ID, Project: api.CardProject{Id: api.ID(c.ProjectID), Name: c.ProjectName},
		Board: c.Board, Template: c.Template, Title: c.Title, Priority: api.CardPriority(c.Priority),
		CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt,
		Fields: map[string]any{}, Facts: map[string]any{}, Body: c.Body, File: c.File,
		Position: api.CardPosition{Column: c.Position.Column}, Awaiting: c.Awaiting, Revision: c.Revision, Notes: []string{},
		Failed: c.Failed, Attempts: c.Attempts, Running: c.Running, WaitingOn: []string{},
		WaitingReason: c.WaitingReason, WaitingToStart: c.WaitingToStart,
		TemplateViews: []api.TemplateView{}, Children: []api.CardSummary{},
	}
	for _, v := range c.TemplateViews {
		out.TemplateViews = append(out.TemplateViews, api.TemplateView{
			Id: v.ID, Label: v.Label, Sections: append([]string{}, v.Sections...),
		})
	}
	if c.WaitingOn != nil {
		out.WaitingOn = c.WaitingOn
	}
	if c.Parent != nil {
		p := toCardSummary(*c.Parent)
		out.Parent = &p
	}
	for _, child := range c.Children {
		out.Children = append(out.Children, toCardSummary(child))
	}
	if r := c.LastRun; r != nil {
		out.LastRun = &api.CardRun{
			Id: r.ID, Column: r.Column, Step: r.Step, Kind: api.CardRunKind(r.Kind), Attempt: r.Attempt,
			StartedAt: r.StartedAt, EndedAt: r.EndedAt, Outcome: r.Outcome, ExitCode: r.ExitCode, Summary: r.Summary, Log: r.Log,
			Model: r.Model,
		}
	}
	for k, v := range c.Fields {
		out.Fields[k] = v
	}
	for k, v := range c.Facts {
		out.Facts[k] = v
	}
	out.Notes = append(out.Notes, c.Notes...)
	if c.Position.SubColumn != "" {
		sub := api.CardPositionSubColumn(c.Position.SubColumn)
		out.Position.SubColumn = &sub
	}
	return out
}

// toCardSummary maps a card's compact family member to the wire summary, carrying both
// the flat column/sub_column pair and the nested position.
func toCardSummary(f cards.Family) api.CardSummary {
	out := api.CardSummary{
		Id: f.ID, Title: f.Title, Board: f.Board, Column: f.Column,
		Position: api.CardPosition{Column: f.Column},
	}
	if f.SubColumn != "" {
		sub := api.CardSummarySubColumn(f.SubColumn)
		out.SubColumn = &sub
		pos := api.CardPositionSubColumn(f.SubColumn)
		out.Position.SubColumn = &pos
	}
	return out
}

// toCardRuns converts a card's runs to the wire list, always a non-nil slice so JSON is [].
func toCardRuns(runs []cards.RunItem) api.CardRuns {
	out := api.CardRuns{Runs: make([]api.CardRunItem, 0, len(runs))}
	for _, r := range runs {
		out.Runs = append(out.Runs, api.CardRunItem{
			Id: r.ID, Column: r.Column, Step: r.Step, Kind: api.CardRunItemKind(r.Kind), Attempt: r.Attempt,
			StartedAt: r.StartedAt, EndedAt: r.EndedAt, Outcome: r.Outcome, ExitCode: r.ExitCode, Model: r.Model, HasLog: r.HasLog,
		})
	}
	return out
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
