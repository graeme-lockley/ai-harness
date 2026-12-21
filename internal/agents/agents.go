// Package agents holds the agent slot pool size N while the server runs, and the view of the
// held slots that /health, GET /agents and the agents stream share.
package agents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/serverconfig"
)

// Idle is the Pi status of a held slot whose card has no run in flight.
const Idle = "idle"

// FlagNote is the note a resize carries when the server was started with an explicit --agents.
const FlagNote = "this server was started with --agents, which overrides the saved value at the next start"

var (
	// ErrInvalid: the pool size is negative.
	ErrInvalid = errors.New("invalid pool size")
	// ErrConfigWrite: server.yaml could not be written, so N is unchanged.
	ErrConfigWrite = errors.New("config write failed")
)

// Test seam — overridden in tests only.
var saveAgents = serverconfig.SaveAgents

// SlotLister lists the held agent slots.
type SlotLister interface {
	Slots(ctx context.Context) ([]cards.HeldSlot, error)
}

// Pool is the agent slot pool: its size N, and the slots cards hold.
type Pool struct {
	path     string
	fromFlag bool
	log      *slog.Logger

	mu       sync.Mutex
	n        int
	slots    SlotLister
	piStatus func(card string) string
	setN     func(int)
	wake     func()
	changed  func()
}

// New builds a pool of n slots whose size is saved to the server config at path; fromFlag is
// whether n came from an explicit --agents.
func New(n int, path string, fromFlag bool, log *slog.Logger) *Pool {
	return &Pool{path: path, fromFlag: fromFlag, log: log, n: n, setN: func(int) {}, wake: func() {}, changed: func() {}}
}

// SetSlots lists held slots from slots, each with its card's live Pi status from piStatus while
// the card has a run in flight. Until it is called no slot is held.
func (p *Pool) SetSlots(slots SlotLister, piStatus func(card string) string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.slots, p.piStatus = slots, piStatus
}

// SetHooks sets what a resize does besides saving: setN applies the new size, wake wakes the
// coordinator and changed tells the agents stream.
func (p *Pool) SetHooks(setN func(int), wake, changed func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setN, p.wake, p.changed = setN, wake, changed
}

// N is the pool size.
func (p *Pool) N() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n
}

// Agents is the pool as /health reports it: N, the slots held, and each held slot, lowest first.
func (p *Pool) Agents(ctx context.Context) (api.HealthAgents, error) {
	p.mu.Lock()
	n, slots, piStatus := p.n, p.slots, p.piStatus
	p.mu.Unlock()
	a := api.HealthAgents{Slots: n, Running: []api.HealthAgentRun{}}
	if slots == nil {
		return a, nil
	}
	held, err := slots.Slots(ctx)
	if err != nil {
		return api.HealthAgents{}, err
	}
	a.Held = len(held)
	for _, slot := range held {
		status := Idle
		if st := piStatus(slot.Card); slot.Running && st != "" {
			status = st
		}
		a.Running = append(a.Running, api.HealthAgentRun{
			Slot: slot.Slot, CardId: slot.Card, Project: slot.Project, PiStatus: status, LogUrl: slot.Log,
		})
	}
	return a, nil
}

// Set resizes the pool to n and saves it to server.yaml. Raising n frees slots at once;
// lowering it is a burn-down: nothing running is stopped, and new starts are refused until
// enough slots are released.
func (p *Pool) Set(ctx context.Context, n int) (api.AgentsSet, error) {
	if n < 0 {
		return api.AgentsSet{}, fmt.Errorf("%w: agents must be >= 0, not %d", ErrInvalid, n)
	}
	p.mu.Lock()
	if err := saveAgents(p.path, n); err != nil {
		p.mu.Unlock()
		return api.AgentsSet{}, fmt.Errorf("%w: %v", ErrConfigWrite, err)
	}
	prev := p.n
	p.n = n
	setN, wake, changed := p.setN, p.wake, p.changed
	p.mu.Unlock()
	setN(n)
	wake()
	changed()
	a, err := p.Agents(ctx)
	if err != nil {
		return api.AgentsSet{}, err
	}
	p.log.InfoContext(ctx, "agents set", "from", prev, "to", n, "held", a.Held, "path", p.path)
	out := api.AgentsSet{Agents: a, Previous: prev}
	if p.fromFlag {
		out.Note = FlagNote
	}
	return out, nil
}
