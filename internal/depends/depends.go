// Package depends owns the question "what is this card waiting on?".
//
// It is pure: it reads cards already loaded by the caller and never touches the store, the
// board or HTTP. A dependency is closed only when the resolved card sits in `closed`;
// failed, stranded, draft and every flow column keep the dependent waiting.
package depends

import (
	"fmt"
	"sort"
	"strings"
)

// Card is one card of a project as the resolver sees it.
type Card struct {
	ID, Title, Column, SubColumn string
	DependsOn                    []string // as declared, ids or unique prefixes
	Failed                       bool
}

// Link is one resolved dependency.
type Link struct {
	Ref    string // as declared
	ID     string // resolved card id, "" when unresolved
	Title  string
	Column string
	Sub    string
	Closed bool
	Failed bool
}

// State is one card's dependency state.
type State struct {
	Links     []Link   // one per declared entry, in order
	WaitingOn []string // ids (or the raw ref when unresolved) not yet closed
	Reason    string   // why it waits, incl. unknown/ambiguous/cycle; "" when it does not
}

// Declared reads the declared dependency refs from a card's fields. A missing field or a value
// of the wrong shape yields nil; entries that are not text are kept as the text they render as,
// so the card gate's list check or the resolver can report them instead of losing a dependency.
func Declared(fields map[string]any) []string {
	return ListRefs(fields, "depends_on")
}

// ListRefs reads every entry of the named list field as a ref. A string entry is kept as is and
// any other entry is kept as the text it renders as (fmt.Sprint), so nothing is dropped in
// silence. A missing field or a value that is not a list yields nil.
func ListRefs(fields map[string]any, name string) []string {
	v, ok := fields[name].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(v))
	for _, e := range v {
		if s, ok := e.(string); ok {
			out = append(out, s)
			continue
		}
		out = append(out, fmt.Sprint(e))
	}
	return out
}

// ResolveRefs resolves one list-field's refs in declared order, reusing the same prefix
// matching rules as depends_on. It returns one Link per declared entry, plus the unknown,
// ambiguous and self problems in the same wording Unresolved uses. Duplicates stay in order.
func ResolveRefs(all []Card, self string, refs []string) ([]Link, []string) {
	var links []Link
	var problems []string
	for _, ref := range refs {
		matches := match(all, ref)
		switch len(matches) {
		case 0:
			links = append(links, Link{Ref: ref})
			problems = append(problems, `unknown dependency "`+ref+`"`)
		case 1:
			m := matches[0]
			links = append(links, Link{
				Ref: ref, ID: m.ID, Title: m.Title, Column: m.Column, Sub: m.SubColumn, Closed: m.Column == "closed",
			})
			if m.ID == self {
				problems = append(problems, `dependency "`+ref+`" is the card itself`)
			}
		default:
			links = append(links, Link{Ref: ref})
			problems = append(problems, `ambiguous dependency "`+ref+`"`)
		}
	}
	return links, problems
}

// Unresolved reports, in declared order, each ref that names no card, more than one, or the
// card self. An entry that resolves to exactly one other card yields nothing, whatever
// column it sits in.
func Unresolved(all []Card, self string, refs []string) []string {
	var out []string
	for _, ref := range refs {
		matches := match(all, ref)
		switch len(matches) {
		case 0:
			out = append(out, `unknown dependency "`+ref+`"`)
		case 1:
			if matches[0].ID == self {
				out = append(out, `dependency "`+ref+`" is the card itself`)
			}
		default:
			out = append(out, `ambiguous dependency "`+ref+`"`)
		}
	}
	return out
}

// Resolve maps every card id to its dependency state.
func Resolve(all []Card) map[string]State {
	byID := make(map[string]Card, len(all))
	ids := make([]string, 0, len(all))
	for _, c := range all {
		byID[c.ID] = c
		ids = append(ids, c.ID)
	}
	sort.Strings(ids)

	states := make(map[string]State, len(all))
	for _, id := range ids {
		c := byID[id]
		var st State
		var problems []string
		var failed []string
		var open []string
		for _, ref := range c.DependsOn {
			matches := match(all, ref)
			switch len(matches) {
			case 0:
				st.Links = append(st.Links, Link{Ref: ref})
				st.WaitingOn = append(st.WaitingOn, ref)
				problems = append(problems, `unknown dependency "`+ref+`"`)
			case 1:
				m := matches[0]
				closed := m.Column == "closed" && !m.Failed
				st.Links = append(st.Links, Link{
					Ref: ref, ID: m.ID, Title: m.Title, Column: m.Column, Sub: m.SubColumn,
					Closed: closed, Failed: m.Failed,
				})
				if !closed {
					st.WaitingOn = append(st.WaitingOn, m.ID)
					if m.Failed {
						failed = append(failed, "failed dependency "+m.ID)
					} else {
						open = append(open, m.ID)
					}
				}
			default:
				st.Links = append(st.Links, Link{Ref: ref})
				st.WaitingOn = append(st.WaitingOn, ref)
				problems = append(problems, `ambiguous dependency "`+ref+`"`)
			}
		}
		parts := append(problems, failed...)
		if len(problems) == 0 && len(open) > 0 {
			parts = append(parts, "waiting on "+strings.Join(open, ", "))
		}
		if len(parts) > 0 {
			st.Reason = strings.Join(parts, "; ")
		}
		states[id] = st
	}

	for _, id := range ids {
		path := findCycle(id, states)
		if path == nil {
			continue
		}
		reason := "dependency cycle: " + strings.Join(path, " → ")
		st := states[id]
		if st.Reason == "" {
			st.Reason = reason
		} else {
			st.Reason = reason + "; " + st.Reason
		}
		states[id] = st
	}
	return states
}

// Cycle returns the first dependency cycle reachable from self as "a → b → a", or "" when
// the graph reachable from self is acyclic. It resolves the board once with Resolve and skips
// unresolved or ambiguous links (Link.ID == "") and a direct self-link (Unresolved already
// reports that as the card itself). The path is sliced from the repeated node so a lead-in
// card is not shown as part of the cycle.
func Cycle(all []Card, self string) string {
	states := Resolve(all)
	done := map[string]bool{}
	path := []string{self}
	var walk func(cur string) []string
	walk = func(cur string) []string {
		for _, l := range states[cur].Links {
			if l.ID == "" || l.ID == cur {
				continue
			}
			for i, p := range path {
				if p == l.ID {
					return append(append([]string{}, path[i:]...), l.ID)
				}
			}
			if done[l.ID] {
				continue
			}
			path = append(path, l.ID)
			if p := walk(l.ID); p != nil {
				return p
			}
			path = path[:len(path)-1]
			done[l.ID] = true
		}
		return nil
	}
	if p := walk(self); p != nil {
		return strings.Join(p, " → ")
	}
	return ""
}

// Blocks maps a card id to the ids that name it, in deterministic id order.
func Blocks(states map[string]State) map[string][]string {
	ids := make([]string, 0, len(states))
	for id := range states {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	out := map[string][]string{}
	for _, id := range ids {
		seen := map[string]bool{}
		for _, l := range states[id].Links {
			if l.ID == "" || seen[l.ID] {
				continue
			}
			seen[l.ID] = true
			out[l.ID] = append(out[l.ID], id)
		}
	}
	return out
}

// match returns every card whose id has ref as a prefix. An empty ref matches nothing.
func match(all []Card, ref string) []Card {
	if ref == "" {
		return nil
	}
	var out []Card
	for _, c := range all {
		if strings.HasPrefix(c.ID, ref) {
			out = append(out, c)
		}
	}
	return out
}

// findCycle returns start → … → start when start is on a dependency cycle, else nil.
func findCycle(start string, states map[string]State) []string {
	var walk func(cur string, path []string) []string
	walk = func(cur string, path []string) []string {
		for _, l := range states[cur].Links {
			if l.ID == "" {
				continue
			}
			if l.ID == start {
				return append(append([]string{}, path...), start)
			}
			if inPath(path, l.ID) {
				continue
			}
			if p := walk(l.ID, append(append([]string{}, path...), l.ID)); p != nil {
				return p
			}
		}
		return nil
	}
	return walk(start, []string{start})
}

func inPath(path []string, id string) bool {
	for _, p := range path {
		if p == id {
			return true
		}
	}
	return false
}
