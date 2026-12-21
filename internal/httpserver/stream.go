package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

// SetHub serves the board stream through h; until it is called the stream is unavailable.
func (s *Server) SetHub(h *boardstream.Hub) { s.hub = h }

// SetRunner serves the Pi runners' WebSocket (not part of the client API) through h.
func (s *Server) SetRunner(h http.Handler) { s.mux.Handle("GET /runner", h) }

// acceptOptions is the WebSocket accept configuration shared by every stream.
func (s *Server) acceptOptions() *websocket.AcceptOptions {
	return &websocket.AcceptOptions{OriginPatterns: s.guard.OriginPatterns()}
}

// handleBoardStream upgrades to a WebSocket that streams one board. The request is checked
// before the upgrade, so a bad one gets an ordinary error response.
func (s *Server) handleBoardStream(w http.ResponseWriter, r *http.Request) {
	if s.boards == nil || s.cards == nil || s.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	q := r.URL.Query()
	projectName, boardID := q.Get("project"), q.Get("board")
	since, err := strconv.ParseInt(q.Get("since"), 10, 64)
	if projectName == "" || boardID == "" || err != nil || since < 0 {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"project (owner/repo), board and since (the seq of a GET /boards snapshot) are required")
		return
	}
	snap, err := s.snapshot(r.Context(), projectName, boardID)
	if err != nil {
		writeBoardsError(w, err)
		return
	}
	p := snap.Projects[0]
	conn, err := websocket.Accept(w, r, s.acceptOptions())
	if err != nil {
		return
	}
	view := func(ctx context.Context) (api.Board, int64, error) {
		snap, err := s.snapshot(ctx, projectName, boardID)
		if errors.Is(err, project.ErrUnknownProject) || errors.Is(err, project.ErrUnknownBoard) {
			return api.Board{}, 0, fmt.Errorf("%w: %v", boardstream.ErrGone, err)
		}
		if err != nil {
			return api.Board{}, 0, err
		}
		return snap.Projects[0].Boards[0], snap.Seq, nil
	}
	s.hub.Serve(conn.CloseRead(r.Context()), wsConn{conn}, boardstream.Project{ID: p.Id.String(), Name: p.Name},
		boardID, since, view)
}

// wsConn adapts a WebSocket to a stream subscriber's connection.
type wsConn struct{ c *websocket.Conn }

func (w wsConn) Write(ctx context.Context, data []byte) error {
	return w.c.Write(ctx, websocket.MessageText, data)
}

func (w wsConn) Ping(ctx context.Context) error { return w.c.Ping(ctx) }

func (w wsConn) Close(status int, reason string) error {
	return w.c.Close(websocket.StatusCode(status), reason)
}
