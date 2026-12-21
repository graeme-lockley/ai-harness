package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/agents"
)

// AgentPool is the agent slot pool: its view and its live resize.
type AgentPool interface {
	Agents(ctx context.Context) (api.HealthAgents, error)
	Set(ctx context.Context, n int) (api.AgentsSet, error)
}

// SetAgents serves GET and PUT /agents and the agents stream through p; until it is called
// they are unavailable.
func (s *Server) SetAgents(p AgentPool) { s.agents = p }

// agentsReady writes store unavailable and is false when the pool cannot be served.
func (s *Server) agentsReady(w http.ResponseWriter) bool {
	if s.agents == nil || s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return false
	}
	return true
}

func (s *Server) handleGetAgents(w http.ResponseWriter, r *http.Request) {
	if !s.agentsReady(w) {
		return
	}
	a, err := s.agents.Agents(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleSetAgents(w http.ResponseWriter, r *http.Request) {
	if !s.agentsReady(w) {
		return
	}
	var req struct {
		Agents *int `json:"agents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Agents == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"agents\": N} with N >= 0")
		return
	}
	set, err := s.agents.Set(r.Context(), *req.Agents)
	switch {
	case errors.Is(err, agents.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, agents.ErrConfigWrite):
		writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
	case err != nil:
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
	default:
		writeJSON(w, http.StatusOK, set)
	}
}

// handleAgentsStream upgrades to a WebSocket that streams the agent slot pool.
func (s *Server) handleAgentsStream(w http.ResponseWriter, r *http.Request) {
	if s.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	if !s.agentsReady(w) {
		return
	}
	conn, err := websocket.Accept(w, r, s.acceptOptions())
	if err != nil {
		return
	}
	s.hub.ServeAgents(conn.CloseRead(r.Context()), wsConn{conn}, s.agents.Agents)
}
