package board

// ActionStep names a column's human action among its steps; gates are named by their ids.
const ActionStep = "action"

// Steps lists the human steps a card answers in this column, in order: the action when it is
// `human`, then every `human` gate.
func (c Column) Steps() []string {
	var steps []string
	if c.Action != nil && c.Action.Type == "human" {
		steps = append(steps, ActionStep)
	}
	for _, g := range c.Gates {
		if g.Type == "human" {
			steps = append(steps, g.ID)
		}
	}
	return steps
}

// Runnable reports whether the coordinator can work a card through this column today: its
// action is absent or `human`, every gate is `human`, and publish is absent or `keep`.
func (c Column) Runnable() bool {
	if c.Action != nil && c.Action.Type != "human" {
		return false
	}
	for _, g := range c.Gates {
		if g.Type != "human" {
			return false
		}
	}
	return c.Publish == nil || c.Publish.Type == "keep"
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
