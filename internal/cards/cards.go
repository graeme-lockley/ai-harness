// Package cards is the card resource: it owns card rows and their history in the store
// (Conceptual: Card, Draft and submit). Content is never judged here; only frontmatter that
// cannot be read, an id that already exists, and addressing errors are refused.
package cards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

var (
	// ErrCardExists: the supplied id is already a card.
	ErrCardExists = errors.New("card exists")
	// ErrCardNotFound: no card id starts with the reference.
	ErrCardNotFound = errors.New("card not found")
	// ErrAmbiguousCard: more than one card id starts with the reference.
	ErrAmbiguousCard = errors.New("ambiguous card")
	// ErrNotDraft: the operation is only for cards in draft.
	ErrNotDraft = errors.New("not a draft")
	// ErrInvalidBoard: the board is invalid, so it cannot take cards into its flow.
	ErrInvalidBoard = errors.New("invalid board")
)

// Holding columns.
const (
	Draft    = "draft"
	Closed   = "closed"
	Stranded = "stranded"
)

// Ready is the sub-column a submitted card enters.
const Ready = "ready"

// CreatedByHuman marks cards created through a client.
const CreatedByHuman = "human"

// Definitions finds the board and templates a card needs; the project registry implements it.
type Definitions interface {
	Definitions(ctx context.Context, projectName, boardID string) (project.Definitions, error)
	Lookup(ctx context.Context, projectID, boardID string) (project.Definitions, error)
}

// Position is a card's place on its board. SubColumn is empty in a holding column.
type Position struct {
	Column    string
	SubColumn string
}

// Card is a stored card as clients see it.
type Card struct {
	cardfile.Card
	ProjectID   string
	ProjectName string
	Position    Position
	Revision    int
	// File is the rendered card file.
	File string
	// Notes are protected changes that were discarded on this write.
	Notes []string
}

// Positions lists card ids by position, each list in rank order.
type Positions map[Position][]string

// NewRequest creates a card. Project may be empty when the board id is unique. Empty Content
// starts the body from the template.
type NewRequest struct {
	Project  string
	Board    string
	Template string
	Content  string
	Submit   bool
}

// Service is the card resource.
type Service struct {
	store *store.Store
	defs  Definitions
	log   *slog.Logger
	newID func() string
	now   func() time.Time
}

// New builds the card resource.
func New(st *store.Store, defs Definitions, log *slog.Logger) *Service {
	return &Service{store: st, defs: defs, log: log, newID: uuid.NewString, now: time.Now}
}

// New creates a card in draft, or at the entry column's ready when Submit is set.
func (s *Service) New(ctx context.Context, req NewRequest) (Card, error) {
	d, err := s.defs.Definitions(ctx, req.Project, req.Board)
	if err != nil {
		return Card{}, err
	}
	front, body := map[string]any{}, ""
	if req.Content == "" {
		body = d.Templates[req.Template].Template.Body
	} else if front, body, err = cardfile.Parse([]byte(req.Content)); err != nil {
		return Card{}, err
	}
	pos := Position{Column: Draft}
	if req.Submit {
		if !d.Board.Valid() {
			return Card{}, fmt.Errorf("%w: board %q has errors and cannot take cards", ErrInvalidBoard, req.Board)
		}
		pos = Position{Column: d.Board.Board.Entry, SubColumn: Ready}
	}

	id := s.newID()
	if supplied, ok := front[cardfile.KeyID].(string); ok {
		if u, err := uuid.Parse(supplied); err == nil {
			id = u.String()
			front[cardfile.KeyID] = id
		}
	}
	base := cardfile.Header{
		ID: id, Board: req.Board, Template: req.Template, Priority: cardfile.PriorityNormal,
		CreatedBy: CreatedByHuman, CreatedAt: s.now().UTC().Format(time.RFC3339),
	}
	h, fields, notes := cardfile.Apply(base, front)
	c := Card{
		Card:      cardfile.Card{Header: h, Fields: fields, Facts: map[string]any{}, Body: body},
		ProjectID: d.Project.ID, ProjectName: d.Project.Name, Position: pos, Revision: 1, Notes: notes,
	}

	events := []event{{"created", map[string]any{"column": Draft}}}
	if req.Submit {
		events = append(events, event{"transition", map[string]any{"from": Draft, "to": pos.Column, "sub_column": Ready}})
	}
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx,
			`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at,
			                    fields, facts, body, column_id, sub_column, rank, revision)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '{}', ?, ?, ?, `+nextRank+`, 1)
			 ON CONFLICT (id) DO NOTHING RETURNING id`,
			h.ID, c.ProjectID, h.Board, h.Template, h.Title, h.Priority, h.CreatedBy, h.CreatedAt,
			toJSON(fields), body, pos.Column, nullable(pos.SubColumn),
			c.ProjectID, h.Board, pos.Column, pos.SubColumn).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrCardExists, h.ID)
		}
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, h.ID, seq, h.CreatedAt, events)
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card created", "project", c.ProjectName, "board", h.Board, "card", h.ID,
		"template", h.Template, "column", Draft)
	if req.Submit {
		s.log.InfoContext(ctx, "card submitted", "card", h.ID, "column", pos.Column)
	}
	c.File = s.render(ctx, c)
	return c, nil
}

// Submit moves a draft to the bottom of its board's entry column's ready.
func (s *Service) Submit(ctx context.Context, ref string) (Card, error) {
	c, err := s.draft(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board)
	if err != nil {
		return Card{}, err
	}
	if !d.Board.Valid() {
		return Card{}, fmt.Errorf("%w: board %q has errors and cannot take cards", ErrInvalidBoard, c.Board)
	}
	pos := Position{Column: d.Board.Board.Entry, SubColumn: Ready}
	at := s.now().UTC().Format(time.RFC3339)
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET column_id = ?, sub_column = ?, rank = `+nextRank+`
			 WHERE id = ? AND column_id = 'draft' RETURNING id`,
			pos.Column, pos.SubColumn, c.ProjectID, c.Board, pos.Column, pos.SubColumn, c.ID).Scan(new(string))
		if err != nil {
			return notDraft(err, c.ID)
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"transition", map[string]any{"from": Draft, "to": pos.Column, "sub_column": Ready}}})
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card submitted", "card", c.ID, "column", pos.Column)
	c.Position = pos
	return c, nil
}

// Edit replaces a draft's fields and body. title and priority are taken from the content when
// present; the fixed header and facts are kept.
func (s *Service) Edit(ctx context.Context, ref, content string) (Card, error) {
	front, body, err := cardfile.Parse([]byte(content))
	if err != nil {
		return Card{}, err
	}
	c, err := s.draft(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	h, fields, notes := cardfile.Apply(c.Header, front)
	at := s.now().UTC().Format(time.RFC3339)
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		err := tx.QueryRowContext(ctx,
			`UPDATE cards SET title = ?, priority = ?, fields = ?, body = ?, revision = revision + 1
			 WHERE id = ? AND column_id = 'draft' RETURNING revision`,
			h.Title, h.Priority, toJSON(fields), body, c.ID).Scan(&c.Revision)
		if err != nil {
			return notDraft(err, c.ID)
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"content", map[string]any{"revision": c.Revision}}})
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card edited", "card", c.ID, "revision", c.Revision)
	c.Header, c.Fields, c.Body, c.Notes = h, fields, body, notes
	c.File = s.render(ctx, c)
	return c, nil
}

// Get reads one card by its id or any unique prefix of it.
func (s *Service) Get(ctx context.Context, ref string) (Card, error) {
	ref = strings.ToLower(strings.TrimSpace(ref))
	if ref == "" || strings.Trim(ref, "0123456789abcdef-") != "" {
		return Card{}, fmt.Errorf("%w: no card matches %q", ErrCardNotFound, ref)
	}
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT c.id, c.project_id, p.name, c.board, c.template, c.title, c.priority, c.created_by,
		        c.created_at, c.fields, c.facts, c.body, c.column_id, COALESCE(c.sub_column, ''), c.revision
		 FROM cards c JOIN projects p ON p.id = c.project_id
		 WHERE c.id LIKE ? ORDER BY c.id LIMIT 2`, ref+"%")
	if err != nil {
		return Card{}, err
	}
	defer rows.Close()
	var found []Card
	for rows.Next() {
		var c Card
		var fields, facts string
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.ProjectName, &c.Board, &c.Template, &c.Title,
			&c.Priority, &c.CreatedBy, &c.CreatedAt, &fields, &facts, &c.Body,
			&c.Position.Column, &c.Position.SubColumn, &c.Revision); err != nil {
			return Card{}, err
		}
		if err := json.Unmarshal([]byte(fields), &c.Fields); err != nil {
			return Card{}, fmt.Errorf("card %s fields: %w", c.ID, err)
		}
		if err := json.Unmarshal([]byte(facts), &c.Facts); err != nil {
			return Card{}, fmt.Errorf("card %s facts: %w", c.ID, err)
		}
		found = append(found, c)
	}
	switch {
	case len(found) == 0:
		return Card{}, fmt.Errorf("%w: no card matches %q", ErrCardNotFound, ref)
	case len(found) > 1:
		return Card{}, fmt.Errorf("%w: %q matches more than one card", ErrAmbiguousCard, ref)
	}
	c := found[0]
	c.File = s.render(ctx, c)
	return c, nil
}

// Positions lists a board's cards by position.
func (s *Service) Positions(ctx context.Context, projectID, boardID string) (Positions, error) {
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT id, column_id, COALESCE(sub_column, '') FROM cards
		 WHERE project_id = ? AND board = ? ORDER BY rank, id`, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := Positions{}
	for rows.Next() {
		var id string
		var p Position
		if err := rows.Scan(&id, &p.Column, &p.SubColumn); err != nil {
			return nil, err
		}
		out[p] = append(out[p], id)
	}
	return out, rows.Err()
}

func (s *Service) draft(ctx context.Context, ref string) (Card, error) {
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	if c.Position.Column != Draft {
		return Card{}, fmt.Errorf("%w: card %s is in %s", ErrNotDraft, c.ID, c.Position.Column)
	}
	return c, nil
}

// render writes the card file, listing the template's fields first when the board is still
// served.
func (s *Service) render(ctx context.Context, c Card) string {
	var order []string
	if d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board); err == nil {
		order = d.Templates[c.Template].Template.FieldOrder()
	}
	return string(cardfile.Render(c.Card, order))
}

// nextRank is the bottom of a position: its placeholders are project, board, column and
// sub-column.
const nextRank = `(SELECT COALESCE(MAX(rank) + 1, 0) FROM cards
                   WHERE project_id = ? AND board = ? AND column_id = ? AND COALESCE(sub_column, '') = ?)`

type event struct {
	kind   string
	detail map[string]any
}

func addEvents(ctx context.Context, tx *sql.Tx, cardID string, seq int64, at string, events []event) error {
	for _, e := range events {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES (?, ?, ?, ?, ?)`,
			cardID, seq, e.kind, at, toJSON(e.detail)); err != nil {
			return err
		}
	}
	return nil
}

func notDraft(err error, id string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: card %s left draft", ErrNotDraft, id)
	}
	return err
}

// toJSON encodes values that came from cardfile.Parse or the store; those always encode.
func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
