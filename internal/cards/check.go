package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/depends"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
)

// Check runs the card gate a card in doing is at, recording it as a finished gate run whose
// summary lists what is unmet. A pass moves the card to its next step. A fail sends it back to
// the column's action: after a human action no attempt is counted, since the human fixes the
// card and answers again; otherwise an attempt is counted as for a failed command.
func (s *Service) Check(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, col, d, err := s.inColumn(ctx, id)
	if err != nil {
		return err
	}
	st, ok := current(d.Board.Board, c)
	if !ok || st.Kind != board.Card || c.Running != "" {
		return fmt.Errorf("%w: card %s is not at a card gate in %s", ErrWrongPosition, c.ID, label(c.Position))
	}
	req := columnRequirements(col, c, d)
	g, _ := req.Gate(st.Name)
	if st.WaitsOnChildren() {
		children, err := openChildren(ctx, s.store.DB(), c.ProjectID, c.Board)
		if err != nil {
			return err
		}
		if n := children[c.ID]; n > 0 {
			s.log.InfoContext(ctx, "card waiting", "card", c.ID, "column", col.ID, "step", st.Name,
				"waiting", n, "reason", "children open")
			return ErrWaiting
		}
	}
	if len(g.Closed) > 0 {
		ds, err := s.depState(ctx, c)
		if err != nil {
			return err
		}
		if len(ds.WaitingOn) > 0 {
			s.log.InfoContext(ctx, "card waiting", "card", c.ID, "column", col.ID, "step", st.Name,
				"waiting", len(ds.WaitingOn), "reason", ds.Reason)
			return ErrWaiting
		}
	}
	unmet := req.Check(g, c.Fields, c.Body, c.Title)
	if len(g.Resolved) > 0 {
		all, err := s.boardCards(ctx, s.store.DB(), c.ProjectID, c.Board)
		if err != nil {
			return err
		}
		for _, f := range g.Resolved {
			for _, msg := range depends.Unresolved(all, c.ID, depends.ListRefs(c.Fields, f.Name)) {
				unmet = append(unmet, f.Name+": "+msg)
			}
			if f.Name == "depends_on" {
				if path := depends.Cycle(all, c.ID); path != "" {
					unmet = append(unmet, "depends_on: dependency cycle: "+path)
				}
			}
		}
	}

	from, attempt := c.Step, c.Attempts+1
	fromPos := c.Position
	rework := ""
	res := execute.Result{RunID: s.newID(), Outcome: execute.OK, ExitCode: -1, Summary: strings.Join(unmet, "\n")}
	switch {
	case len(unmet) == 0:
		c.Step++
	case col.Action != nil && col.Action.Type == board.Human:
		res.Outcome, c.Step = execute.Stuck, 0
	default:
		res.Outcome = execute.Stuck
		c.Step, c.Attempts, c.Failed, rework = failAttempt(c, col)
	}
	now := s.now().UTC()
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		at := now.Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, summary, log)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '')`,
			res.RunID, c.ID, c.ProjectID, col.ID, st.Name, KindGate, attempt, at, at, res.Outcome, res.Summary); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET step = ?, attempts = ?, failed = ?
			 WHERE id = ? AND column_id = ? AND sub_column = 'doing' AND step = ? AND failed = 0 AND run_id IS NULL
			 RETURNING id`, c.Step, c.Attempts, c.Failed, c.ID, col.ID, from).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrWrongPosition, c.ID)
		}
		if err != nil {
			return err
		}
		run := map[string]any{
			"run_id": res.RunID, "column": col.ID, "step": st.Name, "kind": KindGate, "attempt": attempt, "outcome": res.Outcome,
		}
		if len(unmet) > 0 {
			run["unmet"] = unmet
		}
		events := []event{{"run", run}}
		if rework != "" {
			if events, ws, err = s.applyRework(ctx, tx, &c, rework, events); err != nil {
				return err
			}
		}
		return addEvents(ctx, tx, c.ID, seq, now.Format(time.RFC3339), append(events, failedEvent(c)...))
	}); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "card checked", "card", c.ID, "column", col.ID, "step", st.Name, "outcome", res.Outcome,
		"unmet", len(unmet))
	s.logRework(ctx, c, fromPos, rework, ws)
	s.logFailure(ctx, c)
	s.notify(c.ProjectID)
	return nil
}

// columnRequirements is what col's card gates require of c under c's template.
func columnRequirements(col board.Column, c Card, d project.Definitions) requirements.Requirements {
	tmpl, found := d.Templates[c.Template]
	return requirements.For(col, c.Template, tmpl, found)
}

// jobRequirements is the JSON a command in col sees as `$HARNESS_REQUIREMENTS`, or "" when col
// has no card gates. When c's latest run was a failed card gate in col, what it found unmet is
// included so a retry can fix it, prefixed with the gate as `harness card check` prints it.
func jobRequirements(col board.Column, c Card, d project.Definitions) string {
	if len(col.CardGates()) == 0 {
		return ""
	}
	req := columnRequirements(col, c, d)
	if r := c.LastRun; r != nil && r.Column == col.ID && r.Outcome == execute.Stuck {
		if _, ok := req.Gate(r.Step); ok {
			for _, line := range strings.Split(r.Summary, "\n") {
				req.Unmet = append(req.Unmet, r.Step+": "+line)
			}
		}
	}
	return toJSON(req)
}
