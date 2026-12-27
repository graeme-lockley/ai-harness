package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/session"
)

// SessionService is the project session resource the HTTP surface drives. Nil when the
// store or session dependencies are unavailable.
type SessionService interface {
	Status(ctx context.Context, project, board string) (api.ProjectSessionStatus, error)
	Send(ctx context.Context, project, board string, req session.MessageRequest) error
	Abort(ctx context.Context, project, board string) error
	New(ctx context.Context, project, board string) error
	Reset(ctx context.Context, project, board string, branch string) error
	SetModel(ctx context.Context, project, board string, model string) (api.ProjectSessionStatus, error)
	Compact(ctx context.Context, project, board string) error
	Watch(ctx context.Context, project, board string) (session.Snapshot, <-chan session.Update, func(), error)
}

// SetSessions attaches the project session resource.
func (s *Server) SetSessions(sessions SessionService) { s.sessions = sessions }

// sessionProject reads the required project query parameter or writes invalid_request.
func sessionProject(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.URL.Query().Get("project")
	if strings.TrimSpace(name) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "query parameter project is required")
		return "", false
	}
	return name, true
}

// sessionBoard reads the required board query parameter or writes invalid_request.
func sessionBoard(w http.ResponseWriter, r *http.Request) (string, bool) {
	board := r.URL.Query().Get("board")
	if strings.TrimSpace(board) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "query parameter board is required")
		return "", false
	}
	return board, true
}

// writeSessionError writes the error response for a session operation and reports whether
// err was one.
func writeSessionError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, session.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, session.ErrUnknownModel):
		writeError(w, http.StatusBadRequest, "unknown_model", err.Error())
	case errors.Is(err, session.ErrUnknownProject):
		writeError(w, http.StatusNotFound, "unknown_project", err.Error())
	case errors.Is(err, session.ErrUnknownBoard):
		writeError(w, http.StatusNotFound, "unknown_board", err.Error())
	case errors.Is(err, session.ErrUnknownBranch):
		writeError(w, http.StatusNotFound, "unknown_branch", err.Error())
	case errors.Is(err, session.ErrProjectRemoved):
		writeError(w, http.StatusConflict, "project_removed", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	default:
		return false
	}
	return true
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	project, ok := sessionProject(w, r)
	if !ok {
		return
	}
	board, ok := sessionBoard(w, r)
	if !ok {
		return
	}
	status, err := s.sessions.Status(r.Context(), project, board)
	if writeSessionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleSessionMessage(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	project, ok := sessionProject(w, r)
	if !ok {
		return
	}
	board, ok := sessionBoard(w, r)
	if !ok {
		return
	}
	var req api.SessionMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with text")
		return
	}
	if req.Mode != "" && !req.Mode.Valid() {
		writeError(w, http.StatusBadRequest, "invalid_request", "mode must be prompt, steer or follow_up")
		return
	}
	var msgCtx *session.MessageContext
	if req.Context != nil {
		if strings.TrimSpace(req.Context.Card) == "" && strings.TrimSpace(req.Context.File) == "" {
			writeError(w, http.StatusBadRequest, "invalid_request", "context needs card or file")
			return
		}
		msgCtx = &session.MessageContext{Card: req.Context.Card, File: req.Context.File}
	}
	err := s.sessions.Send(r.Context(), project, board, session.MessageRequest{
		Text: req.Text, Mode: string(req.Mode), Context: msgCtx,
	})
	if writeSessionError(w, err) {
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleSessionAbort(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	project, ok := sessionProject(w, r)
	if !ok {
		return
	}
	board, ok := sessionBoard(w, r)
	if !ok {
		return
	}
	if writeSessionError(w, s.sessions.Abort(r.Context(), project, board)) {
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleSessionNew(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	project, ok := sessionProject(w, r)
	if !ok {
		return
	}
	board, ok := sessionBoard(w, r)
	if !ok {
		return
	}
	if writeSessionError(w, s.sessions.New(r.Context(), project, board)) {
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleSessionReset(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	project, ok := sessionProject(w, r)
	if !ok {
		return
	}
	board, ok := sessionBoard(w, r)
	if !ok {
		return
	}
	var req api.SessionResetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with optional branch")
		return
	}
	if writeSessionError(w, s.sessions.Reset(r.Context(), project, board, req.Branch)) {
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleSessionModel(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	project, ok := sessionProject(w, r)
	if !ok {
		return
	}
	board, ok := sessionBoard(w, r)
	if !ok {
		return
	}
	var req api.SessionModelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Model) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with model")
		return
	}
	status, err := s.sessions.SetModel(r.Context(), project, board, req.Model)
	if writeSessionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleSessionCompact(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	project, ok := sessionProject(w, r)
	if !ok {
		return
	}
	board, ok := sessionBoard(w, r)
	if !ok {
		return
	}
	if writeSessionError(w, s.sessions.Compact(r.Context(), project, board)) {
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
