package overview

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/graeme-lockley/ai-harness/internal/depends"
)

// Query seams; tests replace them to fail a pass or force a scan error.
var (
	queryCards = func(ctx context.Context, db *sql.DB, projectID string) (*sql.Rows, error) {
		return db.QueryContext(ctx,
			`SELECT id, board, title, column_id, COALESCE(sub_column, ''), step, rank, attempts, failed,
			        COALESCE(run_id, ''), COALESCE(parent_id, ''), fields, created_at
			 FROM cards WHERE project_id = ? ORDER BY board, column_id, COALESCE(sub_column, ''), rank, id`, projectID)
	}
	queryEvents = func(ctx context.Context, db *sql.DB, projectID string) (*sql.Rows, error) {
		return db.QueryContext(ctx,
			`SELECT e.card_id, e.kind, e.at, e.detail
			 FROM card_events e JOIN cards c ON c.id = e.card_id
			 WHERE c.project_id = ? ORDER BY e.at, e.id`, projectID)
	}
	queryRuns = func(ctx context.Context, db *sql.DB, projectID string) (*sql.Rows, error) {
		return db.QueryContext(ctx,
			`SELECT id, card_id, step, COALESCE(outcome, ''), started_at, COALESCE(ended_at, ''), model, log
			 FROM runs WHERE project_id = ? ORDER BY started_at DESC, rowid DESC`, projectID)
	}
)

// storedCard is one cards row as overview reads it; body is never selected.
type storedCard struct {
	ID        string
	Board     string
	Title     string
	Column    string
	SubColumn string
	Step      int
	Rank      int
	Attempts  int
	Failed    bool
	Running   bool
	RunID     string
	ParentID  string
	Kind      string
	CreatedAt string
	DependsOn []string
}

// storedEvent is one card_events row as overview reads it.
type storedEvent struct {
	CardID string
	Kind   string
	At     string
	Detail string
}

// storedRun is one runs row as overview reads it; summary is never selected.
type storedRun struct {
	ID        string
	CardID    string
	Step      string
	Outcome   string
	StartedAt string
	EndedAt   string
	Model     string
	Log       string
}

// projectData is one project's cards, events, runs and derived relation state.
type projectData struct {
	projectID string
	name      string
	cards     []storedCard
	events    []storedEvent
	runs      []storedRun
	byID      map[string]*storedCard
	children  map[string]int
	deps      map[string]depends.State
}

// loadProjectData reads every card, event and run of one project in bounded queries,
// never selecting card body or run summary.
func (s *Service) loadProjectData(ctx context.Context, projectID, name string) (*projectData, error) {
	d := &projectData{projectID: projectID, name: name, byID: map[string]*storedCard{}, children: map[string]int{}}
	cards, err := s.readCards(ctx, projectID)
	if err != nil {
		return nil, err
	}
	d.cards = cards
	for i := range d.cards {
		d.byID[d.cards[i].ID] = &d.cards[i]
	}
	if d.events, err = s.readEvents(ctx, projectID); err != nil {
		return nil, err
	}
	if d.runs, err = s.readRuns(ctx, projectID); err != nil {
		return nil, err
	}
	all := make([]depends.Card, len(d.cards))
	for i, c := range d.cards {
		all[i] = depends.Card{ID: c.ID, Title: c.Title, Column: c.Column, SubColumn: c.SubColumn,
			DependsOn: c.DependsOn, Failed: c.Failed}
	}
	d.deps = depends.Resolve(all)
	for _, c := range d.cards {
		if c.ParentID == "" {
			continue
		}
		parent, ok := d.byID[c.ParentID]
		if !ok {
			continue
		}
		if c.Column != "closed" {
			d.children[parent.ID]++
		}
	}
	return d, nil
}

func (s *Service) readCards(ctx context.Context, projectID string) ([]storedCard, error) {
	rows, err := queryCards(ctx, s.st.DB(), projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedCard
	for rows.Next() {
		var c storedCard
		var fields string
		if err := rows.Scan(&c.ID, &c.Board, &c.Title, &c.Column, &c.SubColumn, &c.Step, &c.Rank,
			&c.Attempts, &c.Failed, &c.RunID, &c.ParentID, &fields, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.Running = c.RunID != ""
		var parsed map[string]any
		if err := json.Unmarshal([]byte(fields), &parsed); err != nil {
			return nil, fmt.Errorf("card %s fields: %w", c.ID, err)
		}
		c.DependsOn = depends.Declared(parsed)
		if v, ok := parsed["kind"]; ok && v != nil {
			c.Kind = fmt.Sprint(v)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) readEvents(ctx context.Context, projectID string) ([]storedEvent, error) {
	rows, err := queryEvents(ctx, s.st.DB(), projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedEvent
	for rows.Next() {
		var e storedEvent
		if err := rows.Scan(&e.CardID, &e.Kind, &e.At, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) readRuns(ctx context.Context, projectID string) ([]storedRun, error) {
	rows, err := queryRuns(ctx, s.st.DB(), projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedRun
	for rows.Next() {
		var r storedRun
		if err := rows.Scan(&r.ID, &r.CardID, &r.Step, &r.Outcome, &r.StartedAt, &r.EndedAt, &r.Model, &r.Log); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
