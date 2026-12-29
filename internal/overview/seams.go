package overview

import (
	"fmt"

	"github.com/graeme-lockley/ai-harness/internal/board"
)

// cardRefs returns the card's unresolved/closed dependency references as wire CardRefs,
// keeping unresolved refs as their raw id.
func cardRefs(d *projectData, cardID string) []CardRef {
	state := d.deps[cardID]
	out := make([]CardRef, 0, len(state.WaitingOn))
	for _, ref := range state.WaitingOn {
		if target, ok := d.byID[ref]; ok {
			out = append(out, CardRef{Project: d.name, Board: target.Board, ID: target.ID, Title: target.Title})
			continue
		}
		out = append(out, CardRef{Project: d.name, ID: ref})
	}
	return out
}

// cardSeams builds the dependency and open-children seams for one in-flow card on a board.
func cardSeams(d *projectData, card storedCard) []Seam {
	var out []Seam
	state := d.deps[card.ID]
	for _, ref := range state.WaitingOn {
		if target, ok := d.byID[ref]; ok {
			out = append(out, Seam{
				Kind:          SeamWaitingOnDependency,
				Card:          card.ID,
				TargetProject: d.name,
				TargetBoard:   target.Board,
				TargetCard:    target.ID,
				Label:         fmt.Sprintf("waiting on %s #%s", target.Board, shortID(target.ID)),
			})
			continue
		}
		out = append(out, Seam{
			Kind:          SeamWaitingOnDependency,
			Card:          card.ID,
			TargetProject: d.name,
			TargetCard:    ref,
			Label:         "waiting on " + ref,
		})
	}
	if n := d.children[card.ID]; n > 0 {
		out = append(out, Seam{
			Kind:  SeamChildrenOpen,
			Card:  card.ID,
			Count: n,
			Label: fmt.Sprintf("children open %d", n),
		})
	}
	return out
}

// shortID is the 8-rune identifier prefix used in seam labels.
func shortID(id string) string {
	r := []rune(id)
	if len(r) > 8 {
		r = r[:8]
	}
	return string(r)
}

// inFlow reports whether a card is in a declared flow column with a non-empty sub-column.
func inFlow(b board.Board, c storedCard) (board.Column, bool) {
	if c.SubColumn == "" {
		return board.Column{}, false
	}
	col, _, ok := b.Column(c.Column)
	if !ok {
		return board.Column{}, false
	}
	return col, true
}

// verbFor derives one card's verb and step label from the board column and relation state.
func verbFor(b board.Board, d *projectData, c storedCard) (CardVerb, board.Column, bool) {
	col, ok := inFlow(b, c)
	if !ok {
		return CardVerb{}, board.Column{}, false
	}
	runStep := ""
	if c.RunID != "" {
		for _, r := range d.runs {
			if r.ID == c.RunID {
				runStep = r.Step
				break
			}
		}
	}
	v := ClassifyVerb(VerbInput{
		Column:       col,
		SubColumn:    c.SubColumn,
		Step:         c.Step,
		Failed:       c.Failed,
		Running:      c.Running,
		RunStep:      runStep,
		Waiting:      len(d.deps[c.ID].WaitingOn) > 0,
		ChildrenOpen: d.children[c.ID],
	})
	return v, col, true
}
