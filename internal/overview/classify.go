package overview

import (
	"strconv"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
)

// BoardInput is the classification input for one board.
type BoardInput struct {
	Frozen       bool
	NeedsYou     bool
	HasRunning   bool
	Doing        bool
	HasActivity  bool
	LastActivity time.Time
	Now          time.Time
}

// ClassifyBoard returns one of the five board activity states, with frozen winning
// first and silent separated from stalled by whether a card is in doing.
func ClassifyBoard(in BoardInput) string {
	if in.Frozen {
		return StateFrozen
	}
	if in.NeedsYou {
		return StateNeedsYou
	}
	if in.HasRunning {
		return StateWorking
	}
	if !in.HasActivity {
		return StateWorking
	}
	age := in.Now.Sub(in.LastActivity)
	if age < Moved {
		return StateWorking
	}
	if !in.Doing && age >= Silent {
		return StateSilent
	}
	if age >= Stalled {
		return StateStalled
	}
	return StateWorking
}

// VerbInput is the classification input for one in-flow card.
type VerbInput struct {
	Column       board.Column
	SubColumn    string
	Step         int
	Failed       bool
	Running      bool
	RunStep      string
	Waiting      bool
	ChildrenOpen int
}

// CardVerb is a card's single derived verb and its chosen step label.
type CardVerb struct {
	Verb string
	Step string
}

// ClassifyVerb applies the exclusive card verb precedence and picks the step label:
// the active run step, the human step awaited in doing, or the column step index.
func ClassifyVerb(in VerbInput) CardVerb {
	index := strconv.Itoa(in.Step)
	if in.Failed {
		return CardVerb{Verb: VerbFailed, Step: index}
	}
	if in.Running {
		step := in.RunStep
		if step == "" {
			step = index
		}
		return CardVerb{Verb: VerbRunning, Step: step}
	}
	if in.SubColumn == "doing" && in.Column.Workable() {
		steps := in.Column.Steps()
		if in.Step >= 0 && in.Step < len(steps) && steps[in.Step].Kind == board.Human {
			return CardVerb{Verb: VerbAwaitingHuman, Step: steps[in.Step].Name}
		}
	}
	if waitsOnChildren(in.Column) && in.ChildrenOpen > 0 {
		return CardVerb{Verb: VerbDelivering, Step: index}
	}
	if in.Waiting {
		return CardVerb{Verb: VerbWaitingOnDependency, Step: index}
	}
	return CardVerb{Verb: VerbWaitingForSeat, Step: index}
}

// ClassifyColumn returns one of the five column states from that column's in-flow
// cards in snapshot order. A waiting_for_seat card counts as waiting only in the
// doing sub-column of a workable column; queued and finished cards leave it idle.
func ClassifyColumn(col board.Column, cards []Card) string {
	human := false
	waiting := false
	ok := false
	for _, c := range cards {
		switch c.Verb {
		case VerbFailed:
			return ColumnStateBlocked
		case VerbAwaitingHuman:
			human = true
		case VerbWaitingOnDependency, VerbDelivering:
			waiting = true
		case VerbWaitingForSeat:
			if c.SubColumn == "doing" && col.Workable() {
				waiting = true
			}
		case VerbRunning:
			ok = true
		}
	}
	if human {
		return ColumnStateHuman
	}
	if waiting {
		return ColumnStateWaiting
	}
	if ok {
		return ColumnStateOK
	}
	return ColumnStateIdle
}

// waitsOnChildren reports whether the column declares a children-closed card gate.
func waitsOnChildren(c board.Column) bool {
	for _, step := range c.Steps() {
		if step.WaitsOnChildren() {
			return true
		}
	}
	return false
}
