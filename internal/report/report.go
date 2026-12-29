// Package report reads a board's card history for a date window. It owns the query and the
// domain shape; callers map the result to their own wire types.
package report

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

var (
	// ErrInvalidRange: the requested window is empty or inverted.
	ErrInvalidRange = errors.New("invalid report range")
	// ErrInvalidBoard: the loaded board has errors, so its report cannot be built.
	ErrInvalidBoard = errors.New("invalid board")
)

// Definitions finds the board and templates a report needs; the project registry implements it.
type Definitions interface {
	Definitions(ctx context.Context, projectName, boardID string) (project.Definitions, error)
}

// Request names the board and the half-open window [From, To).
type Request struct {
	Project string
	Board   string
	From    time.Time
	To      time.Time
}

// Report is one board's history for a window, with its columns in declared order.
type Report struct {
	From         string
	To           string
	Columns      []string
	Markers      []Marker
	MarkersError string
	DraftCount   int
	Cards        []Card
}

// Marker is one commit on main inside the window that touched an instruction area.
type Marker struct {
	SHA     string
	At      time.Time
	Subject string
	Paths   []string
}

// Card is one card on the board with the events and runs that fall inside the window.
type Card struct {
	ID            string
	Title         string
	Kind          string
	Estimate      string
	Priority      string
	Column        string
	OpeningColumn string
	SubColumn     string
	CreatedAt     string
	Events        []Event
	Runs          []Run
}

// Event is one reportable card event with only the fields its kind carries.
type Event struct {
	Kind          string
	At            string
	From          string
	FromSubColumn string
	To            string
	SubColumn     string
	Column        string
	Pass          *bool
	Note          string
}

// Run is one run with the facts a report needs; no log or transcript.
type Run struct {
	Column    string
	Step      string
	Kind      string
	Attempt   int
	Outcome   string
	Model     string
	StartedAt string
	EndedAt   string
	Summary   string
}

// Service reads reports from the store and main's instruction markers from the project mirror.
type Service struct {
	store     *store.Store
	defs      Definitions
	mirror    Mirror
	markerGit MarkerGit
	log       *slog.Logger
}

// New builds a report service over the open store, a definitions reader, the pull-only mirror
// and the git history reader.
func New(st *store.Store, defs Definitions, mirror Mirror, markerGit MarkerGit, log *slog.Logger) *Service {
	return &Service{store: st, defs: defs, mirror: mirror, markerGit: markerGit, log: log}
}

// Query seams; tests replace them to fail a pass.
var (
	queryCards = func(ctx context.Context, db *sql.DB, projectID, boardID string) (*sql.Rows, error) {
		return db.QueryContext(ctx,
			`SELECT id, title, priority, created_at, column_id, COALESCE(sub_column, ''), fields
			 FROM cards WHERE project_id = ? AND board = ? ORDER BY created_at, id`,
			projectID, boardID)
	}
	queryEvents = func(ctx context.Context, db *sql.DB, projectID, boardID string) (*sql.Rows, error) {
		return db.QueryContext(ctx,
			`SELECT e.card_id, e.kind, e.at, e.detail
			 FROM card_events e JOIN cards c ON c.id = e.card_id
			 WHERE c.project_id = ? AND c.board = ?
			   AND e.kind IN ('transition', 'rework', 'failed', 'restart', 'answer')
			 ORDER BY e.card_id, e.at, e.id`,
			projectID, boardID)
	}
	queryRuns = func(ctx context.Context, db *sql.DB, projectID, boardID string) (*sql.Rows, error) {
		return db.QueryContext(ctx,
			`SELECT r.card_id, r.column_id, r.step, r.kind, r.attempt, COALESCE(r.outcome, ''),
			        r.model, r.started_at, COALESCE(r.ended_at, ''), COALESCE(r.summary, '')
			 FROM runs r JOIN cards c ON c.id = r.card_id
			 WHERE c.project_id = ? AND c.board = ?
			 ORDER BY r.card_id, r.started_at, r.id`,
			projectID, boardID)
	}
)

type cardRow struct {
	card    Card
	created time.Time
}

type eventRow struct {
	event Event
	at    time.Time
}

type runRow struct {
	run     Run
	started time.Time
}

// Report reads the board's cards, report events and runs, then applies the window in Go.
func (s *Service) Report(ctx context.Context, req Request) (Report, error) {
	if !req.From.Before(req.To) {
		return Report{}, ErrInvalidRange
	}
	d, err := s.defs.Definitions(ctx, req.Project, req.Board)
	if err != nil {
		return Report{}, err
	}
	if !d.Board.Valid() {
		return Report{}, fmt.Errorf("%w: board %q has errors", ErrInvalidBoard, req.Board)
	}
	out := Report{
		From:    req.From.UTC().Format(time.RFC3339Nano),
		To:      req.To.UTC().Format(time.RFC3339Nano),
		Columns: make([]string, 0, len(d.Board.Board.Columns)),
		Markers: []Marker{},
		Cards:   []Card{},
	}
	for _, col := range d.Board.Board.Columns {
		out.Columns = append(out.Columns, col.ID)
	}

	cards, err := readCards(ctx, s.store.DB(), d.Project.ID, req.Board)
	if err != nil {
		return Report{}, err
	}
	events, err := readEvents(ctx, s.store.DB(), d.Project.ID, req.Board)
	if err != nil {
		return Report{}, err
	}
	runs, err := readRuns(ctx, s.store.DB(), d.Project.ID, req.Board)
	if err != nil {
		return Report{}, err
	}

	from, to := req.From, req.To
	for _, c := range cards {
		cardEvents := events[c.card.ID]
		if c.card.Column == "draft" && c.created.Before(to) {
			hasTransition := false
			for _, e := range cardEvents {
				if e.event.Kind == "transition" {
					hasTransition = true
					break
				}
			}
			if !hasTransition {
				out.DraftCount++
			}
		}
		inWindow := false
		for _, e := range cardEvents {
			if !e.at.Before(from) && e.at.Before(to) {
				inWindow = true
				break
			}
		}
		included := inWindow
		if !included && !c.created.After(from) {
			latest := ""
			hasTransition := false
			for _, e := range cardEvents {
				if e.event.Kind == "transition" && !e.at.After(from) {
					latest, hasTransition = e.event.To, true
				}
			}
			included = !hasTransition || latest != "closed"
		}
		if !included {
			continue
		}
		card := c.card
		card.OpeningColumn = openingColumn(c.card.Column, cardEvents, from)
		card.Events = []Event{}
		for _, e := range cardEvents {
			if !e.at.Before(from) && e.at.Before(to) {
				card.Events = append(card.Events, e.event)
			}
		}
		card.Runs = []Run{}
		for _, r := range runs[c.card.ID] {
			if !r.started.Before(from) && r.started.Before(to) {
				card.Runs = append(card.Runs, r.run)
			}
		}
		out.Cards = append(out.Cards, card)
	}
	s.attachMarkers(ctx, req, &out)
	return out, nil
}

// openingColumn finds the column a card held just before the window's events by walking its
// loaded events in reverse from the stored current column.
func openingColumn(current string, events []eventRow, from time.Time) string {
	opening := current
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.at.Before(from) {
			continue
		}
		switch e.event.Kind {
		case "transition":
			if e.event.From != "" {
				opening = e.event.From
			}
		case "rework":
			opening = e.event.Column
		}
	}
	return opening
}

func readCards(ctx context.Context, db *sql.DB, projectID, boardID string) ([]cardRow, error) {
	rows, err := queryCards(ctx, db, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []cardRow
	for rows.Next() {
		var c Card
		var created, fieldsJSON string
		if err := rows.Scan(&c.ID, &c.Title, &c.Priority, &created, &c.Column, &c.SubColumn, &fieldsJSON); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, created)
		if err != nil {
			continue
		}
		var fields map[string]any
		_ = json.Unmarshal([]byte(fieldsJSON), &fields)
		c.Kind = stringField(fields, "kind")
		c.Estimate = stringField(fields, "estimate")
		c.CreatedAt = created
		out = append(out, cardRow{card: c, created: at})
	}
	return out, rows.Err()
}

func readEvents(ctx context.Context, db *sql.DB, projectID, boardID string) (map[string][]eventRow, error) {
	rows, err := queryEvents(ctx, db, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]eventRow{}
	for rows.Next() {
		var cardID, kind, atRaw, rawDetail string
		if err := rows.Scan(&cardID, &kind, &atRaw, &rawDetail); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, atRaw)
		if err != nil {
			continue
		}
		var detail map[string]any
		_ = json.Unmarshal([]byte(rawDetail), &detail)
		out[cardID] = append(out[cardID], eventRow{event: projectEvent(kind, atRaw, detail), at: at})
	}
	return out, rows.Err()
}

func readRuns(ctx context.Context, db *sql.DB, projectID, boardID string) (map[string][]runRow, error) {
	rows, err := queryRuns(ctx, db, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]runRow{}
	for rows.Next() {
		var cardID, startedRaw, endedRaw, summaryRaw string
		var r Run
		if err := rows.Scan(&cardID, &r.Column, &r.Step, &r.Kind, &r.Attempt, &r.Outcome, &r.Model, &startedRaw, &endedRaw, &summaryRaw); err != nil {
			return nil, err
		}
		started, err := time.Parse(time.RFC3339Nano, startedRaw)
		if err != nil {
			continue
		}
		if endedRaw != "" {
			if _, err := time.Parse(time.RFC3339Nano, endedRaw); err != nil {
				continue
			}
		}
		r.StartedAt, r.EndedAt, r.Summary = startedRaw, endedRaw, redactReportText(summaryRaw)
		out[cardID] = append(out[cardID], runRow{run: r, started: started})
	}
	return out, rows.Err()
}

func projectEvent(kind, at string, detail map[string]any) Event {
	e := Event{Kind: kind, At: at}
	switch kind {
	case "transition":
		e.From = stringField(detail, "from")
		e.FromSubColumn = stringField(detail, "from_sub_column")
		e.To = stringField(detail, "to")
		e.SubColumn = stringField(detail, "sub_column")
	case "rework":
		e.Column = stringField(detail, "column")
		e.To = stringField(detail, "to")
	case "failed":
		e.Column = stringField(detail, "column")
	case "restart":
		e.Column = stringField(detail, "column")
		e.FromSubColumn = stringField(detail, "from_sub_column")
		e.To = stringField(detail, "to")
	case "answer":
		e.Column = stringField(detail, "column")
		e.Note = redactReportText(stringField(detail, "note"))
		switch stringField(detail, "outcome") {
		case "pass":
			pass := true
			e.Pass = &pass
		case "fail":
			pass := false
			e.Pass = &pass
		}
	}
	return e
}

func stringField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// redactReportText strips credentials from each line of free text while keeping its line structure.
func redactReportText(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = githubrepo.RedactText(line)
	}
	return strings.Join(lines, "\n")
}
