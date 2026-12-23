// Package docsguard holds the tests that keep the design documents, CLI help and definitions in
// agreement with the artefacts they describe. It has no non-test file, so it adds no statements
// to the coverage gate.
package docsguard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/board"
)

// read returns the text of a file in the repo, named relative to the repo root.
func read(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

// assertContains fails unless rel holds every needle.
func assertContains(t *testing.T, rel string, needles ...string) {
	t.Helper()
	text := read(t, rel)
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

// assertAbsent fails if rel holds any needle.
func assertAbsent(t *testing.T, rel string, needles ...string) {
	t.Helper()
	text := read(t, rel)
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			t.Errorf("%s: still contains %q", rel, needle)
		}
	}
}

// boardDef parses this repo's build board, failing the test if it is invalid.
func boardDef(t *testing.T) board.Board {
	t.Helper()
	b, errs := board.ParseBoard("build", []byte(read(t, ".ai-harness/boards/build.board.yaml")))
	if len(errs) != 0 {
		t.Fatalf("build board invalid: %v", errs)
	}
	return b
}

// gateIDs returns every gate id on this repo's build board.
func gateIDs(t *testing.T) []string {
	t.Helper()
	var ids []string
	for _, c := range boardDef(t).Columns {
		for _, g := range c.Gates {
			ids = append(ids, g.ID)
		}
	}
	return ids
}

func TestBoardReadmeListsEveryGateAndRework(t *testing.T) {
	b := boardDef(t)
	rel := ".ai-harness/README.md"
	for _, c := range b.Columns {
		assertContains(t, rel, "`"+c.ID+"`")
		if c.Rework != nil {
			assertContains(t, rel, fmt.Sprintf("%s → %s", c.ID, c.Rework.Column))
		}
	}
	for _, id := range gateIDs(t) {
		assertContains(t, rel, "`"+id+"`")
	}
}

func TestAPIReadmeMatchesRestartContract(t *testing.T) {
	rel := "docs/api/README.md"
	text := read(t, rel)
	start := strings.Index(text, "**`POST /cards/{ref}/restart`**")
	if start < 0 {
		t.Fatalf("%s: missing restart endpoint", rel)
	}
	restart := text[start:]
	if end := strings.Index(restart, "\n\n"); end >= 0 {
		restart = restart[:end]
	}
	for _, needle := range []string{"`to`", "`action`", "`publish`", "`facts`", "CardRestartRequest"} {
		if !strings.Contains(restart, needle) {
			t.Errorf("%s restart section: missing %q", rel, needle)
		}
	}
	assertContains(t, rel, "`CardRef`", "`depends_on`", "`waiting_on`")
	assertContains(t, "docs/api/openapi.yaml", "CardRestartRequest:", "enum: [action, publish]", "default: publish", "depends_on:", "waiting_on:")
}

func TestDocsReadmeHasNoTBDStatus(t *testing.T) {
	assertAbsent(t, "docs/README.md", "TBD")
	assertContains(t, "docs/README.md", "(api/README.md)", "(runner/README.md)")
}

func TestOpenDecisionsDoNotListSettledTopics(t *testing.T) {
	text := read(t, "docs/conceptual-design.md")
	start := strings.Index(text, "## Open decisions")
	if start < 0 {
		t.Fatal("conceptual-design.md: missing Open decisions")
	}
	section := text[start:]
	if end := strings.Index(section[len("## Open decisions"):], "\n## "); end >= 0 {
		section = section[:len("## Open decisions")+end]
	}
	for _, settled := range []string{"freshen", "seq"} {
		if strings.Contains(strings.ToLower(section), settled) {
			t.Errorf("conceptual Open decisions still lists settled topic %q", settled)
		}
	}
}

func TestConceptualSaysWhenEditsAreRefused(t *testing.T) {
	assertContains(t, "docs/conceptual-design.md", "refused while a run is in flight", "Every dispatch writes the current card")
	assertAbsent(t, "docs/conceptual-design.md", "Pi run is in progress")
}
