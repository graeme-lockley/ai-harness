package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/session"
)

type sessionStatusMessage struct {
	Type string                   `json:"type"`
	TS   string                   `json:"ts"`
	Data api.ProjectSessionStatus `json:"data"`
}

type sessionEntryData struct {
	Entry     api.TranscriptEntry `json:"entry"`
	Truncated bool                `json:"truncated,omitempty"`
}

type sessionEntryMessage struct {
	Type string           `json:"type"`
	TS   string           `json:"ts"`
	Data sessionEntryData `json:"data"`
}

func streamTS() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func statusUpdateMessage(status api.ProjectSessionStatus) []byte {
	data, _ := json.Marshal(sessionStatusMessage{Type: "status", TS: streamTS(), Data: status})
	return data
}

func entryUpdateMessage(entry api.TranscriptEntry, truncated bool) []byte {
	data, _ := json.Marshal(sessionEntryMessage{
		Type: "entry", TS: streamTS(), Data: sessionEntryData{Entry: entry, Truncated: truncated},
	})
	return data
}

// forwardSessionUpdates converts session updates into wire messages. It closes out only when
// src ends, because ServePush reads a closed feed as the source dropping a slow subscriber; on
// a cancelled ctx it returns with out open, so a client close is logged as the client's.
func forwardSessionUpdates(ctx context.Context, out chan<- []byte, src <-chan session.Update) {
	for {
		select {
		case u, ok := <-src:
			if !ok {
				close(out)
				return
			}
			var msg []byte
			switch {
			case u.Status != nil:
				msg = statusUpdateMessage(*u.Status)
			case u.Entry != nil:
				msg = entryUpdateMessage(*u.Entry, false)
			default:
				continue
			}
			select {
			case out <- msg:
			case <-ctx.Done():
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// handleSessionStream upgrades to a WebSocket that sends the session status, replays the
// bounded transcript, then follows live entry and status updates. The request and the
// subscription are checked before the upgrade.
func (s *Server) handleSessionStream(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil || s.hub == nil {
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
	snap, updates, unwatch, err := s.sessions.Watch(r.Context(), project, board)
	if writeSessionError(w, err) {
		return
	}
	defer unwatch()
	conn, err := websocket.Accept(w, r, s.acceptOptions())
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(conn.CloseRead(r.Context()))
	initial := make([][]byte, 0, 1+len(snap.Entries))
	initial = append(initial, statusUpdateMessage(snap.Status))
	for i, entry := range snap.Entries {
		initial = append(initial, entryUpdateMessage(entry, snap.Truncated && i == 0))
	}
	out := make(chan []byte)
	done := make(chan struct{})
	go func() {
		defer close(done)
		forwardSessionUpdates(ctx, out, updates)
	}()
	s.hub.ServePush(ctx, wsConn{conn}, boardstream.PushFeed{
		Attrs:   []any{"stream", "session", "project", project, "board", board},
		Initial: initial,
		Updates: out,
	})
	cancel()
	unwatch()
	<-done
}
