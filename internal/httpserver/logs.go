package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/runner"
)

// MaxLogRead is the most bytes GET /logs returns, and its default.
const MaxLogRead = 1 << 20

// Test seams — overridden in tests only.
var (
	statFile       = (*os.File).Stat
	createTempFile = os.CreateTemp
	renameFile     = os.Rename
)

// RunLogs finds run logs and how their runs ended.
type RunLogs interface {
	RunLog(ctx context.Context, ref string, slot *int) (cards.LogRun, error)
	RunLogByID(ctx context.Context, id string) (cards.LogRun, error)
	RunEnded(ctx context.Context, id string) (outcome string, ended bool, err error)
	RecordTranscript(ctx context.Context, id, path string) error
}

// SetLogs serves GET /logs and the log stream through l; until it is called they are
// unavailable.
func (s *Server) SetLogs(l RunLogs) { s.logs = l }

// findLog resolves the card or slot query to a run log, or writes the error and is false.
func (s *Server) findLog(w http.ResponseWriter, r *http.Request) (cards.LogRun, bool) {
	if s.logs == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return cards.LogRun{}, false
	}
	q := r.URL.Query()
	card, slotArg, runID := q.Get("card"), q.Get("slot"), q.Get("run")
	var slot *int
	if slotArg != "" {
		if n, err := strconv.Atoi(slotArg); err == nil && n >= 0 {
			slot = &n
		}
	}
	chosen := 0
	for _, v := range []string{card, slotArg, runID} {
		if v != "" {
			chosen++
		}
	}
	if chosen != 1 || (slotArg != "" && slot == nil) {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"exactly one of card (a card GUID or prefix), slot (an index >= 0) and run (a run id) is required")
		return cards.LogRun{}, false
	}
	var run cards.LogRun
	var err error
	if runID != "" {
		run, err = s.logs.RunLogByID(r.Context(), runID)
	} else {
		run, err = s.logs.RunLog(r.Context(), card, slot)
	}
	switch {
	case errors.Is(err, cards.ErrCardNotFound):
		writeError(w, http.StatusNotFound, "card_not_found", err.Error())
	case errors.Is(err, cards.ErrSlotFree):
		writeError(w, http.StatusNotFound, "slot_free", err.Error())
	case errors.Is(err, cards.ErrRunNotFound):
		writeError(w, http.StatusNotFound, "run_not_found", err.Error())
	case errors.Is(err, cards.ErrNoRunLog):
		writeError(w, http.StatusNotFound, "no_run_log", err.Error())
	case errors.Is(err, cards.ErrAmbiguousCard):
		writeError(w, http.StatusConflict, "ambiguous_card", err.Error())
	case err != nil:
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
	default:
		return run, true
	}
	return cards.LogRun{}, false
}

func (s *Server) handleReadLog(w http.ResponseWriter, r *http.Request) {
	format := api.RunLogReadFormat(r.URL.Query().Get("format"))
	if format == "" {
		format = api.RunLogReadFormatText
	}
	if !format.Valid() {
		writeError(w, http.StatusBadRequest, "invalid_request", "format must be text or transcript")
		return
	}
	limit := MaxLogRead
	if arg := r.URL.Query().Get("limit"); arg != "" {
		n, err := strconv.Atoi(arg)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "invalid_request", "limit must be an integer >= 1")
			return
		}
		limit = min(n, MaxLogRead)
	}
	run, ok := s.findLog(w, r)
	if !ok {
		return
	}
	out := api.RunLogRead{Card: run.Card, Run: run.Run, Step: run.Step, Running: run.Running,
		Format: api.RunLogReadFormatText, Entries: []api.TranscriptEntry{}}
	if format == api.RunLogReadFormatTranscript {
		if run.Transcript == "" && !run.Running {
			path, ok, err := s.transcriptPath(r.Context(), run)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal", err.Error())
				return
			}
			if ok {
				run.Transcript = path
			}
		}
		if run.Transcript != "" {
			out.Format = api.RunLogReadFormatTranscript
			if err := readTranscript(run.Transcript, &out); err != nil {
				writeError(w, http.StatusInternalServerError, "internal", err.Error())
				return
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
	}
	if err := readTail(run.Path, int64(limit), &out); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// transcriptPath rebuilds run's transcript from its saved events on first read, caches it beside
// the log and records it on the run. An absent events file means the run has no transcript: ok
// is false and the caller falls back to the text log.
func (s *Server) transcriptPath(ctx context.Context, run cards.LogRun) (path string, ok bool, err error) {
	events, err := os.Open(execute.EventsFile(run.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer events.Close()
	start, err := time.Parse(time.RFC3339Nano, run.StartedAt)
	if err != nil {
		return "", false, err
	}
	end, err := time.Parse(time.RFC3339Nano, run.EndedAt)
	if err != nil {
		return "", false, err
	}
	target := execute.TranscriptFile(run.Path)
	tmp, err := createTempFile(filepath.Dir(target), ".transcript-*")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(tmp.Name())
	n, err := runner.RebuildTranscript(events, tmp, start, end)
	if err != nil {
		_ = tmp.Close()
		return "", false, err
	}
	_ = tmp.Close()
	if err := renameFile(tmp.Name(), target); err != nil {
		return "", false, err
	}
	if err := s.logs.RecordTranscript(ctx, run.Run, target); err != nil {
		return "", false, err
	}
	s.log.InfoContext(ctx, "transcript rebuilt", "run", run.Run, "card", run.Card, "entries", n)
	return target, true, nil
}

// readTranscript reads the whole transcript at path into out. A transcript not yet created is
// empty; a malformed line fails the read.
func readTranscript(path string, out *api.RunLogRead) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	out.Size = int64(len(b))
	for _, line := range bytes.Split(b, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var e api.TranscriptEntry
		if err := json.Unmarshal(line, &e); err != nil {
			return err
		}
		if e.At == "" || !e.Kind.Valid() {
			return errors.New("malformed transcript entry")
		}
		out.Entries = append(out.Entries, e)
	}
	return nil
}

// readTail reads at most the last limit bytes of the log at path into out. When that starts part
// way through a line, the line is dropped unless nothing follows it. A log not yet created is
// empty.
func readTail(path string, limit int64, out *api.RunLogRead) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := statFile(f)
	if err != nil {
		return err
	}
	out.Size = info.Size()
	start := max(0, out.Size-limit)
	b, err := io.ReadAll(io.NewSectionReader(f, start, out.Size-start))
	if err != nil {
		return err
	}
	if start > 0 {
		out.Truncated = true
		if i := bytes.IndexByte(b, '\n'); i >= 0 && i+1 < len(b) {
			b = b[i+1:]
		}
	}
	out.Content = string(b)
	return nil
}

// handleLogStream upgrades to a WebSocket that follows a run log from its start until the run
// ends. The request is checked before the upgrade, so a bad one gets an ordinary error response.
// format=transcript follows an agent run's transcript entries and falls back to the text log on
// a command or land run.
func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	format := api.RunLogReadFormat(r.URL.Query().Get("format"))
	if format == "" {
		format = api.RunLogReadFormatText
	}
	if !format.Valid() {
		writeError(w, http.StatusBadRequest, "invalid_request", "format must be text or transcript")
		return
	}
	if s.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	run, ok := s.findLog(w, r)
	if !ok {
		return
	}
	conn, err := websocket.Accept(w, r, s.acceptOptions())
	if err != nil {
		return
	}
	spec := boardstream.LogRun{
		Card: run.Card, Run: run.Run, Path: run.Path, Transcript: run.Transcript,
		Ended: func(ctx context.Context) (string, bool, error) { return s.logs.RunEnded(ctx, run.Run) },
	}
	if format == api.RunLogReadFormatTranscript && run.Transcript != "" {
		s.hub.FollowTranscript(conn.CloseRead(r.Context()), wsConn{conn}, spec)
		return
	}
	s.hub.FollowLog(conn.CloseRead(r.Context()), wsConn{conn}, spec)
}
