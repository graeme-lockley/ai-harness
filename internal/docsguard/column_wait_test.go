package docsguard

import (
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/board"
)

func flatDoc(t *testing.T, rel string) string {
	t.Helper()
	return strings.Join(strings.Fields(read(t, rel)), " ")
}

func assertFlatContains(t *testing.T, text, rel string, needles ...string) {
	t.Helper()
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestColumnWaitDocumented(t *testing.T) {
	conceptual := flatDoc(t, "docs/conceptual-design.md")
	assertFlatContains(t, conceptual, "docs/conceptual-design.md",
		"**pre-start, published** wait",
		"`wait: { published: [<field>] }`",
		"a dependency in `closed` is published",
		"published only in its `published` sub-column",
		"any other flow column with a sub-column",
		"unresolved, ambiguous or self reference is not published",
		"A cycle is not refused here",
		"The deps `card` gate's `closed` wait is unchanged and composes with this pre-start wait",
		"required `waiting_to_start`",
		"Waiting — dependencies unpublished",
		"a column's `wait.published` pre-start wait separately holds a card in `ready`",
		"waiting leaves the card where it is",
	)
	assertAbsent(t, "docs/conceptual-design.md",
		"Dependencies hold a card only at this gate",
		"only at the `closed` gate",
	)
	assertFlatContains(t, flatDoc(t, "docs/architecture.md"), "docs/architecture.md",
		"### Dependency waits",
		"**Pre-start published wait.**",
		"**Post-start closed wait.**",
		"`Column.Wait`",
		"`Column.WaitsOnPublished`",
		"`internal/depends.ResolveRefs`",
		"`planWait`",
		"`FlowCard.WaitOpen`",
		"`WaitingToStart`",
		"`ErrWaiting`",
		"`ColumnDefinition.wait`",
		"`waiting_to_start`",
		"Waiting — dependencies unpublished",
	)
	assertFlatContains(t, flatDoc(t, "docs/technical-design.md"), "docs/technical-design.md",
		"**Column pre-start waits**",
		"`wait: {published: [<field>]}`",
		"`Column.Wait []string`",
		"`Column.WaitsOnPublished(field)`",
		"`internal/depends.ResolveRefs(all, self, refs)`",
		"`planWait`",
		"`FlowCard.WaitOpen`",
		"`FlowCard.WaitReason`",
		"`Card.WaitingToStart`",
		"`Ref.WaitingToStart`",
		"`ErrWaiting`",
		"`Store.Mutate` before freeze, slot or workspace handling",
		"`published` sub-column",
		"cycles merely keep waiting",
		"`INFO card waiting`",
		"step `start`",
		"`ColumnDefinition.wait.published`",
		"`waiting_to_start`",
		"`.cue.waiting-deps`",
		"Waiting — dependencies unpublished",
		"deps `card` gate `closed` wait composes unchanged",
	)
	assertFlatContains(t, flatDoc(t, "docs/ui-ux.md"), "docs/ui-ux.md",
		"`waiting_to_start`",
		"`.cue.waiting-deps`",
		"Waiting — dependencies unpublished",
		"same quiet style as the frozen cue",
		"`Wait` section",
		"`published` field names",
		"`WAITING_DEPS_TEXT`",
		"`.ci-sec.ci-wait`",
	)
	assertFlatContains(t, flatDoc(t, "docs/api/README.md"), "docs/api/README.md",
		"declared `wait` with its `published` list",
		"required `waiting_to_start`",
		"`wait.published` dependency wait",
	)
	assertFlatContains(t, flatDoc(t, "docs/codebase-map.md"), "docs/codebase-map.md",
		"`Column.WaitsOnPublished`",
		"`ResolveRefs`",
		"`planWait`",
		"`FlowCard.WaitOpen`",
		"`WaitingToStart`",
		"`waitingToStart`",
		"`waiting_to_start`",
		"`Waiting — dependencies unpublished`",
		"`.waiting-deps`",
		"`.ci-sec.ci-wait`",
		"`WAITING_DEPS_TEXT`",
	)
	assertContains(t, "docs/api/openapi.yaml",
		"ColumnDefinitionWait:",
		"waiting_to_start:",
	)
}

func TestBuildBoardPlanWaitsForDependencyPlans(t *testing.T) {
	b := boardDef(t)
	var plan board.Column
	found := false
	for _, c := range b.Columns {
		if c.ID == "plan" {
			plan = c
			found = true
			break
		}
	}
	if !found {
		t.Fatal("build plan column missing")
	}
	if want := []string{"depends_on"}; !reflect.DeepEqual(plan.Wait, want) {
		t.Errorf("plan wait = %v, want %v", plan.Wait, want)
	}
	if !plan.WaitsOnPublished("depends_on") || plan.WaitsOnPublished("parent") {
		t.Errorf("plan WaitsOnPublished must match only depends_on: %v", plan.Wait)
	}
	if plan.Action == nil || plan.Action.Type != board.Agent || plan.Action.Prompt != ".ai-harness/prompts/plan.md" {
		t.Errorf("plan action = %+v, want agent with plan prompt", plan.Action)
	}
	assertContains(t, ".ai-harness/README.md",
		"A card in `plan` waits in `ready` until every card named in its `depends_on`",
		"Wait in `ready` until dependency plans are published",
	)
}
