package httpserver

import (
	"context"
	"net/http"
	"strconv"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/internal/overview"
)

// Overview reads the estate-wide overview snapshot. Nil when the store is unavailable.
type Overview interface {
	Snapshot(context.Context) (overview.Snapshot, error)
}

// SetOverview serves GET /overview and GET /ws/overview through o; until it is called they are
// unavailable.
func (s *Server) SetOverview(o Overview) { s.overview = o }

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if s.overview == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	snap, err := s.overview.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

// handleOverviewStream upgrades to a WebSocket that streams the estate-wide overview snapshot.
// The request is checked and the first snapshot read before the upgrade, so a bad request or
// unavailable store gets an ordinary error response.
func (s *Server) handleOverviewStream(w http.ResponseWriter, r *http.Request) {
	if s.overview == nil || s.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	since, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if err != nil || since < 0 {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"since (the seq of a GET /overview snapshot) is required and must be non-negative")
		return
	}
	if _, err := s.overview.Snapshot(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
		return
	}
	conn, err := websocket.Accept(w, r, s.acceptOptions())
	if err != nil {
		return
	}
	view := func(ctx context.Context) (overview.Snapshot, int64, error) {
		snap, err := s.overview.Snapshot(ctx)
		if err != nil {
			return overview.Snapshot{}, 0, err
		}
		return snap, snap.Seq, nil
	}
	s.hub.ServeOverview(conn.CloseRead(r.Context()), wsConn{conn}, since, view)
}
