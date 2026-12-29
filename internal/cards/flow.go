package cards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/depends"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

// Sub-columns of a flow column, in order.
const (
	Doing     = "doing"
	Done      = "done"
	Published = "published"
)

// Reorder directions.
const (
	Top  = "top"
	Up   = "up"
	Down = "down"
)

// FlowCard is what the coordinator needs to select a card.
type FlowCard struct {
	ID       string
	Priority string
	Position Position
	Rank     int
	Step     int
	Attempts int
	// Failed cards wait for a restart; Running cards wait for their run to complete. DepsOpen is
	// how many declared dependencies are not yet closed (including unknown, ambiguous and cyclic
	// references); DepsReason is the resolver's reason, empty when DepsOpen is zero.
	// ChildrenOpen is how many direct children of the card are not closed across every board of
	// the project. WaitOpen is how many dependencies named by the column's wait fields have not
	// published their plan; WaitReason is why it waits, empty when WaitOpen is zero.
	Failed       bool
	Running      bool
	DepsOpen     int
	DepsReason   string
	ChildrenOpen int
	WaitOpen     int
	WaitReason   string
	// Bound cards hold a workspace; Slotted cards hold an agent slot.
	Bound   bool
	Slotted bool
}

// AnswerRequest resolves the human step a card waits on. Facts are recorded on the card, last
// write wins.
type AnswerRequest struct {
	Pass  bool
	Note  string
	Facts map[string]string
}

// Flow lists a board's cards in its columns, leaving out draft, closed and stranded. It reads
// every card on the board, holding cards included, so dependency prefixes resolve.
func (s *Service) Flow(ctx context.Context, projectID, boardID string) ([]FlowCard, error) {
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT id, title, priority, column_id, COALESCE(sub_column, ''), rank, step, attempts, failed,
		        run_id IS NOT NULL, EXISTS (SELECT 1 FROM workspaces w WHERE w.card_id = cards.id),
		        slot IS NOT NULL, fields
		 FROM cards WHERE project_id = ? AND board = ? ORDER BY rank, id`, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type row struct {
		card   FlowCard
		inFlow bool
		fields map[string]any
	}
	var rowsOut []row
	var all []depends.Card
	for rows.Next() {
		var c FlowCard
		var title, column, sub, fields string
		if err := rows.Scan(&c.ID, &title, &c.Priority, &column, &sub, &c.Rank, &c.Step,
			&c.Attempts, &c.Failed, &c.Running, &c.Bound, &c.Slotted, &fields); err != nil {
			return nil, err
		}
		var f map[string]any
		if err := json.Unmarshal([]byte(fields), &f); err != nil {
			return nil, fmt.Errorf("card %s fields: %w", c.ID, err)
		}
		c.Position = Position{Column: column, SubColumn: sub}
		all = append(all, depends.Card{ID: c.ID, Title: title, Column: column, SubColumn: sub,
			DependsOn: depends.Declared(f), Failed: c.Failed})
		rowsOut = append(rowsOut, row{card: c, inFlow: sub != "", fields: f})
	}
	childErr := rows.Err()
	children, err := openChildren(ctx, s.store.DB(), projectID, boardID)
	if err == nil {
		err = childErr
	}
	if err != nil {
		return nil, err
	}
	states := depends.Resolve(all)
	var b board.Board
	boardOK := false
	if d, err := s.defs.Lookup(ctx, projectID, boardID); err == nil && d.Board.Valid() {
		b, boardOK = d.Board.Board, true
	}
	out := make([]FlowCard, 0, len(rowsOut))
	for _, r := range rowsOut {
		if !r.inFlow {
			continue
		}
		state := states[r.card.ID]
		r.card.DepsOpen = len(state.WaitingOn)
		r.card.DepsReason = state.Reason
		r.card.ChildrenOpen = children[r.card.ID]
		if boardOK {
			if col, _, ok := b.Column(r.card.Position.Column); ok {
				w := planWaitFor(b, col, r.card.Position, all, r.card.ID, r.fields)
				r.card.WaitOpen, r.card.WaitReason = w.Open, w.Reason
			}
		}
		out = append(out, r.card)
	}
	return out, nil
}

// openChildren counts the open direct children of each card on boardID; tests replace it to
// fail.
var openChildren = countOpenChildren

// countOpenChildren counts the direct children of cards on boardID whose column is not closed,
// across every board of the project, including holding columns.
func countOpenChildren(ctx context.Context, db *sql.DB, projectID, boardID string) (map[string]int, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT child.parent_id, COUNT(*)
		 FROM cards child
		 JOIN cards parent ON parent.id = child.parent_id
		 WHERE parent.project_id = ? AND parent.board = ? AND child.project_id = ? AND child.column_id != ?
		 GROUP BY child.parent_id`, projectID, boardID, projectID, Closed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		counts[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}

// Start moves a card from ready to doing in a column the coordinator can work. A column with
// command or agent steps binds the card to a workspace of its project, refusing with
// ErrNoWorkspace when the project already has every agent's worth bound; an agent column also
// takes the lowest free agent slot, refusing with ErrNoSlot when every slot is held.
func (s *Service) Start(ctx context.Context, id string) error {
	var c Card
	var ws string
	var slot *int
	err := s.advance(ctx, id, Ready, func(_ Card, col board.Column, _ board.Board) (Position, error) {
		if !col.Workable() {
			return Position{}, fmt.Errorf("%w: column %q cannot be worked yet", ErrWrongPosition, col.ID)
		}
		return Position{Column: col.ID, SubColumn: Doing}, nil
	}, func(ctx context.Context, tx *sql.Tx, card Card, b board.Board, _ Position) (err error) {
		c = card
		col, _, _ := b.Column(c.Position.Column)
		if len(col.Wait) > 0 {
			all, err := s.boardCards(ctx, tx, c.ProjectID, c.Board)
			if err != nil {
				return err
			}
			if w := planWaitFor(b, col, c.Position, all, c.ID, c.Fields); w.Open > 0 {
				return fmt.Errorf("%w: card %s is waiting for dependencies to publish: %s", ErrWaiting, c.ID, w.Reason)
			}
		}
		if col.NeedsSlot() {
			frozen, err := s.frozen(ctx, tx, c.ProjectID, c.Board)
			if err != nil {
				return err
			}
			if frozen {
				return fmt.Errorf("%w: card %s cannot enter agent column %q", ErrFrozen, c.ID, col.ID)
			}
			if slot, err = s.takeSlot(ctx, tx, c); err != nil {
				return err
			}
		}
		if col.NeedsWorkspace() {
			ws, _, err = s.bind(ctx, tx, c)
		}
		return err
	})
	if err == nil {
		s.logSlot(ctx, "slot taken", c, slot)
		s.logWorkspace(ctx, "workspace bound", c, ws)
	}
	return err
}

// Finish moves a card from doing to done once every step has passed, releasing its agent slot:
// nothing in done runs Pi.
func (s *Service) Finish(ctx context.Context, id string) error {
	var c Card
	err := s.advance(ctx, id, Doing, func(c Card, col board.Column, _ board.Board) (Position, error) {
		if c.Step < len(col.Steps()) {
			return Position{}, fmt.Errorf("%w: card %s still awaits %s", ErrWrongPosition, c.ID, col.Steps()[c.Step].Name)
		}
		return Position{Column: col.ID, SubColumn: Done}, nil
	}, func(_ context.Context, _ *sql.Tx, card Card, _ board.Board, _ Position) error {
		c = card
		return nil
	})
	if err == nil {
		s.releasedSlot(ctx, c, c.Slot)
	}
	return err
}

// Publish moves a card from done to published when the column keeps its output, releasing
// its workspace and agent slot. A command publish goes through Dispatch and Complete instead.
func (s *Service) Publish(ctx context.Context, id string) error {
	var c Card
	var ws string
	err := s.advance(ctx, id, Done, func(_ Card, col board.Column, _ board.Board) (Position, error) {
		if _, runs := col.PublishStep(); runs || !col.Workable() {
			return Position{}, fmt.Errorf("%w: column %q cannot publish by keeping", ErrWrongPosition, col.ID)
		}
		return Position{Column: col.ID, SubColumn: Published}, nil
	}, func(ctx context.Context, tx *sql.Tx, card Card, _ board.Board, _ Position) (err error) {
		c = card
		ws, err = release(ctx, tx, c.ID)
		return err
	})
	if err == nil {
		s.releasedSlot(ctx, c, c.Slot)
		s.logWorkspace(ctx, "workspace released", c, ws)
	}
	return err
}

// Strand moves a card whose column is no longer on its (valid) board into the stranded holding
// column, releasing its workspace and agent slot and clearing failed and attempts. A human sends
// it back into the flow with Move.
func (s *Service) Strand(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board)
	if err != nil {
		return err
	}
	if !d.Board.Valid() {
		return fmt.Errorf("%w: board %q has errors", ErrInvalidBoard, c.Board)
	}
	if c.Position.SubColumn == "" {
		return fmt.Errorf("%w: card %s is already in holding column %s", ErrWrongPosition, c.ID, c.Position.Column)
	}
	if c.Running != "" {
		return fmt.Errorf("%w: card %s is running %s", ErrWrongPosition, c.ID, c.Running)
	}
	if _, _, ok := d.Board.Board.Column(c.Position.Column); ok {
		return fmt.Errorf("%w: card %s is in %s, which is still a column of board %q", ErrWrongPosition, c.ID, c.Position.Column, c.Board)
	}
	at := s.now().UTC().Format(time.RFC3339)
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET column_id = 'stranded', sub_column = NULL, rank = `+nextRank+`,
			        step = 0, attempts = 0, failed = 0, slot = NULL
			 WHERE id = ? AND column_id = ? AND sub_column = ? AND run_id IS NULL RETURNING id`,
			c.ProjectID, c.Board, Stranded, "", c.ID, c.Position.Column, c.Position.SubColumn).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrWrongPosition, c.ID)
		}
		if err != nil {
			return err
		}
		ws, err = release(ctx, tx, c.ID)
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"transition", map[string]any{
			"from": c.Position.Column, "from_sub_column": c.Position.SubColumn,
			"to": Stranded, "sub_column": nil,
		}}})
	}); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "card stranded", "card", c.ID, "project", c.ProjectName, "board", c.Board,
		"column", c.Position.Column, "sub_column", c.Position.SubColumn)
	s.releasedSlot(ctx, c, c.Slot)
	s.logWorkspace(ctx, "workspace released", c, ws)
	s.notify(c.ProjectID)
	return nil
}

// Pull moves a published card to the bottom of its selected next column's ready, or to closed
// after the last column. A full next column refuses it with ErrColumnFull.
func (s *Service) Pull(ctx context.Context, id string) error {
	var projectID string
	closed := false
	err := s.advance(ctx, id, Published, func(c Card, col board.Column, b board.Board) (Position, error) {
		projectID = c.ProjectID
		switch next := b.Next(col.ID); next {
		case "":
			return Position{}, fmt.Errorf("%w: column %q has no selected next", ErrWrongPosition, col.ID)
		case board.Closed:
			closed = true
			return Position{Column: Closed}, nil
		default:
			return Position{Column: next, SubColumn: Ready}, nil
		}
	}, func(ctx context.Context, tx *sql.Tx, c Card, b board.Board, to Position) error {
		if to.Column == Closed {
			return nil
		}
		col, _, _ := b.Column(to.Column)
		total, err := countColumn(ctx, tx, c.ProjectID, c.Board, to.Column)
		if err != nil {
			return err
		}
		if !col.Open(total) {
			return fmt.Errorf("%w: column %q", ErrColumnFull, to.Column)
		}
		return nil
	})
	if err == nil && closed {
		s.notify(projectID)
	}
	return err
}

// Move sends a stranded card to the bottom of an existing open column's ready. It is the only
// way out of stranded.
func (s *Service) Move(ctx context.Context, ref, column string) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	if c.Position.Column != Stranded {
		return Card{}, fmt.Errorf("%w: card %s is in %s, not stranded", ErrNotStranded, c.ID, label(c.Position))
	}
	d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board)
	if err != nil {
		return Card{}, err
	}
	if !d.Board.Valid() {
		return Card{}, fmt.Errorf("%w: board %q has errors", ErrInvalidBoard, c.Board)
	}
	col, _, ok := d.Board.Board.Column(column)
	if !ok {
		return Card{}, fmt.Errorf("%w: %q is not a column of board %q", ErrUnknownColumn, column, c.Board)
	}
	at := s.now().UTC().Format(time.RFC3339)
	var rank int
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		total, err := countColumn(ctx, tx, c.ProjectID, c.Board, column)
		if err != nil {
			return err
		}
		if !col.Open(total) {
			return fmt.Errorf("%w: column %q", ErrColumnFull, column)
		}
		err = tx.QueryRowContext(ctx,
			`UPDATE cards SET column_id = ?, sub_column = 'ready', rank = `+nextRank+`,
			        step = 0, attempts = 0, failed = 0
			 WHERE id = ? AND column_id = 'stranded' RETURNING rank`,
			column, c.ProjectID, c.Board, column, Ready, c.ID).Scan(&rank)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrWrongPosition, c.ID)
		}
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"transition", map[string]any{
			"from": Stranded, "to": column, "sub_column": Ready,
		}}})
	}); err != nil {
		return Card{}, err
	}
	c.Position, c.Rank, c.Step, c.Attempts, c.Failed = Position{Column: column, SubColumn: Ready}, rank, 0, 0, false
	s.log.InfoContext(ctx, "card moved", "card", c.ID, "from", Stranded, "to", label(c.Position))
	s.notify(c.ProjectID)
	s.decorate(ctx, &c)
	return c, nil
}

// advance runs one coordinator transition under the lock: the card must be in sub-column from
// of a column on its valid board; target picks the position, and guard, when set, checks it
// inside the store write.
func (s *Service) advance(
	ctx context.Context, id, from string,
	target func(Card, board.Column, board.Board) (Position, error),
	guard func(context.Context, *sql.Tx, Card, board.Board, Position) error,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, col, d, err := s.inColumn(ctx, id)
	if err != nil {
		return err
	}
	b := d.Board.Board
	switch {
	case c.Position.SubColumn != from:
		return fmt.Errorf("%w: card %s is in %s, not %s", ErrWrongPosition, c.ID, c.Position.SubColumn, from)
	case c.Failed:
		return fmt.Errorf("%w: card %s has failed", ErrWrongPosition, c.ID)
	case c.Running != "":
		return fmt.Errorf("%w: card %s is running %s", ErrWrongPosition, c.ID, c.Running)
	}
	to, err := target(c, col, b)
	if err != nil {
		return err
	}
	at := s.now().UTC().Format(time.RFC3339)
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		if guard != nil {
			if err := guard(ctx, tx, c, b, to); err != nil {
				return err
			}
		}
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET column_id = ?, sub_column = ?, rank = `+nextRank+`, step = 0,
			        attempts = CASE WHEN ? THEN 0 ELSE attempts END, slot = CASE WHEN ? THEN NULL ELSE slot END
			 WHERE id = ? AND column_id = ? AND sub_column = ? AND failed = 0 AND run_id IS NULL RETURNING id`,
			to.Column, nullable(to.SubColumn), c.ProjectID, c.Board, to.Column, to.SubColumn, to.Column != c.Position.Column,
			to.SubColumn == Published || to.SubColumn == Done,
			c.ID, c.Position.Column, c.Position.SubColumn).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrWrongPosition, c.ID)
		}
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"transition", map[string]any{
			"from": c.Position.Column, "from_sub_column": c.Position.SubColumn,
			"to": to.Column, "sub_column": nullable(to.SubColumn),
		}}})
	}); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "card moved", "card", c.ID, "from", label(c.Position), "to", label(to))
	return nil
}

// inColumn reads a card in one of its board's columns, with that column and the board's
// definitions.
func (s *Service) inColumn(ctx context.Context, ref string) (Card, board.Column, project.Definitions, error) {
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, board.Column{}, project.Definitions{}, err
	}
	col, d, err := s.column(ctx, c)
	return c, col, d, err
}

// gone reports whether c's column is no longer on its board; a board that cannot be loaded or has
// errors is not an answer, so restart behaves as it does today.
func (s *Service) gone(ctx context.Context, c Card) bool {
	d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board)
	if err != nil || !d.Board.Valid() {
		return false
	}
	_, _, ok := d.Board.Board.Column(c.Position.Column)
	return !ok
}

// column finds c's column on its board, which must be valid.
func (s *Service) column(ctx context.Context, c Card) (board.Column, project.Definitions, error) {
	d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board)
	if err != nil {
		return board.Column{}, project.Definitions{}, err
	}
	if !d.Board.Valid() {
		return board.Column{}, project.Definitions{}, fmt.Errorf("%w: board %q has errors", ErrInvalidBoard, c.Board)
	}
	col, _, ok := d.Board.Board.Column(c.Position.Column)
	if !ok {
		return board.Column{}, project.Definitions{}, fmt.Errorf("%w: card %s is in %s", ErrWrongPosition, c.ID, c.Position.Column)
	}
	return col, d, nil
}

// Answer resolves the human step a card waits on in doing. A pass moves it to its next step;
// a fail counts an attempt and sends it back to the column's action, or fails it when the
// column's attempts are used up.
func (s *Service) Answer(ctx context.Context, ref string, req AnswerRequest) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	step := c.Awaiting
	if step == "" {
		return Card{}, fmt.Errorf("%w: card %s is in %s", ErrNotAwaitingAnswer, c.ID, label(c.Position))
	}
	col, _, err := s.column(ctx, c)
	if err != nil {
		return Card{}, err
	}
	for k, v := range req.Facts {
		c.Facts[k] = v
	}
	from, outcome := c.Step, "pass"
	rework := ""
	if req.Pass {
		c.Step++
	} else {
		outcome = "fail"
		c.Step, c.Attempts, c.Failed, rework = failAttempt(c, col)
	}
	at := s.now().UTC().Format(time.RFC3339)
	fromPos := c.Position
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET facts = ?, step = ?, attempts = ?, failed = ?
			 WHERE id = ? AND sub_column = 'doing' AND step = ? AND failed = 0 RETURNING id`,
			toJSON(c.Facts), c.Step, c.Attempts, c.Failed, c.ID, from).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrNotAwaitingAnswer, c.ID)
		}
		if err != nil {
			return err
		}
		events := []event{{"answer", map[string]any{
			"column": fromPos.Column, "step": step, "outcome": outcome, "note": req.Note,
		}}}
		keys := make([]string, 0, len(req.Facts))
		for k := range req.Facts {
			keys = append(keys, k)
		}
		events = append(events, factsEvent("answer", keys)...)
		if rework != "" {
			events, ws, err = s.applyRework(ctx, tx, &c, rework, events)
			if errors.Is(err, ErrWrongPosition) {
				return fmt.Errorf("%w: card %s moved", ErrNotAwaitingAnswer, c.ID)
			}
			if err != nil {
				return err
			}
		}
		return addEvents(ctx, tx, c.ID, seq, at, append(events, failedEvent(c)...))
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card answered", "card", c.ID, "column", fromPos.Column, "step", step, "outcome", outcome)
	s.logRework(ctx, c, fromPos, rework, ws)
	if rework != "" {
		c.Slot = nil
	}
	s.logFailure(ctx, c)
	s.notify(c.ProjectID)
	s.decorate(ctx, &c)
	return c, nil
}

// failAttempt counts a failed try at c's column: the card goes back to its first step and
// fails when the column's attempts are used up, unless the column declares a rework target
// and the card has hops left there.
func failAttempt(c Card, col board.Column) (step, attempts int, failed bool, rework string) {
	attempts = c.Attempts + 1
	if attempts < col.Attempts() {
		return 0, attempts, false, ""
	}
	rework, failed = reworkOrFail(c, col)
	return 0, attempts, failed, rework
}

// reworkOrFail decides whether an exhausted column reworks c to its declared target or fails
// it in place when the column declares no target or c has spent its rework limit.
func reworkOrFail(c Card, col board.Column) (rework string, failed bool) {
	if to, limit, ok := col.ReworkTarget(); ok && reworkCount(c) < limit {
		return to, false
	}
	return "", true
}

// reworkCount is how many rework hops c has made: facts.rework_count, or 0 when absent.
func reworkCount(c Card) int {
	n, _ := strconv.Atoi(fmt.Sprint(c.Facts["rework_count"]))
	return n
}

// reworkTo sends c to the bottom of to's ready after its column exhausted its attempts. It
// writes the rework facts, clears the card's state and releases its workspace and agent slot.
// The target may be at or over its WIP; the coordinator starts the queued card when capacity
// frees.
func (s *Service) reworkTo(ctx context.Context, tx *sql.Tx, c Card, to string) (ws string, err error) {
	c.Facts["rework_from"] = c.Position.Column
	c.Facts["rework_count"] = float64(reworkCount(c) + 1)
	err = tx.QueryRowContext(ctx,
		`UPDATE cards SET column_id = ?, sub_column = 'ready', rank = `+nextRank+`,
		        step = 0, attempts = 0, failed = 0, slot = NULL, facts = ?
		 WHERE id = ? AND column_id = ? AND sub_column = ? AND step = ? AND failed = 0 AND run_id IS NULL
		 RETURNING rank`,
		to, c.ProjectID, c.Board, to, Ready, toJSON(c.Facts),
		c.ID, c.Position.Column, c.Position.SubColumn, c.Step).Scan(new(int))
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: card %s moved", ErrWrongPosition, c.ID)
	}
	if err != nil {
		return "", err
	}
	return release(ctx, tx, c.ID)
}

// applyRework hands c to its rework target, appending the transition and rework events to
// events.
func (s *Service) applyRework(ctx context.Context, tx *sql.Tx, c *Card, to string, events []event) ([]event, string, error) {
	from := c.Position
	ws, err := s.reworkTo(ctx, tx, *c, to)
	if err != nil {
		return nil, "", err
	}
	c.Position = Position{Column: to, SubColumn: Ready}
	c.Step, c.Attempts, c.Failed = 0, 0, false
	events = append(events,
		event{"transition", map[string]any{
			"from": from.Column, "from_sub_column": from.SubColumn, "to": to, "sub_column": Ready,
		}},
		event{"rework", map[string]any{"column": from.Column, "to": to, "count": reworkCount(*c)}},
	)
	return events, ws, nil
}

// logRework records a rework that moved c.
func (s *Service) logRework(ctx context.Context, c Card, from Position, to, ws string) {
	if to == "" {
		return
	}
	moved := c
	moved.Position = Position{Column: to, SubColumn: Ready}
	s.log.InfoContext(ctx, "card moved", "card", c.ID, "from", label(from), "to", label(moved.Position))
	s.log.InfoContext(ctx, "card reworked", "card", c.ID, "column", from.Column, "to", to, "count", reworkCount(c))
	s.releasedSlot(ctx, c, c.Slot)
	s.logWorkspace(ctx, "workspace released", c, ws)
}

// failedEvent is the event recording that c has failed, if it has.
func failedEvent(c Card) []event {
	if !c.Failed {
		return nil
	}
	return []event{{"failed", map[string]any{"column": c.Position.Column, "attempts": c.Attempts}}}
}

func (s *Service) logFailure(ctx context.Context, c Card) {
	if c.Failed {
		s.log.WarnContext(ctx, "card failed", "card", c.ID, "column", c.Position.Column, "attempts", c.Attempts)
	}
}

// Reorder moves a card to the top of its position, or one place up or down. A card already at
// that edge stays put, with a note.
func (s *Service) Reorder(ctx context.Context, ref, dir string) (Card, error) {
	var query string
	switch dir {
	case Top:
		query = `SELECT id, MIN(rank) - 1 FROM cards WHERE ` + samePosition + ` AND rank < ?`
	case Up:
		query = `SELECT id, rank FROM cards WHERE ` + samePosition + ` AND rank < ? ORDER BY rank DESC LIMIT 1`
	case Down:
		query = `SELECT id, rank FROM cards WHERE ` + samePosition + ` AND rank > ? ORDER BY rank LIMIT 1`
	default:
		return Card{}, fmt.Errorf("unknown direction %q: use top, up or down", dir)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	at := s.now().UTC().Format(time.RFC3339)
	moved := false
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		var other sql.NullString
		var rank sql.NullInt64
		if err := tx.QueryRowContext(ctx, query, c.ProjectID, c.Board, c.Position.Column, c.Position.SubColumn, c.Rank).
			Scan(&other, &rank); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !rank.Valid {
			return nil
		}
		if dir != Top {
			if _, err := tx.ExecContext(ctx, `UPDATE cards SET rank = ? WHERE id = ?`, c.Rank, other.String); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE cards SET rank = ? WHERE id = ?`, rank.Int64, c.ID); err != nil {
			return err
		}
		moved = true
		c.Rank = int(rank.Int64)
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"reorder", map[string]any{"to": dir, "position": label(c.Position)}}})
	}); err != nil {
		return Card{}, err
	}
	if !moved {
		c.Notes = []string{fmt.Sprintf("already at the %s of %s", edge(dir), label(c.Position))}
	} else {
		s.log.InfoContext(ctx, "card reordered", "card", c.ID, "to", dir)
		s.notify(c.ProjectID)
	}
	return c, nil
}

// samePosition matches a card's position; its placeholders are project, board, column and
// sub-column.
const samePosition = `project_id = ? AND board = ? AND column_id = ? AND COALESCE(sub_column, '') = ?`

func edge(dir string) string {
	if dir == Down {
		return "bottom"
	}
	return "top"
}

// label writes a position as column/sub-column, or the holding column alone.
func label(p Position) string {
	if p.SubColumn == "" {
		return p.Column
	}
	return p.Column + "/" + p.SubColumn
}
