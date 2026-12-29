// Package coordinator runs the loop that moves cards through their boards (Conceptual:
// Coordinator loop, Selection). It decides which transition comes next and asks the card
// resource to make it; the resource re-checks every rule under its lock, so a decision made
// on a stale read is refused there rather than applied.
//
// Columns made of human, command and agent steps are worked: a card is started (bound to a
// workspace when the column runs commands or an agent, and holding an agent slot when it runs
// an agent), waits in doing for each answer or dispatched command, then
// is finished, published and pulled into its selected next column. Commands run on the
// executor, off the loop; their results come back through the card resource, which wakes the
// loop. A ready card in a column with a published wait is held before any start until its
// listed-field dependencies have published, and a card in doing at a card gate can wait on
// closed dependencies or children; in every other position open or unresolved dependencies do
// not stop it.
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
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

// Cards is the card resource as the loop uses it.
type Cards interface {
	Flow(ctx context.Context, projectID, boardID string) ([]cards.FlowCard, error)
	Frozen(ctx context.Context, projectID, boardID string) (bool, error)
	Start(ctx context.Context, id string) error
	Finish(ctx context.Context, id string) error
	Check(ctx context.Context, id string) error
	Publish(ctx context.Context, id string) error
	Pull(ctx context.Context, id string) error
	Dispatch(ctx context.Context, id string) (execute.Job, error)
	Complete(ctx context.Context, res execute.Result) error
	FreeWorkspaces(ctx context.Context, projectID string) (int, error)
	FreeSlots(ctx context.Context) (int, error)
	Strand(ctx context.Context, id string) error
}

// Executor runs a dispatched job in the background and reports its result through done.
type Executor interface {
	Run(ctx context.Context, job execute.Job, done func(execute.Result))
}

// Boards lists the served projects in serving order, each with its boards by priority.
type Boards interface {
	Boards(ctx context.Context) ([]project.ProjectBoards, error)
}

// Mirror refreshes a project's definition mirror and returns its boards by priority.
type Mirror interface {
	Pull(ctx context.Context, projectID string) ([]board.Loaded, error)
}

// LandWait reports whether a card's land must wait because the running server cannot load its
// branch harness config.
type LandWait interface {
	LandConfigWait(ctx context.Context, cardID string) (bool, error)
}

// Verbs a move can make.
const (
	Strand   = "strand"
	Finish   = "finish"
	Check    = "check"
	Dispatch = "dispatch"
	Publish  = "publish"
	Pull     = "pull"
	Start    = "start"
)

// Move is one transition chosen for a card.
type Move struct {
	Verb string
	Card string
}

// Default pacing: a project that moved nothing is visited again after Base, doubling up to Max.
// A project whose model gateway was unavailable is not dispatched an agent run for ModelBase,
// doubling to Max.
const (
	Base      = 2 * time.Second
	Max       = 5 * time.Minute
	ModelBase = 30 * time.Second
)

// Loop is the coordinator loop. It remembers which cards were waiting at a dependency gate on
// each board's previous read so entering the waiting state is logged once.
type Loop struct {
	cards    Cards
	boards   Boards
	exec     Executor
	mirror   Mirror
	landWait LandWait
	log      *slog.Logger
	now      func() time.Time
	after    func(time.Duration) <-chan time.Time
	wake     chan struct{}

	mu      sync.Mutex
	woken   map[string]bool
	all     bool
	pace    map[string]*pace
	waiting map[string]map[string]bool
	parked  map[string]bool
}

// pace is one project's backoff: idle visits and the model-gateway retry deadline.
type pace struct {
	delay    time.Duration
	due      time.Time
	model    time.Duration
	modelDue time.Time
}

func newPace(now time.Time) *pace {
	return &pace{delay: Base, due: now, model: ModelBase}
}

// New builds the loop.
func New(c Cards, b Boards, x Executor, log *slog.Logger) *Loop {
	return &Loop{
		cards: c, boards: b, exec: x, log: log, now: time.Now, after: time.After,
		wake: make(chan struct{}, 1), woken: map[string]bool{}, pace: map[string]*pace{},
		waiting: map[string]map[string]bool{}, parked: map[string]bool{},
	}
}

// SetMirror gives the loop the mirror it pulls before the first move of a project's pass.
func (l *Loop) SetMirror(m Mirror) { l.mirror = m }

// SetLandWait gives the loop the pre-dispatch check that parks a land whose branch config the
// running server cannot load; nil disables the check.
func (l *Loop) SetLandWait(w LandWait) { l.landWait = w }

// Wake asks for the project to be visited now; a pass is run as soon as the loop is free.
func (l *Loop) Wake(projectID string) {
	l.mu.Lock()
	l.woken[projectID] = true
	l.mu.Unlock()
	l.signal()
}

// WakeAll asks for every project to be visited now, as when the agent slot pool grows.
func (l *Loop) WakeAll() {
	l.mu.Lock()
	l.all = true
	l.mu.Unlock()
	l.signal()
}

func (l *Loop) signal() {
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
	woken, all := l.woken, l.all
	l.woken, l.all = map[string]bool{}, false
	l.mu.Unlock()

	next := now.Add(Max)
	for _, pb := range pbs {
		l.mu.Lock()
		p := l.pace[pb.Project.ID]
		if p == nil {
			p = newPace(now)
			l.pace[pb.Project.ID] = p
		} else if all || woken[pb.Project.ID] {
			// Wake resets idle pacing, never the model gateway's retry deadline.
			p.delay, p.due = Base, now
		}
		due := p.due
		l.mu.Unlock()
		if !now.Before(due) {
			moved, err := l.project(ctx, pb)
			if err != nil {
				l.log.WarnContext(ctx, "coordinator pass failed", "project", pb.Project.Name, "err", err)
			}
			l.mu.Lock()
			switch {
			case moved > 0:
				p.delay = Base
			case p.delay < Max:
				p.delay = min(2*p.delay, Max)
			}
			p.due = now.Add(p.delay)
			if moved == 0 && p.modelDue.After(now) {
				p.due = p.modelDue
			}
			due = p.due
			l.mu.Unlock()
		}
		if due.Before(next) {
			next = due
		}
	}
	return next.Sub(now)
}

// project makes every move its valid boards allow and returns how many it made. It decides
// whether the cached boards offer a move first; if so, it pulls the project's mirror once and
// re-decides from the reloaded boards before applying anything. A move the card resource
// refuses because the board changed under it, or because no workspace or agent slot is free,
// ends that board's turn.
func (l *Loop) project(ctx context.Context, pb project.ProjectBoards) (int, error) {
	ready, err := l.hasMove(ctx, pb)
	if err != nil || !ready {
		return 0, err
	}
	if l.mirror != nil {
		boards, err := l.mirror.Pull(ctx, pb.Project.ID)
		if err != nil {
			l.log.WarnContext(ctx, "mirror pull failed", "project", pb.Project.Name, "err", err)
		} else {
			pb.Boards = boards
		}
	}
	moved := 0
	for _, b := range pb.Boards {
		if !b.Valid() {
			continue
		}
		for {
			m, ok, err := l.nextBoardMove(ctx, pb.Project.ID, b)
			if err != nil {
				return moved, err
			}
			if !ok {
				break
			}
			if m.Verb == Dispatch && l.landWait != nil {
				wait, err := l.landWait.LandConfigWait(ctx, m.Card)
				if err != nil {
					return moved, err
				}
				if wait {
					l.parked[m.Card] = true
					continue
				}
			}
			if err := l.apply(ctx, pb.Project.ID, pb.Project.Name, m); err != nil && !errors.Is(err, cards.ErrLadderExhausted) {
				if errors.Is(err, cards.ErrColumnFull) || errors.Is(err, cards.ErrWrongPosition) || errors.Is(err, cards.ErrNoWorkspace) ||
					errors.Is(err, cards.ErrNoSlot) || errors.Is(err, cards.ErrWaiting) || errors.Is(err, cards.ErrFrozen) {
					break
				}
				return moved, err
			}
			moved++
		}
	}
	return moved, nil
}

// hasMove reports whether any valid cached board offers a move right now.
func (l *Loop) hasMove(ctx context.Context, pb project.ProjectBoards) (bool, error) {
	for _, b := range pb.Boards {
		if !b.Valid() {
			continue
		}
		_, ok, err := l.nextBoardMove(ctx, pb.Project.ID, b)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// nextBoardMove picks the next move for one valid board, if any.
func (l *Loop) nextBoardMove(ctx context.Context, projectID string, b board.Loaded) (Move, bool, error) {
	flow, err := l.cards.Flow(ctx, projectID, b.Ref.ID)
	if err != nil {
		return Move{}, false, err
	}
	current := make(map[string]bool, len(flow))
	for _, c := range flow {
		if landWaitCandidate(b.Board, c) {
			current[c.ID] = true
		}
	}
	for id := range l.parked {
		if !current[id] {
			delete(l.parked, id)
		}
	}
	key := projectID + "/" + b.Ref.ID
	prev := l.waiting[key]
	now := map[string]bool{}
	for _, c := range flow {
		waiting, reason, hold, step := waitingFor(b.Board, c)
		if !hold {
			continue
		}
		now[c.ID] = true
		if prev[c.ID] {
			continue
		}
		l.log.InfoContext(ctx, "card waiting", "card", c.ID, "column", c.Position.Column,
			"step", step, "waiting", waiting, "reason", reason)
	}
	l.waiting[key] = now
	free, err := l.cards.FreeWorkspaces(ctx, projectID)
	if err != nil {
		return Move{}, false, err
	}
	slots, err := l.cards.FreeSlots(ctx)
	if err != nil {
		return Move{}, false, err
	}
	frozen, err := l.cards.Frozen(ctx, projectID, b.Ref.ID)
	if err != nil {
		return Move{}, false, err
	}
	available := flow
	if len(l.parked) > 0 {
		available = make([]cards.FlowCard, 0, len(flow))
		for _, c := range flow {
			if !l.parked[c.ID] {
				available = append(available, c)
			}
		}
	}
	m, ok := nextMove(b.Board, available, free, slots, l.modelOpen(projectID, l.now()), frozen)
	return m, ok, nil
}

// modelOpen reports whether an agent run may be dispatched for the project at now.
func (l *Loop) modelOpen(projectID string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.pace[projectID]
	return p == nil || !now.Before(p.modelDue)
}

// ModelBackoffs returns each project's active model-gateway backoff deadline. Projects with
// no backoff or whose deadline has passed are omitted.
func (l *Loop) ModelBackoffs() map[string]time.Time {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string]time.Time)
	for id, p := range l.pace {
		if p != nil && p.modelDue.After(now) {
			out[id] = p.modelDue
		}
	}
	return out
}

// noteModelResult updates the project's model-gateway backoff from an agent run's result: an
// unavailable result defers agent dispatch, logging how long until the retry, and backs off
// further up to Max; any other agent result reached the model and resets the backoff.
func (l *Loop) noteModelResult(ctx context.Context, projectID, projectName, cardID string, job execute.Job, res execute.Result) {
	if job.Kind != execute.KindAgent {
		return
	}
	now := l.now()
	l.mu.Lock()
	p := l.pace[projectID]
	if p == nil {
		p = newPace(now)
		l.pace[projectID] = p
	}
	if res.Outcome != execute.Unavailable {
		p.model = ModelBase
		p.modelDue = time.Time{}
		l.mu.Unlock()
		return
	}
	retryIn := p.model
	p.modelDue = now.Add(retryIn)
	p.model = min(2*retryIn, Max)
	l.mu.Unlock()
	l.log.WarnContext(ctx, "model unavailable", "project", projectName, "card", cardID,
		"run_id", res.RunID, "model", job.Model, "err", res.Summary, "retry_in", retryIn.String())
}

func (l *Loop) apply(ctx context.Context, projectID, projectName string, m Move) error {
	switch m.Verb {
	case Finish:
		return l.cards.Finish(ctx, m.Card)
	case Check:
		return l.cards.Check(ctx, m.Card)
	case Dispatch:
		job, err := l.cards.Dispatch(ctx, m.Card)
		if err != nil {
			return err
		}
		l.exec.Run(ctx, job, func(res execute.Result) {
			// Note the model before Complete notifies the loop, so an unavailable result's
			// retry deadline is in place before the next pass can dispatch again.
			l.noteModelResult(ctx, projectID, projectName, m.Card, job, res)
			// A run that finished as the loop stopped is still recorded, so it is not run again.
			if err := l.cards.Complete(context.WithoutCancel(ctx), res); err != nil {
				l.log.WarnContext(ctx, "run result refused", "card", m.Card, "run_id", res.RunID, "err", err)
			}
		})
		return nil
	case Publish:
		return l.cards.Publish(ctx, m.Card)
	case Pull:
		return l.cards.Pull(ctx, m.Card)
	case Strand:
		return l.cards.Strand(ctx, m.Card)
	default:
		return l.cards.Start(ctx, m.Card)
	}
}

// landWaitCandidate reports whether c is a done card in a column whose publish step is land.
func landWaitCandidate(b board.Board, c cards.FlowCard) bool {
	if c.Position.SubColumn != cards.Done {
		return false
	}
	col, _, ok := b.Column(c.Position.Column)
	if !ok {
		return false
	}
	st, ok := col.PublishStep()
	return ok && st.Kind == board.Land
}

// waitingAtGate reports whether c is in doing at a column step that waits on open children
// or closed dependencies, returning the open count and reason for the wait log.
func waitingAtGate(b board.Board, c cards.FlowCard) (int, string, bool) {
	if c.Position.SubColumn != cards.Doing {
		return 0, "", false
	}
	col, _, ok := b.Column(c.Position.Column)
	if !ok || !col.Workable() {
		return 0, "", false
	}
	steps := col.Steps()
	if c.Step >= len(steps) {
		return 0, "", false
	}
	step := steps[c.Step]
	switch {
	case step.WaitsOnChildren() && c.ChildrenOpen > 0:
		return c.ChildrenOpen, "children open", true
	case step.WaitsOnDeps() && c.DepsOpen > 0:
		return c.DepsOpen, c.DepsReason, true
	}
	return 0, "", false
}

// waitingToStart reports whether c is a ready card held by its column's published wait,
// returning the open count and reason for the wait log.
func waitingToStart(c cards.FlowCard) (int, string, bool) {
	if c.Position.SubColumn != cards.Ready || c.WaitOpen <= 0 {
		return 0, "", false
	}
	return c.WaitOpen, c.WaitReason, true
}

// waitingFor classifies c as waiting at a card gate or before a start, returning the open
// count, reason and log step for the wait.
func waitingFor(b board.Board, c cards.FlowCard) (int, string, bool, string) {
	if waiting, reason, hold := waitingAtGate(b, c); hold {
		col, _, _ := b.Column(c.Position.Column)
		return waiting, reason, true, col.Steps()[c.Step].Name
	}
	if waiting, reason, hold := waitingToStart(c); hold {
		return waiting, reason, true, Start
	}
	return 0, "", false, ""
}

// NextMove picks the board's next transition: finish a card whose steps have all passed, then
// check a card at a card gate, then dispatch the command a card in doing is at, then publish a done card (keeping its output, or
// dispatching its publish command), then pull a published card into an open next column, then
// start a ready card — in a column that runs commands or an agent only while one of the
// project's free workspaces is left, and in an agent column only while an agent slot is free. A
// command or agent is dispatched for a card without a workspace only while one is free, and an
// agent for a card without a slot only while one is free. Failed cards and cards with a run in
// flight are never chosen, though they count against WIP. Dependencies hold a ready card back
// while its column declares a published wait and one of its listed-field dependencies has not
// published, and hold a card in doing back while it is at a card gate whose require names
// closed cards and one of its declared dependencies is not closed, or whose require waits on
// children and one of them is not closed; in every other position open dependencies or children
// do not affect selection, and a waiting card still counts against WIP. Within each phase, cards are taken by priority (high first),
// then further right, then nearer the top.
func NextMove(b board.Board, flow []cards.FlowCard, freeWorkspaces, freeSlots int) (Move, bool) {
	return nextMove(b, flow, freeWorkspaces, freeSlots, true, false)
}

// nextMove is NextMove with the project's model gate and the board's freeze flag: when
// agentReady is false an agent action step is not dispatched; when frozen, agent Start and
// Dispatch are withheld, though every non-agent move remains available.
func nextMove(b board.Board, flow []cards.FlowCard, freeWorkspaces, freeSlots int, agentReady, frozen bool) (Move, bool) {
	totals := map[string]int{}
	index := map[string]int{}
	for i, c := range b.Columns {
		index[c.ID] = i
	}
	var inBoard []cards.FlowCard
	strand := ""
	for _, c := range flow {
		if _, ok := index[c.Position.Column]; ok {
			totals[c.Position.Column]++
			if !c.Failed && !c.Running {
				if _, _, wait, _ := waitingFor(b, c); !wait {
					inBoard = append(inBoard, c)
				}
			}
			continue
		}
		if strand == "" && !c.Running {
			strand = c.ID
		}
	}
	if strand != "" {
		return Move{Verb: Strand, Card: strand}, true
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

	canRun := func(c cards.FlowCard) bool { return c.Bound || freeWorkspaces > 0 }
	canRunAgent := func(c cards.FlowCard) bool { return canRun(c) && (c.Slotted || freeSlots > 0) }
	phases := []struct {
		sub  string
		verb func(cards.FlowCard, board.Column) string
	}{
		{cards.Doing, func(c cards.FlowCard, col board.Column) string {
			return verbIf(col.Workable() && c.Step >= len(col.Steps()), Finish)
		}},
		{cards.Doing, func(c cards.FlowCard, col board.Column) string {
			steps := col.Steps()
			return verbIf(col.Workable() && c.Step < len(steps) && steps[c.Step].Kind == board.Card, Check)
		}},
		{cards.Doing, func(c cards.FlowCard, col board.Column) string {
			steps := col.Steps()
			if !col.Workable() || c.Step >= len(steps) {
				return ""
			}
			switch steps[c.Step].Kind {
			case board.Command:
				return verbIf(canRun(c), Dispatch)
			case board.Agent:
				return verbIf(canRunAgent(c) && agentReady && !frozen, Dispatch)
			}
			return ""
		}},
		{cards.Done, func(c cards.FlowCard, col board.Column) string {
			if _, runs := col.PublishStep(); runs {
				return verbIf(col.Workable() && canRun(c), Dispatch)
			}
			return verbIf(col.Workable(), Publish)
		}},
		{cards.Published, func(_ cards.FlowCard, col board.Column) string {
			next := b.Next(col.ID)
			target, _, ok := b.Column(next)
			return verbIf(next == board.Closed || ok && target.Open(totals[next]), Pull)
		}},
		{cards.Ready, func(_ cards.FlowCard, col board.Column) string {
			return verbIf(col.Workable() && (!col.NeedsWorkspace() || freeWorkspaces > 0) && (!col.NeedsSlot() || freeSlots > 0 && !frozen), Start)
		}},
	}
	for _, ph := range phases {
		for _, c := range inBoard {
			if c.Position.SubColumn != ph.sub {
				continue
			}
			if verb := ph.verb(c, b.Columns[index[c.Position.Column]]); verb != "" {
				return Move{Verb: verb, Card: c.ID}, true
			}
		}
	}
	return Move{}, false
}

// verbIf is verb if ok, else "".
func verbIf(ok bool, verb string) string {
	if ok {
		return verb
	}
	return ""
}
