// Package httpserver serves the sync HTTP API.
package httpserver

import (
	"encoding/json"
	"net/http"

	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// Server is the HTTP surface for the harness process.
type Server struct {
	Snapshot *runtime.Snapshot
	mux      *http.ServeMux
}

// New builds a server with GET /health registered.
func New(snap *runtime.Snapshot) *Server {
	s := &Server{Snapshot: snap, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /health", s.handleHealth)
	return s
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	h := s.Snapshot.Health()
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(h); err != nil {
		http.Error(w, `{"error":{"code":"encode_failed","message":"failed to encode health"}}`, http.StatusInternalServerError)
	}
}
