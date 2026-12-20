package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// Run kinds.
const (
	KindAction  = "action"
	KindGate    = "gate"
	KindPublish = "publish"
)

// Interrupted is the outcome of a run the server stopped before it reported.
const Interrupted = "interrupted"

// Workspaces says where command steps run: at most Agents workspaces per project under Dir
// (`$SYSTEM_HOME/workspaces`), with run logs under Runs (`$SYSTEM_HOME/runs`).
type Workspaces struct {
	Agents int
	Dir    string
	Runs   string
}

// SetWorkspaces configures workspaces; until it is called no workspace can be bound.
func (s *Service) SetWorkspaces(w Workspaces) { s.ws = w }

// FreeWorkspaces is how many more of a project's cards can be bound to a workspace.
func (s *Service) FreeWorkspaces(ctx context.Context, projectID string) (int, error) {
	var bound int
	if err := s.store.DB().QueryRowContext(ctx,
		`SELECT COUNT(card_id) FROM workspaces WHERE project_id = ?`, projectID).Scan(&bound); err != nil {
		return 0, err
	}
	return max(0, s.ws.Agents-bound), nil
}

// bind gives c an idle workspace of its project, or a new one while the project has fewer
// than Agents, marked to be freshened before its first run.
func (s *Service) bind(ctx context.Context, tx *sql.Tx, c Card) (string, error) {
	var bound, total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(card_id), COUNT(*) FROM workspaces WHERE project_id = ?`,
		c.ProjectID).Scan(&bound, &total); err != nil {
		return "", err
	}
	if bound >= s.ws.Agents {
		return "", fmt.Errorf("%w: %s has %d of %d workspaces bound", ErrNoWorkspace, c.ProjectName, bound, s.ws.Agents)
	}
	var name string
	err := tx.QueryRowContext(ctx,
		`UPDATE workspaces SET card_id = ?, freshen = 1
		 WHERE project_id = ? AND name = (SELECT name FROM workspaces WHERE project_id = ? AND card_id IS NULL ORDER BY name LIMIT 1)
		 RETURNING name`, c.ID, c.ProjectID, c.ProjectID).Scan(&name)
	if !errors.Is(err, sql.ErrNoRows) {
		return name, err
	}
	name = fmt.Sprintf("ws%d", total+1)
	_, err = tx.ExecContext(ctx, `INSERT INTO workspaces (project_id, name, dir, card_id, freshen) VALUES (?, ?, ?, ?, 1)`,
		c.ProjectID, name, filepath.Join(s.ws.Dir, filepath.FromSlash(c.ProjectName), name), c.ID)
	return name, err
}

// release frees the workspace bound to a card, returning its name, or "" when it had none.
func release(ctx context.Context, tx *sql.Tx, cardID string) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, `UPDATE workspaces SET card_id = NULL WHERE card_id = ? RETURNING name`, cardID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// commandStep is the command c is waiting to run: its current step in doing, or the column's
// command publish in done.
func commandStep(b board.Board, col board.Column, c Card) (board.Step, string, bool) {
	if c.Failed || c.Running != "" {
		return board.Step{}, "", false
	}
	if c.Position.SubColumn == Done {
		st, ok := col.PublishCommand()
		return st, KindPublish, ok && col.Workable()
	}
	st, ok := current(b, c)
	kind := KindGate
	if st.Name == board.ActionStep {
		kind = KindAction
	}
	return st, kind, ok && st.Kind == board.Command
}

// Dispatch records a run of the command a card is waiting on and returns the job to run it in
// the card's workspace. The run stays in flight until Complete.
func (s *Service) Dispatch(ctx context.Context, id string) (execute.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, col, b, err := s.inColumn(ctx, id)
	if err != nil {
		return execute.Job{}, err
	}
	st, kind, ok := commandStep(b, col, c)
	if !ok {
		return execute.Job{}, fmt.Errorf("%w: card %s is not waiting on a command in %s", ErrWrongPosition, c.ID, label(c.Position))
	}
	d, _ := s.defs.Lookup(ctx, c.ProjectID, c.Board)
	job := execute.Job{
		RunID: s.newID(), Card: c.ID, Step: st.Name, Run: st.Run, Timeout: st.Timeout,
		Remote: d.Remote, Branch: branch(c.Facts), Content: c.File, Facts: c.Facts,
	}
	job.Log = filepath.Join(s.ws.Runs, filepath.FromSlash(c.ProjectName), c.ID, job.RunID+".log")
	var ws string
	at := s.now().UTC()
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx, `SELECT name, dir, freshen FROM workspaces WHERE card_id = ?`, c.ID).
			Scan(&ws, &job.Workspace, &job.Freshen)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s holds no workspace", ErrNoWorkspace, c.ID)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			job.RunID, c.ID, c.ProjectID, col.ID, st.Name, kind, c.Attempts+1, at.Format(time.RFC3339Nano), job.Log); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx,
			`UPDATE cards SET run_id = ? WHERE id = ? AND column_id = ? AND sub_column = ? AND step = ? AND failed = 0 AND run_id IS NULL
			 RETURNING id`, job.RunID, c.ID, col.ID, c.Position.SubColumn, c.Step).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrWrongPosition, c.ID)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE workspaces SET freshen = 0 WHERE card_id = ?`, c.ID); err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, at.Format(time.RFC3339), []event{{"run", map[string]any{
			"run_id": job.RunID, "column": col.ID, "step": st.Name, "kind": kind, "attempt": c.Attempts + 1,
		}}})
	}); err != nil {
		return execute.Job{}, err
	}
	s.log.InfoContext(ctx, "run started", "card", c.ID, "run_id", job.RunID, "column", col.ID, "step", st.Name,
		"kind", kind, "attempt", c.Attempts+1, "workspace", ws)
	return job, nil
}

// branch is the branch a card's workspace works on: the one an action recorded in
// `facts.branch`, else main.
func branch(facts map[string]any) string {
	if b, ok := facts["branch"].(string); ok && b != "" {
		return b
	}
	return "main"
}

// Complete ends a run in flight. The card file the command left is taken back as an edit (the
// fixed header kept) and its facts are merged. ok moves the card to its next step, or for a
// publish to published, releasing its workspace; anything else counts an attempt as Answer's
// fail does.
func (s *Service) Complete(ctx context.Context, res execute.Result) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cardID, step, kind, started string
	err := s.store.DB().QueryRowContext(ctx,
		`SELECT card_id, step, kind, started_at FROM runs WHERE id = ? AND ended_at IS NULL`, res.RunID).
		Scan(&cardID, &step, &kind, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: run %s is not in flight", ErrWrongPosition, res.RunID)
	}
	if err != nil {
		return err
	}
	c, col, _, err := s.inColumn(ctx, cardID)
	if err != nil {
		return err
	}
	from := c.Position

	harvested := false
	if res.Content != "" && res.Content != c.File {
		if front, body, err := cardfile.Parse([]byte(res.Content)); err != nil {
			s.log.WarnContext(ctx, "card harvest refused", "card", c.ID, "run_id", res.RunID, "err", err)
		} else {
			c.Header, c.Fields, _ = cardfile.Apply(c.Header, front)
			c.Body, harvested = body, true
		}
	}
	for k, v := range res.Facts {
		c.Facts[k] = v
	}
	switch {
	case res.Outcome == execute.OK && kind == KindPublish:
		c.Position, c.Step, c.Attempts = Position{Column: col.ID, SubColumn: Published}, 0, 0
	case res.Outcome == execute.OK:
		c.Step++
	default:
		c.Step, c.Attempts, c.Failed = miss(c, col)
	}
	moved := c.Position != from

	now := s.now().UTC()
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		if _, err := tx.ExecContext(ctx,
			`UPDATE runs SET ended_at = ?, outcome = ?, exit_code = ?, summary = ? WHERE id = ?`,
			now.Format(time.RFC3339Nano), res.Outcome, exitCode(res.ExitCode), res.Summary, res.RunID); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET title = ?, priority = ?, fields = ?, body = ?, revision = revision + ?, facts = ?,
			        step = ?, attempts = ?, failed = ?, run_id = NULL, sub_column = ?,
			        rank = CASE WHEN ? THEN `+nextRank+` ELSE rank END
			 WHERE id = ? AND run_id = ? RETURNING revision, rank`,
			c.Title, c.Priority, toJSON(c.Fields), c.Body, harvested, toJSON(c.Facts),
			c.Step, c.Attempts, c.Failed, c.Position.SubColumn,
			moved, c.ProjectID, c.Board, c.Position.Column, c.Position.SubColumn,
			c.ID, res.RunID).Scan(&c.Revision, &c.Rank)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s is not running %s", ErrWrongPosition, c.ID, res.RunID)
		}
		if err != nil {
			return err
		}
		events := []event{{"run", map[string]any{
			"run_id": res.RunID, "column": col.ID, "step": step, "outcome": res.Outcome, "exit_code": res.ExitCode,
		}}}
		if harvested {
			events = append(events, event{"content", map[string]any{"revision": c.Revision}})
		}
		if moved {
			if ws, err = release(ctx, tx, c.ID); err != nil {
				return err
			}
			events = append(events, event{"transition", map[string]any{
				"from": from.Column, "from_sub_column": from.SubColumn, "to": c.Position.Column, "sub_column": c.Position.SubColumn,
			}})
		}
		return addEvents(ctx, tx, c.ID, seq, now.Format(time.RFC3339), append(events, failure(c)...))
	}); err != nil {
		return err
	}
	begun, _ := time.Parse(time.RFC3339Nano, started)
	s.log.InfoContext(ctx, "run finished", "card", c.ID, "run_id", res.RunID, "step", step, "outcome", res.Outcome,
		"exit_code", res.ExitCode, "duration_ms", now.Sub(begun).Milliseconds())
	if harvested {
		s.log.InfoContext(ctx, "card edited", "card", c.ID, "revision", c.Revision)
	}
	if moved {
		s.log.InfoContext(ctx, "card moved", "card", c.ID, "from", label(from), "to", label(c.Position))
	}
	if ws != "" {
		s.log.InfoContext(ctx, "workspace released", "project", c.ProjectName, "card", c.ID, "workspace", ws)
	}
	s.logFailure(ctx, c)
	s.notify(c.ProjectID)
	return nil
}

// exitCode stores -1 (did not run or did not exit) as no exit code.
func exitCode(code int) any {
	if code < 0 {
		return nil
	}
	return code
}

// Restart sends a failed card to the bottom of its column's ready with its attempts cleared,
// releasing its workspace.
func (s *Service) Restart(ctx context.Context, ref string) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	if !c.Failed {
		return Card{}, fmt.Errorf("%w: card %s is in %s and has not failed", ErrNotFailed, c.ID, label(c.Position))
	}
	from := c.Position
	c.Position.SubColumn, c.Step, c.Attempts, c.Failed = Ready, 0, 0, false
	at := s.now().UTC().Format(time.RFC3339)
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		ws, err = s.requeue(ctx, tx, seq, at, c, from, `failed = 1`, event{"restart", map[string]any{
			"column": c.Position.Column, "from_sub_column": from.SubColumn,
		}})
		return err
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card restarted", "card", c.ID, "column", c.Position.Column)
	s.logReleased(ctx, c, ws)
	s.notify(c.ProjectID)
	s.decorate(ctx, &c)
	return c, nil
}

// requeue moves c from `from` to the bottom of its column's ready, cleared to start again, when
// the card still matches cond, and releases its workspace.
func (s *Service) requeue(ctx context.Context, tx *sql.Tx, seq int64, at string, c Card, from Position, cond string, ev event) (string, error) {
	err := tx.QueryRowContext(ctx,
		`UPDATE cards SET sub_column = 'ready', rank = `+nextRank+`, step = 0, attempts = 0, failed = 0, run_id = NULL
		 WHERE id = ? AND sub_column = ? AND `+cond+` RETURNING rank`,
		c.ProjectID, c.Board, c.Position.Column, Ready, c.ID, from.SubColumn).Scan(new(int))
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: card %s moved", ErrNotFailed, c.ID)
	}
	if err != nil {
		return "", err
	}
	ws, err := release(ctx, tx, c.ID)
	if err != nil {
		return "", err
	}
	return ws, addEvents(ctx, tx, c.ID, seq, at, []event{ev})
}

func (s *Service) logReleased(ctx context.Context, c Card, ws string) {
	if ws != "" {
		s.log.InfoContext(ctx, "workspace released", "project", c.ProjectName, "card", c.ID, "workspace", ws)
	}
}

// Requeue recovers from a stop with runs in flight: each such run is marked interrupted and its
// card goes back to the bottom of its column's ready, releasing its workspace. The server calls
// it before the coordinator starts.
func (s *Service) Requeue(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT c.id, c.project_id, p.name, c.board, c.column_id, c.sub_column, r.id, r.step
		 FROM cards c JOIN runs r ON r.id = c.run_id JOIN projects p ON p.id = c.project_id ORDER BY c.rank, c.id`)
	if err != nil {
		return err
	}
	type inFlight struct {
		c         Card
		run, step string
	}
	var found []inFlight
	for rows.Next() {
		var f inFlight
		if err := rows.Scan(&f.c.ID, &f.c.ProjectID, &f.c.ProjectName, &f.c.Board, &f.c.Position.Column,
			&f.c.Position.SubColumn, &f.run, &f.step); err != nil {
			rows.Close()
			return err
		}
		found = append(found, f)
	}
	rows.Close()
	for _, f := range found {
		c, from := f.c, f.c.Position
		c.Position.SubColumn = Ready
		now := s.now().UTC()
		var ws string
		if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
			if _, err := tx.ExecContext(ctx, `UPDATE runs SET ended_at = ?, outcome = ? WHERE id = ?`,
				now.Format(time.RFC3339Nano), Interrupted, f.run); err != nil {
				return err
			}
			ws, err = s.requeue(ctx, tx, seq, now.Format(time.RFC3339), c, from, `run_id IS NOT NULL`, event{"run", map[string]any{
				"run_id": f.run, "column": c.Position.Column, "step": f.step, "outcome": Interrupted,
			}})
			return err
		}); err != nil {
			return err
		}
		s.log.WarnContext(ctx, "run interrupted", "card", c.ID, "run_id", f.run, "step", f.step)
		s.log.InfoContext(ctx, "card moved", "card", c.ID, "from", label(from), "to", label(c.Position))
		s.logReleased(ctx, c, ws)
		s.notify(c.ProjectID)
	}
	return nil
}
