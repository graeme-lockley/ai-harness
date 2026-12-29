// Package cards is the card resource: it owns card rows and their history in the store
// (Conceptual: Card, Draft and submit). Content is not judged here; only frontmatter that
// cannot be read, a missing title, an id that already exists, and addressing errors are refused.
package cards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/depends"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/serverconfig"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

var (
	// ErrCardExists: the supplied id is already a card.
	ErrCardExists = errors.New("card exists")
	// ErrMissingTitle: the card has no title, or its title is only whitespace.
	ErrMissingTitle = errors.New("missing title")
	// ErrCardNotFound: no card id starts with the reference.
	ErrCardNotFound = errors.New("card not found")
	// ErrAmbiguousCard: more than one card id starts with the reference.
	ErrAmbiguousCard = errors.New("ambiguous card")
	// ErrNotDraft: the operation is only for cards in draft.
	ErrNotDraft = errors.New("not a draft")
	// ErrInvalidBoard: the board is invalid, so it cannot take cards into its flow.
	ErrInvalidBoard = errors.New("invalid board")
	// ErrColumnFull: the target column is at its WIP limit.
	ErrColumnFull = errors.New("column full")
	// ErrNotAwaitingAnswer: the card is not waiting on a human step.
	ErrNotAwaitingAnswer = errors.New("not awaiting an answer")
	// ErrWrongPosition: the card is not where a coordinator transition expects it.
	ErrWrongPosition = errors.New("wrong position")
	// ErrNoWorkspace: the project has no workspace free for the card.
	ErrNoWorkspace = errors.New("no workspace")
	// ErrNoSlot: every agent slot is held.
	ErrNoSlot = errors.New("no agent slot")
	// ErrLadderExhausted: the card's next attempt fell beyond its column's escalation ladder,
	// and the card has been failed.
	ErrLadderExhausted = errors.New("escalation ladder exhausted")
	// ErrFrozen: the card's board is frozen, so no new agent work may start.
	ErrFrozen = errors.New("board frozen — resume the board first")
	// ErrNotFailed: restart is only for failed cards.
	ErrNotFailed = errors.New("not failed")
	// ErrNotStranded: move is only for cards in the stranded holding column.
	ErrNotStranded = errors.New("not stranded")
	// ErrUnknownColumn: the target column is not on the card's board.
	ErrUnknownColumn = errors.New("unknown column")
	// ErrDependedOn: an open card depends on this one.
	ErrDependedOn = errors.New("depended on")
	// ErrRunning: a command is running for the card.
	ErrRunning = errors.New("running")
	// ErrLanded: the card has land history and cannot be deleted.
	ErrLanded = errors.New("landed")
	// ErrStaleRevision: the edit was based on a revision the card has moved past.
	ErrStaleRevision = errors.New("stale revision")
	// ErrWaiting: the card is waiting at a dependency gate; nothing was recorded.
	ErrWaiting = errors.New("card waiting")
	// ErrParentNotFound: no card id starts with the parent reference.
	ErrParentNotFound = errors.New("parent not found")
	// ErrAmbiguousParent: more than one card id starts with the parent reference.
	ErrAmbiguousParent = errors.New("ambiguous parent")
	// ErrParentProject: the proposed parent is in another project.
	ErrParentProject = errors.New("parent in another project")
	// ErrParentSelf: the card cannot be its own parent.
	ErrParentSelf = errors.New("card cannot be its own parent")
	// ErrParentCycle: linking the parent would make a cycle.
	ErrParentCycle = errors.New("parent cycle")
)

// requireTitle refuses a card whose title is empty or only whitespace.
func requireTitle(title string) error {
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("%w: title is required: add a `title:` line to the frontmatter", ErrMissingTitle)
	}
	return nil
}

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

// LandConfig checks a branch's harness config before land is dispatched; the executor
// implements it.
type LandConfig interface {
	CheckLandConfig(ctx context.Context, dir, branch string) error
}

// FreezeState reads a board's server-owned freeze flag through a query reader, so card writes
// can read it in their active transaction.
type FreezeState interface {
	Frozen(ctx context.Context, q store.Queryer, projectID, boardID string) (bool, error)
}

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
	// Awaiting is the human step the card waits on in doing: board.ActionStep or a gate id.
	Awaiting string
	// Notes are protected changes that were discarded on this write.
	Notes []string
	// Step counts the steps answered in the current column; Rank orders the card in its
	// position, lowest first.
	Step int
	Rank int
	// Failed is set when the column's attempts ran out; Attempts counts the failed tries in the
	// current column.
	Failed   bool
	Attempts int
	// Running is the step of the run in flight, if any; LastRun is the card's latest run.
	Running string
	LastRun *Run
	// Slot is the agent slot the card holds, if any.
	Slot *int
	// WaitingOn is the dependencies of the card that are not yet closed; WaitingReason is the
	// resolver's sentence explaining the wait, empty when not waiting. WaitingToStart is true
	// when the card is ready in a column whose wait holds it until every listed-field dependency
	// has published its plan.
	WaitingOn      []string
	WaitingReason  string
	WaitingToStart bool
	// TemplateViews is the card's resolved template views; nil when the template is unknown,
	// invalid, viewless or no longer served.
	TemplateViews []template.View
	// Parent is the structural parent summary, nil when the card has none.
	Parent *Family
	// Children are summaries of cards whose parent is this card; non-nil, ordered by
	// created_at then id.
	Children []Family
}

// Family is a compact relative of a card: enough to show and follow a parent or child link.
type Family struct {
	ID        string
	Title     string
	Board     string
	Column    string
	SubColumn string
}

// Run is a record of one command step run for a card.
type Run struct {
	ID        string
	Column    string
	Step      string
	Kind      string
	Attempt   int
	StartedAt string
	EndedAt   string
	// Outcome is ok, stuck or interrupted, or empty while the run is in flight; ExitCode is nil
	// until the command exits.
	Outcome  string
	ExitCode *int
	Summary  string
	// Log is the path of the run's log file.
	Log string
	// Model is an agent run's Pi model (`provider/id`); empty for a command, a card gate or
	// Pi's default model.
	Model string
}

// RefRun is the compact summary of a card's latest run that a board ref carries: the fields a
// card face needs. It deliberately omits the summary, log and exit code of Run so no card
// content or host path reaches a snapshot.
type RefRun struct {
	ID        string
	Column    string
	Step      string
	Kind      string
	Attempt   int
	StartedAt string
	EndedAt   string
	Outcome   string
	Model     string
}

// Ref is a card as a board lists it. Awaiting and Running are as on Card; Awaiting is empty
// when the board is not served. LastRun is nil when the card has never run.
type Ref struct {
	ID             string
	Title          string
	Priority       string
	Attempts       int
	Failed         bool
	Awaiting       string
	Running        string
	Facts          map[string]any
	DependsOn      []string
	WaitingOn      []string
	WaitingReason  string
	WaitingToStart bool
	LastRun        *RefRun
	// Parent is the structural parent summary, nil when the card has none.
	Parent *Family
	// Children are summarized children; non-nil, ordered by created_at then id.
	Children []Family
}

// Positions lists cards by position, each list in rank order.
type Positions map[Position][]Ref

// NewRequest creates a card. Project may be empty when the board id is unique. Content must
// include a non-empty title in its frontmatter; the body comes from the content, not the
// template.
type NewRequest struct {
	Project  string
	Board    string
	Template string
	Content  string
	Parent   string
	Submit   bool
}

// EditRequest replaces a card's content, optionally conditional on the revision the editor was
// based on. A nil Revision edits unconditionally, as the CLI does.
type EditRequest struct {
	Content  string
	Revision *int
}

// Service is the card resource.
// State changes run one at a time under mu; reads do not take it.
type Service struct {
	mu         sync.Mutex
	notify     func(projectID string)
	wakeAll    func()
	store      *store.Store
	freeze     FreezeState
	landConfig LandConfig
	landWait   map[string]bool
	defs       Definitions
	log        *slog.Logger
	newID      func() string
	now        func() time.Time
	ws         Workspaces
	// agents is N, changed live by SetAgents; it shadows ws.Agents.
	agents atomic.Int64
	cfg    serverconfig.Config
}

// New builds the card resource.
func New(st *store.Store, defs Definitions, log *slog.Logger) *Service {
	return &Service{store: st, defs: defs, log: log, newID: uuid.NewString, now: time.Now,
		landWait: map[string]bool{}, notify: func(string) {}, wakeAll: func() {}}
}

// SetLandConfig sets the checker LandConfigWait uses before land is dispatched; nil disables
// the pre-dispatch wait check.
func (s *Service) SetLandConfig(c LandConfig) { s.landConfig = c }

// SetFreezeState sets the freeze-state reader used to guard agent admission and restart; nil
// means every board is treated as active.
func (s *Service) SetFreezeState(freeze FreezeState) { s.freeze = freeze }

// Frozen reports whether projectID's boardID is frozen, reading through the store; with no
// freeze state set it reports not frozen.
func (s *Service) Frozen(ctx context.Context, projectID, boardID string) (bool, error) {
	return s.frozen(ctx, s.store.DB(), projectID, boardID)
}

// frozen reads boardID's freeze flag through q, the store or an active transaction.
func (s *Service) frozen(ctx context.Context, q store.Queryer, projectID, boardID string) (bool, error) {
	if s.freeze == nil {
		return false, nil
	}
	return s.freeze.Frozen(ctx, q, projectID, boardID)
}

// SetNotifier registers fn to be told, after commit, which project a client change touched:
// a submit, an answer or a reorder.
func (s *Service) SetNotifier(fn func(projectID string)) { s.notify = fn }

// SetSlotNotifier registers fn to be told, after commit, that an agent slot was released so
// every project may now be able to move.
func (s *Service) SetSlotNotifier(fn func()) { s.wakeAll = fn }

// New creates a card in draft, or at the entry column's ready when Submit is set.
func (s *Service) New(ctx context.Context, req NewRequest) (Card, error) {
	d, err := s.defs.Definitions(ctx, req.Project, req.Board)
	if err != nil {
		return Card{}, err
	}
	front, body := map[string]any{}, ""
	if req.Content != "" {
		parsed, parsedBody, err := cardfile.Parse([]byte(req.Content))
		if err != nil {
			return Card{}, err
		}
		front, body = parsed.FieldsAs(d.Templates[req.Template].Template.TextFields()), parsedBody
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
	c := Card{
		Card:      cardfile.Card{Fields: map[string]any{}, Facts: map[string]any{}, Body: body},
		ProjectID: d.Project.ID, ProjectName: d.Project.Name, Position: pos, Revision: 1,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		parentID := ""
		if req.Parent != "" {
			p, err := resolveParent(ctx, tx, req.Parent)
			if err != nil {
				return err
			}
			if p.projectID != c.ProjectID {
				return fmt.Errorf("%w: card %s is in project %s", ErrParentProject, p.id, p.projectID)
			}
			if p.id == id {
				return fmt.Errorf("%w: card %s", ErrParentSelf, id)
			}
			if err := checkParentCycle(ctx, tx, id, p.id); err != nil {
				return err
			}
			parentID = p.id
		}
		base := cardfile.Header{
			ID: id, Board: req.Board, Template: req.Template, Priority: cardfile.PriorityNormal,
			CreatedBy: CreatedByHuman, CreatedAt: s.now().UTC().Format(time.RFC3339), ParentID: parentID,
		}
		h, fields, notes := cardfile.Apply(base, front)
		if err := requireTitle(h.Title); err != nil {
			return err
		}
		c.Header, c.Fields, c.Notes = h, fields, notes
		events := []event{{"created", map[string]any{"column": Draft}}}
		if req.Submit {
			open, err := entryOpen(ctx, tx, c.ProjectID, d.Board.Board)
			if err != nil {
				return err
			}
			if open {
				events = append(events, event{"transition", map[string]any{"from": Draft, "to": pos.Column, "sub_column": Ready}})
			} else {
				c.Notes = append(c.Notes, fmt.Sprintf("column_full: entry column %q is full; the card stays in draft", pos.Column))
				pos = Position{Column: Draft}
				c.Position = pos
			}
		}
		err := tx.QueryRowContext(ctx,
			`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at,
			                    fields, facts, body, column_id, sub_column, rank, revision, parent_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '{}', ?, ?, ?, `+nextRank+`, 1, ?)
			 ON CONFLICT (id) DO NOTHING RETURNING id`,
			h.ID, c.ProjectID, h.Board, h.Template, h.Title, h.Priority, h.CreatedBy, h.CreatedAt,
			toJSON(fields), body, pos.Column, nullable(pos.SubColumn),
			c.ProjectID, h.Board, pos.Column, pos.SubColumn, nullable(parentID)).Scan(new(string))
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
	s.log.InfoContext(ctx, "card created", "project", c.ProjectName, "board", c.Board, "card", c.ID,
		"template", c.Template, "column", Draft, "parent", c.ParentID)
	if c.Position.Column != Draft {
		s.log.InfoContext(ctx, "card submitted", "card", c.ID, "column", c.Position.Column)
		s.notify(c.ProjectID)
	}
	s.decorate(ctx, &c)
	return c, nil
}

// entryOpen reports whether b's entry column can take one more card.
func entryOpen(ctx context.Context, tx *sql.Tx, projectID string, b board.Board) (bool, error) {
	col, _, _ := b.Column(b.Entry)
	total, err := countColumn(ctx, tx, projectID, b.ID, col.ID)
	return col.Open(total), err
}

// countColumn is columnTotal; tests replace it to fail.
var countColumn = columnTotal

// columnTotal counts the cards in every sub-column of a column.
func columnTotal(ctx context.Context, tx *sql.Tx, projectID, boardID, column string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cards WHERE project_id = ? AND board = ? AND column_id = ?`,
		projectID, boardID, column).Scan(&n)
	return n, err
}

// Submit moves a draft to the bottom of its board's entry column's ready.
func (s *Service) Submit(ctx context.Context, ref string) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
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
		open, err := entryOpen(ctx, tx, c.ProjectID, d.Board.Board)
		if err != nil {
			return err
		}
		if !open {
			return fmt.Errorf("%w: entry column %q is full; the card stays in draft", ErrColumnFull, pos.Column)
		}
		err = tx.QueryRowContext(ctx,
			`UPDATE cards SET column_id = ?, sub_column = ?, rank = `+nextRank+`, step = 0
			 WHERE id = ? AND column_id = 'draft' RETURNING rank`,
			pos.Column, pos.SubColumn, c.ProjectID, c.Board, pos.Column, pos.SubColumn, c.ID).Scan(&c.Rank)
		if err != nil {
			return notDraft(err, c.ID)
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"transition", map[string]any{"from": Draft, "to": pos.Column, "sub_column": Ready}}})
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card submitted", "card", c.ID, "column", pos.Column)
	s.notify(c.ProjectID)
	c.Position = pos
	return c, nil
}

// Edit replaces a card's fields and body, in draft or anywhere in the flow while no command runs
// for it. title and priority are taken from the content when present, and the result must keep
// a non-empty title; the fixed header and facts are kept.
func (s *Service) Edit(ctx context.Context, ref string, req EditRequest) (Card, error) {
	parsed, body, err := cardfile.Parse([]byte(req.Content))
	if err != nil {
		return Card{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	front := parsed.Fields()
	if d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board); err == nil {
		front = parsed.FieldsAs(d.Templates[c.Template].Template.TextFields())
	}
	if c.Running != "" {
		return Card{}, fmt.Errorf("%w: card %s is running %s", ErrRunning, c.ID, c.Running)
	}
	if req.Revision != nil && *req.Revision != c.Revision {
		return Card{}, fmt.Errorf("%w: card %s is at revision %d, not %d", ErrStaleRevision, c.ID, c.Revision, *req.Revision)
	}
	h, fields, notes := cardfile.Apply(c.Header, front)
	if err := requireTitle(h.Title); err != nil {
		return Card{}, err
	}
	at := s.now().UTC().Format(time.RFC3339)
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, seq int64) error {
		var err error
		if req.Revision == nil {
			err = tx.QueryRowContext(ctx,
				`UPDATE cards SET title = ?, priority = ?, fields = ?, body = ?, revision = revision + 1
				 WHERE id = ? AND run_id IS NULL RETURNING revision`,
				h.Title, h.Priority, toJSON(fields), body, c.ID).Scan(&c.Revision)
		} else {
			err = tx.QueryRowContext(ctx,
				`UPDATE cards SET title = ?, priority = ?, fields = ?, body = ?, revision = revision + 1
				 WHERE id = ? AND run_id IS NULL AND revision = ? RETURNING revision`,
				h.Title, h.Priority, toJSON(fields), body, c.ID, *req.Revision).Scan(&c.Revision)
		}
		if errors.Is(err, sql.ErrNoRows) {
			if req.Revision == nil {
				return fmt.Errorf("%w: card %s started a run", ErrRunning, c.ID)
			}
			var rev int
			var runID sql.NullString
			if err := tx.QueryRowContext(ctx, `SELECT revision, run_id FROM cards WHERE id = ?`, c.ID).Scan(&rev, &runID); err != nil {
				return err
			}
			if runID.Valid {
				return fmt.Errorf("%w: card %s started a run", ErrRunning, c.ID)
			}
			return fmt.Errorf("%w: card %s is at revision %d, not %d", ErrStaleRevision, c.ID, rev, *req.Revision)
		}
		if err != nil {
			return err
		}
		return addEvents(ctx, tx, c.ID, seq, at, []event{{"content", map[string]any{"revision": c.Revision}}})
	}); err != nil {
		return Card{}, err
	}
	s.log.InfoContext(ctx, "card edited", "card", c.ID, "revision", c.Revision)
	s.notify(c.ProjectID)
	c.Header, c.Fields, c.Body, c.Notes = h, fields, body, notes
	s.decorate(ctx, &c)
	return c, nil
}

// SetParent sets or clears a card's structural parent. An empty parent clears it. The parent
// must exist, be in the same project, not be the card itself and not create a cycle. The parent
// is store state: this does not bump the card's revision, write a card event or wake the
// coordinator.
func (s *Service) SetParent(ctx context.Context, ref, parent string) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return Card{}, err
	}
	target := ""
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
		if parent != "" {
			p, err := resolveParent(ctx, tx, parent)
			if err != nil {
				return err
			}
			if p.projectID != c.ProjectID {
				return fmt.Errorf("%w: card %s is in project %s", ErrParentProject, p.id, p.projectID)
			}
			if p.id == c.ID {
				return fmt.Errorf("%w: card %s", ErrParentSelf, c.ID)
			}
			if err := checkParentCycle(ctx, tx, c.ID, p.id); err != nil {
				return err
			}
			target = p.id
		}
		_, err := tx.ExecContext(ctx, `UPDATE cards SET parent_id = ? WHERE id = ?`, nullable(target), c.ID)
		return err
	}); err != nil {
		return Card{}, err
	}
	c.ParentID = target
	s.log.InfoContext(ctx, "card parent set", "card", c.ID, "project", c.ProjectName, "parent", target)
	s.decorate(ctx, &c)
	return c, nil
}

// parentRef is a resolved parent card and its project.
type parentRef struct {
	id        string
	projectID string
}

// resolveParent resolves a parent reference inside tx with the same syntax as Get.
func resolveParent(ctx context.Context, tx *sql.Tx, ref string) (parentRef, error) {
	ref = strings.ToLower(strings.TrimSpace(ref))
	if ref == "" || strings.Trim(ref, "0123456789abcdef-") != "" {
		return parentRef{}, fmt.Errorf("%w: no card matches %q", ErrParentNotFound, ref)
	}
	var n int
	var p parentRef
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(MAX(id), ''), COALESCE(MAX(project_id), '')
		 FROM (SELECT id, project_id FROM cards WHERE id LIKE ? ORDER BY id LIMIT 2)`, ref+"%").
		Scan(&n, &p.id, &p.projectID); err != nil {
		return parentRef{}, err
	}
	switch {
	case n == 0:
		return parentRef{}, fmt.Errorf("%w: no card matches %q", ErrParentNotFound, ref)
	case n > 1:
		return parentRef{}, fmt.Errorf("%w: %q matches more than one card", ErrAmbiguousParent, ref)
	}
	return p, nil
}

// checkParentCycle refuses linking cardID under parentID when walking parentID's ancestors
// reaches cardID. A visited set stops a pre-existing corrupt loop.
func checkParentCycle(ctx context.Context, tx *sql.Tx, cardID, parentID string) error {
	seen := map[string]bool{}
	for cur := parentID; cur != ""; {
		if cur == cardID {
			return fmt.Errorf("%w: card %s cannot descend from itself", ErrParentCycle, cardID)
		}
		if seen[cur] {
			return nil
		}
		seen[cur] = true
		var next sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT parent_id FROM cards WHERE id = ?`, cur).Scan(&next)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		cur = next.String
	}
	return nil
}

// hasLandRun reports whether cardID has any run of kind land, whatever its outcome.
var hasLandRun = func(ctx context.Context, db *sql.DB, cardID string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE card_id = ? AND kind = 'land'`, cardID).Scan(&n)
	return n > 0, err
}

// Delete removes a card in any column and its runs and events, releasing its workspace and
// slot. A card that is running, has land history, or is depended on by a non-closed card on
// the same board is refused and nothing is written. Run log files under runs/ remain on disk.
func (s *Service) Delete(ctx context.Context, ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(ctx, ref)
	if err != nil {
		return err
	}
	if c.Running != "" {
		return fmt.Errorf("%w: card %s is running %s", ErrRunning, c.ID, c.Running)
	}
	landed, err := hasLandRun(ctx, s.store.DB(), c.ID)
	if err != nil {
		return err
	}
	if landed {
		return fmt.Errorf("%w: card %s has land history", ErrLanded, c.ID)
	}
	deps, err := s.dependants(ctx, c)
	if err != nil {
		return err
	}
	if len(deps) > 0 {
		return fmt.Errorf("%w: card %s is depended on by %s", ErrDependedOn, c.ID, strings.Join(deps, ", "))
	}
	var ws string
	if _, err := s.store.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
		var err error
		if ws, err = release(ctx, tx, c.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM runs WHERE card_id = ?`, c.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM card_events WHERE card_id = ?`, c.ID); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `DELETE FROM cards WHERE id = ? RETURNING id`, c.ID).Scan(new(string))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: card %s vanished under the lock", ErrCardNotFound, c.ID)
		}
		return err
	}); err != nil {
		return err
	}
	s.releasedSlot(ctx, c, c.Slot)
	s.logWorkspace(ctx, "workspace released", c, ws)
	s.log.InfoContext(ctx, "card deleted", "project", c.ProjectName, "board", c.Board, "card", c.ID, "column", c.Position.Column)
	s.notify(c.ProjectID)
	return nil
}

// Get reads one card by its id or any unique prefix of it.
func (s *Service) Get(ctx context.Context, ref string) (Card, error) {
	ref = strings.ToLower(strings.TrimSpace(ref))
	if ref == "" || strings.Trim(ref, "0123456789abcdef-") != "" {
		return Card{}, fmt.Errorf("%w: no card matches %q", ErrCardNotFound, ref)
	}
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT c.id, c.project_id, p.name, c.board, c.template, c.title, c.priority, c.created_by,
		        c.created_at, COALESCE(c.parent_id, ''), c.fields, c.facts, c.body, c.column_id, COALESCE(c.sub_column, ''), c.revision,
		        c.step, c.rank, c.failed, c.attempts,
		        COALESCE((SELECT r.step FROM runs r WHERE r.id = c.run_id), ''), c.slot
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
			&c.Priority, &c.CreatedBy, &c.CreatedAt, &c.ParentID, &fields, &facts, &c.Body,
			&c.Position.Column, &c.Position.SubColumn, &c.Revision, &c.Step, &c.Rank,
			&c.Failed, &c.Attempts, &c.Running, &c.Slot); err != nil {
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
	if c.LastRun, err = s.lastRun(ctx, c.ID); err != nil {
		return Card{}, err
	}
	if err := s.decorateCard(ctx, &c); err != nil {
		return Card{}, err
	}
	return c, nil
}

// lastRun reads a card's latest run, or nil when it has none.
func (s *Service) lastRun(ctx context.Context, cardID string) (*Run, error) {
	var r Run
	var exit sql.NullInt64
	err := s.store.DB().QueryRowContext(ctx,
		`SELECT id, column_id, step, kind, attempt, started_at, COALESCE(ended_at, ''), COALESCE(outcome, ''),
		        exit_code, summary, log, model
		 FROM runs WHERE card_id = ? ORDER BY started_at DESC, rowid DESC LIMIT 1`, cardID).
		Scan(&r.ID, &r.Column, &r.Step, &r.Kind, &r.Attempt, &r.StartedAt, &r.EndedAt, &r.Outcome, &exit, &r.Summary, &r.Log, &r.Model)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	if exit.Valid {
		code := int(exit.Int64)
		r.ExitCode = &code
	}
	return &r, nil
}

// Positions lists a board's cards by position.
func (s *Service) Positions(ctx context.Context, projectID, boardID string) (Positions, error) {
	rows, err := s.store.DB().QueryContext(ctx,
		`SELECT c.id, c.title, c.priority, c.attempts, c.failed, c.facts, c.column_id, COALESCE(c.sub_column, ''), c.step,
		        COALESCE((SELECT r.step FROM runs r WHERE r.id = c.run_id), ''), c.fields,
		        r.id, COALESCE(r.column_id, ''), COALESCE(r.step, ''), COALESCE(r.kind, ''), COALESCE(r.attempt, 0),
		        COALESCE(r.started_at, ''), COALESCE(r.ended_at, ''), COALESCE(r.outcome, ''), COALESCE(r.model, '')
		 FROM cards c
		 LEFT JOIN (SELECT id, card_id, column_id, step, kind, attempt, started_at,
		                   COALESCE(ended_at, '') AS ended_at, COALESCE(outcome, '') AS outcome, model,
		                   ROW_NUMBER() OVER (PARTITION BY card_id
		                                      ORDER BY started_at DESC, rowid DESC) AS rn
		            FROM runs) r ON r.card_id = c.id AND r.rn = 1
		 WHERE c.project_id = ? AND c.board = ? ORDER BY c.rank, c.id`, projectID, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	d, lookupErr := s.defs.Lookup(ctx, projectID, boardID)
	type item struct {
		pos    Position
		ref    Ref
		fields map[string]any
	}
	var items []item
	var all []depends.Card
	for rows.Next() {
		var r Ref
		var c Card
		var facts, fields string
		var run RefRun
		var runID sql.NullString
		if err := rows.Scan(&r.ID, &r.Title, &r.Priority, &r.Attempts, &r.Failed, &facts,
			&c.Position.Column, &c.Position.SubColumn, &c.Step, &r.Running, &fields,
			&runID, &run.Column, &run.Step, &run.Kind, &run.Attempt, &run.StartedAt,
			&run.EndedAt, &run.Outcome, &run.Model); err != nil {
			return nil, err
		}
		if runID.Valid {
			run.ID = runID.String
			r.LastRun = &run
		}
		if err := json.Unmarshal([]byte(facts), &r.Facts); err != nil {
			return nil, fmt.Errorf("card %s facts: %w", r.ID, err)
		}
		var f map[string]any
		if err := json.Unmarshal([]byte(fields), &f); err != nil {
			return nil, fmt.Errorf("card %s fields: %w", r.ID, err)
		}
		r.DependsOn = depends.Declared(f)
		if lookupErr == nil {
			c.Failed = r.Failed
			r.Awaiting = awaiting(d.Board.Board, c)
		}
		all = append(all, depends.Card{ID: r.ID, Title: r.Title, Column: c.Position.Column,
			SubColumn: c.Position.SubColumn, DependsOn: r.DependsOn, Failed: r.Failed})
		items = append(items, item{pos: c.Position, ref: r, fields: f})
	}
	rows.Close()
	idx, err := loadFamily(ctx, s.store.DB(), projectID)
	if err != nil {
		return nil, err
	}
	states := depends.Resolve(all)
	boardOK := lookupErr == nil && d.Board.Valid()
	out := Positions{}
	for _, it := range items {
		it.ref.WaitingOn = states[it.ref.ID].WaitingOn
		it.ref.WaitingReason = states[it.ref.ID].Reason
		if boardOK {
			if col, _, ok := d.Board.Board.Column(it.pos.Column); ok {
				it.ref.WaitingToStart = planWaitFor(d.Board.Board, col, it.pos, all, it.ref.ID, it.fields).Open > 0
			}
		}
		it.ref.Parent, it.ref.Children = idx.attach(it.ref.ID)
		out[it.pos] = append(out[it.pos], it.ref)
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

// familyIndex is one project's cards indexed for derived family summaries.
type familyIndex struct {
	byID     map[string]Family
	parentOf map[string]string
	children map[string][]Family
}

// loadFamily reads one project's cards in created_at, id order and indexes their parent links.
func loadFamily(ctx context.Context, db *sql.DB, projectID string) (idx familyIndex, err error) {
	rows, err := db.QueryContext(ctx,
		`SELECT id, title, board, column_id, COALESCE(sub_column, ''), COALESCE(parent_id, '')
		 FROM cards WHERE project_id = ? ORDER BY created_at, id`, projectID)
	if err != nil {
		return familyIndex{}, err
	}
	defer rows.Close()
	idx = familyIndex{byID: map[string]Family{}, parentOf: map[string]string{}, children: map[string][]Family{}}
	for rows.Next() {
		var f Family
		var parentID string
		if err := rows.Scan(&f.ID, &f.Title, &f.Board, &f.Column, &f.SubColumn, &parentID); err != nil {
			return familyIndex{}, err
		}
		idx.byID[f.ID] = f
		if parentID != "" {
			idx.parentOf[f.ID] = parentID
			idx.children[parentID] = append(idx.children[parentID], f)
		}
	}
	return idx, rows.Err()
}

// attach returns id's parent summary (nil when unset or unknown) and a non-nil copy of its
// children in created_at, id order.
func (idx familyIndex) attach(id string) (*Family, []Family) {
	var parent *Family
	if pid := idx.parentOf[id]; pid != "" {
		if f, ok := idx.byID[pid]; ok {
			p := f
			parent = &p
		}
	}
	src := idx.children[id]
	children := make([]Family, len(src))
	copy(children, src)
	return parent, children
}

// decorate fills what is derived from the board: the rendered file, listing the template's
// fields first, and the step a card in doing waits on. Neither is known once the board is no
// longer served, so the file then lists fields alphabetically. A family read failure leaves the
// family summaries empty, like the dependency read.
func (s *Service) decorate(ctx context.Context, c *Card) {
	_ = s.decorateCard(ctx, c)
}

// decorateCard is decorate, returning a family read error. Get propagates it; other callers
// ignore it through decorate.
func (s *Service) decorateCard(ctx context.Context, c *Card) error {
	var order []string
	c.TemplateViews = nil
	c.WaitingToStart = false
	var waitBoard board.Board
	waitBoardOK := false
	if d, err := s.defs.Lookup(ctx, c.ProjectID, c.Board); err == nil {
		tmpl := d.Templates[c.Template]
		order = tmpl.Template.FieldOrder()
		c.TemplateViews = tmpl.Views()
		c.Awaiting = awaiting(d.Board.Board, *c)
		if d.Board.Valid() {
			waitBoard, waitBoardOK = d.Board.Board, true
		}
	}
	var familyErr error
	if idx, err := loadFamily(ctx, s.store.DB(), c.ProjectID); err != nil {
		c.Parent, c.Children = nil, []Family{}
		familyErr = err
	} else {
		c.Parent, c.Children = idx.attach(c.ID)
	}
	c.WaitingOn, c.WaitingReason = s.waitingOn(ctx, *c)
	if waitBoardOK {
		c.WaitingToStart = s.waitingToStart(ctx, *c, waitBoard)
	}
	c.File = string(cardfile.Render(c.Card, order))
	return familyErr
}

// waitingToStart reports whether c is ready in a column whose wait excludes it.
func (s *Service) waitingToStart(ctx context.Context, c Card, b board.Board) bool {
	col, _, ok := b.Column(c.Position.Column)
	if !ok || len(col.Wait) == 0 || c.Position.SubColumn != Ready {
		return false
	}
	all, err := s.boardCards(ctx, s.store.DB(), c.ProjectID, c.Board)
	if err != nil {
		return false
	}
	return planWaitFor(b, col, c.Position, all, c.ID, c.Fields).Open > 0
}

// waitingOn resolves c's dependencies against every card on its board, including holding
// cards, so prefixes resolve. A read failure leaves the waiting ids and reason empty.
func (s *Service) waitingOn(ctx context.Context, c Card) ([]string, string) {
	st, err := s.depState(ctx, c)
	if err != nil {
		return nil, ""
	}
	return st.WaitingOn, st.Reason
}

// boardCards reads every card on a board, holding columns included, so prefixes resolve.
func (s *Service) boardCards(ctx context.Context, q store.Queryer, projectID, board string) ([]depends.Card, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, title, column_id, COALESCE(sub_column, ''), failed, fields FROM cards
		 WHERE project_id = ? AND board = ?`, projectID, board)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []depends.Card
	for rows.Next() {
		var d depends.Card
		var fields string
		if err := rows.Scan(&d.ID, &d.Title, &d.Column, &d.SubColumn, &d.Failed, &fields); err != nil {
			return nil, err
		}
		var f map[string]any
		if err := json.Unmarshal([]byte(fields), &f); err != nil {
			return nil, fmt.Errorf("card %s fields: %w", d.ID, err)
		}
		d.DependsOn = depends.Declared(f)
		all = append(all, d)
	}
	return all, rows.Err()
}

// dependants lists the ids of cards on c's board that name c and are not closed.
func (s *Service) dependants(ctx context.Context, c Card) ([]string, error) {
	all, err := s.boardCards(ctx, s.store.DB(), c.ProjectID, c.Board)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]depends.Card, len(all))
	for _, d := range all {
		byID[d.ID] = d
	}
	var out []string
	for _, id := range depends.Blocks(depends.Resolve(all))[c.ID] {
		if byID[id].Column != Closed {
			out = append(out, id)
		}
	}
	return out, nil
}

// depState resolves c's dependency state against every card on its board, holding cards
// included, so prefixes resolve.
func (s *Service) depState(ctx context.Context, c Card) (depends.State, error) {
	all, err := s.boardCards(ctx, s.store.DB(), c.ProjectID, c.Board)
	if err != nil {
		return depends.State{}, err
	}
	return depends.Resolve(all)[c.ID], nil
}

// awaiting is the human step c waits on, or "" when it is not in doing of a workable column
// at a human step, or has failed.
func awaiting(b board.Board, c Card) string {
	s, ok := current(b, c)
	if !ok || s.Kind != board.Human {
		return ""
	}
	return s.Name
}

// current is the step c is at in doing of a workable column, if it has one left and has not
// failed.
func current(b board.Board, c Card) (board.Step, bool) {
	col, _, ok := b.Column(c.Position.Column)
	steps := col.Steps()
	if !ok || c.Position.SubColumn != Doing || c.Failed || !col.Workable() || c.Step >= len(steps) {
		return board.Step{}, false
	}
	return steps[c.Step], true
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

// factsEvent records that keys of the card's facts were written by source
// ("run", "answer" or "restart"); nil when nothing changed. Values are not recorded —
// the current values are on the card.
func factsEvent(source string, keys []string) []event {
	if len(keys) == 0 {
		return nil
	}
	sorted := slices.Clone(keys)
	slices.Sort(sorted)
	return []event{{"facts", map[string]any{"source": source, "keys": sorted}}}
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

// Seq is the store's change counter: every change to a card advances it.
func (s *Service) Seq(ctx context.Context) (int64, error) { return s.store.Seq(ctx) }
