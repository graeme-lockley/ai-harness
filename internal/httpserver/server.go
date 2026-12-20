// Package httpserver serves the sync HTTP API.
package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/cards"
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

// CardService creates, reads and moves cards. Nil when the store is unavailable.
type CardService interface {
	New(ctx context.Context, req cards.NewRequest) (cards.Card, error)
	Get(ctx context.Context, ref string) (cards.Card, error)
	Edit(ctx context.Context, ref, content string) (cards.Card, error)
	Submit(ctx context.Context, ref string) (cards.Card, error)
	Answer(ctx context.Context, ref string, req cards.AnswerRequest) (cards.Card, error)
	Reorder(ctx context.Context, ref, dir string) (cards.Card, error)
	Restart(ctx context.Context, ref string) (cards.Card, error)
	Positions(ctx context.Context, projectID, boardID string) (cards.Positions, error)
}

// Server is the HTTP surface for the harness process.
type Server struct {
	Snapshot *runtime.Snapshot
	projects ProjectRegistrar
	boards   BoardLister
	cards    CardService
	mux      *http.ServeMux
	log      *slog.Logger
}

// New builds a server. projects, boards and cards are nil when the store did not open.
func New(snap *runtime.Snapshot, projects ProjectRegistrar, boards BoardLister, cards CardService, log *slog.Logger) *Server {
	s := &Server{Snapshot: snap, projects: projects, boards: boards, cards: cards, mux: http.NewServeMux(), log: log}
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /projects", s.handleAddProject)
	s.mux.HandleFunc("GET /boards", s.handleBoards)
	s.mux.HandleFunc("POST /cards", s.handleNewCard)
	s.mux.HandleFunc("GET /cards/{ref}", s.handleGetCard)
	s.mux.HandleFunc("PUT /cards/{ref}/content", s.handleEditCard)
	s.mux.HandleFunc("POST /cards/{ref}/submit", s.handleSubmitCard)
	s.mux.HandleFunc("POST /cards/{ref}/answer", s.handleAnswerCard)
	s.mux.HandleFunc("POST /cards/{ref}/reorder", s.handleReorderCard)
	s.mux.HandleFunc("POST /cards/{ref}/restart", s.handleRestartCard)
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
	if s.boards == nil || s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	pbs, err := s.boards.Boards(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
		return
	}
	out := api.BoardsSnapshot{Projects: []api.ProjectBoards{}}
	for _, pb := range pbs {
		p := api.ProjectBoards{Id: api.ID(pb.Project.ID), Name: pb.Project.Name, Boards: []api.Board{}}
		for _, l := range pb.Boards {
			pos, err := s.cards.Positions(r.Context(), pb.Project.ID, l.Ref.ID)
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
				return
			}
			p.Boards = append(p.Boards, toBoard(l, pos))
		}
		out.Projects = append(out.Projects, p)
	}
	writeJSON(w, http.StatusOK, out)
}

func refs(in []cards.Ref) []api.CardRef {
	out := []api.CardRef{}
	for _, r := range in {
		out = append(out, api.CardRef{Id: r.ID, Failed: r.Failed})
	}
	return out
}

// toBoard maps a loaded board and its cards. Cards are listed in holding columns even when the
// board is invalid, so they stay visible.
func toBoard(l board.Loaded, pos cards.Positions) api.Board {
	b := api.Board{
		Id: l.Ref.ID, Priority: l.Ref.Priority, State: api.BoardStateValid, Errors: []string{},
		Columns:  []api.Column{},
		Draft:    refs(pos[cards.Position{Column: cards.Draft}]),
		Closed:   refs(pos[cards.Position{Column: cards.Closed}]),
		Stranded: refs(pos[cards.Position{Column: cards.Stranded}]),
	}
	if !l.Valid() {
		b.State = api.BoardStateInvalid
		b.Errors = l.Errors
		return b
	}
	b.Entry = l.Board.Entry
	for _, c := range l.Board.Columns {
		b.Columns = append(b.Columns, toColumn(c, pos))
	}
	return b
}

func toColumn(c board.Column, pos cards.Positions) api.Column {
	at := func(sub string) []api.CardRef { return refs(pos[cards.Position{Column: c.ID, SubColumn: sub}]) }
	col := api.Column{
		Id: c.ID, Gates: []string{},
		Ready: at("ready"), Doing: at("doing"), Done: at("done"), Published: at("published"),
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
		Project: req.Project, Board: req.Board, Template: req.Template, Content: req.Content, Submit: req.Submit,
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
	c, err := s.cards.Edit(r.Context(), r.PathValue("ref"), req.Content)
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

func (s *Server) handleRestartCard(w http.ResponseWriter, r *http.Request) {
	if s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	c, err := s.cards.Restart(r.Context(), r.PathValue("ref"))
	writeCard(w, http.StatusOK, c, err)
}

// writeCard writes c with status, or maps err to its error response.
func writeCard(w http.ResponseWriter, status int, c cards.Card, err error) {
	var syntax *cardfile.SyntaxError
	switch {
	case errors.As(err, &syntax):
		writeError(w, http.StatusUnprocessableEntity, "invalid_frontmatter", err.Error())
	case errors.Is(err, project.ErrUnknownProject):
		writeError(w, http.StatusNotFound, "unknown_project", err.Error())
	case errors.Is(err, project.ErrUnknownBoard):
		writeError(w, http.StatusNotFound, "unknown_board", err.Error())
	case errors.Is(err, cards.ErrCardNotFound):
		writeError(w, http.StatusNotFound, "card_not_found", err.Error())
	case errors.Is(err, project.ErrAmbiguousBoard):
		writeError(w, http.StatusConflict, "ambiguous_board", err.Error())
	case errors.Is(err, cards.ErrAmbiguousCard):
		writeError(w, http.StatusConflict, "ambiguous_card", err.Error())
	case errors.Is(err, cards.ErrCardExists):
		writeError(w, http.StatusConflict, "card_exists", err.Error())
	case errors.Is(err, cards.ErrNotDraft):
		writeError(w, http.StatusConflict, "not_draft", err.Error())
	case errors.Is(err, cards.ErrRunning):
		writeError(w, http.StatusConflict, "running", err.Error())
	case errors.Is(err, cards.ErrInvalidBoard):
		writeError(w, http.StatusConflict, "invalid_board", err.Error())
	case errors.Is(err, cards.ErrColumnFull):
		writeError(w, http.StatusConflict, "column_full", err.Error())
	case errors.Is(err, cards.ErrNotAwaitingAnswer):
		writeError(w, http.StatusConflict, "not_awaiting_answer", err.Error())
	case errors.Is(err, cards.ErrNotFailed):
		writeError(w, http.StatusConflict, "not_failed", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	default:
		writeJSON(w, status, toCard(c))
	}
}

func toCard(c cards.Card) api.Card {
	out := api.Card{
		Id: c.ID, Project: api.CardProject{Id: api.ID(c.ProjectID), Name: c.ProjectName},
		Board: c.Board, Template: c.Template, Title: c.Title, Priority: api.CardPriority(c.Priority),
		CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt,
		Fields: map[string]any{}, Facts: map[string]any{}, Body: c.Body, File: c.File,
		Position: api.CardPosition{Column: c.Position.Column}, Awaiting: c.Awaiting, Revision: c.Revision, Notes: []string{},
		Failed: c.Failed, Attempts: c.Attempts, Running: c.Running,
	}
	if r := c.LastRun; r != nil {
		out.LastRun = &api.CardRun{
			Id: r.ID, Column: r.Column, Step: r.Step, Kind: api.CardRunKind(r.Kind), Attempt: r.Attempt,
			StartedAt: r.StartedAt, EndedAt: r.EndedAt, Outcome: r.Outcome, ExitCode: r.ExitCode, Summary: r.Summary, Log: r.Log,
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
