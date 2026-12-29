package httpserver

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/report"
)

// Test seam — overridden in tests only.
var now = time.Now

// Reporter builds a board's card report for a date window.
type Reporter interface {
	Report(ctx context.Context, req report.Request) (report.Report, error)
}

// SetReport serves GET /report through r; until it is called the route is unavailable.
func (s *Server) SetReport(r Reporter) { s.report = r }

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	if s.report == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	q := r.URL.Query()
	projectName, boardID := q.Get("project"), q.Get("board")
	if strings.TrimSpace(projectName) == "" || strings.TrimSpace(boardID) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "project and board are required")
		return
	}
	to := now().UTC()
	if raw := q.Get("to"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "to must be RFC 3339")
			return
		}
		to = parsed
	}
	from := to.AddDate(0, 0, -30)
	if raw := q.Get("from"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "from must be RFC 3339")
			return
		}
		from = parsed
	}
	if !from.Before(to) {
		writeError(w, http.StatusBadRequest, "invalid_request", "from must be before to")
		return
	}
	rep, err := s.report.Report(r.Context(), report.Request{Project: projectName, Board: boardID, From: from, To: to})
	switch {
	case errors.Is(err, report.ErrInvalidRange):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, project.ErrUnknownProject):
		writeError(w, http.StatusNotFound, "unknown_project", err.Error())
	case errors.Is(err, project.ErrUnknownBoard):
		writeError(w, http.StatusNotFound, "unknown_board", err.Error())
	case errors.Is(err, project.ErrAmbiguousBoard):
		writeError(w, http.StatusConflict, "ambiguous_board", err.Error())
	case errors.Is(err, report.ErrInvalidBoard):
		writeError(w, http.StatusConflict, "invalid_board", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	default:
		writeJSON(w, http.StatusOK, toReport(rep))
	}
}

func toReport(rep report.Report) api.Report {
	out := api.Report{
		From:         rep.From,
		To:           rep.To,
		Columns:      append([]string{}, rep.Columns...),
		Markers:      []api.ReportMarker{},
		MarkersError: rep.MarkersError,
		DraftCount:   rep.DraftCount,
		Cards:        []api.ReportCard{},
	}
	for _, m := range rep.Markers {
		paths := make([]api.ReportMarkerPaths, 0, len(m.Paths))
		for _, p := range m.Paths {
			paths = append(paths, api.ReportMarkerPaths(p))
		}
		out.Markers = append(out.Markers, api.ReportMarker{
			Sha: m.SHA, At: m.At.UTC(), Subject: m.Subject, Paths: paths,
		})
	}
	for _, c := range rep.Cards {
		card := api.ReportCard{
			Id: c.ID, Title: c.Title, Kind: c.Kind, Estimate: c.Estimate, Priority: c.Priority,
			Column: c.Column, OpeningColumn: c.OpeningColumn, CreatedAt: c.CreatedAt,
			Events: []api.ReportEvent{}, Runs: []api.ReportRun{},
		}
		if c.SubColumn != "" {
			sub := c.SubColumn
			card.SubColumn = &sub
		}
		for _, e := range c.Events {
			card.Events = append(card.Events, api.ReportEvent{
				Kind: api.ReportEventKind(e.Kind), At: e.At, From: e.From,
				FromSubColumn: e.FromSubColumn, To: e.To, SubColumn: e.SubColumn,
				Column: e.Column, Pass: e.Pass, Note: e.Note,
			})
		}
		for _, run := range c.Runs {
			card.Runs = append(card.Runs, api.ReportRun{
				Column: run.Column, Step: run.Step, Kind: run.Kind, Attempt: run.Attempt,
				Outcome: run.Outcome, Model: run.Model, StartedAt: run.StartedAt, EndedAt: run.EndedAt,
				Summary: run.Summary,
			})
		}
		out.Cards = append(out.Cards, card)
	}
	return out
}
