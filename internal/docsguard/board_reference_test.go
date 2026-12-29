package docsguard

import (
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/board"
)

// fencedYAMLBlocks returns every fenced ```yaml block in rel, without the fences.
func fencedYAMLBlocks(t *testing.T, rel string) []string {
	t.Helper()
	var blocks []string
	var current []string
	inYAML := false
	for _, line := range strings.Split(read(t, rel), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case !inYAML && trimmed == "```yaml":
			inYAML = true
			current = nil
		case inYAML && trimmed == "```":
			blocks = append(blocks, strings.Join(current, "\n"))
			inYAML = false
		case inYAML:
			current = append(current, line)
		}
	}
	if inYAML {
		t.Fatalf("%s: unterminated yaml fence", rel)
	}
	return blocks
}

func TestBoardReferenceExamplesParse(t *testing.T) {
	const rel = "docs/board-reference.md"
	blocks := fencedYAMLBlocks(t, rel)
	if len(blocks) == 0 {
		t.Fatalf("%s: has no fenced yaml examples", rel)
	}
	configs, boards := 0, 0
	for i, block := range blocks {
		trimmed := strings.TrimSpace(block)
		if strings.HasPrefix(trimmed, "integration:") {
			configs++
			if _, err := board.ParseConfig([]byte(block)); err != nil {
				t.Errorf("%s yaml block %d does not parse as project config: %v", rel, i+1, err)
			}
			continue
		}
		boards++
		b, errs := board.ParseBoard("example", []byte(block))
		if len(errs) != 0 {
			t.Errorf("%s yaml block %d does not parse as board %q: %v", rel, i+1, "example", errs)
			continue
		}
		if b.ID != "example" {
			t.Errorf("%s yaml block %d parsed board id %q, want example", rel, i+1, b.ID)
		}
	}
	if configs == 0 {
		t.Errorf("%s: has no project config example", rel)
	}
	if boards == 0 {
		t.Errorf("%s: has no board example", rel)
	}
}

func TestBoardReferenceDocumentsSchema(t *testing.T) {
	const rel = "docs/board-reference.md"
	raw := read(t, rel)
	text := strings.Join(strings.Fields(raw), " ")
	for _, field := range []string{
		"integration", "boards", "priority", "id", "version", "entry", "columns",
		"description", "wip", "action", "wait", "published", "gates", "publish", "next", "rework",
		"type", "prompt", "run", "budget", "timeout", "attempts", "escalation",
		"model", "require", "fields", "sections", "checklists", "header",
		"closed", "resolved", "children_closed", "column", "limit", "when",
		"waiting_to_start",
	} {
		if !strings.Contains(raw, "`"+field+"`") {
			t.Errorf("%s: does not document field %q", rel, field)
		}
	}
	for _, needle := range []string{
		"Boards are configurable project configuration",
		"the harness hard-codes no board layout",
		"`human`, `agent` or `command`",
		"`human`, `command`, `card` or `llm`",
		"`keep`, `command`, `land`, `agent` or `human`",
		"`draft`, `closed` and `stranded`",
		"`unlimited` disables the limit",
		"default `30m`",
		"default `10m`",
		"defaults to 1",
		"a rung of 0 counts as 1",
		"sum of the rung attempts",
		"`land` in a project with `integration: main`",
		"`land needs integration: branch`",
		"unknown key",
		"report every validation problem together",
		"`closed` is the drain",
		"Optional pre-start wait `{published: [<field>]}`",
		"This is a **pre-start wait** owned by the column, not a `card` gate",
		"a dependency in `closed` is published",
		"published only in its `published` sub-column",
		"a dependency in `draft`, `stranded`, a column not on the board, a waiting column before `published`, or an unresolved, ambiguous or self reference is not published",
		"A cycle is not refused here",
		"The existing `deps` `card` gate keeps requiring `closed`; the two dependency waits compose",
		"required `waiting_to_start` (true only for a held ready card)",
		"Waiting — dependencies unpublished",
		"Column wait: a `wait.published` list with no names, a blank name, a repeated name, or an unknown key under `wait`.",
		"`when` is kept verbatim as a string and predicates are not interpreted yet",
		"the first row without `when` is the catch-all successor",
		"even if the target is at or over its WIP",
		"Reaching the limit marks the card failed in place",
		"not workable by the coordinator today",
		"`require` on a non-`card` gate is a validation error",
		"is invalid when `integration` is not `branch` or `main`",
		"an `entry` that is not a declared non-holding column",
		"targeting itself, `closed` or `stranded`",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing schema rule %q", rel, needle)
		}
	}
	assertAbsent(t, rel, "TBD", "harness server")
}
