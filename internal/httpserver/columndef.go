package httpserver

import (
	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
)

// toColumnDefinition maps a column's full loaded definition to the wire shape. Gates and next
// are always non-nil so they serialise as arrays; optional members stay absent when undeclared.
func toColumnDefinition(c board.Column) api.ColumnDefinition {
	d := api.ColumnDefinition{
		Description: c.Description,
		Gates:       []api.ColumnDefinitionGate{},
		Next:        []api.ColumnDefinitionNext{},
	}
	if c.Action != nil {
		a := toActionDefinition(*c.Action)
		d.Action = &a
	}
	for _, g := range c.Gates {
		d.Gates = append(d.Gates, toGateDefinition(g))
	}
	if c.Publish != nil {
		p := toPublishDefinition(*c.Publish)
		d.Publish = &p
	}
	if to, limit, ok := c.ReworkTarget(); ok {
		d.Rework = &api.ColumnDefinitionRework{Column: to, Limit: limit}
	}
	if len(c.Wait) > 0 {
		d.Wait = &api.ColumnDefinitionWait{Published: strs(c.Wait)}
	}
	for _, n := range c.Next {
		d.Next = append(d.Next, toNextDefinition(n))
	}
	return d
}

func toActionDefinition(a board.Action) api.ColumnDefinitionAction {
	out := api.ColumnDefinitionAction{
		Description: a.Description,
		Type:        api.ColumnDefinitionActionType(a.Type),
		Prompt:      a.Prompt,
		Run:         a.Run,
		Budget:      a.Budget,
		Timeout:     a.Timeout,
		Attempts:    a.Attempts,
	}
	for _, e := range a.Escalation {
		out.Escalation = append(out.Escalation, toEscalationDefinition(e))
	}
	return out
}

func toEscalationDefinition(e board.Escalation) api.ColumnDefinitionEscalation {
	return api.ColumnDefinitionEscalation{
		Attempts:    e.Attempts,
		Model:       e.Model,
		Description: e.Description,
	}
}

func toGateDefinition(g board.Gate) api.ColumnDefinitionGate {
	out := api.ColumnDefinitionGate{
		Id:          g.ID,
		Type:        api.ColumnDefinitionGateType(g.Type),
		Description: g.Description,
		Run:         g.Run,
		Timeout:     g.Timeout,
		Model:       g.Model,
		Prompt:      g.Prompt,
	}
	if g.Require != nil {
		r := toRequireDefinition(*g.Require)
		out.Require = &r
	}
	return out
}

func toRequireDefinition(r board.Require) api.ColumnDefinitionRequire {
	return api.ColumnDefinitionRequire{
		Header:         strs(r.Header),
		Fields:         strs(r.Fields),
		Sections:       strs(r.Sections),
		Checklists:     strs(r.Checklists),
		Closed:         strs(r.Closed),
		Resolved:       strs(r.Resolved),
		ChildrenClosed: r.ChildrenClosed,
	}
}

func strs(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return append([]string(nil), in...)
}

func toPublishDefinition(p board.Publish) api.ColumnDefinitionPublish {
	return api.ColumnDefinitionPublish{
		Description: p.Description,
		Type:        api.ColumnDefinitionPublishType(p.Type),
		Run:         p.Run,
		Timeout:     p.Timeout,
		Prompt:      p.Prompt,
	}
}

func toNextDefinition(n board.Next) api.ColumnDefinitionNext {
	return api.ColumnDefinitionNext{Column: n.Column, When: n.When}
}
