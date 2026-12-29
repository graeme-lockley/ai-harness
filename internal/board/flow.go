package board

import (
	"strings"
	"time"
)

// ActionStep names a column's action among its steps; gates are named by their ids.
const ActionStep = "action"

// Step kinds the coordinator works. A Card step is a `card` gate, checked in-process; an Agent
// step is an `agent` action, run by Pi through the runner.
const (
	Human   = "human"
	Command = "command"
	Card    = "card"
	Agent   = "agent"
	Land    = "land"
)

// Keep is the publish that keeps a column's output where it is.
const Keep = "keep"

// DefaultTimeout bounds a command step whose board gives no timeout; DefaultBudget bounds an
// agent action whose board gives no budget.
const (
	DefaultTimeout = 10 * time.Minute
	DefaultBudget  = 30 * time.Minute
)

// Step is one thing a card waits on in doing: the column's action, then each gate in order.
type Step struct {
	Name string
	Kind string
	Run  string
	// Timeout bounds a Command step; for an Agent step it is the action's budget.
	Timeout time.Duration
	// Require is what a Card step checks.
	Require *Require
	// Prompt is an Agent step's prompt file; its model depends on the attempt (Column.Model).
	Prompt string
}

// Steps lists the column's steps in order: its `human`, `command` or `agent` action, then each
// `human`, `command` or `card` gate. Other gate types are left out; a column that has any is not
// Workable.
func (c Column) Steps() []Step {
	var steps []Step
	switch {
	case c.Action == nil:
	case c.Action.Type == Human || c.Action.Type == Command:
		steps = append(steps, Step{Name: ActionStep, Kind: c.Action.Type, Run: c.Action.Run, Timeout: timeout(c.Action.Timeout)})
	case c.Action.Type == Agent:
		st := Step{Name: ActionStep, Kind: Agent, Prompt: c.Action.Prompt, Timeout: DefaultBudget}
		if d, err := time.ParseDuration(c.Action.Budget); err == nil {
			st.Timeout = d
		}
		steps = append(steps, st)
	}
	for _, g := range c.Gates {
		switch g.Type {
		case Human, Command:
			steps = append(steps, Step{Name: g.ID, Kind: g.Type, Run: g.Run, Timeout: timeout(g.Timeout)})
		case Card:
			steps = append(steps, Step{Name: g.ID, Kind: Card, Require: g.Require})
		}
	}
	return steps
}

// WaitsOnDeps reports whether the step is a `card` gate that requires the cards named by a
// `closed` list field to be closed.
func (s Step) WaitsOnDeps() bool {
	return s.Kind == Card && s.Require != nil && len(s.Require.Closed) > 0
}

// WaitsOnChildren reports whether the step is a `card` gate that requires every child of the
// card to be closed.
func (s Step) WaitsOnChildren() bool {
	return s.Kind == Card && s.Require != nil && s.Require.ChildrenClosed
}

// WaitsOnPublished reports whether the column waits for the cards named by the list field to
// have published their plan before a ready card starts.
func (c Column) WaitsOnPublished(field string) bool {
	for _, f := range c.Wait {
		if f == field {
			return true
		}
	}
	return false
}

// CardGates lists the column's `card` gates in order.
func (c Column) CardGates() []Gate {
	var gates []Gate
	for _, g := range c.Gates {
		if g.Type == Card {
			gates = append(gates, g)
		}
	}
	return gates
}

// PublishStep is the column's publish as a step when it runs one — a `command` publish or a
// `land` publish, told apart by Step.Kind. A column that keeps, or has no publish, has none.
func (c Column) PublishStep() (Step, bool) {
	if c.Publish == nil || (c.Publish.Type != Command && c.Publish.Type != Land) {
		return Step{}, false
	}
	return Step{Name: "publish", Kind: c.Publish.Type, Run: c.Publish.Run,
		Timeout: timeout(c.Publish.Timeout)}, true
}

// Attempts is how many times the column's action may be tried before the card is failed: the
// sum of the escalation rungs' `attempts` (a rung of 0 counting as 1) for an agent action with
// a ladder, else the action's `attempts`, or 1.
func (c Column) Attempts() int {
	if ladder := c.ladder(); len(ladder) > 0 {
		total := 0
		for _, r := range ladder {
			total += max(r.Attempts, 1)
		}
		return total
	}
	if c.Action != nil && c.Action.Attempts > 0 {
		return c.Action.Attempts
	}
	return 1
}

// Model is the model name attempt (1-based) of the column's agent action runs on: the rung the
// attempt falls in, or "" (Pi's default) without a ladder. It is false when the attempt falls
// beyond the ladder, as it can after the ladder is shortened under a card.
func (c Column) Model(attempt int) (string, bool) {
	ladder := c.ladder()
	if len(ladder) == 0 {
		return "", true
	}
	for _, r := range ladder {
		if attempt <= max(r.Attempts, 1) {
			return r.Model, true
		}
		attempt -= max(r.Attempts, 1)
	}
	return "", false
}

// ladder is the escalation ladder of the column's agent action, if it has one.
func (c Column) ladder() []Escalation {
	if c.Action == nil || c.Action.Type != Agent {
		return nil
	}
	return c.Action.Escalation
}

// Workable reports whether the coordinator can work a card through this column today: its
// action is absent, `human`, `command` or `agent`, every gate is `human`, `command` or `card`,
// and publish is absent, `keep`, `command` or `land`.
func (c Column) Workable() bool {
	if c.Action != nil && c.Action.Type != Human && c.Action.Type != Command && c.Action.Type != Agent {
		return false
	}
	for _, g := range c.Gates {
		if g.Type != Human && g.Type != Command && g.Type != Card {
			return false
		}
	}
	return c.Publish == nil || c.Publish.Type == Keep || c.Publish.Type == Command || c.Publish.Type == Land
}

// NeedsWorkspace reports whether a card in this column runs a command, an agent or a land, and
// so binds a workspace from start until it is published.
func (c Column) NeedsWorkspace() bool {
	if _, ok := c.PublishStep(); ok {
		return true
	}
	for _, s := range c.Steps() {
		if s.Kind == Command || s.Kind == Agent {
			return true
		}
	}
	return false
}

// NeedsSlot reports whether the column runs an agent, and so holds an agent slot from start
// until the card reaches done.
func (c Column) NeedsSlot() bool {
	return c.Action != nil && c.Action.Type == Agent
}

// timeout parses a validated board timeout, defaulting when it is absent.
func timeout(s string) time.Duration {
	if d, err := time.ParseDuration(s); err == nil {
		return d
	}
	return DefaultTimeout
}

// ReworkTarget is where an exhausted failure in this column goes: the target column and the
// effective hop limit (default 1). It is false when the column declares no target.
func (c Column) ReworkTarget() (string, int, bool) {
	if c.Rework == nil || strings.TrimSpace(c.Rework.Column) == "" {
		return "", 0, false
	}
	limit := c.Rework.Limit
	if limit < 1 {
		limit = 1
	}
	return c.Rework.Column, limit, true
}

// Open reports whether a column holding total cards across its four sub-columns can take one
// more. A column without a limit is open.
func (c Column) Open(total int) bool {
	return c.WIP == nil || c.WIP.Unlimited || total < c.WIP.Limit
}

// Column finds a column by id and returns its index.
func (b Board) Column(id string) (Column, int, bool) {
	for i, c := range b.Columns {
		if c.ID == id {
			return c, i, true
		}
	}
	return Column{}, -1, false
}

// Next is the selected next of column id: the first `next` row without a predicate, or the
// next declared column when there are no rows, or Closed after the last column. Rows with a
// `when` are skipped until predicates are interpreted, so a column whose every row has one
// has no selected next and "" is returned; so is an unknown column.
func (b Board) Next(id string) string {
	c, i, ok := b.Column(id)
	switch {
	case !ok:
		return ""
	case len(c.Next) > 0:
		for _, n := range c.Next {
			if n.When == "" {
				return n.Column
			}
		}
		return ""
	case i+1 < len(b.Columns):
		return b.Columns[i+1].ID
	default:
		return Closed
	}
}
