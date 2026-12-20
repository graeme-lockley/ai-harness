// Package coordinator runs the loop that moves cards through their boards (Conceptual:
// Coordinator loop, Selection). It decides which transition comes next and asks the card
// resource to make it; the resource re-checks every rule under its lock, so a decision made
// on a stale read is refused there rather than applied.
//
// Only columns made of human steps are worked so far: a card is started, waits in doing for
// each answer, then is finished, published and pulled into its selected next column.
package coordinator

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

// Cards is the card resource as the loop uses it.
type Cards interface {
	Flow(ctx context.Context, projectID, boardID string) ([]cards.FlowCard, error)
	Start(ctx context.Context, id string) error
	Finish(ctx context.Context, id string) error
	Publish(ctx context.Context, id string) error
	Pull(ctx context.Context, id string) error
}

// Boards lists the served projects in serving order, each with its boards by priority.
type Boards interface {
	Boards(ctx context.Context) ([]project.ProjectBoards, error)
}

// Verbs a move can make.
const (
	Finish  = "finish"
	Publish = "publish"
	Pull    = "pull"
	Start   = "start"
)

// Move is one transition chosen for a card.
type Move struct {
	Verb string
	Card string
}

// Default pacing: a project that moved nothing is visited again after Base, doubling up to Max.
const (
	Base = 2 * time.Second
	Max  = 60 * time.Second
)

// Loop is the coordinator loop.
type Loop struct {
	cards  Cards
	boards Boards
	log    *slog.Logger
	now    func() time.Time
	after  func(time.Duration) <-chan time.Time
	wake   chan struct{}

	mu    sync.Mutex
	woken map[string]bool
	pace  map[string]*pace
}

// pace is one project's backoff.
type pace struct {
	delay time.Duration
	due   time.Time
}

// New builds the loop.
func New(c Cards, b Boards, log *slog.Logger) *Loop {
	return &Loop{
		cards: c, boards: b, log: log, now: time.Now, after: time.After,
		wake: make(chan struct{}, 1), woken: map[string]bool{}, pace: map[string]*pace{},
	}
}

// Wake asks for the project to be visited now; a pass is run as soon as the loop is free.
func (l *Loop) Wake(projectID string) {
	l.mu.Lock()
	l.woken[projectID] = true
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Run passes over the projects until ctx ends: at once, when woken, and when the next project
// is due.
func (l *Loop) Run(ctx context.Context) {
	l.log.InfoContext(ctx, "coordinator started")
	for {
		wait := l.pass(ctx)
		select {
		case <-ctx.Done():
			l.log.Info("coordinator stopped")
			return
		case <-l.wake:
		case <-l.after(wait):
		}
	}
}

// pass visits every project that is due or woken and returns how long until the next one is.
func (l *Loop) pass(ctx context.Context) time.Duration {
	pbs, err := l.boards.Boards(ctx)
	if err != nil {
		l.log.WarnContext(ctx, "coordinator pass failed", "err", err)
		return Max
	}
	now := l.now()
	l.mu.Lock()
	woken := l.woken
	l.woken = map[string]bool{}
	l.mu.Unlock()

	next := now.Add(Max)
	for _, pb := range pbs {
		p := l.pace[pb.Project.ID]
		if p == nil || woken[pb.Project.ID] {
			p = &pace{delay: Base, due: now}
			l.pace[pb.Project.ID] = p
		}
		if !now.Before(p.due) {
			moved, err := l.project(ctx, pb)
			if err != nil {
				l.log.WarnContext(ctx, "coordinator pass failed", "project", pb.Project.Name, "err", err)
			}
			switch {
			case moved > 0:
				p.delay = Base
			case p.delay < Max:
				p.delay = min(2*p.delay, Max)
			}
			p.due = now.Add(p.delay)
		}
		if p.due.Before(next) {
			next = p.due
		}
	}
	return next.Sub(now)
}

// project makes every move its valid boards allow and returns how many it made. A move the
// card resource refuses because the board changed under it ends that board's turn.
func (l *Loop) project(ctx context.Context, pb project.ProjectBoards) (int, error) {
	moved := 0
	for _, b := range pb.Boards {
		if !b.Valid() {
			continue
		}
		for {
			flow, err := l.cards.Flow(ctx, pb.Project.ID, b.Ref.ID)
			if err != nil {
				return moved, err
			}
			m, ok := NextMove(b.Board, flow)
			if !ok {
				break
			}
			if err := l.apply(ctx, m); err != nil {
				if errors.Is(err, cards.ErrColumnFull) || errors.Is(err, cards.ErrWrongPosition) {
					break
				}
				return moved, err
			}
			moved++
		}
	}
	return moved, nil
}

func (l *Loop) apply(ctx context.Context, m Move) error {
	switch m.Verb {
	case Finish:
		return l.cards.Finish(ctx, m.Card)
	case Publish:
		return l.cards.Publish(ctx, m.Card)
	case Pull:
		return l.cards.Pull(ctx, m.Card)
	default:
		return l.cards.Start(ctx, m.Card)
	}
}

// NextMove picks the board's next transition: finish a card whose steps are all answered,
// then publish a done card, then pull a published card into an open next column, then start a
// ready card — the loop's verify, publish, pull and start, in that order. Within each, cards
// are taken by priority (high first), then further right, then nearer the top.
func NextMove(b board.Board, flow []cards.FlowCard) (Move, bool) {
	totals := map[string]int{}
	index := map[string]int{}
	for i, c := range b.Columns {
		index[c.ID] = i
	}
	var inBoard []cards.FlowCard
	for _, c := range flow {
		if _, ok := index[c.Position.Column]; ok {
			totals[c.Position.Column]++
			inBoard = append(inBoard, c)
		}
	}
	sort.SliceStable(inBoard, func(i, j int) bool {
		a, c := inBoard[i], inBoard[j]
		if (a.Priority == cardfile.PriorityHigh) != (c.Priority == cardfile.PriorityHigh) {
			return a.Priority == cardfile.PriorityHigh
		}
		if index[a.Position.Column] != index[c.Position.Column] {
			return index[a.Position.Column] > index[c.Position.Column]
		}
		return a.Rank < c.Rank
	})

	phases := []struct {
		verb     string
		sub      string
		eligible func(cards.FlowCard, board.Column) bool
	}{
		{Finish, cards.Doing, func(c cards.FlowCard, col board.Column) bool {
			return col.Runnable() && c.Step >= len(col.Steps())
		}},
		{Publish, cards.Done, func(_ cards.FlowCard, col board.Column) bool { return col.Runnable() }},
		{Pull, cards.Published, func(_ cards.FlowCard, col board.Column) bool {
			next := b.Next(col.ID)
			target, _, ok := b.Column(next)
			return next == board.Closed || ok && target.Open(totals[next])
		}},
		{Start, cards.Ready, func(_ cards.FlowCard, col board.Column) bool { return col.Runnable() }},
	}
	for _, ph := range phases {
		for _, c := range inBoard {
			col := b.Columns[index[c.Position.Column]]
			if c.Position.SubColumn == ph.sub && ph.eligible(c, col) {
				return Move{Verb: ph.verb, Card: c.ID}, true
			}
		}
	}
	return Move{}, false
}
