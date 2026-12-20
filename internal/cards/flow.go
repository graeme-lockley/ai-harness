package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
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
	// Failed cards wait for a restart; Running cards wait for their run to complete.
	Failed  bool
	Running bool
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

// Flow lists a board's cards in its columns, leaving out draft, closed and stranded.
func (s *Service) Flow(ctx context.Context, projectID, boardID string) ([]FlowCard, error) {
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT id, priority, column_id, sub_column, rank, step, attempts, failed, run_id IS NOT NULL,
		        EXISTS (SELECT 1 FROM workspaces w WHERE w.card_id = cards.id), slot IS NOT NULL
		 FROM cards WHERE project_id = ? AND board = ? AND sub_column IS NOT NULL ORDER BY rank, id`, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlowCard
	for rows.Next() {
		var c FlowCard
		if err := rows.Scan(&c.ID, &c.Priority, &c.Position.Column, &c.Position.SubColumn, &c.Rank, &c.Step,
			&c.Attempts, &c.Failed, &c.Running, &c.Bound, &c.Slotted); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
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
		if col.NeedsSlot() {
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

// Finish moves a card from doing to done once every step has passed.
func (s *Service) Finish(ctx context.Context, id string) error {
	return s.advance(ctx, id, Doing, func(c Card, col board.Column, _ board.Board) (Position, error) {
		if c.Step < len(col.Steps()) {
			return Position{}, fmt.Errorf("%w: card %s still awaits %s", ErrWrongPosition, c.ID, col.Steps()[c.Step].Name)
		}
		return Position{Column: col.ID, SubColumn: Done}, nil
	}, nil)
}

// Publish moves a card from done to published when the column keeps its output, releasing
// its workspace and agent slot. A command publish goes through Dispatch and Complete instead.
func (s *Service) Publish(ctx context.Context, id string) error {
	var c Card
	var ws string
	err := s.advance(ctx, id, Done, func(_ Card, col board.Column, _ board.Board) (Position, error) {
		if _, command := col.PublishCommand(); command || !col.Workable() {
			return Position{}, fmt.Errorf("%w: column %q cannot publish by keeping", ErrWrongPosition, col.ID)
		}
		return Position{Column: col.ID, SubColumn: Published}, nil
	}, func(ctx context.Context, tx *sql.Tx, card Card, _ board.Board, _ Position) (err error) {
		c = card
		ws, err = release(ctx, tx, c.ID)
		return err
	})
	if err == nil {
		s.logSlot(ctx, "slot released", c, c.Slot)
		s.logWorkspace(ctx, "workspace released", c, ws)
	}
	return err
}

// Pull moves a published card to the bottom of its selected next column's ready, or to closed
// after the last column. A full next column refuses it with ErrColumnFull.
func (s *Service) Pull(ctx context.Context, id string) error {
	return s.advance(ctx, id, Published, func(c Card, col board.Column, b board.Board) (Position, error) {
		switch next := b.Next(col.ID); next {
		case "":
			return Position{}, fmt.Errorf("%w: column %q has no selected next", ErrWrongPosition, col.ID)
		case board.Closed:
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
			to.SubColumn == Published,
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
	if req.Pass {
		c.Step++
	} else {
		outcome = "fail"
		c.Step, c.Attempts, c.Failed = failAttempt(c, col)
	}
	at := s.now().UTC().Format(time.RFC3339)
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
			"column": c.Position.Column, "step": step, "outcome": outcome, "note": req.Note, "facts": req.Facts,
		}}}
		return addEvents(ctx, tx, c.ID, seq, at, append(events, failedEvent(c)...))
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card answered", "card", c.ID, "column", c.Position.Column, "step", step, "outcome", outcome)
	s.logFailure(ctx, c)
	s.notify(c.ProjectID)
	s.decorate(ctx, &c)
	return c, nil
}

// failAttempt counts a failed try at c's column: the card goes back to its first step, and
// fails when the column's attempts are used up.
func failAttempt(c Card, col board.Column) (step, attempts int, failed bool) {
	attempts = c.Attempts + 1
	return 0, attempts, attempts >= col.Attempts()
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
