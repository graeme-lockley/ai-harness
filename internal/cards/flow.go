package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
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
		`SELECT id, priority, column_id, sub_column, rank, step FROM cards
		 WHERE project_id = ? AND board = ? AND sub_column IS NOT NULL ORDER BY rank, id`, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlowCard
	for rows.Next() {
		var c FlowCard
		if err := rows.Scan(&c.ID, &c.Priority, &c.Position.Column, &c.Position.SubColumn, &c.Rank, &c.Step); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Start moves a card from ready to doing in a column the coordinator can run.
func (s *Service) Start(ctx context.Context, id string) error {
	return s.advance(ctx, id, Ready, func(c Card, col board.Column, _ board.Board) (Position, error) {
		if !col.Runnable() {
			return Position{}, fmt.Errorf("%w: column %q cannot be run yet", ErrWrongPosition, col.ID)
		}
		return Position{Column: col.ID, SubColumn: Doing}, nil
	}, nil)
}

// Finish moves a card from doing to done once every human step is answered.
func (s *Service) Finish(ctx context.Context, id string) error {
	return s.advance(ctx, id, Doing, func(c Card, col board.Column, _ board.Board) (Position, error) {
		if c.Step < len(col.Steps()) {
			return Position{}, fmt.Errorf("%w: card %s still awaits %s", ErrWrongPosition, c.ID, col.Steps()[c.Step])
		}
		return Position{Column: col.ID, SubColumn: Done}, nil
	}, nil)
}

// Publish moves a card from done to published when the column keeps its output.
func (s *Service) Publish(ctx context.Context, id string) error {
	return s.advance(ctx, id, Done, func(c Card, col board.Column, _ board.Board) (Position, error) {
		if !col.Runnable() {
			return Position{}, fmt.Errorf("%w: column %q cannot publish yet", ErrWrongPosition, col.ID)
		}
		return Position{Column: col.ID, SubColumn: Published}, nil
	}, nil)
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
	c, col, b, err := s.inColumn(ctx, id)
	if err != nil {
		return err
	}
	if c.Position.SubColumn != from {
		return fmt.Errorf("%w: card %s is in %s, not %s", ErrWrongPosition, c.ID, c.Position.SubColumn, from)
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
			`UPDATE cards SET column_id = ?, sub_column = ?, rank = `+nextRank+`, step = 0
			 WHERE id = ? AND column_id = ? AND sub_column = ? RETURNING id`,
			to.Column, nullable(to.SubColumn), c.ProjectID, c.Board, to.Column, to.SubColumn,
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

// inColumn reads a card in one of its board's columns, with that column and board.
func (s *Service) inColumn(ctx context.Context, ref string) (Card, board.Column, board.Board, error) {
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, board.Column{}, board.Board{}, err
	}
	d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board)
	if err != nil {
		return Card{}, board.Column{}, board.Board{}, err
	}
	if !d.Board.Valid() {
		return Card{}, board.Column{}, board.Board{}, fmt.Errorf("%w: board %q has errors", ErrInvalidBoard, c.Board)
	}
	col, _, ok := d.Board.Board.Column(c.Position.Column)
	if !ok {
		return Card{}, board.Column{}, board.Board{}, fmt.Errorf("%w: card %s is in %s", ErrWrongPosition, c.ID, c.Position.Column)
	}
	return c, col, d.Board.Board, nil
}

// Answer resolves the human step a card waits on in doing. Only a pass is applied; failing a
// step needs failed and restart, which are not built yet.
func (s *Service) Answer(ctx context.Context, ref string, req AnswerRequest) (Card, error) {
	if !req.Pass {
		return Card{}, fmt.Errorf("%w: --fail is not supported yet", ErrUnsupportedOutcome)
	}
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
	for k, v := range req.Facts {
		c.Facts[k] = v
	}
	at := s.now().UTC().Format(time.RFC3339)
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET facts = ?, step = step + 1 WHERE id = ? AND sub_column = 'doing' AND step = ? RETURNING step`,
			toJSON(c.Facts), c.ID, c.Step).Scan(&c.Step)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s moved", ErrNotAwaitingAnswer, c.ID)
		}
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"answer", map[string]any{
			"column": c.Position.Column, "step": step, "outcome": "pass", "note": req.Note, "facts": req.Facts,
		}}})
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card answered", "card", c.ID, "column", c.Position.Column, "step", step)
	s.notify(c.ProjectID)
	s.decorate(ctx, &c)
	return c, nil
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
