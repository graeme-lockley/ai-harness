package cards

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// Run kinds.
const (
	KindAction  = board.ActionStep
	KindGate    = "gate"
	KindPublish = "publish"
)

// Interrupted is the outcome of a run the server stopped before it reported.
const Interrupted = "interrupted"

// interruptReason is the run summary recorded when a stop interrupts a run in flight.
const interruptReason = "server stopped before the run reported"

// RunItem is one row of a card's run list: its facts, with no log path or summary, so a host
// path never leaks through this seam.
type RunItem struct {
	ID        string
	Column    string
	Step      string
	Kind      string
	Attempt   int
	StartedAt string
	EndedAt   string
	Outcome   string
	ExitCode  *int
	Model     string
	HasLog    bool
}

// queryRunItems queries a card's runs; tests replace it to fail.
var queryRunItems = func(ctx context.Context, db *sql.DB, cardID string) (*sql.Rows, error) {
	return db.QueryContext(ctx,
		`SELECT id, column_id, step, kind, attempt, started_at, COALESCE(ended_at, ''), COALESCE(outcome, ''),
		        exit_code, model, log != ''
		 FROM runs WHERE card_id = ? ORDER BY started_at DESC, rowid DESC`, cardID)
}

// Runs lists a card's runs, newest first. It returns an empty slice for a card with no runs.
func (s *Service) Runs(ctx context.Context, ref string) ([]RunItem, error) {
	c, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	rows, err := queryRunItems(ctx, s.store.DB(), c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunItem{}
	for rows.Next() {
		var r RunItem
		var exit sql.NullInt64
		if err := rows.Scan(&r.ID, &r.Column, &r.Step, &r.Kind, &r.Attempt, &r.StartedAt, &r.EndedAt, &r.Outcome,
			&exit, &r.Model, &r.HasLog); err != nil {
			return nil, err
		}
		if exit.Valid {
			code := int(exit.Int64)
			r.ExitCode = &code
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Workspaces says where command and agent steps run: at most Agents workspaces per project
// under Dir (`$SYSTEM_HOME/workspaces`), with run logs under RunLogs (`$SYSTEM_HOME/runs`).
// Agents is also the number of harness-wide agent slots.
type Workspaces struct {
	Agents  int
	Dir     string
	RunLogs string
}

// SetWorkspaces configures workspaces; until it is called no workspace can be bound.
func (s *Service) SetWorkspaces(w Workspaces) {
	s.ws = w
	s.agents.Store(int64(w.Agents))
}

// SetAgents changes N, the agent slots and the workspaces per project, while the server runs.
// Lowering it below what is held kills nothing: new starts are refused until enough are released.
func (s *Service) SetAgents(n int) { s.agents.Store(int64(n)) }

// pool is the current N.
func (s *Service) pool() int { return int(s.agents.Load()) }

// FreeWorkspaces is how many more of a project's cards can be bound to a workspace.
func (s *Service) FreeWorkspaces(ctx context.Context, projectID string) (int, error) {
	var bound int
	if err := s.store.DB().QueryRowContext(ctx,
		`SELECT COUNT(card_id) FROM workspaces WHERE project_id = ?`, projectID).Scan(&bound); err != nil {
		return 0, err
	}
	return max(0, s.pool()-bound), nil
}

// bind gives c an idle workspace of its project, or a new one while the project has fewer
// than Agents, marked to be freshened before its first run. It returns the workspace's name
// and directory.
func (s *Service) bind(ctx context.Context, tx *sql.Tx, c Card) (name, dir string, err error) {
	var bound, total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(card_id), COUNT(*) FROM workspaces WHERE project_id = ?`,
		c.ProjectID).Scan(&bound, &total); err != nil {
		return "", "", err
	}
	if bound >= s.pool() {
		return "", "", fmt.Errorf("%w: %s has %d of %d workspaces bound", ErrNoWorkspace, c.ProjectName, bound, s.pool())
	}
	err = tx.QueryRowContext(ctx,
		`UPDATE workspaces SET card_id = ?, freshen = 1
		 WHERE project_id = ? AND name = (SELECT name FROM workspaces WHERE project_id = ? AND card_id IS NULL ORDER BY name LIMIT 1)
		 RETURNING name, dir`, c.ID, c.ProjectID, c.ProjectID).Scan(&name, &dir)
	if !errors.Is(err, sql.ErrNoRows) {
		return name, dir, err
	}
	name = fmt.Sprintf("ws%d", total+1)
	dir = filepath.Join(s.ws.Dir, filepath.FromSlash(c.ProjectName), name)
	_, err = tx.ExecContext(ctx, `INSERT INTO workspaces (project_id, name, dir, card_id, freshen) VALUES (?, ?, ?, ?, 1)`,
		c.ProjectID, name, dir, c.ID)
	return name, dir, err
}

// FreeSlots is how many more cards can take an agent slot. Lowering Agents below the slots
// held leaves none free until enough are released.
func (s *Service) FreeSlots(ctx context.Context) (int, error) {
	var held int
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(slot) FROM cards`).Scan(&held); err != nil {
		return 0, err
	}
	return max(0, s.pool()-held), nil
}

// HeldSlot is an agent slot a card holds: Running when the card has a run in flight, and Log
// the log of its current or latest run, if any.
type HeldSlot struct {
	Slot    int
	Card    string
	Project string
	Running bool
	Log     string
}

// Slots lists the held agent slots, lowest first.
func (s *Service) Slots(ctx context.Context) ([]HeldSlot, error) {
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT c.slot, c.id, p.name, c.run_id IS NOT NULL,
		        COALESCE((SELECT r.log FROM runs r WHERE r.card_id = c.id AND r.log != ''
		                  ORDER BY r.started_at DESC, r.rowid DESC LIMIT 1), '')
		 FROM cards c JOIN projects p ON p.id = c.project_id WHERE c.slot IS NOT NULL ORDER BY c.slot`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HeldSlot
	for rows.Next() {
		var h HeldSlot
		if err := rows.Scan(&h.Slot, &h.Card, &h.Project, &h.Running, &h.Log); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// takeSlot gives c the lowest free agent slot while fewer than Agents are held.
func (s *Service) takeSlot(ctx context.Context, tx *sql.Tx, c Card) (*int, error) {
	var slot int
	err := tx.QueryRowContext(ctx,
		`UPDATE cards SET slot = (
		     SELECT MIN(n) FROM (SELECT 0 AS n UNION SELECT slot + 1 FROM cards WHERE slot IS NOT NULL)
		     WHERE n NOT IN (SELECT slot FROM cards WHERE slot IS NOT NULL))
		 WHERE id = ? AND (SELECT COUNT(slot) FROM cards) < ? RETURNING slot`, c.ID, s.pool()).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: all %d agent slots are held", ErrNoSlot, s.pool())
	}
	if err != nil {
		return nil, err
	}
	return &slot, nil
}

// logSlot records an agent slot taken or released by c; slot is nil when there was none.
func (s *Service) logSlot(ctx context.Context, msg string, c Card, slot *int) {
	if slot != nil {
		s.log.InfoContext(ctx, msg, "slot", *slot, "card", c.ID, "project", c.ProjectName)
	}
}

// releasedSlot records that c gave up slot, if it held one, and tells the coordinator that
// capacity is free for every project.
func (s *Service) releasedSlot(ctx context.Context, c Card, slot *int) {
	if slot == nil {
		return
	}
	s.logSlot(ctx, "slot released", c, slot)
	s.wakeAll()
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

// logWorkspace records a workspace bound to or released from c; ws is "" when there was none.
func (s *Service) logWorkspace(ctx context.Context, msg string, c Card, ws string) {
	if ws != "" {
		s.log.InfoContext(ctx, msg, "project", c.ProjectName, "card", c.ID, "workspace", ws)
	}
}

// commandStep is the command c is waiting to run: its current step in doing, or the column's
// command or land publish in done.
func commandStep(b board.Board, col board.Column, c Card) (board.Step, string, bool) {
	if c.Failed || c.Running != "" {
		return board.Step{}, "", false
	}
	if c.Position.SubColumn == Done {
		st, ok := col.PublishStep()
		if !ok {
			return board.Step{}, KindPublish, false
		}
		kind := KindPublish
		if st.Kind == board.Land {
			kind = execute.KindLand
		}
		return st, kind, col.Workable()
	}
	st, ok := current(b, c)
	kind := KindGate
	if st.Name == board.ActionStep {
		kind = KindAction
	}
	return st, kind, ok && (st.Kind == board.Command || st.Kind == board.Agent)
}

// landWorkspaceDir reads a card's bound workspace directory; tests replace it to fail.
var landWorkspaceDir = func(ctx context.Context, db *sql.DB, cardID string) (string, bool, error) {
	var dir string
	err := db.QueryRowContext(ctx, `SELECT dir FROM workspaces WHERE card_id = ?`, cardID).Scan(&dir)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return dir, true, nil
}

// LandConfigWait reports whether a card waiting to land must be parked because the running
// server cannot load the branch head's harness config. It snapshots the card under s.mu, runs
// the git check unlocked, and logs INFO card waiting once per parked entry. A non-config error
// returns false so normal land dispatch and its existing failure path still run.
func (s *Service) LandConfigWait(ctx context.Context, id string) (bool, error) {
	s.mu.Lock()
	c, col, d, err := s.inColumn(ctx, id)
	if err != nil {
		s.mu.Unlock()
		return false, err
	}
	st, kind, ok := commandStep(d.Board.Board, col, c)
	if !ok || kind != execute.KindLand || s.landConfig == nil {
		delete(s.landWait, id)
		s.mu.Unlock()
		return false, nil
	}
	column, step, br, checker := c.Position.Column, st.Name, branch(c.Facts), s.landConfig
	dir, found, err := landWorkspaceDir(ctx, s.store.DB(), c.ID)
	if err != nil {
		s.mu.Unlock()
		return false, err
	}
	if !found {
		s.mu.Unlock()
		return false, nil
	}
	s.mu.Unlock()
	if err := checker.CheckLandConfig(ctx, dir, br); err != nil {
		if !errors.Is(err, execute.ErrLandConfig) {
			return false, nil
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.landWait[id] {
			s.landWait[id] = true
			s.log.InfoContext(ctx, "card waiting", "card", id, "column", column, "step", step,
				"reason", "config_unloadable", "err", err)
		}
		return true, nil
	}
	s.mu.Lock()
	delete(s.landWait, id)
	s.mu.Unlock()
	return false, nil
}

// jobKind is the executor's kind for a board step: the one place board vocabulary becomes
// execute vocabulary.
func jobKind(k string) string {
	switch k {
	case board.Agent:
		return execute.KindAgent
	case board.Land:
		return execute.KindLand
	default:
		return execute.KindCommand
	}
}

// Dispatch records a run of the command a card is waiting on and returns the job to run it in
// the card's workspace, binding one first if the card holds none (its column gained commands
// after it started). The run stays in flight until Complete.
func (s *Service) Dispatch(ctx context.Context, id string) (execute.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, col, d, err := s.inColumn(ctx, id)
	if err != nil {
		return execute.Job{}, err
	}
	st, kind, ok := commandStep(d.Board.Board, col, c)
	if !ok {
		return execute.Job{}, fmt.Errorf("%w: card %s is not waiting on a command in %s", ErrWrongPosition, c.ID, label(c.Position))
	}
	job := execute.Job{
		RunID: s.newID(), Project: c.ProjectName, Card: c.ID, Step: st.Name, Kind: jobKind(st.Kind), Run: st.Run,
		Timeout: st.Timeout, Remote: d.Remote, Branch: branch(c.Facts), Content: c.File, Facts: c.Facts,
		Requirements: jobRequirements(col, c, d), Slot: -1,
	}
	haveModel := true
	if st.Kind == board.Agent {
		var name string
		name, haveModel = col.Model(c.Attempts + 1)
		if haveModel {
			job.PromptPath = st.Prompt
			job.ReviewArtifacts = col.ID == reviewColumn
			if job.Appendix, err = s.appendix(ctx, col, c, d); err != nil {
				return execute.Job{}, err
			}
			if job.Model, err = s.cfg.Model(name); err != nil {
				job.ModelError = err.Error()
			}
		}
	}
	job.Log = filepath.Join(s.ws.RunLogs, filepath.FromSlash(c.ProjectName), c.ID, job.RunID+".log")
	if st.Kind == board.Agent {
		job.Transcript = execute.TranscriptFile(job.Log)
	}
	bound := false
	var slot *int
	at := s.now().UTC()
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		if st.Kind == board.Agent {
			frozen, err := s.frozen(ctx, tx, c.ProjectID, c.Board)
			if err != nil {
				return err
			}
			if frozen {
				return fmt.Errorf("%w: card %s cannot dispatch agent step %q in column %q", ErrFrozen, c.ID, st.Name, col.ID)
			}
			if !haveModel {
				return ErrLadderExhausted
			}
			if c.Slot == nil {
				var err error
				if slot, err = s.takeSlot(ctx, tx, c); err != nil {
					return err
				}
			}
		}
		err := tx.QueryRowContext(ctx, `SELECT name, dir, freshen FROM workspaces WHERE card_id = ?`, c.ID).
			Scan(&job.Workspace, &job.Dir, &job.Freshen)
		if errors.Is(err, sql.ErrNoRows) {
			job.Workspace, job.Dir, err = s.bind(ctx, tx, c)
			job.Freshen, bound = true, true
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log, transcript, model)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			job.RunID, c.ID, c.ProjectID, col.ID, st.Name, kind, c.Attempts+1, at.Format(time.RFC3339Nano), job.Log,
			job.Transcript, job.Model); err != nil {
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
		return addEvents(ctx, tx, c.ID, seq, at.Format(time.RFC3339), []event{{"run", map[string]any{
			"run_id": job.RunID, "column": col.ID, "step": st.Name, "kind": kind, "attempt": c.Attempts + 1,
		}}})
	}); err != nil {
		if errors.Is(err, ErrLadderExhausted) {
			return execute.Job{}, s.exhaust(ctx, c)
		}
		return execute.Job{}, err
	}
	if st.Kind == board.Agent {
		job.Slot = *cmp.Or(slot, c.Slot)
	}
	s.logSlot(ctx, "slot taken", c, slot)
	if bound {
		s.logWorkspace(ctx, "workspace bound", c, job.Workspace)
	}
	s.log.InfoContext(ctx, "run started", "card", c.ID, "run_id", job.RunID, "column", col.ID, "step", st.Name,
		"kind", kind, "attempt", c.Attempts+1, "workspace", job.Workspace)
	return job, nil
}

// exhaust fails a card whose next attempt falls beyond its column's escalation ladder, and
// returns ErrLadderExhausted.
func (s *Service) exhaust(ctx context.Context, c Card) error {
	c.Failed = true
	at := s.now().UTC().Format(time.RFC3339)
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET failed = 1 WHERE id = ? AND column_id = ? AND sub_column = ? AND step = ? AND failed = 0 AND run_id IS NULL
			 RETURNING id`, c.ID, c.Position.Column, c.Position.SubColumn, c.Step).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrWrongPosition, c.ID)
		}
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, at, failedEvent(c))
	}); err != nil {
		return err
	}
	s.logFailure(ctx, c)
	s.notify(c.ProjectID)
	return fmt.Errorf("%w: card %s is past attempt %d of %s", ErrLadderExhausted, c.ID, c.Attempts, c.Position.Column)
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
// publish or land to published, releasing its workspace; unavailable leaves the card in doing
// at the same step with its workspace and slot, counting no attempt; anything else counts an
// attempt as Answer's fail does. A failed land counts one attempt and follows its column's
// rework target when one is declared under the limit, otherwise it fails in done with its
// workspace so a restart retries only the land. A card that can no longer be placed on its
// board is failed instead, unless a land succeeded: a landed card closes, because main already
// moved and its board reloading invalid cannot undo that.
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
	c, err := s.Get(ctx, cardID)
	if err != nil {
		return err
	}
	col, d, colErr := s.column(ctx, c)
	invalidBoard := colErr != nil
	if invalidBoard && (kind != execute.KindLand || res.Outcome != execute.OK) {
		return s.abandon(ctx, c, res, step, colErr)
	}
	from := c.Position

	harvested := false
	var notes []string
	if res.Content != "" && res.Content != c.File {
		if parsed, body, err := cardfile.Parse([]byte(res.Content)); err != nil {
			s.log.WarnContext(ctx, "card harvest refused", "card", c.ID, "run_id", res.RunID, "err", err)
		} else {
			fields := parsed.FieldsAs(d.Templates[c.Template].Template.TextFields())
			c.Header, c.Fields, notes = cardfile.Apply(c.Header, fields)
			c.Body, harvested = body, true
		}
	}
	for k, v := range res.Facts {
		c.Facts[k] = v
	}
	rework := ""
	switch {
	case res.Outcome == execute.OK && (kind == KindPublish || kind == execute.KindLand):
		c.Position, c.Step = Position{Column: col.ID, SubColumn: Published}, 0
		if invalidBoard {
			c.Position = Position{Column: Closed}
		}
	case res.Outcome == execute.OK:
		c.Step++
	case res.Outcome == execute.Unavailable:
		// The model could not serve the run, so it is not an attempt: the card stays at
		// the same step, keeps its workspace and slot, and is dispatched again after backoff.
	case kind == execute.KindLand:
		c.Attempts++
		c.Step = 0
		rework, c.Failed = reworkOrFail(c, col)
	default:
		c.Step, c.Attempts, c.Failed, rework = failAttempt(c, col)
	}
	moved := c.Position != from

	now := s.now().UTC()
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		if err := endRun(ctx, tx, now, res); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET title = ?, priority = ?, fields = ?, body = ?, revision = revision + ?, facts = ?,
			        step = ?, attempts = ?, failed = ?, run_id = NULL, column_id = ?, sub_column = ?,
			        rank = CASE WHEN ? THEN `+nextRank+` ELSE rank END, slot = CASE WHEN ? THEN NULL ELSE slot END
			 WHERE id = ? AND run_id = ? RETURNING revision, rank`,
			c.Title, c.Priority, toJSON(c.Fields), c.Body, harvested, toJSON(c.Facts),
			c.Step, c.Attempts, c.Failed, c.Position.Column, nullable(c.Position.SubColumn),
			moved, c.ProjectID, c.Board, c.Position.Column, c.Position.SubColumn, moved,
			c.ID, res.RunID).Scan(&c.Revision, &c.Rank)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s is not running %s", ErrWrongPosition, c.ID, res.RunID)
		}
		if err != nil {
			return err
		}
		if res.Freshened {
			if _, err := tx.ExecContext(ctx, `UPDATE workspaces SET freshen = 0 WHERE card_id = ?`, c.ID); err != nil {
				return err
			}
		}
		events := []event{runEnded(res, from.Column, step)}
		if harvested {
			content := map[string]any{"revision": c.Revision}
			if len(notes) > 0 {
				content["notes"] = notes
			}
			events = append(events, event{"content", content})
		}
		if moved {
			if ws, err = release(ctx, tx, c.ID); err != nil {
				return err
			}
			events = append(events, event{"transition", map[string]any{
				"from": from.Column, "from_sub_column": from.SubColumn, "to": c.Position.Column, "sub_column": nullable(c.Position.SubColumn),
			}})
		}
		if rework != "" {
			if events, ws, err = s.applyRework(ctx, tx, &c, rework, events); err != nil {
				return err
			}
		}
		keys := make([]string, 0, len(res.Facts))
		for k := range res.Facts {
			keys = append(keys, k)
		}
		events = append(events, factsEvent("run", keys)...)
		return addEvents(ctx, tx, c.ID, seq, now.Format(time.RFC3339), append(events, failedEvent(c)...))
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
		s.releasedSlot(ctx, c, c.Slot)
		s.logWorkspace(ctx, "workspace released", c, ws)
	}
	if invalidBoard {
		s.log.WarnContext(ctx, "land closed with invalid board", "project", c.ProjectName, "board", c.Board,
			"card", c.ID, "run_id", res.RunID, "reason", "board_invalid", "err", colErr)
	}
	s.logRework(ctx, c, from, rework, ws)
	s.logFailure(ctx, c)
	s.notify(c.ProjectID)
	return nil
}

// abandon ends a run whose card can no longer be placed on its board — the board turned invalid
// or lost the card's column while the command ran — and fails the card, keeping its workspace,
// so a restart recovers it once the board is fixed. Nothing the run returned is kept.
func (s *Service) abandon(ctx context.Context, c Card, res execute.Result, step string, cause error) error {
	now := s.now().UTC()
	c.Failed = true
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		if err := endRun(ctx, tx, now, res); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, `UPDATE cards SET failed = 1, run_id = NULL WHERE id = ? AND run_id = ? RETURNING id`,
			c.ID, res.RunID).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s is not running %s", ErrWrongPosition, c.ID, res.RunID)
		}
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, now.Format(time.RFC3339),
			append([]event{runEnded(res, c.Position.Column, step)}, failedEvent(c)...))
	}); err != nil {
		return err
	}
	s.log.WarnContext(ctx, "card failed", "card", c.ID, "column", c.Position.Column, "attempts", c.Attempts,
		"run_id", res.RunID, "err", cause)
	s.notify(c.ProjectID)
	return nil
}

// endRun records how a run in flight ended.
func endRun(ctx context.Context, tx *sql.Tx, at time.Time, res execute.Result) error {
	_, err := tx.ExecContext(ctx, `UPDATE runs SET ended_at = ?, outcome = ?, exit_code = ?, summary = ? WHERE id = ?`,
		at.Format(time.RFC3339Nano), res.Outcome, exitCode(res.ExitCode), res.Summary, res.RunID)
	return err
}

// runEnded is the event recording how a run ended.
func runEnded(res execute.Result, column, step string) event {
	return event{"run", map[string]any{
		"run_id": res.RunID, "column": column, "step": step, "outcome": res.Outcome, "exit_code": res.ExitCode,
	}}
}

// exitCode stores -1 (did not run or did not exit) as no exit code.
func exitCode(code int) any {
	if code < 0 {
		return nil
	}
	return code
}

// RestartRequest selects what a restart of a card failed in done retries, and records facts.
type RestartRequest struct {
	ToAction bool              // retry the column's action from ready, not just the publish
	Facts    map[string]string // merged into the card's facts, last write wins
}

// Restart clears a failed card: by default a card failed in done stays there with its workspace
// and retries only the publish, while any other card goes to the bottom of its column's ready
// with its workspace and agent slot released. ToAction sends a failed done card back to ready
// as well. Facts are merged into the card, last write wins.
func (s *Service) Restart(ctx context.Context, ref string, req RestartRequest) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	if !c.Failed {
		return Card{}, fmt.Errorf("%w: card %s is in %s and has not failed", ErrNotFailed, c.ID, label(c.Position))
	}
	if s.gone(ctx, c) {
		return Card{}, fmt.Errorf("%w: card %s is in %s, which is no longer a column of board %q; use harness move",
			ErrWrongPosition, c.ID, c.Position.Column, c.Board)
	}
	if len(req.Facts) > 0 {
		merged := make(map[string]any, len(c.Facts)+len(req.Facts))
		for k, v := range c.Facts {
			merged[k] = v
		}
		for k, v := range req.Facts {
			merged[k] = v
		}
		c.Facts = merged
	}
	at := s.now().UTC().Format(time.RFC3339)
	inDone := c.Position.SubColumn == Done
	retryPublish := inDone && !req.ToAction
	to, facts := "action", ""
	if retryPublish {
		to, facts = "publish", toJSON(c.Facts)
	} else if len(req.Facts) > 0 {
		facts = toJSON(c.Facts)
	}
	keys := make([]string, 0, len(req.Facts))
	for k := range req.Facts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) (err error) {
		if frozen, err := s.frozen(ctx, tx, c.ProjectID, c.Board); err != nil {
			return err
		} else if frozen {
			return fmt.Errorf("%w: card %s in board %q", ErrFrozen, c.ID, c.Board)
		}
		if retryPublish {
			err = tx.QueryRowContext(ctx,
				`UPDATE cards SET attempts = 0, failed = 0, facts = ? WHERE id = ? AND column_id = ? AND sub_column = ? AND failed = 1 AND run_id IS NULL
				 RETURNING id`, facts, c.ID, c.Position.Column, Done).Scan(new(string))
		} else {
			ws, err = requeue(ctx, tx, c, "", facts)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrNotFailed, c.ID)
		}
		if err != nil {
			return err
		}
		events := []event{{"restart", map[string]any{
			"column": c.Position.Column, "from_sub_column": c.Position.SubColumn, "to": to,
		}}}
		events = append(events, factsEvent("restart", keys)...)
		return addEvents(ctx, tx, c.ID, seq, at, events)
	}); err != nil {
		return Card{}, err
	}
	c.Attempts, c.Failed = 0, false
	if !retryPublish {
		c.Position.SubColumn, c.Step = Ready, 0
	}
	s.log.InfoContext(ctx, "card restarted", "card", c.ID, "column", c.Position.Column, "sub_column", c.Position.SubColumn,
		"to", to, "fact_keys", keys)
	if !retryPublish {
		s.releasedSlot(ctx, c, c.Slot)
	}
	s.logWorkspace(ctx, "workspace released", c, ws)
	s.notify(c.ProjectID)
	s.decorate(ctx, &c)
	return c, nil
}

// requeue sends c to the bottom of its column's ready, cleared to start again, and releases its
// workspace and agent slot — provided the card is still where c was read, failed as c is, and running run (""
// for none). A non-empty facts JSON is written in the same update. Otherwise it returns
// sql.ErrNoRows.
func requeue(ctx context.Context, tx *sql.Tx, c Card, run, facts string) (string, error) {
	query := `UPDATE cards SET sub_column = 'ready', rank = ` + nextRank + `, step = 0, attempts = 0, failed = 0, run_id = NULL, slot = NULL`
	args := []any{c.ProjectID, c.Board, c.Position.Column, Ready}
	if facts != "" {
		query += `, facts = ?`
		args = append(args, facts)
	}
	query += ` WHERE id = ? AND column_id = ? AND sub_column = ? AND failed = ? AND COALESCE(run_id, '') = ? RETURNING rank`
	args = append(args, c.ID, c.Position.Column, c.Position.SubColumn, c.Failed, run)
	err := tx.QueryRowContext(ctx, query, args...).Scan(new(int))
	if err != nil {
		return "", err
	}
	return release(ctx, tx, c.ID)
}

// inFlight is a run the store still has in flight, with its card.
type inFlight struct {
	c               Card
	run, step, kind string
}

// Requeue recovers from a stop with runs in flight: each such run is marked interrupted and its
// card goes back to the bottom of its column's ready, releasing its workspace and agent slot. The
// run of an interrupted publish (command or land) is the intent to finish the card: its card stays
// in done with its workspace, so the publish is run again and a land says whether it already
// happened. The server calls it before the coordinator starts.
func (s *Service) Requeue(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, err := s.inFlight(ctx)
	if err != nil {
		return err
	}
	for _, f := range found {
		now := s.now().UTC()
		var ws string
		stay := f.kind == execute.KindLand || f.kind == KindPublish
		if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) (err error) {
			res := execute.Result{RunID: f.run, Outcome: Interrupted, ExitCode: -1, Summary: interruptReason}
			if err := endRun(ctx, tx, now, res); err != nil {
				return err
			}
			if stay {
				err = tx.QueryRowContext(ctx, `UPDATE cards SET run_id = NULL WHERE id = ? AND run_id = ? RETURNING id`,
					f.c.ID, f.run).Scan(new(string))
			} else {
				ws, err = requeue(ctx, tx, f.c, f.run, "")
			}
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: card %s moved", ErrWrongPosition, f.c.ID)
			}
			if err != nil {
				return err
			}
			return addEvents(ctx, tx, f.c.ID, seq, now.Format(time.RFC3339), []event{runEnded(res, f.c.Position.Column, f.step)})
		}); err != nil {
			return err
		}
		s.log.WarnContext(ctx, "run interrupted", "card", f.c.ID, "run_id", f.run, "step", f.step, "kind", f.kind)
		if !stay {
			to := f.c.Position
			to.SubColumn = Ready
			s.log.InfoContext(ctx, "card moved", "card", f.c.ID, "from", label(f.c.Position), "to", label(to))
			s.releasedSlot(ctx, f.c, f.c.Slot)
			s.logWorkspace(ctx, "workspace released", f.c, ws)
		}
		s.notify(f.c.ProjectID)
	}
	return nil
}

// inFlight lists the runs in flight, top of the board first.
func (s *Service) inFlight(ctx context.Context) ([]inFlight, error) {
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT c.id, c.project_id, p.name, c.board, c.column_id, c.sub_column, c.slot, r.id, r.step, r.kind
		 FROM cards c JOIN runs r ON r.id = c.run_id JOIN projects p ON p.id = c.project_id ORDER BY c.rank, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []inFlight
	for rows.Next() {
		var f inFlight
		if err := rows.Scan(&f.c.ID, &f.c.ProjectID, &f.c.ProjectName, &f.c.Board, &f.c.Position.Column,
			&f.c.Position.SubColumn, &f.c.Slot, &f.run, &f.step, &f.kind); err != nil {
			return nil, err
		}
		found = append(found, f)
	}
	return found, rows.Err()
}
