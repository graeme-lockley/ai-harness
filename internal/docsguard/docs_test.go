// Package docsguard holds the tests that keep the design documents, CLI help and definitions in
// agreement with the artefacts they describe. It has no non-test file, so it adds no statements
// to the coverage gate.
package docsguard

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
	"github.com/graeme-lockley/ai-harness/internal/skills"
	"github.com/graeme-lockley/ai-harness/internal/template"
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

func TestUIUXChartsStatesTheChartLanguage(t *testing.T) {
	text := read(t, "docs/ui-ux.md")
	vocab := strings.Index(text, "### Fact vocabulary")
	charts := strings.Index(text, "### Charts")
	anatomy := strings.Index(text, "### Card anatomy (north star)")
	if vocab < 0 || charts < 0 || anatomy < 0 || !(vocab < charts && charts < anatomy) {
		t.Fatalf("### Charts must sit between Fact vocabulary and Card anatomy (vocab=%d charts=%d anatomy=%d)", vocab, charts, anatomy)
	}
	assertContains(t, "docs/ui-ux.md",
		`Colour means pipeline: column series take agent pine, command fjord, human tide and coordinator-only stone; no purple, no Primer blue, no rainbow categorical palette, and every colour is a CSS custom property, never a hex literal in JS.`,
		"| `--tide` | Awaiting human | `#2E5F7A` | |",
		"| `--ochre` | Waiting / operator attention | `#B8873A` | The Frank leaf |",
		`Each series is named directly at its right end in its own colour with collision avoidance.`,
		`A legend row is allowed only for a stacked composition with more than five bands; a legend box is never drawn.`,
		`The compare range is a ghost of the current series: same hue at 35% opacity, dashed 4/3 for lines, never a second hue.`,
		`Horizontal gridlines only, at most four, --hairline 1px; no vertical gridlines.`,
		`No outer frame, no plot background, no 3D, no gradients as decoration, no drop shadows, no default legend box.`,
		"Each chart SVG is `role=\"img\"` with an `aria-label` summarising the finding, and a \"View as table\" toggle renders the same data as a plain table.",
	)
}

func TestUIUXReasoningAndLiveLog(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	needles := []string{
		"Expanding the summary shows long thoughts captioning the tools they led to, expanded by default with **Show less** and collapsing to the three-line clamp with **Show more** only after the operator collapses them",
		"Thoughts and opened or closed work and tool folds keep their state across live repaints, filter toggles and Summary/Timeline switches.",
		"a live Summary opens the work fold so streaming reasoning is visible while the live activity line and elapsed time stay.",
		"Follow sticks to the bottom while live, **jump to live** appears when scrolled away, and scrolling up pauses following without a repaint pulling the reader back.",
		"Long thoughts render expanded by default with **Show less** and collapse to **Show more** only after the operator collapses them; thought and work/tool fold state survives live repaints, filter toggles and Summary/Timeline switches.",
		"A live Summary opens the work fold so streaming reasoning is visible while the live activity line and elapsed time stay, and Follow/Jump and scroll-up-to-pause are unchanged.",
		"Chat's live turn keeps its single calm line with elapsed and Stop intact.",
		"long thoughts expanded by default with an explicit **Show less** control and collapsing to the existing `-webkit-line-clamp: 3` clamp with **Show more** only after the operator collapses them; short thoughts keep no toggle.",
		"Stable `kind`/`at` occurrence keys feed internal `foldOpen` and give each thought, tool result, turn work fold and tool group a `data-fold-key`; per-tab `folds` Maps capture open/closed `<details>` and thought `aria-expanded` state before repaint, so state survives live repaints, filter toggles and Summary/Timeline switches and resets with the run or conversation.",
		"live Chat turns stay one activity line with elapsed and Stop while expanding shows every step",
		"opens the work fold while live so streaming reasoning is visible with the activity line and elapsed time, keeps Follow/Jump and scroll-up-to-pause unchanged",
	}
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertAbsent(t, "docs/ui-ux.md",
		"clamped to about three lines with *Show more*",
		"thinking muted and clamped to one line of its first line",
		"turn with its header, collapsed work and answer",
	)
}

func TestUIUXReportFullWidthView(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	needles := []string{
		"The Report is one work-area view that replaces the board (the Overview is the other; see **Overview**), opened by the command palette's **Open Report** action: it takes the board's full width while the panel stays independently open or closed, creates no tab and leaves the panel's active tab and drafts untouched, so report and board never share width. **Show board**, **Back to board** or Escape returns to the board with its scroll and zoom restored exactly.",
		"The command palette's **Open Report** action opens the report as a full-width work-area view replacing the board, not a panel body; opening Report creates no panel tab and leaves the panel's open state, active tab and drafts untouched, the panel may remain open beside it, and **Show board**, **Back to board** or Escape restores the board's scroll and zoom.",
		"The Report is a full-width work-area view opened by the command palette's **Open Report** action and left via **Show board**, **Back to board** or Escape: it creates no panel tab and leaves the panel's open state, active tab and drafts untouched, and report and board never share width.",
		"The view scrolls on `--canvas`; its content is `max-width: 1280px`, centred with canvas side margins, and chart figures and sections sit on `--card` paper.",
		"In the full-width Report view, charts sit on `--card` paper inside the 1280px centred page with canvas side margins; no card-in-card, no shadows and no plot borders.",
		"**Real-pixel chart sizing** — every chart renders at the measured pixel width of its container rather than scaling a fixed-width drawing. The chart's `viewBox` width equals the rendered container width, so the SVG scale is 1 and 11px labels stay 11 CSS pixels at 480, 960 and 1280 wide containers.",
		"A debounced `ResizeObserver` measures the chart containers, repaints only when a width changed, and never replays the range-change morph.",
	}
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertAbsent(t, "docs/ui-ux.md",
		"the board stays visible beside the panel",
		"Selecting it keeps the board visible",
		"The board is always available and full size.",
		"inside the panel/view",
		"the pinned Report entry",
		"The pinned Report entry in the tab strip",
		"The Report entry is the pinned project-panel tab",
		"Chat · Closed <n> · Files · Report",
		"permanent Chat, Closed, Files and Report tabs",
		"pinned Report tab",
	)
}

func TestCodebaseMapReportView(t *testing.T) {
	text := read(t, "docs/codebase-map.md")
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "| `ui/src/tabs.js` |") || strings.HasPrefix(line, "| `ui/src/report.js` |") {
			if strings.Contains(line, "reportTab") || strings.Contains(line, "Report tab") {
				t.Errorf("docs/codebase-map.md: stale Report tab wording in %q", line)
			}
		}
	}
	assertContains(t, "docs/codebase-map.md",
		"Report view pure model",
		"`KINDS` registers chat, closed, card, files and file kinds; Chat, Closed and Files are pinned",
		"**Open Report** and **Show board** work-area view actions",
	)
}

func TestUIUXReportEditorialComposition(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	needles := []string{
		"four equal headline tiles",
		"2×2 below 720px",
		"full-width hero",
		"stack below 960px",
		"one line per column that had any retry in the range",
		"compact cause split beside the chart for the hovered or selected column",
		"No retries:",
		"one horizontal stacked-bar chart on a shared time scale",
		"one labelled row per column in board order",
		"until the selection matches cards",
		"exactly one heading per chart",
		"no section label above a single-chart section",
	}
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertAbsent(t, "docs/ui-ux.md", "regular grid of small multiples")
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

func TestPreReviewRebaseDocs(t *testing.T) {
	assertContains(t, "docs/conceptual-design.md",
		"a deterministic `rebase` column between `build` and `review`",
		"aborts the rebase and sends the card back to `build` through `rework`",
	)
	assertContains(t, "docs/architecture.md",
		"A deterministic `rebase` column between `build` and `review`",
	)
	assertContains(t, "docs/technical-design.md",
		"`rebase-before-review.sh`",
		"`git rebase --abort`",
	)
	assertContains(t, ".ai-harness/README.md",
		"| `rebase` | command |",
		"rework `rebase → build`",
		"`rebase-before-review.sh`",
	)
	assertContains(t, ".ai-harness/prompts/build.md",
		"sent back from `rebase`",
	)
	assertContains(t, ".ai-harness/prompts/review.md",
		"Do not implement. Do not commit. Do not push.",
	)
	assertAbsent(t, ".ai-harness/prompts/review.md",
		"resolve conflicts",
		"git rebase",
	)
}

func TestPrConflictReworksToBuildDocs(t *testing.T) {
	assertContains(t, "docs/conceptual-design.md",
		"`review` and `pr` keep a deterministic `conflict-free` gate, so a conflict that appears after the pre-review rebase goes back to `build` through `rework`",
	)
	assertContains(t, "docs/technical-design.md",
		"`rebase`, `review`, `pr` and `land` share the card's `facts.rework_count`: `rebase`, `review` and `pr` each set `rework: { column: build, limit: 2 }` and `land` sets `rework: { column: build, limit: 3 }`: three send-backs total across the four columns.",
	)
	assertContains(t, ".ai-harness/README.md",
		"| `pr` | command | — | `gh pr create` titled with the card's Conventional `pr_title`; `facts.pr` | `conflict-free`, `pr-open` gates; rework `pr → build` |",
	)
}

func TestBuildBoardRunsFixupBeforeCheckGates(t *testing.T) {
	var build board.Column
	found := false
	for _, c := range boardDef(t).Columns {
		if c.ID == "build" {
			build = c
			found = true
			break
		}
	}
	if !found {
		t.Fatal("build column missing")
	}
	index := map[string]int{}
	for i, g := range build.Gates {
		index[g.ID] = i
	}
	at := func(id string) int {
		t.Helper()
		i, ok := index[id]
		if !ok {
			t.Fatalf("build gate %q missing", id)
		}
		return i
	}
	fixup := at("fixup")
	if at("has-commits") >= fixup {
		t.Errorf("fixup (%d) must follow has-commits (%d)", fixup, at("has-commits"))
	}
	for _, id := range []string{"clean-tree", "gofmt", "generated", "facts-sha"} {
		if fixup >= at(id) {
			t.Errorf("fixup (%d) must precede %s (%d)", fixup, id, at(id))
		}
	}
}

func TestBuildBoardFoldsRaceIntoCoverage(t *testing.T) {
	b := boardDef(t)
	byID := map[string]board.Column{}
	for _, c := range b.Columns {
		byID[c.ID] = c
	}
	plan := byID["plan"]
	var planIDs []string
	var named board.Gate
	var prTitle board.Gate
	for _, g := range plan.Gates {
		planIDs = append(planIDs, g.ID)
		if g.ID == "named-tests" {
			named = g
		}
		if g.ID == "pr-title" {
			prTitle = g
		}
	}
	if len(planIDs) != 4 || planIDs[0] != "shape" || planIDs[1] != "task-graph" || planIDs[2] != "named-tests" || planIDs[3] != "pr-title" {
		t.Errorf("plan gates = %v, want [shape task-graph named-tests pr-title]", planIDs)
	}
	if named.Type != "command" || named.Run != "bash .ai-harness/gates/named-tests.sh" || named.Timeout != "30s" {
		t.Errorf("named-tests gate = %+v, want command 30s running named-tests.sh", named)
	}
	if prTitle.Type != "command" || prTitle.Run != "bash .ai-harness/gates/pr-title.sh" || prTitle.Timeout != "30s" {
		t.Errorf("pr-title gate = %+v, want command 30s running pr-title.sh", prTitle)
	}

	build := byID["build"]
	foundCoverage := false
	for _, g := range build.Gates {
		if g.ID == "race" {
			t.Error("build still has a race gate; race belongs inside coverage")
		}
		if g.ID == "coverage" {
			foundCoverage = true
			if g.Timeout != "30m" {
				t.Errorf("coverage timeout = %q, want 30m", g.Timeout)
			}
			if g.Run != "bash .ai-harness/gates/coverage.sh" {
				t.Errorf("coverage run = %q", g.Run)
			}
		}
	}
	if !foundCoverage {
		t.Fatal("build coverage gate missing")
	}

	for _, rel := range []string{".ai-harness/gates/named-tests.sh", ".ai-harness/gates/pr-title.sh", ".ai-harness/gates/coverage.sh"} {
		if _, err := os.Stat(filepath.Join("..", "..", rel)); err != nil {
			t.Errorf("%s missing: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "..", ".ai-harness/gates/race.sh")); !os.IsNotExist(err) {
		t.Errorf("race.sh should be deleted, stat err = %v", err)
	}
	assertContains(t, ".ai-harness/gates/coverage.sh", "GO_RACE=1 SKIP_RUNNER=1 ./scripts/check-coverage.sh")
	assertContains(t, "scripts/check-coverage.sh", "${GO_RACE:+-race}")
	assertContains(t, ".ai-harness/README.md", "`named-tests`", "`pr-title`")
	assertAbsent(t, ".ai-harness/README.md", "`race`")
	assertContains(t, ".pi/skills/harness-gates/SKILL.md",
		"`named-tests`",
		"`pr-title`",
		"at most eight nodes",
		"`Test…`/`it(`/`test(`",
		"coverage (runs the Go suite under the",
	)
	assertAbsent(t, ".pi/skills/harness-gates/SKILL.md", "coverage, race,")
	assertContains(t, "docs/codebase-map.md", "named-tests.sh", "race-in-coverage", "task-graph.sh", "has-commits.sh", "pr-title.sh", "8-node task graph cap")
	assertContains(t, "docs/technical-design.md",
		"The `coverage` gate sets `GO_RACE=1` so the same `go test ./...` pass runs under the race detector with no separate `race` gate, and CI's `go` job sets `GO_RACE=1` too.",
	)
	assertContains(t, ".github/workflows/ci.yml", `GO_RACE: "1"`)
}

func TestBuildBoardShapeRequiresTitle(t *testing.T) {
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
		t.Fatal("plan column missing")
	}
	var planIDs []string
	var shape board.Gate
	shapeFound := false
	for _, g := range plan.Gates {
		planIDs = append(planIDs, g.ID)
		if g.ID == "shape" {
			shape = g
			shapeFound = true
		}
	}
	if want := []string{"shape", "task-graph", "named-tests", "pr-title"}; !reflect.DeepEqual(planIDs, want) {
		t.Errorf("plan gates = %v, want %v", planIDs, want)
	}
	if !shapeFound {
		t.Fatal("plan shape gate missing")
	}
	if shape.Require == nil {
		t.Fatal("plan shape gate has no require block")
	}
	if got := shape.Require.Header; !reflect.DeepEqual(got, []string{"title"}) {
		t.Errorf("plan shape require.header = %v, want [title]", got)
	}
	if got := shape.Require.Fields; !reflect.DeepEqual(got, []string{"estimate", "kind", "pr_title"}) {
		t.Errorf("plan shape require.fields = %v", got)
	}
	wantSections := []string{"Scope", "Context", "Solution", "Approach", "Task graph", "Tasks", "Acceptance criteria", "Risks"}
	if got := shape.Require.Sections; !reflect.DeepEqual(got, wantSections) {
		t.Errorf("plan shape require.sections = %v, want %v", got, wantSections)
	}
	if got := shape.Require.Resolved; !reflect.DeepEqual(got, []string{"depends_on"}) {
		t.Errorf("plan shape require.resolved = %v, want [depends_on]", got)
	}

	loaded, ok := template.LoadDir(filepath.Join("..", ".."))["story"]
	if !ok {
		t.Fatal("story template missing")
	}
	r := requirements.For(plan, "story", loaded, true)
	if got := r.CheckAll(map[string]any{}, "", ""); !slicesContains(got, "shape: title: missing") {
		t.Errorf("blank title CheckAll = %v, want shape: title: missing", got)
	}
	if got := r.CheckAll(map[string]any{}, "", "Plan the card"); slicesContains(got, "shape: title: missing") {
		t.Errorf("titled card CheckAll = %v, must not report shape: title: missing", got)
	}
}

func TestDesignDocsFailResolvedDependencyCycle(t *testing.T) {
	cycle := "`depends_on` graph with a cycle is unmet and fails the gate rather than waiting"
	detail := "a cycle reachable from the card is reported as `<field>: dependency cycle: a → b → a`"
	assertContains(t, "docs/conceptual-design.md", cycle)
	assertContains(t, "docs/technical-design.md", cycle, detail)
	assertContains(t, "docs/board-reference.md", cycle, detail)
	assertContains(t, "docs/codebase-map.md", "`Resolve`, `Cycle`, `Declared`, `ListRefs`, `Blocks`")
	assertContains(t, ".ai-harness/boards/build.board.yaml", cycle)
	b := boardDef(t)
	found := false
	for _, c := range b.Columns {
		if c.ID != "plan" {
			continue
		}
		for _, g := range c.Gates {
			if g.ID == "shape" {
				found = true
				if !strings.Contains(g.Description, cycle) {
					t.Errorf("plan shape gate description = %q, want %q", g.Description, cycle)
				}
			}
		}
	}
	if !found {
		t.Fatal("plan shape gate missing")
	}
}

func slicesContains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestBuildBoardDescribesEveryRule(t *testing.T) {
	b := boardDef(t)
	for _, c := range b.Columns {
		if strings.TrimSpace(c.Description) == "" {
			t.Errorf("column %q has no description", c.ID)
		}
		if c.Action != nil {
			if strings.TrimSpace(c.Action.Description) == "" {
				t.Errorf("column %q action has no description", c.ID)
			}
			for i, e := range c.Action.Escalation {
				if strings.TrimSpace(e.Description) == "" {
					t.Errorf("column %q escalation[%d] has no description", c.ID, i)
				}
			}
		}
		for _, g := range c.Gates {
			if strings.TrimSpace(g.Description) == "" {
				t.Errorf("column %q gate %q has no description", c.ID, g.ID)
			} else if len(g.Description) < 20 {
				t.Errorf("column %q gate %q description too short: %q", c.ID, g.ID, g.Description)
			}
		}
		if c.Publish == nil || strings.TrimSpace(c.Publish.Description) == "" {
			t.Errorf("column %q publish has no description", c.ID)
		}
	}
	byID := map[string]board.Column{}
	for _, c := range b.Columns {
		byID[c.ID] = c
	}
	const reviewComment = "One attempt on the fast model: review cannot change the branch, so a retry sees the same diff."
	review := byID["review"]
	if review.Action == nil || len(review.Action.Escalation) != 1 || review.Action.Escalation[0].Description != reviewComment {
		t.Errorf("review escalation rung does not carry the moved comment: %+v", review.Action)
	}
	if review.Action != nil && (len(review.Action.Escalation) != 1 || review.Action.Escalation[0].Model != "fast") {
		t.Errorf("review escalation must have exactly one fast rung: %+v", review.Action)
	}
	const prComment = "Open the PR with the plan's Conventional pr_title. Land fast-forwards main to the PR's head, so GitHub marks it merged; nobody merges it by hand."
	if byID["pr"].Description != prComment {
		t.Errorf("pr column description = %q, want %q", byID["pr"].Description, prComment)
	}
}

func TestDesignDocsNameBoardDescriptionsAndServedDefinition(t *testing.T) {
	assertContains(t, "docs/conceptual-design.md",
		"A column, an action, a gate, a publish and each escalation rung may carry a free-form `description`.",
		"served in the board snapshot as the column's `definition`",
		"coordinator ignores prose",
		"Unknown keys still error",
		"`rework` has no description",
	)
	assertContains(t, "docs/architecture.md",
		"each column's full definition",
	)
	assertContains(t, "docs/technical-design.md",
		"`description` is accepted on a column, action, gate, publish and escalation rung",
		"carries each column's `definition`",
		"the action's description, type, prompt, run, budget, timeout, attempts and escalation rungs",
		"gates in run order",
		"only on a `card` gate",
		"rework's column and effective limit",
		"verbatim `when`",
		"`gates` and `next` are always arrays",
		"omitted when undeclared",
		"served only for valid boards and never logged",
	)
	assertContains(t, "docs/api/README.md",
		"`definition` (the column's description, action, gates, publish, rework and next)",
	)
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
	assertContains(t, rel, "`CardRef`", "`depends_on`", "`waiting_on`", "`last_run`")
	assertContains(t, "docs/api/openapi.yaml", "CardRestartRequest:", "enum: [action, publish]", "default: publish", "depends_on:", "waiting_on:", "last_run:")
}

func TestOpenAPIDocumentsCardDelete(t *testing.T) {
	const rel = "docs/api/openapi.yaml"
	text := read(t, rel)
	const marker = "operationId: deleteCard"
	start := strings.Index(text, marker)
	if start < 0 {
		t.Fatalf("%s: missing deleteCard operation", rel)
	}
	section := text[start:]
	if end := strings.Index(section[len(marker):], "operationId:"); end >= 0 {
		section = section[:len(marker)+end]
	}
	flat := strings.Join(strings.Fields(section), " ")
	for _, needle := range []string{
		"summary: Delete a card in any column",
		"Removes a card in any column",
		"`runs` and `card_events` rows",
		"releases its workspace binding and frees its slot",
		"advancing `seq` and notifying the project after commit",
		"Run log files under `runs/` remain on disk",
		"unlinks its children (`parent_id` becomes `NULL`) rather than deleting them, so open children survive",
		"Refused with 409 `running` while a run is in flight, `landed` when the card has any `land` run whatever its outcome, and `depended_on` when an open card depends on it",
		"`ambiguous_card`, `depended_on`, `landed` or `running`",
	} {
		if !strings.Contains(flat, needle) {
			t.Errorf("%s delete section: missing %q", rel, needle)
		}
	}
	for _, absent := range []string{"not_draft", "Delete a draft card"} {
		if strings.Contains(flat, absent) {
			t.Errorf("%s delete section: still contains %q", rel, absent)
		}
	}
}

func TestAPIReadmeDocumentsCardDelete(t *testing.T) {
	const rel = "docs/api/README.md"
	text := read(t, rel)
	const marker = "**`DELETE /cards/{ref}`**"
	start := strings.Index(text, marker)
	if start < 0 {
		t.Fatalf("%s: missing DELETE /cards/{ref} entry", rel)
	}
	section := text[start:]
	const next = "**`GET /cards/{ref}/runs`**"
	if end := strings.Index(section, next); end >= 0 {
		section = section[:end]
	}
	flat := strings.Join(strings.Fields(section), " ")
	for _, needle := range []string{
		"delete a card in any column and its events",
		"`runs` and `card_events` rows",
		"releases its workspace binding and frees its slot",
		"advances `seq` and notifies the project after commit",
		"run log files under `runs/` remain on disk",
		"unlinks its children (`parent_id` becomes `NULL`) rather than deleting them, so open children survive",
		"204 with no body",
		"404 `card_not_found`",
		"409 `ambiguous_card`, `depended_on` (an open card depends on it), `landed` (any land run, whatever its outcome) or `running` (a run is in flight)",
		"503 `store_unavailable`",
	} {
		if !strings.Contains(flat, needle) {
			t.Errorf("%s delete section: missing %q", rel, needle)
		}
	}
	for _, absent := range []string{"not_draft", "draft card"} {
		if strings.Contains(flat, absent) {
			t.Errorf("%s delete section: still contains %q", rel, absent)
		}
	}
}

func TestDesignDocsDescribeCardDelete(t *testing.T) {
	check := func(rel string, needles []string, absent []string) {
		t.Helper()
		flat := strings.Join(strings.Fields(read(t, rel)), " ")
		for _, needle := range needles {
			if !strings.Contains(flat, needle) {
				t.Errorf("%s: missing %q", rel, needle)
			}
		}
		for _, needle := range absent {
			if strings.Contains(flat, needle) {
				t.Errorf("%s: still contains %q", rel, needle)
			}
		}
	}

	check("docs/conceptual-design.md", []string{
		"remove a card in any column and its events",
		"A card in any column may also be deleted",
		"409 `running` while a run is in flight",
		"`landed` when it has any `land` run whatever its outcome",
		"`depended_on` when a non-closed card on the same board depends on it",
		"unlinks its children (`parent_id` becomes `NULL`) rather than deleting them, so open children survive",
		"Run log files under `runs/` remain on disk",
		"delete a card in any column and its events",
	}, []string{
		"delete a draft card and its events",
		"A draft may also be deleted",
		"Nothing in the flow, in `closed` or in `stranded` can be deleted",
	})

	check("docs/technical-design.md", []string{
		"Deleting a card in any column clears its children's links through the foreign key (children survive, including open ones), removes its `runs` and `card_events` rows explicitly",
		"`harness card delete <card>` (`DELETE /cards/{ref}`) removes a card in any column",
		"it refuses a card with a run in flight (`running`, 409, naming the step), any card with a `land` run whatever its outcome (`landed`, 409), and one a non-closed card on the same board names in `depends_on` (`depended_on`, 409, naming the dependant ids; prefixes resolved through `internal/depends`)",
		"releases the card's workspace binding, deletes its `runs` rows, deletes its `card_events` rows and deletes the `cards` row by id with `RETURNING id`",
		"a vanished row is `card_not_found`",
		"run log files under `runs/` remain on disk, and deleting a parent unlinks its children (`parent_id` becomes `NULL`) so they survive",
		"After commit it logs `slot released` and calls the slot notifier when the card held a slot, logs `workspace released` when it held a workspace, logs `INFO card deleted` (`project`, `board`, `card`, real `column`; never title, body or fields) and wakes the project.",
		"after a submit, answer, reorder, move, strand, delete, a pull into `closed`",
		"`Strand`, `Delete`, or each card `Requeue` interrupts",
		"a delete of a card holding no slot",
		"card created, submitted, edited, parent set, answered, checked, waited, reordered, moved, deleted, restarted or reworked",
		"stranded, deleted in any column",
		"stranded, or deleted.",
		"kept for the life of the card (deleting a card removes its `runs` and `card_events` rows; run log files under `runs/` remain on disk)",
	}, []string{
		"`harness card delete <card>` removes a `draft`",
		"`not_draft`, 409, naming the column",
		"a row with a `runs` or `workspaces` row (`not_draft`)",
	})

	check("docs/ui-ux.md", []string{
		"delete `trash-2` (**Delete card**, every card except while running or with land history)",
		"(delete a card). The delete confirmation is titled **Delete card** and asks `Delete “<title>”? This cannot be undone.` before **Delete**.",
		"submit / restart / delete the focused card (delete hints `any column`)",
		"the palette's delete row hints `any column`",
	}, []string{
		"(delete draft)",
		"delete draft",
	})

	check("docs/codebase-map.md", []string{
		"any-column card deletion",
		"`Service` methods `New`/`Get`/`Edit`/`Delete`/`SetParent`",
		"`Delete` accepts a card in any column, refusing in order a run in flight (`running`), any `land` run whatever its outcome (`landed`) and a non-closed same-board dependant (`depended_on`)",
		"leaving run log files under `runs/` and unlinking children through `ON DELETE SET NULL` so they survive",
		"`ErrDependedOn`/`ErrRunning`/`ErrLanded` to 409 `depended_on`/`running`/`landed` (including any-column delete)",
		"`actionsHTML` offers delete (label **Delete card**) on every card except while running or with a `land` `last_run`, while submit stays draft-only",
		"delete descriptor is titled **Delete card** with the cannot-be-undone message and confirm label **Delete**",
		"delete action hints `any column`",
	}, nil)
}

func TestAPIReadmeMatchesSystemRestartContract(t *testing.T) {
	rel := "docs/api/README.md"
	text := read(t, rel)
	start := strings.Index(text, "**`POST /system/restart`**")
	if start < 0 {
		t.Fatalf("%s: missing system restart endpoint", rel)
	}
	restart := text[start:]
	if end := strings.Index(restart, "\n\n"); end >= 0 {
		restart = restart[:end]
	}
	for _, needle := range []string{
		"SystemRestart", "`status`", "`log`", "`restart_unavailable`", "`restart_in_progress`", "`restart_failed`",
		"`X-Harness-UI-PID`", "`X-Harness-UI-Port`", "`X-Harness-UI-Addr`",
	} {
		if !strings.Contains(restart, needle) {
			t.Errorf("%s system restart section: missing %q", rel, needle)
		}
	}
	assertContains(t, "docs/api/openapi.yaml",
		"/system/restart:", "operationId: restartSystem", "tags: [meta]",
		"SystemRestart:", "required: [status, log]", "enum: [restarting]",
		"X-Harness-UI-PID", "X-Harness-UI-Port", "X-Harness-UI-Addr",
		"`restart_unavailable`", "`restart_in_progress`", "`restart_failed`",
	)
}

func TestAPIAddProjectDocs(t *testing.T) {
	assertContains(t, "docs/api/openapi.yaml",
		"/projects/inspect:",
		"operationId: inspectProject",
		"ProjectInspectRequest:",
		"ProjectInspect:",
		"required: [url, name, registered, main, harness, errors]",
		"enum: [valid, missing, invalid]",
		"`invalid_request`",
		"`invalid_url`",
		"`git_failed`",
		"`store_unavailable`",
		"credentials removed",
	)
	readme := strings.Join(strings.Fields(read(t, "docs/api/README.md")), " ")
	for _, needle := range []string{
		"**`POST /projects/inspect`**",
		"`registered`",
		"`main`",
		"`harness`",
		"`valid`, `missing` or `invalid`",
		"`errors`",
		"`git ls-remote --heads`",
		"without cloning when `main` is absent",
		"temporary clone removed on every return",
		"writes no store row, mirror or cache",
		"never logs the raw URL",
		"`invalid_request`",
		"`invalid_url`",
		"`git_failed`",
		"`internal`",
		"`store_unavailable`",
	} {
		if !strings.Contains(readme, needle) {
			t.Errorf("docs/api/README.md: missing %q", needle)
		}
	}
	assertContains(t, "docs/codebase-map.md",
		"`POST /projects/inspect`",
		"`ProjectInspector`",
		"`Inspect`",
	)
}

func TestProjectRefreshDocs(t *testing.T) {
	assertContains(t, "docs/api/openapi.yaml",
		"/projects/refresh:",
		"operationId: refreshProject",
		"name: project",
		"in: query",
		"required: true",
		"`git pull --ff-only origin main`",
		"`invalid_request`",
		"`unknown_project`",
		"`git_failed`",
		"`store_unavailable`",
		"URL credentials removed",
	)
	assertContains(t, "docs/api/README.md",
		"**`POST /projects/refresh?project=<owner/repo>`**",
		"`git pull --ff-only origin main`",
		"204 with no body",
		"`invalid_request`",
		"`unknown_project`",
		"`git_failed`",
		"`store_unavailable`",
		"URL credentials removed",
		"workspaces are untouched",
	)
	assertContains(t, "docs/technical-design.md",
		"`POST /projects/refresh?project=<owner/repo>`",
		"`Registry.Refresh`",
		"`invalid_request`",
		"`unknown_project`",
		"`git_failed`",
		"`store_unavailable`",
		"`githubrepo.RedactText`",
		"`WARN pull failed`",
		"`redactErr`",
	)
	assertContains(t, "docs/architecture.md",
		"`POST /projects/refresh?project=<owner/repo>`",
		"definition-clone pull path",
		"never",
		"touches workspaces or other projects",
		"project add/remove/refresh",
	)
	assertContains(t, "docs/codebase-map.md",
		"`POST /projects/refresh`",
	)
}

func TestBoardReloadDocs(t *testing.T) {
	assertContains(t, "docs/ui-ux.md",
		"**Reload board definitions**",
		"(hint `pull and reload`) immediately after **Restart and rebuild harness** and before quick open",
		"searchable by `reload`, `board` or `definitions`",
		"POST /api/projects/refresh?project=<owner/repo>",
		"no success notice is shown",
		"preserving the active card",
		"tab, edit text, panel width/open state, tab strip, view mode, zoom",
		"closing transient column-info and card-progress popovers",
		"`No boards served for <project>.`",
		"disabled selector placeholder",
		"`boardPopoverHTML`",
		"Other projects are never pulled, fetched or re-rendered.",
		"reload board definitions",
	)
	assertContains(t, "docs/conceptual-design.md",
		"**Reload board definitions**",
		"`POST /projects/refresh?project=<owner/repo>`",
		"without restarting the harness or losing the active card, panel, edit, view or zoom state",
		"unsaved-edit guard",
		"`No boards served for <project>.`",
		"inline error notice",
	)
	assertContains(t, "docs/codebase-map.md",
		"`reload-board`",
		"`ui/src/reload.js`",
		"`reloadProject`",
		"`snapshotAndStream()`",
	)
	assertContains(t, "docs/technical-design.md",
		"`ui/src/reload.js`",
	)
}

func TestUIUXBoardSelectorFullLabel(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	for _, needle := range []string{
		"The trigger sizes itself to its longest `owner/repo · board` option (or the `No boards served for <project>.` placeholder) plus the status cue, never truncates the label, stays on one line, and remeasures when the options or the Schibsted Grotesk web font change.",
		"**Header board picker sizes to its longest label.**",
		"`ui/src/boardselect.js`",
		"`boardOptionLabel`",
		"`boardSelectLabels`",
		"`boardSelectWidth`",
		"`BOARD_SELECT_STATUS_PX`",
		"`boardPopoverHTML`",
		"`renderBoardPicker`",
		"`document.fonts.ready`",
		"`header .board-trigger` has no `max-width` cap and is `flex: 0 0 auto`",
		"`#chat-model` keeps its own 120px cap",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertContains(t, "docs/codebase-map.md",
		"`ui/src/boardselect.js`",
		"`boardOptionLabel`",
		"`boardSelectLabels`",
		"`boardSelectWidth`",
		"`BOARD_SELECT_STATUS_PX` reserving the status cue width",
	)
}

func TestUIUXBoardScopedChatFacts(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	for _, needle := range []string{
		"Selecting another board closes the old `/ws/session` socket, opens one with both `project` and `board`, clears the old transcript/status/cue/files state, history, errors and live connection/composer state, ignores stale old-socket messages and loads the new board's draft and stream.",
		"Chat drafts are keyed exactly `harness:draft:<project>:<board>`, and a missing project or board reads and writes nothing.",
		"Every session helper in `ui/src/api.js` and `ui/src/session.js` sends both `project` and `board`, including raw file URLs and URL-encoded board ids; every session call site in `ui/src/main.js` uses the active board.",
		"The Chat header names the active board as `project · board` in a `#chat-board` pill before the branch pill; the session seat's `aria-label` and `title` name the active board (`Session idle · <board>`, `Session working · <board>`, `Session replied · <board>`).",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertContains(t, "docs/codebase-map.md",
		"`ui/src/api.js`",
		"`sessionQuery`",
		"`ui/src/session.js`",
		"`sessionBoardLabel`",
		"`sessionSeatLabel`",
		"`ui/src/chat.js`",
		"`harness:draft:<project>:<board>`",
		"`ui/src/html.js`",
		"`sessionSeatHTML`",
		"`ui/src/main.js`",
		"`ui/public/index.html`",
		"`#chat-board`",
	)
}

func TestUIUXBoardFreezeControls(t *testing.T) {
	contains := func(rel string, needles ...string) {
		t.Helper()
		raw := read(t, rel)
		flat := strings.Join(strings.Fields(raw), " ")
		for _, needle := range needles {
			if !strings.Contains(flat, needle) && !strings.Contains(raw, needle) {
				t.Errorf("%s: missing %q", rel, needle)
			}
		}
	}
	contains("docs/ui-ux.md",
		"**Board picker and freeze cues.**",
		"`ui/src/boardpicker.js`",
		"`boardPopoverHTML`",
		"`boardStatus`",
		"`boardGroups`",
		"`boardTriggerModel`",
		"`boardTriggerHTML`",
		"`boardListFromSnapshot`",
		"`applyFreezeResponse`",
		"`applyBoardSnapshot`",
		"`isBoardFrozen`",
		"`freezeActionFor`",
		"`freezeTargetForAction`",
		"`freezeRequestBody`",
		"`readyCardWaiting`",
		"`FROZEN_BANNER_TEXT`",
		"`WAITING_FROZEN_TEXT`",
		"Frozen — no new agent work starts. Command and human steps still run.",
		"Waiting — board frozen",
		"Freeze this board",
		"Resume this board",
		"Freeze all boards",
		"Resume all boards",
		"Freezing never blocks board or card controls",
		"server refusal on a frozen board shows its message in the notice area",
		"focus returns to the toggled row after the repaint",
		"outside pointerdown or Escape",
		"POST /api/boards/freeze",
		"POST /api/boards/resume",
		"100% coverage",
	)
	contains("docs/codebase-map.md",
		"`ui/src/boardpicker.js`",
		"`boardPopoverHTML`",
		"`readyCardWaiting`",
		"`FROZEN_BANNER_TEXT`",
		"`WAITING_FROZEN_TEXT`",
		"`ui/public/index.html`",
		"`ui/public/style.css`",
		"`#board-select`",
		"`#board-popover`",
		"`#board-banner`",
		".board-banner",
		".waiting-frozen",
	)
}

func TestUIUXAddProject(t *testing.T) {
	const rel = "docs/ui-ux.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Add project from GitHub**",
		"(hint `owner/repo or URL`) immediately after quick open and before the zoom rows",
		"searchable by `add`, `project` or `github`",
		"**Restart and rebuild harness** and **Reload board definitions** stay pinned ahead of quick open",
		"opens `#dlg-add-project` with `#add-project-url` focused",
		"`owner/repo`, `github.com/owner/repo`, `www.github.com/owner/repo` or `https://github.com/owner/repo`",
		"optional trailing slash and one `.git` suffix",
		"normalises them to `https://github.com/<owner>/<repo>`",
		"**Enter a GitHub repository, for example owner/repo.**",
		"**Use a GitHub repository like owner/repo or https://github.com/owner/repo.**",
		"Neither message echoes raw input or credentials.",
		"`POST /api/projects/inspect` (`Checking…`)",
		"**This repository has no main branch. Push main and try again.**",
		"**This repository is not an ai-harness project yet: add .ai-harness/harness.yaml on main.**",
		"**This repository's harness.yaml is invalid: <errors>**",
		"no blocked repository calls `POST /api/projects`",
		"already registered valid project is selected from the inspect result without a second registration",
		"`POST /api/projects` (`Adding…`)",
		"**Could not reach the repository: <detail>**",
		"**The harness store is unavailable. Check the server and try again.**",
		"never echo raw input",
		"duplicate submits, Cancel and Escape are ignored",
		"stale responses after close or reopen are discarded",
		"`replaceProjectBoards` and re-renders the board picker through `boardPopoverHTML` without `loadBoards()`",
		"writes no storage and shows no success notice",
		"`snapshotAndStream()`",
		"declining the guard keeps the current board, tabs, editor text, panel, view and zoom untouched",
		"A project with no boards only merges selector entries.",
		"**Add project shipped.**",
		"`ui/src/addproject.js`",
		"`inspectProject` and `addProject`",
		"`#dlg-add-project` and `.empty` carry non-italic",
		"Board with no projects: \"Nothing is served. Add a project from the command palette (⌘K).\" (no inline button).",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel, "Add a project from the CLI.")
}

func TestConceptualAddProject(t *testing.T) {
	const rel = "docs/conceptual-design.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Add project from GitHub** action",
		"preflights the GitHub repository read-only",
		"checks that `main` exists and that `.ai-harness/harness.yaml` is present and valid",
		"without writing the store, a definition clone or the board cache",
		"missing `main` branch, missing harness or invalid harness is reported inline",
		"project is not registered",
		"already registered project is selected from the preflight without a second registration",
		"merges that project's boards into the selector",
		"unsaved-edit guard runs before switching boards",
		"No message echoes the raw input or credentials.",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestArchitectureProjectInspect(t *testing.T) {
	const rel = "docs/architecture.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"`POST /projects/inspect` (`Registry.Inspect`)",
		"preflights a GitHub URL read-only",
		"`RemoteMain` probes `refs/heads/main` with `git ls-remote --heads` before any clone",
		"existing `repos/<project>/` definition clone is read when present",
		"cloned into a temporary directory removed on every return",
		"without writing the store, mirror or cache",
		"canonical `url`/`name`",
		"`registered`, `main`, `harness` (`valid`, `missing`, `invalid`), `errors`",
		"registered `project` when present",
		"palette **Add project from GitHub** action uses this preflight before `project add`",
		"project add/remove/refresh, project inspect",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestTechnicalDesignProjectInspect(t *testing.T) {
	const rel = "docs/technical-design.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Project inspection**",
		"`POST /projects/inspect` (`operationId: inspectProject`)",
		"`Registry.Inspect` read-only under the registry mutex",
		"`githubrepo.Parse` canonicalises and validates the URL",
		"`git.RemoteMain` probes `refs/heads/main` with `git ls-remote --heads -- <remote> refs/heads/main` before any clone",
		"`git clone --branch main` runs into a temporary directory removed by a single deferred `os.RemoveAll` on every return",
		"`board.LoadProject` reports `harness` as `valid`, `missing` or `invalid` with `errors` (always an array)",
		"writes no store row, mirror or cache",
		"`INFO project inspected` with `project`, `registered`, `main` and `harness`",
		"`WARN project inspection failed` with the parsed `project` or redacted `url` and redacted `err`",
		"`400 invalid_request`",
		"`400 invalid_url`",
		"`502 git_failed`",
		"`503 store_unavailable`",
		"`500 internal`",
		"`githubrepo.RedactText`",
		"`ui/src/addproject.js`",
		"blocks missing `main`, missing or invalid harness inline",
		"skips `POST /projects` for a registered valid project",
		"`replaceProjectBoards` and re-renders the board picker through `boardPopoverHTML` without `loadBoards()`",
		"without writing `localStorage`",
		"runs `mayLeave()` before switching away",
		"never echoes raw input or credentials",
		"ignores stale responses by request sequence",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestCodebaseMapAddProject(t *testing.T) {
	const rel = "docs/codebase-map.md"
	for _, needle := range []string{
		"`ui/src/addproject.js`",
		"`normalizeProjectInput`",
		"`projectInputError`",
		"`inspectSummary`",
		"`emptyBoardsHTML`",
		"`inspectProject`",
		"`addProject`",
		"`add-project` sits after `quick-open` and before the zoom rows",
		"add-project palette/dialog preflight flow",
		"validates via `addproject.js` before `/projects/inspect`",
		"skips `POST /projects` for a registered project",
		"merges boards with `reload.js` without `loadBoards()`",
		"guards fallback switches with `mayLeave()`",
		"ignores stale responses by sequence",
		"uses `emptyBoardsHTML()` for the no-projects fallback",
		"wires `SetProjectInspector(reg)` alongside the registrar",
		"read-only inspection",
		"`Inspect` reads an existing clone or a temp clone removed on every return and writes no store row, mirror or cache",
		"`project inspected` / `project inspection failed`",
		"`KeyParent`",
		"`parent` is a header key set only from `cards.parent_id`",
		"`SetParent`",
		"`loadFamily` reads one project-level index per `Get`/`Positions`",
		"`handleSetCardParent` parses `{parent}`",
		"required nullable `parent` and required `children` as `CardSummary`",
		"`00011_name.sql`",
		"never `facts.emitted`",
		"`api/card_summary.go` `CardParent`",
		"`Card` and `CardRef` carry required nullable `parent` and required `children` `CardSummary` fields",
	} {
		assertContains(t, rel, needle)
	}
	assertAbsent(t, rel, "family fields stay optional")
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

// harnessUsage returns the text of the usage literal in cmd/harness/main.go.
func harnessUsage(t *testing.T) string {
	t.Helper()
	src := read(t, "cmd/harness/main.go")
	const marker = "fmt.Fprintf(w, `"
	start := strings.Index(src, marker)
	if start < 0 {
		t.Fatal("cmd/harness/main.go: missing usage literal")
	}
	rest := src[start+len(marker):]
	end := strings.Index(rest, "`")
	if end < 0 {
		t.Fatal("cmd/harness/main.go: unterminated usage literal")
	}
	return rest[:end]
}

// commandToken returns the command a line invokes after the leading "harness ".
func commandToken(line string) string {
	fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "harness "))
	if len(fields) == 0 {
		return ""
	}
	switch fields[0] {
	case "card", "branch", "project":
		if len(fields) > 1 && !strings.HasPrefix(fields[1], "-") && !strings.HasPrefix(fields[1], "<") {
			return fields[0] + " " + fields[1]
		}
	case "agents":
		if len(fields) > 1 && fields[1] == "set" {
			return "agents set"
		}
	}
	return fields[0]
}

// shippedCommands returns the map of commands shipped by cmd/harness/main.go.
func shippedCommands(t *testing.T) map[string]bool {
	t.Helper()
	usage := harnessUsage(t)
	if i := strings.Index(usage, "\nEnvironment:"); i >= 0 {
		usage = usage[:i]
	}
	shipped := map[string]bool{}
	for _, line := range strings.Split(usage, "\n") {
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			continue
		}
		if cmd := commandToken(line); cmd != "" {
			shipped[cmd] = true
		}
	}
	return shipped
}

func TestConceptualCLIMatchesHarnessUsage(t *testing.T) {
	shipped := shippedCommands(t)

	conceptual := read(t, "docs/conceptual-design.md")
	start := strings.Index(conceptual, "## CLI")
	if start < 0 {
		t.Fatal("conceptual-design.md: missing CLI section")
	}
	open := strings.Index(conceptual[start:], "```")
	if open < 0 {
		t.Fatal("conceptual-design.md: missing CLI block")
	}
	rest := conceptual[start+open+3:]
	if nl := strings.Index(rest, "\n"); nl >= 0 {
		rest = rest[nl+1:]
	}
	end := strings.Index(rest, "```")
	if end < 0 {
		t.Fatal("conceptual-design.md: unterminated CLI block")
	}
	block := rest[:end]

	inBlock := map[string]bool{}
	for _, line := range strings.Split(block, "\n") {
		if !strings.HasPrefix(line, "harness ") {
			continue
		}
		cmd := commandToken(line)
		inBlock[cmd] = true
		if strings.Contains(line, "planned") {
			continue
		}
		if !shipped[cmd] {
			t.Errorf("conceptual CLI block lists unshipped command %q without a planned marker: %s", cmd, line)
		}
	}
	for cmd := range shipped {
		if !inBlock[cmd] {
			t.Errorf("conceptual CLI block does not list shipped command %q", cmd)
		}
	}
	assertContains(t, "docs/conceptual-design.md", "harness logs <slot|card>")
	assertAbsent(t, "docs/conceptual-design.md", "harness logs <agent|card>")
}

func TestArchitectureDoesNotWorkLLMGates(t *testing.T) {
	assertContains(t, "docs/architecture.md", "`llm` gates are accepted by the parser but not workable")
	assertAbsent(t, "docs/architecture.md",
		"agent / `llm` work",
		"action, `llm` gate, or agent publish",
		"action / `llm` / agent publish",
	)
	if (board.Column{Gates: []board.Gate{{ID: "g", Type: "llm"}}}).Workable() {
		t.Error("a column with an llm gate must not be workable")
	}
}

func TestNoHarnessServerCommandInDocs(t *testing.T) {
	root := filepath.Join("..", "..", "docs")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "harness server") && !strings.Contains(line, "planned") {
				rel, _ := filepath.Rel(filepath.Join("..", ".."), path)
				t.Errorf("%s: names the non-existent harness server command: %s", rel, line)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertAbsent(t, "docs/technical-design.md", "on freshen, land, predicates")
	assertContains(t, "docs/technical-design.md", "harness-server", "Do not block module init or `/health` on freshen, predicates, forge split, or sessions.")
}

func TestADR0002UsesPooledWorkspacePath(t *testing.T) {
	const rel = "docs/adr/0002-land-in-workspace-repos-pull-only.md"
	assertContains(t, rel, "workspaces/<owner>/<repo>/ws<n>", "ADR-0003")
	assertAbsent(t, rel, "workspaces/<project>/<card>/")
}

func TestTechnicalDesignDescribesBoardSkillsAndAppendix(t *testing.T) {
	assertContains(t, "docs/technical-design.md",
		"**Other open cards** (in the `plan` column only",
		"**Parent** (for any card with a parent, in every agent column: one read-only line naming the parent card's title, id, board and position",
		"each directory under the workspace's `.pi/skills` explicitly with `--skill .pi/skills/<name>` in name order, except `harness-session`",
		"mutating `harness` CLI commands are forbidden, while read-only `harness card show <card> [--json]` is allowed to follow the Parent pointer or a dependency",
		"[README.md](../README.md)",
		"[agents.md](agents.md)",
		"[board-reference.md](board-reference.md)",
		"[ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md)",
	)
	text := strings.Join(strings.Fields(read(t, "docs/technical-design.md")), " ")
	for _, needle := range []string{
		"Boards are configurable project configuration loaded from `.ai-harness/`",
		"`internal/board` parses and validates both files with unknown YAML keys rejected",
		"not by a hard-coded board layout",
		"The workspace skills are the directories under `.pi/skills`",
		"the harness ships six harness-generic skills embedded under `internal/skills`",
		"`harness-session` is denied to board runs because it is the operator's interactive board-session playbook",
		"`execute` lists the directories under `$SYSTEM_HOME/skills` except `harness-session` on `AgentSpec.DeployedSkills`",
		"skipping deployed names shadowed by a workspace skill; explicit `skills` replaces both",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/technical-design.md: missing %q", needle)
		}
	}
}

func TestConceptualDescribesShippedSkills(t *testing.T) {
	const rel = "docs/conceptual-design.md"
	assertContains(t, rel,
		"[README.md](../README.md)",
		"[agents.md](agents.md)",
		"[board-reference.md](board-reference.md)",
		"[ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md)",
	)
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"Boards are configurable project configuration loaded from `.ai-harness/`",
		"the harness hard-codes no board layout",
		"The workspace skills are the directories under `.pi/skills`",
		"`harness-gates`, `harness-planning`, `harness-session` and `ideation`",
		"`conventional-commits`, `deep-modules`, `go-coverage`, `harness`, `incremental-commits` and `spec-spine`",
		"Board runs pass `--approve` and `--no-skills`, then deployed `--skill $SYSTEM_HOME/skills/<name>` entries in name order ahead of workspace `--skill .pi/skills/<name>` entries in name order",
		"workspace copies win name clashes with deployed skills",
		"An explicit `skills` list replaces both deployed and workspace discovery",
		"`harness-session` is denied to board runs because it is the operator's interactive board-session playbook",
		"Session agents discover `harness-session` and every other workspace skill",
		"Column prompts are self-contained and carry their own rules",
		"The server embeds the harness-generic skills and reconciles them into `$SYSTEM_HOME/skills` on start: managed files are written atomically, stale managed files are removed, and unmanaged files are kept and warned about.",
		"The deployed directory keeps a `manifest.json` of managed files; reconciliation logs `WARN` `skills unmanaged file` for each unmanaged file and `INFO` `skills synced` with the `installed`, `updated`, `unchanged`, `removed` and `unmanaged` counts.",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertContains(t, rel, "├── skills/                         # embedded harness-generic skills and manifest.json")
}

func TestArchitectureDescribesEntryPathsAndConfigurableBoards(t *testing.T) {
	const rel = "docs/architecture.md"
	assertContains(t, rel,
		"[README.md](../README.md)",
		"[agents.md](agents.md)",
		"[board-reference.md](board-reference.md)",
		"[ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md)",
	)
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"Boards are configurable project configuration loaded from `.ai-harness/`",
		"hard-codes no board layout",
		"board runs receive deployed `$SYSTEM_HOME/skills` skill directories ahead of workspace `.pi/skills` directory entries, both through explicit `--skill` arguments except `harness-session`",
		"workspace copies win name clashes with deployed skills",
		"session agents discover `harness-session` and every other workspace skill",
		"Column prompts carry their own rules",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestTechnicalDesignDescribesShippedSkills(t *testing.T) {
	const rel = "docs/technical-design.md"
	assertContains(t, rel,
		"`store/`, `repos/`, `workspaces/`, `runs/`, `skills/` and `logs/` are created on start",
		"| **Shipped skills** |",
	)
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"internal/skills/skills/<name>/SKILL.md",
		"skills.Reconcile",
		"manifest.json",
		"version: 1",
		"written atomically",
		"stale manifest-listed files and their empty skill directories are removed",
		"`WARN` `skills unmanaged file`",
		"`INFO` `skills synced` with `dir`, `installed`, `updated`, `unchanged`, `removed` and `unmanaged`",
		"`ERROR` `skills sync failed`",
		"aborts startup with exit code 1",
		"board runs receive the deployed directories except `harness-session` ahead of workspace skills, with workspace copies winning name clashes",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestCodebaseMapNamesSkillsOwner(t *testing.T) {
	const rel = "docs/codebase-map.md"
	assertContains(t, rel,
		"| `internal/skills` | Embeds the harness-generic skills under `internal/skills/skills`, returns sorted names and reconciles them into a `skills` directory with `manifest.json`",
		"`Reconcile`, `parseManifest`, `atomicWrite`",
		"`skillFS`, `globFS`, `readFile`",
		"| `internal/syshome` | Resolves `$SYSTEM_HOME` and its directory layout, including `skills/` and `logs/restart.log`",
		"`SkillsDir`",
		"`Ensure` creates the `skills` directory",
		"`deps.syncSkills` defaults to `skills.Reconcile`",
		"`ERROR` `skills sync failed`",
	)
}

func TestTechnicalDesignDescribesParentPointerAndReadOnlyContract(t *testing.T) {
	const rel = "docs/technical-design.md"
	assertContains(t, rel,
		"**Parent** (for any card with a parent, in every agent column: one read-only line naming the parent card's title, id, board and position, either `column` or `column/sub-column`, and ending with `harness card show <id> --json`; no parent body or Solution)",
		"mutating `harness` CLI commands are forbidden, while read-only `harness card show <card> [--json]` is allowed to follow the Parent pointer or a dependency",
	)
	assertAbsent(t, rel, "board agents must not run the `harness` CLI")
}

func TestCodebaseMapNamesBoardSkillDenylist(t *testing.T) {
	assertContains(t, "docs/codebase-map.md",
		"passes deployed `--skill` entries ahead of workspace skill directory entries except `harness-session`",
		"sorted `$SYSTEM_HOME/skills` dirs except `harness-session` on `AgentSpec.DeployedSkills`",
		"card runs send `deployed_skills` and transient runs send explicit `skills`",
	)
}

func TestPlanPromptScopesDependsOnToCardIds(t *testing.T) {
	const rel = ".ai-harness/prompts/plan.md"
	assertContains(t, rel,
		"card ids or unique id prefixes only",
		"never commit shas, branch names, PR numbers",
		"Dependencies: added",
	)
	assertAbsent(t, rel, "every card named in Scope's `Builds on:`, plus")
}

func TestPlanPromptCarriesItsSkillRules(t *testing.T) {
	const rel = ".ai-harness/prompts/plan.md"
	assertContains(t, rel,
		"The rules from this column's skills are already in this prompt: do not spend a tool call reading skill files or AGENTS.md.",
		"If an invariant must move, it moves here first.",
		"If restart, land, publish-failure, or on-`main` evidence changes, update Conceptual **and** Architecture in the same slice as the code, or the code is lying.",
		"If an HTTP path or schema changes, edit `docs/api/openapi.yaml` and run `go generate ./api`. Never hand-edit `api/api.gen.go`.",
		"`docs/README.md` is the rule that the later document must not fork a second list.",
		"Put git steps behind `gitclient.Exec` (or a tighter interface), not in `cards`.",
		"Do not return `gitclient.Landing` from `execute.Git` — the caller owns its result type.",
		"Tests go through the interface.",
		"**Keep-publish releases the workspace.**",
		"`llm` gates are not implemented.",
	)
	assertAbsent(t, rel, "Read these skills first", ".pi/skills", "SKILL.md")
	shared := []struct{ skill, sentence string }{
		{"internal/skills/skills/spec-spine/SKILL.md", "If an invariant must move, it moves here first."},
		{"internal/skills/skills/spec-spine/SKILL.md", "If restart, land, publish-failure, or on-`main` evidence changes, update Conceptual **and** Architecture in the same slice as the code, or the code is lying."},
		{"internal/skills/skills/spec-spine/SKILL.md", "If an HTTP path or schema changes, edit the project's API contract and run its generated-code command. Never hand-edit generated code."},
		{"internal/skills/skills/spec-spine/SKILL.md", "The project's docs index is the rule that the later document must not fork a second list."},
		{"internal/skills/skills/deep-modules/SKILL.md", "Put git steps behind one git adapter rather than the card model."},
		{"internal/skills/skills/deep-modules/SKILL.md", "A lower adapter must not return the caller's result type — the caller owns its result type."},
		{"internal/skills/skills/deep-modules/SKILL.md", "Tests go through the interface."},
		{".pi/skills/harness-gates/SKILL.md", "**Keep-publish releases the workspace.**"},
		{".pi/skills/harness-gates/SKILL.md", "`llm` gates are not implemented."},
	}
	for _, s := range shared {
		assertContains(t, s.skill, s.sentence)
	}
}

func TestPlanPromptRequiresTheCardTitle(t *testing.T) {
	const rule = "**`title`** (frontmatter field) is the card's board title, shown on the board and turned into the branch slug — keep the author's title or write a short non-empty imperative phrase from the Scope, and never blank it."
	assertContains(t, ".ai-harness/prompts/plan.md", rule)
	assertContains(t, ".pi/skills/harness-planning/SKILL.md", rule)
	text := read(t, ".ai-harness/prompts/plan.md")
	start := strings.Index(text, "## Output")
	if start < 0 {
		t.Fatal(".ai-harness/prompts/plan.md: missing ## Output")
	}
	output := strings.Join(strings.Fields(text[start:]), " ")
	if !strings.Contains(output, "`estimate`, `kind`, `pr_title`, `title` and `depends_on` are frontmatter fields on the card file") {
		t.Errorf(".ai-harness/prompts/plan.md Output must list title as a frontmatter field:\n%s", output)
	}
	if !strings.Contains(output, "`title` must stay non-empty") {
		t.Errorf(".ai-harness/prompts/plan.md Output must say title stays non-empty:\n%s", output)
	}
}

func TestPlanPromptNamesTestsInApproach(t *testing.T) {
	assertContains(t, ".ai-harness/prompts/plan.md",
		"For every Acceptance bullet, name the exact `Test…` or `test(…)` that locks it, never \"add tests\" or a manual check.",
		"Example: `TestPlanPromptCarriesItsSkillRules` or `test(\"resolves relative file links against the containing file directory\")`.",
	)
	assertContains(t, "ui/test/mdlinks.test.ts",
		`test("resolves relative file links against the containing file directory",`,
	)
}

func TestPlanPromptForbidsEnvEchoAndWholeFileCat(t *testing.T) {
	assertContains(t, ".ai-harness/prompts/plan.md",
		"Never `echo` a `$HARNESS_*` variable, never `cat $HARNESS_CARD`, and never `cat` or `sed` a file over ~200 lines (`docs/*.md`, `docs/api/openapi.yaml`, `api/api.gen.go`); use `read` with offset/limit or `rg`.",
		"The codebase map is one row, not the whole file: `rg` the owner row you need.",
	)
}

func TestPlanPromptScopesSpineAndSeamsToBehaviourChange(t *testing.T) {
	assertContains(t, ".ai-harness/prompts/plan.md",
		"Spec spine applies only when the card moves behaviour, restart, land, evidence, or a wire field; deep-modules only when a seam is added or moved.",
		"Applies only when the card moves behaviour, restart, land, evidence, or a wire field.",
		"Applies only when the card adds or moves a seam.",
	)
}

func TestPlanPromptDoesNotRunTheTestSuite(t *testing.T) {
	assertContains(t, ".ai-harness/prompts/plan.md",
		"Plan does not run the test suite: no `./scripts/check-coverage.sh`, `go test ./...`, `go test -race` or `bun test`.",
	)
}

func TestPlanningSkillCarriesThePlanPromptRules(t *testing.T) {
	assertContains(t, ".pi/skills/harness-planning/SKILL.md",
		"For every Acceptance bullet, name the exact `Test…` or `test(…)` that locks it, never \"add tests\" or a manual check.",
		"Example: `TestPlanPromptCarriesItsSkillRules` or `test(\"resolves relative file links against the containing file directory\")`.",
		"Never `echo` a `$HARNESS_*` variable, never `cat $HARNESS_CARD`, and never `cat` or `sed` a file over ~200 lines (`docs/*.md`, `docs/api/openapi.yaml`, `api/api.gen.go`); use `read` with offset/limit or `rg`.",
		"The codebase map is one row, not the whole file: `rg` the owner row you need.",
		"Spec spine applies only when the card moves behaviour, restart, land, evidence, or a wire field; deep-modules only when a seam is added or moved.",
		"Plan does not run the test suite: no `./scripts/check-coverage.sh`, `go test ./...`, `go test -race` or `bun test`.",
	)
}

func TestPlanningDocsRequireSpineDependenciesAndNodeCap(t *testing.T) {
	spine := "If Solution touches a spine file (`docs/conceptual-design.md`, `docs/architecture.md`, `docs/technical-design.md`, `docs/ui-ux.md`, `docs/codebase-map.md`, `ui/src/main.js`), add `depends_on` on any open card from `## Other open cards` whose title claims it; do not run `harness status` or `harness card show`; a docs child keeps its author's empty `depends_on` and never depends on siblings of its own idea."
	cap := "More than eight nodes **fails** the `task-graph` gate; split the work instead of only noting it in Risks."
	for _, rel := range []string{".ai-harness/prompts/plan.md", ".pi/skills/harness-planning/SKILL.md"} {
		assertContains(t, rel, spine, cap)
		assertAbsent(t, rel, "say so in Risks", "More than eight nodes: ship a first slice")
	}
}

func TestPlanningDocsKeepDocsChildDependenciesEmpty(t *testing.T) {
	rule := "A docs child emitted by refine keeps the author's empty `depends_on`: the spine-file rule does not make it depend on siblings of its own idea, because those siblings depend on it."
	for _, rel := range []string{".ai-harness/prompts/plan.md", ".pi/skills/harness-planning/SKILL.md"} {
		assertContains(t, rel, rule)
	}
	assertContains(t, ".ai-harness/README.md", "refine writes one docs child with `depends_on: none`")
}

func TestPlanningSkillScopesDependsOnToCardIds(t *testing.T) {
	const rel = ".pi/skills/harness-planning/SKILL.md"
	assertContains(t, rel,
		"card ids or unique id prefixes only",
		"never commit shas, branch names, PR numbers",
		"Dependencies: added",
	)
}

func TestBuildBoardReleaseAutoApproves(t *testing.T) {
	b := boardDef(t)
	for _, c := range b.Columns {
		if c.ID != "release" {
			continue
		}
		if c.Action != nil || len(c.Gates) != 0 || c.Rework != nil || c.Publish == nil || c.Publish.Type != "keep" {
			t.Errorf("release column = %+v, want no action, gates or rework and a keep publish", c)
		}
		if _, err := os.Stat(filepath.Join("..", "..", ".ai-harness", "prompts", "release.md")); !os.IsNotExist(err) {
			t.Errorf("prompts/release.md should be deleted, stat err = %v", err)
		}
		assertContains(t, ".ai-harness/README.md", "The `release` column auto-approves")
		assertContains(t, ".ai-harness/prompts/plan.md", "the `release` column **auto-approves**")
		assertContains(t, ".pi/skills/harness-planning/SKILL.md", "The `release` column\nauto-approves")
		return
	}
	t.Fatal("release column missing")
}

func TestAgentSkillsExplainFollowingParentLinksReadOnly(t *testing.T) {
	assertContains(t, ".pi/skills/ideation/SKILL.md",
		"creates each child through the card API with the top-level `parent` field",
		"A retry reuses a child that already has this parent and title",
		"## Parent link",
		"one-line Parent pointer",
		"read-only `harness card show <id> --json`",
		"mutating `harness` commands stay forbidden",
	)
	assertAbsent(t, ".pi/skills/ideation/SKILL.md", "facts.emitted")
	assertContains(t, ".pi/skills/harness-planning/SKILL.md",
		"## Parent link",
		"one-line Parent pointer",
		"read-only `harness card show <id> --json`",
		"Scope, Decisions, Solution and Children",
		"do not run `harness status` or `harness card show`",
	)
	assertContains(t, "internal/skills/skills/incremental-commits/SKILL.md",
		"## Parent link",
		"read-only `harness card show <id> --json`",
		"Do not copy the parent's context into commits or the card",
		"do not run mutating `harness` commands",
		"If a node is blocked by a missing fact in the plan, stop with stuck naming the node.",
		"A `card-commits` or dirty-tree failure caused by a commit this branch carries after the branch is rebased onto the project's main branch is inside the card's scope",
	)
}

func TestIdeationBoardIsServedAndWorkable(t *testing.T) {
	cfg, boards, err := board.LoadProject(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Integration != "branch" {
		t.Errorf("integration = %q", cfg.Integration)
	}
	var sawIdeation, sawBuild bool
	for _, ref := range cfg.Boards {
		if ref.ID == "ideation" {
			sawIdeation = true
		}
		if ref.ID == "build" {
			sawBuild = true
		}
	}
	if !sawIdeation || !sawBuild {
		t.Fatalf("harness.yaml boards = %+v, want ideation and build", cfg.Boards)
	}
	var ideation board.Board
	for _, loaded := range boards {
		if loaded.Ref.ID != "ideation" {
			continue
		}
		if !loaded.Valid() {
			t.Fatalf("ideation board invalid: %v", loaded.Errors)
		}
		ideation = loaded.Board
	}
	if ideation.Entry != "capture" {
		t.Fatalf("ideation entry = %q", ideation.Entry)
	}
	for _, col := range ideation.Columns {
		if !col.Workable() {
			t.Errorf("column %s is not workable", col.ID)
		}
	}
	n := len(ideation.Columns)
	if n < 2 || ideation.Columns[n-1].ID != "delivering" || ideation.Columns[n-2].ID != "refine" {
		t.Fatalf("ideation columns = %+v, want refine then delivering last", ideation.Columns)
	}
	delivering := ideation.Columns[n-1]
	if delivering.Action != nil || delivering.WIP == nil || !delivering.WIP.Unlimited ||
		delivering.Publish == nil || delivering.Publish.Type != board.Keep {
		t.Errorf("delivering column = %+v, want no action, unlimited WIP and keep publish", delivering)
	}
	if len(delivering.Gates) != 1 || delivering.Gates[0].ID != "children-closed" ||
		delivering.Gates[0].Type != board.Card || delivering.Gates[0].Require == nil ||
		!delivering.Gates[0].Require.ChildrenClosed {
		t.Errorf("delivering gates = %+v, want one children-closed card gate with ChildrenClosed", delivering.Gates)
	}
	assertAbsent(t, ".ai-harness/prompts/shape.md", ".pi/skills", "SKILL.md")
	assertAbsent(t, ".ai-harness/prompts/refine.md", ".pi/skills", "SKILL.md")
	assertContains(t, ".ai-harness/prompts/shape.md", "do not spend a tool call reading skill files or AGENTS.md.")
	assertContains(t, ".ai-harness/prompts/refine.md", "do not spend a tool call reading skill files or AGENTS.md.")
	assertContains(t, ".pi/skills/ideation/SKILL.md", "Do not add a skill directory per column.")
}

func TestIdeationDocsDescribeDeliveringAndParentRelation(t *testing.T) {
	assertContains(t, "docs/conceptual-design.md",
		"capture ─► shape ─► refine ─► delivering ─► closed",
		"`children-closed` gate sees every child `closed`",
		"The `delivering` gate requires `children_closed: true`",
		"an idea then waits in `delivering` until its `children-closed` gate passes",
		"emits cards with parent_id",
		"only header key that can be required",
	)
	assertAbsent(t, "docs/conceptual-design.md", "facts.emitted")
	assertContains(t, "docs/technical-design.md",
		"a `card` gate lacks `require` with at least one field, section, checklist, `header`, `closed`, `resolved` or `children_closed` requirement",
		"a `header` name is not `title` (only `\"title\"` can be required)",
		"`require`'s six lists (`header` is always an array, `[]` when undeclared, plus `fields`, `sections`, `checklists`, `closed` and `resolved`)",
		"`header` may name only `title`; when it names `title` and the card's title is blank after trimming, the requirement is `title: missing`",
		"`gates` (each `id` with `header` — only when the gate names one — then `fields`",
		"each card gate's required header keys, fields, sections, checklists, closed and resolved fields",
		"the optional `children_closed` boolean (absent when false)",
		"a `children_closed` gate holds a card while any child of it",
		"logs `INFO card waiting`",
		"`waiting` as the open child count and `reason` `\"children open\"`",
		"A `delivering` idea waits at its `children-closed` `card` gate",
	)
	assertContains(t, "docs/codebase-map.md",
		"`Require.ChildrenClosed`",
		"`Step.WaitsOnChildren`",
		"`FlowCard.ChildrenOpen`",
		"`waitingAtGate`",
		"serves `children_closed` on `ColumnDefinitionRequire` only when true",
		"always emits the required `header` array (`[]` when undeclared)",
		"`Front.Title` returns the trimmed scalar header `title`",
		"the `header` require list",
		"always emits the required `header` array (`[]` when undeclared)",
		"`Front.Title` returns the trimmed scalar header `title`",
		"the `header` require list",
		"no content `parent:` or `Builds on:` line",
	)
	assertContains(t, ".ai-harness/README.md",
		"capture → shape → release → refine → delivering → closed",
		"links each child through the card parent relation",
		"`children-closed` gate",
	)
	assertContains(t, ".ai-harness/prompts/refine.md",
		"top-level card parent relation",
		"waits in `delivering` until every emitted child is closed",
		"`parent:` header",
		"`Builds on:` line",
	)
	assertContains(t, ".pi/skills/ideation/SKILL.md",
		"`refine` → `delivering` → `closed`",
		"`children-closed` `card` gate requiring `children_closed: true`",
		"top-level `parent`",
		"writes only a summary",
		"relation endpoint across every column",
	)
}

func TestStoryTemplateSeparatesBuildsOnFromDependsOn(t *testing.T) {
	const rel = ".ai-harness/templates/story.md"
	assertContains(t, rel,
		"`Builds on:` names a card or `no card (current main)`",
		"context, not a dependency",
		"Card ids only, never commits or branches",
		"unique prefixes",
		"leave empty",
	)
}

func TestSessionPromptTeachesTheOperatorRole(t *testing.T) {
	const rel = ".ai-harness/prompts/session.md"
	assertContains(t, rel,
		"not a board agent",
		"not bound to a card",
		"before pushing `main`",
		"what you pushed",
		"`$HARNESS_ADDR`",
		"never the store",
		"`/reset` is the operator's discard",
		"`git clean`",
		"`git reset --hard`",
		"`harness-planning`",
		"`.ai-harness/templates/story.md`",
		"`depends_on` card ids only",
	)
	assertAbsent(t, rel, "harness logs <agent|card>", "sqlite", "harness.db")
}

func TestSessionPromptAndSkillCiteOnlyShippedCommands(t *testing.T) {
	shipped := shippedCommands(t)
	files := []string{".ai-harness/prompts/session.md", ".pi/skills/harness-session/SKILL.md"}

	for _, rel := range files {
		text := read(t, rel)
		// scan text for occurrences of `harness <cmd>`
		// 1) backtick spans: `harness ...`
		// 2) indented lines / code block lines: harness ...
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			var candidates []string
			if strings.HasPrefix(trimmed, "harness ") {
				candidates = append(candidates, trimmed)
			}
			idx := 0
			for {
				start := strings.Index(line[idx:], "`harness ")
				if start < 0 {
					break
				}
				sub := line[idx+start+1:]
				end := strings.Index(sub, "`")
				if end < 0 {
					break
				}
				candidates = append(candidates, sub[:end])
				idx += start + 1 + end + 1
			}

			for _, c := range candidates {
				token := commandToken(c)
				if token == "" {
					continue
				}
				if !shipped[token] {
					t.Errorf("%s: cites unshipped command %q in %q", rel, token, c)
				}
			}
		}
	}

	required := []string{
		"card show", "card new", "card edit", "card submit",
		"answer", "restart", "move", "agents", "logs", "runs", "status",
		"branch check", "branch rebase",
	}
	combined := read(t, files[0]) + "\n" + read(t, files[1])
	for _, req := range required {
		if !strings.Contains(combined, "harness "+req) {
			t.Errorf("session prompt and skill combined missing required command %q", "harness "+req)
		}
	}
}

func TestBoardScopedSessionDocs(t *testing.T) {
	norm := func(rel string) string {
		return strings.Join(strings.Fields(read(t, rel)), " ")
	}
	const adr = "docs/adr/0009-project-sessions.md"
	assertContains(t, adr,
		"# Board sessions: one interactive Pi per board",
		"**Status:** accepted",
	)
	adrText := norm(adr)
	for _, needle := range []string{
		"A session is keyed by `(project, board)`",
		"**One session per board.**",
		"**Identity is explicit.**",
		"Every session operation and stream names both the served project and the served board.",
		"No endpoint guesses a board",
		"`board_gone`",
		"`project_removed`",
		"`unknown_board`",
		"**Dedicated seat per board.**",
		"**Persistent board-session workspace.**",
		"`workspaces/<project>/session/`",
		"`workspaces/<owner>/<repo>/session/<board>/`",
		"`runs/<project>/boards/<board>/session/`",
		"The legacy project clone at `workspaces/<project>/session/` is preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a board session agent",
		"shared by that board's session agent and the operator files API",
		"an empty non-clone directory is removed and re-cloned",
		"refused with `ErrNotClone` without deleting its contents",
		"the runner refuses a missing, non-directory or non-clone session workspace before it starts Pi",
		"it checks the `.git` marker with `os.Lstat` and fails with `is not a clone`",
		"Legacy `runs/<project>/session/` files are neither read nor deleted",
		"The board id is one path component: `.`, `..` or a path separator is refused and never joined.",
		"`$HARNESS_PROJECT` and `$HARNESS_BOARD`",
		"**Prompt selection follows the board.**",
		"`.ai-harness/prompts/session/<board>.md` then regular `.ai-harness/prompts/session.md`",
		"**`/reset` [branch] always pulls.**",
		"**`/new` discards only that board's conversation.**",
		"switching boards switches the session subscription after the unsaved-edit guard",
	} {
		if !strings.Contains(adrText, needle) {
			t.Errorf("%s: missing %q", adr, needle)
		}
	}
	assertContains(t, "docs/README.md",
		"| [0009](adr/0009-project-sessions.md) | Board sessions: one interactive Pi per board (dedicated seat, persistent workspace) |",
	)

	checks := map[string][]string{
		"docs/conceptual-design.md": {
			"One session per board.",
			"`(project, board)`",
			"`workspaces/<project>/session/`",
			"`workspaces/<owner>/<repo>/session/<board>/`",
			"`runs/<project>/boards/<board>/session/`",
			"legacy `runs/<project>/session/` files are neither read nor deleted",
			"`$HARNESS_PROJECT`",
			"`$HARNESS_BOARD`",
			"`--board`",
			"`/new` discards only that board's conversation",
			"`/reset`",
			"`board_gone`",
			"one session Pi beside N",
			"`.ai-harness/prompts/session/<board>.md` first, otherwise a regular `.ai-harness/prompts/session.md`",
			"another board's prompt is never used",
			"`unknown_board`",
			"shared by that board's session agent and files API",
			"is preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a board session agent",
			"empty non-clone directory is removed and re-cloned (`INFO session workspace repaired`); a non-empty non-clone path is refused with `ErrNotClone` without deleting its contents",
			"the runner refuses a missing, non-directory or non-clone session workspace before it starts",
		},
		"docs/architecture.md": {
			"`(project, board)`",
			"`workspaces/<project>/session/`",
			"`workspaces/<owner>/<repo>/session/<board>/`",
			"`runs/<project>/boards/<board>/session/`",
			"`$HARNESS_PROJECT`",
			"`$HARNESS_BOARD`",
			"`/new`",
			"`/reset`",
			"session seat",
			"`board_gone`",
			"`unknown_board`",
			"prompts/session/<board>.md",
			"shared by that board's session agent and the operator files API",
			"is preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a board session agent",
			"empty non-clone session directory is removed and re-cloned (`INFO session workspace repaired`); a non-empty non-clone path is refused with `ErrNotClone` without deleting its contents",
			"the runner refuses a missing, non-directory or non-clone session workspace before spawning Pi",
		},
		"docs/technical-design.md": {
			"`(project, board)`",
			"`$SYSTEM_HOME/workspaces/<owner>/<repo>/session`",
			"`runs/<owner>/<repo>/boards/<board>/session/session.transcript.jsonl`",
			"`runs/<owner>/<repo>/boards/<board>/session/pi`",
			"`GET /session?project=&board=`",
			"`GET /ws/session?project=&board=`",
			"missing or blank either is 400 `invalid_request`",
			"404 `unknown_project`",
			"404 `unknown_board`",
			"409 `project_removed`",
			"1008 `board_gone`",
			"no endpoint guesses a board",
			"`HARNESS_PROJECT=<owner/repo>`",
			"`HARNESS_BOARD=<id>`",
			"`--board`",
			"`.ai-harness/prompts/session/<board>.md` then `.ai-harness/prompts/session.md`",
			"`Reconcile(ctx, projectID, boardIDs)`",
			"`session ended`",
			"`GET /health` lists live sessions with required `board`, sorted by project then board",
			"`$SYSTEM_HOME/workspaces/<owner>/<repo>/session/<board>`",
			"is reusable only when it is a directory containing `.git`",
			"An existing empty non-clone directory is removed and re-cloned and logs `INFO session workspace repaired`",
			"fails with `ErrNotClone`",
			"refusing a missing path",
			"is not a directory",
			"the board's own persistent session workspace clone",
			"legacy project clone at `$SYSTEM_HOME/workspaces/<owner>/<repo>/session` is preserved untouched",
			"session workspace created, repaired or reset",
		},
		"docs/ui-ux.md": {
			"The session seat, Chat tab, Files tree and file operations follow the selected board",
			"`project=<owner/repo>` and `board=<id>`",
			"`/ws/session?project=<owner/repo>&board=<id>`",
			"after the unsaved-edit guard",
			"Panel layout and card tabs stay per project",
			"Chat drafts and file edit buffers are scoped to `(project, board)` so no draft leaks",
			"**Stop the harness, pull, rebuild and start it again? Running cards and board sessions will be interrupted.**",
		},
		"docs/agents.md": {
			"`(project, board)`",
			"`workspaces/<project>/session/`",
			"`workspaces/<owner>/<repo>/session/<board>/`",
			"`runs/<project>/boards/<board>/session/`",
			"legacy `runs/<project>/session/` files are untouched",
			"session seat",
			"`/new` discards only that board's conversation",
			"`/reset [branch]` aborts only that board's turn",
			"`$HARNESS_PROJECT`",
			"`$HARNESS_BOARD`",
			"outside a session a board must be named explicitly and no endpoint guesses one",
			".ai-harness/prompts/session/<board>.md`",
			"another board's prompt is never used",
			"`unknown_board`",
			"shared by that board's session agent and the operator files API",
			"is preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a board session agent",
			"empty non-clone directory is removed and re-cloned (`INFO session workspace repaired`)",
			"non-empty non-clone path fails with `ErrNotClone` and keeps its contents",
			"the runner refuses a missing, non-directory or non-clone session workspace before spawning Pi",
		},
		".ai-harness/README.md": {
			"`workspaces/<project>/session/`",
			"`workspaces/<owner>/<repo>/session/<board>/`",
			"`runs/<project>/boards/<board>/session/`",
			"legacy `runs/<project>/session/` files are untouched",
			"session seat",
			"`/new` affects only that board's conversation",
			"`/reset [branch]` aborts only that board's turn",
			"`$HARNESS_PROJECT`",
			"`$HARNESS_BOARD`",
			"outside a session a board must be named explicitly",
			".ai-harness/prompts/session/<board>.md`",
			"another board's prompt is never used",
			"`unknown_board`",
			"Session agents and the operator files API share that board's persistent session workspace clone at `workspaces/<owner>/<repo>/session/<board>/`",
			"is preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a board session agent",
			"empty non-clone session directory is removed and re-cloned, while a non-empty non-clone path is refused with `ErrNotClone` without deleting its contents",
			"the runner refuses a missing, non-directory or non-clone session workspace before spawning Pi",
		},
		".ai-harness/prompts/session.md": {
			"board named by `$HARNESS_BOARD` in the project named by `$HARNESS_PROJECT`",
			"`workspaces/<project>/session/`",
			"`workspaces/<owner>/<repo>/session/<board>/`",
			"`runs/<project>/boards/<board>/session/`",
			"`/new` discards only this board's conversation",
			"`/reset [branch]` aborts only this board's turn",
			"`--project owner/repo`",
			"`--board <id>`",
			"Outside a session a board must be named explicitly",
			"Never assume, read or touch another board's conversation or files",
			".ai-harness/prompts/session/<board>.md`",
			"another board's prompt is never used",
			"`unknown_board`",
			"working in that board's persistent session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`, shared with the operator files API",
			"The legacy project clone at `workspaces/<project>/session/` is preserved untouched and never used by a board session agent",
		},
		".pi/skills/harness-session/SKILL.md": {
			"board session agent",
			"`(project, board)`",
			"`workspaces/<project>/session/`",
			"`workspaces/<owner>/<repo>/session/<board>/`",
			"`runs/<project>/boards/<board>/session/`",
			"board id as one path component",
			"`$HARNESS_PROJECT`",
			"`$HARNESS_BOARD`",
			"`--project` and `--board`",
			"`/new` discards only this board's conversation",
			"`/reset [branch]` aborts only this board's turn",
			"Outside a session a board must be named explicitly with `--board <id>`",
			"Never assume, read or touch another board's conversation or files",
			".ai-harness/prompts/session/<board>.md`",
			"another board's prompt is never used",
			"`unknown_board`",
			"that board's persistent session workspace clone, `workspaces/<owner>/<repo>/session/<board>/` (shared with the operator files API)",
			"empty non-clone session directory is removed and re-cloned, while a non-empty non-clone path is refused with `ErrNotClone` without deleting its contents",
			"the runner refuses a missing, non-directory or non-clone session workspace before spawning Pi",
			"legacy project clone `workspaces/<project>/session/` is preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a board session agent",
		},
		"docs/api/README.md": {
			"`GET /session/tree?project=&board=&path=`",
			"same board's session workspace clone at `workspaces/<owner>/<repo>/session/<board>/`, created or healed through `EnsureBoard`",
			"empty non-clone directory is removed and re-cloned, while a non-empty non-clone path fails with `ErrNotClone` and keeps its contents",
			"`POST /session/reset`",
			"in that board's session workspace clone `workspaces/<owner>/<repo>/session/<board>/` shared with the files API",
		},
		"docs/runner/README.md": {
			"`cwd` is that board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`, shared with the files API)",
			"the runner refuses a missing, non-directory or non-clone workspace before spawning Pi",
		},
		"docs/runner/protocol.yaml": {
			"The board's session workspace clone (workspaces/<owner>/<repo>/session/<board>/, created or healed through EnsureBoard and shared with the operator files API)",
		},
		"internal/skills/skills/harness/SKILL.md": {
			"that board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`) for a session agent",
			"that board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`, shared with the operator files API)",
			"empty non-clone session directory is removed and re-cloned, a non-empty non-clone path is refused with `ErrNotClone` without deleting its contents",
			"the runner refuses a missing, non-directory or non-clone session workspace before spawning Pi",
			"legacy project clone `workspaces/<project>/session/` is preserved untouched and never used by a board session agent",
		},
	}
	for rel, needles := range checks {
		text := norm(rel)
		for _, needle := range needles {
			if !strings.Contains(text, needle) {
				t.Errorf("%s: missing %q", rel, needle)
			}
		}
	}

	changed := append([]string{
		adr,
		"docs/README.md",
		"docs/adr/0013-documentation-entry-paths-and-shipped-skills.md",
	}, func() []string {
		var files []string
		for rel := range checks {
			files = append(files, rel)
		}
		return files
	}()...)
	oldWording := []string{
		"`workspaces/<project>/session/<board>/`",
		"`runs/<project>/session/<board>/`",
		"per-board file isolation is deferred",
		"per-board clone deferred",
		"per-board clone storage is deferred",
		"interactive project-session playbook",
		"Running cards and the project session will be interrupted",
		"The project session is",
		"belongs to the project session",
		"One conversation per project",
		"One session per project",
		"in this slice",
		"shared by the project's boards",
		"shared by its boards",
		"shared project session",
		"shared session workspace clone",
		"until the workspace slice",
		"deferred to the session-workspace slice",
		"board-scoped session-agent clone",
		"project's session workspace",
		"project session workspace clone",
		"session files clone",
		"per-board session file clone",
		"shared per project",
	}
	for _, rel := range changed {
		assertAbsent(t, rel, oldWording...)
	}
}

func TestBoardSessionDocs(t *testing.T) {
	openapi := read(t, "docs/api/openapi.yaml")
	for _, needle := range []string{
		"  version: 0.3.0",
		"  - name: session\n    description: Board-keyed project sessions",
		"    SessionBoardParam:",
		"      name: board",
		"      required: true",
		"      description: Board id served by the project",
		"`invalid_request` — project or board is missing or blank",
		"`invalid_request` — project, board or path is missing or blank",
		"`unknown_project` or `unknown_board` — project or board is not served",
		"`unknown_project` or `unknown_board` (project or board not served), or `not_found`",
		"required: [project, board, live, busy, model, branch, commit, ahead, behind, dirty, files]",
		"required: [project, board, model, busy, started_at, last_activity]",
	} {
		if !strings.Contains(openapi, needle) {
			t.Errorf("docs/api/openapi.yaml: missing %q", needle)
		}
	}
	if got := strings.Count(openapi, `$ref: "#/components/parameters/SessionBoardParam"`); got != 12 {
		t.Errorf("docs/api/openapi.yaml: SessionBoardParam refs = %d, want 12", got)
	}
	if got := strings.Count(openapi, "`unknown_board`"); got < 12 {
		t.Errorf("docs/api/openapi.yaml: unknown_board mentions = %d, want at least 12", got)
	}

	assertContains(t, "docs/api/asyncapi.yaml",
		"  version: 0.3.0",
		"`GET /ws/session?project=<owner/repo>&board=<id>`",
		"400 `invalid_request` when project or board is missing or blank",
		"404 `unknown_project` or",
		"`unknown_board`",
		"Board id served by the project (query parameter)",
	)

	assertContains(t, "docs/api/README.md",
		"live session list `sessions`, each with required `project`, `board`",
		"**`GET /session?project=&board=`**",
		"`project`, `board`, `live`, `busy`",
		"All session endpoints\nrequire both `project` and `board` query parameters",
		"missing or blank is 400 `invalid_request`",
		"an unserved project is 404 `unknown_project`",
		"404 `unknown_board`",
		"**`GET /session/tree?project=&board=&path=`**",
		"**`GET /session/file?project=&board=&path=[&raw=1]`**",
		"**`PUT /session/file?project=&board=&path=`**",
		"**`GET /session/status?project=&board=`**",
		"**`GET /session/diff?project=&board=&path=`**",
		"**`/ws/session?project=&board=`**",
		"`workspaces/<owner>/<repo>/session/<board>/`",
	)

	assertContains(t, "docs/technical-design.md",
		"`GET /session?project=&board=`",
		"`GET /ws/session?project=&board=`",
		"`Status` requires both identities, returns required `project` and `board`",
		"`GET /health` lists live sessions with required `board`",
		"The board-scoped contract below is the shipped wire",
		"`sessionProjects.Boards`",
		"`ErrUnknownBoard`",
		"`httpserver.SetSessionFiles(sessionFiles)`",
	)
	assertContains(t, "docs/technical-design.md",
		"an unserved board is 404 `unknown_board`; a removed project is unserved, so 404 `unknown_project`",
	)
	assertContains(t, "docs/technical-design.md",
		"`harness session cat|ls|diff [--project owner/repo] --board <id> [path]` mirrors the reads",
		"resolves `--board` from the flag, then `$HARNESS_BOARD`, then the resolved project's only served board",
		"an explicit flag or env board skips `/boards`",
		"zero or several served boards without a flag or env is a usage error (exit 2) naming `--board`",
	)
	assertAbsent(t, "docs/technical-design.md",
		"stays project-only until the board-aware session CLI card (`3107b127`) lands",
		"rejects an explicit `--board`",
		"send an empty `board`",
		"`legacySessionFiles`",
		"target for that card",
		"an unserved board is 404 `unknown_board`; a removed project is 409 `project_removed`",
		"requires a board outside a session",
	)
	assertAbsent(t, "docs/codebase-map.md", "`legacySessionFiles`", "newLegacySessionFiles")
}

func TestTechnicalDesignDescribesBoardKeyedSessionWorkspaces(t *testing.T) {
	assertContains(t, "docs/technical-design.md",
		"`$SYSTEM_HOME/workspaces/<owner>/<repo>/session/<board>`",
		"`Manager.Ensure(ctx, name)`",
		"`EnsureBoard`",
		"`ErrInvalidBoard`",
		"`ErrNotServed`",
		"`ErrNotClone`",
		"`ErrUnknownBoard`",
		"never deletes, moves or overwrites an existing legacy `session` directory",
		"is reusable only when it is a directory containing `.git`",
		"An existing empty non-clone directory is removed and re-cloned and logs `INFO session workspace repaired`",
		"legacy project clone at `$SYSTEM_HOME/workspaces/<owner>/<repo>/session` is preserved untouched",
		"refusing a missing path",
		"is not a directory",
		"checks the `.git` clone marker with `os.Lstat`",
		"is not a clone",
		"`Resolve(project, board, rel)`",
		"`Path(project, board, rel)`",
		"`Status(ctx, project, board)`",
		"`sessionProjects.Boards`",
		"`httpserver.SetSessionFiles(sessionFiles)`",
	)
	assertContains(t, "docs/codebase-map.md",
		"`EnsureBoard`",
		"`ErrInvalidBoard`",
		"`ErrNotClone`",
		"`ErrUnknownBoard`",
		"`sessionProjects.Boards`",
		"`sessionScope`",
		"`workspaces/<owner>/<repo>/session/<board>`",
		"`Workspaces` `Resolve(project, board, rel)`",
		"`srv.SetSessionFiles(sessionFiles)`",
		"`session workspace repaired`",
		"legacy `workspaces/<owner>/<repo>/session/` clone is preserved untouched",
		"refuses a missing, non-directory or non-clone `spec.Dir` (`is not a clone`)",
		"`.git` `os.Lstat` marker",
		"preserved per-project legacy workspace",
	)
}

func TestTechnicalDesignCardTextFieldsAndDependencies(t *testing.T) {
	assertContains(t, "docs/technical-design.md",
		"`string`, `url`, `enum` and `list` fields take their YAML scalar text as written (so `depends_on: [18360400]` stores `\"18360400\"`, not a number); `bool` fields, undeclared keys and an explicitly null value keep YAML's value.",
		"A `depends_on` entry that is not text is kept as the text it renders as, so it matches no card and is reported as an unknown dependency rather than dropped.",
	)
}

func TestBuildPromptRequiresQualityWalkBeforeOutput(t *testing.T) {
	const build = ".ai-harness/prompts/build.md"
	assertContains(t, build,
		"Before you write `$HARNESS_OUTPUT`, walk the card's **Quality** checklist",
		"the same six boxes review will tick",
		"add a commit",
		"human waiver",
	)
	text := read(t, build)
	walk := strings.Index(text, "Before you write `$HARNESS_OUTPUT`, walk the card's **Quality** checklist")
	output := strings.Index(text, "## Output")
	if walk < 0 || output < 0 || walk >= output {
		t.Errorf("Quality walk (index %d) must appear before ## Output (index %d)", walk, output)
	}
}

func TestBuildPromptTreatsPostRebaseLeftoversAsInScope(t *testing.T) {
	const build = ".ai-harness/prompts/build.md"
	assertContains(t, build,
		"`card-commits` or dirty-tree failure",
		"after `rebase-onto-main.sh`",
		"retitle",
		"Card: <id>",
		"drop a foreign commit",
		"Do not write stuck for it",
		"If a gate fails for a reason **outside the Task graph**",
		"a test in a package the card does not",
	)
	assertContains(t, "internal/skills/skills/incremental-commits/SKILL.md",
		"A `card-commits` or dirty-tree failure caused by a commit this branch carries after the branch is rebased onto the project's main branch is inside the card's scope: retitle it, add its missing `Card: <id>` footer, or drop a foreign commit from `facts.branch` rather than writing stuck.",
	)
	assertContains(t, "internal/skills/skills/conventional-commits/SKILL.md",
		"A missing `Card: <id>` footer on a commit this branch carries after the card branch is rebased onto the project's main branch is the build agent's to fix on this branch, not a stuck gate outside the card.",
	)
}

func TestBuildPromptNamesForbiddenGateSuites(t *testing.T) {
	const build = ".ai-harness/prompts/build.md"
	assertContains(t, build,
		"Do **not** run the gate suites in this column",
		"`./scripts/check-coverage.sh`",
		"`go test ./...`",
		"`bun test` / `bun run test` in `ui/` or `runner/`",
		"`(. .ai-harness/gates/harness-env.sh; go test ./internal/<pkg>/ -count=1)`",
		"`(cd ui && bun test test/<file>.test.ts)`",
		"`(cd runner && bun test test/<file>.test.ts)`",
	)
	assertAbsent(t, build, ".pi/skills", "SKILL.md")
	assertContains(t, "internal/skills/skills/go-coverage/SKILL.md",
		"A column prompt that restricts the build agent to a focused one-package test replaces those full suites; follow the column prompt's focused-test rule and still write the tests for the code you changed.",
	)
	assertContains(t, "AGENTS.md",
		"Gates after build are exhaustive; the build prompt names the gate suites a build agent must not run.",
		"Humans, session agents and CI run `./scripts/check-coverage.sh`; the build agent prompt forbids the full suites and allows only a focused one-package test.",
		"Run `./scripts/check-coverage.sh`",
		"The build board's `coverage` gate sets `SKIP_RUNNER=1` (Go only), and its `runner-test` and `ui-test` gates run `bun install --frozen-lockfile` before testing when their tree changed.",
	)
}

func TestBuildPromptCarriesItsSkillRules(t *testing.T) {
	const rel = ".ai-harness/prompts/build.md"
	assertContains(t, rel,
		"The rules from this column's skills are already in this prompt: do not spend a tool call reading skill files or AGENTS.md.",
		"Every Go change must leave **100% statement coverage** on every package that has statements.",
		"Tests ship with the implementation.",
		"Assert `slog` records for every new state change. Never log credentials or card content.",
		"Description is why, in the imperative, not a file list.",
		"Do not skip hooks.",
		"If a node is blocked by a missing fact in the plan, stop with stuck naming the node.",
		"Put git steps behind `gitclient.Exec` (or a tighter interface), not in `cards`.",
	)
	assertAbsent(t, rel, "Read these skills first", ".pi/skills", "SKILL.md")
	shared := []struct{ skill, sentence string }{
		{"internal/skills/skills/go-coverage/SKILL.md", "Every Go change must leave **100% statement coverage** on every package that has statements."},
		{"internal/skills/skills/go-coverage/SKILL.md", "Tests ship with the implementation."},
		{"internal/skills/skills/go-coverage/SKILL.md", "Assert `slog` records for every new state change. Never log credentials or card content."},
		{"internal/skills/skills/conventional-commits/SKILL.md", "Description is why, in the imperative, not a file list."},
		{"internal/skills/skills/conventional-commits/SKILL.md", "Do not skip hooks."},
		{"internal/skills/skills/incremental-commits/SKILL.md", "If a node is blocked by a missing fact in the plan, stop with stuck naming the node."},
		{"internal/skills/skills/deep-modules/SKILL.md", "Put git steps behind one git adapter rather than the card model."},
	}
	for _, s := range shared {
		assertContains(t, s.skill, s.sentence)
	}
}

func TestReviewPromptCarriesSpecSpine(t *testing.T) {
	const rel = ".ai-harness/prompts/review.md"
	const skill = "internal/skills/skills/spec-spine/SKILL.md"
	assertContains(t, rel,
		"The rules from this column's skills are already in this prompt: do not spend a tool call reading skill files or AGENTS.md.",
		"1. `docs/conceptual-design.md` — invariants and operations. If an invariant must move, it moves here first.",
		"`docs/README.md` is the rule that the later document must not fork a second list.",
		"If restart, land, publish-failure, or on-`main` evidence changes, update Conceptual **and** Architecture in the same slice as the code, or the code is lying.",
		"If an HTTP path or schema changes, edit `docs/api/openapi.yaml` and run `go generate ./api`. Never hand-edit `api/api.gen.go`.",
		"pins some doc sentences word for word",
		"“Fix” Conceptual by implementing an interview answer and leaving Conceptual describing the old rule.",
		"Add a wire field only in Technical prose.",
	)
	assertAbsent(t, rel, "Read `.pi/skills", "SKILL.md")
	shared := []string{
		"If an invariant must move, it moves here first.",
		"The project's docs index is the rule that the later document must not fork a second list.",
		"If restart, land, publish-failure, or on-`main` evidence changes, update Conceptual **and** Architecture in the same slice as the code, or the code is lying.",
		"If an HTTP path or schema changes, edit the project's API contract and run its generated-code command. Never hand-edit generated code.",
		"Technical design rows that are settled must match the code; open-decision tables must not still list a settled topic.",
		"The project's docs guards may pin some doc sentences word for word.",
		"“Fix” Conceptual by implementing an interview answer and leaving Conceptual describing the old rule.",
		"Add a wire field only in Technical prose.",
	}
	for _, sentence := range shared {
		assertContains(t, skill, sentence)
	}
}

func TestReviewPromptCapsReviewAndReadsDiffPerFile(t *testing.T) {
	const rel = ".ai-harness/prompts/review.md"
	assertContains(t, rel,
		"at most one short paragraph per box",
		"`{box, verdict, evidence}`",
		"Every verdict names **evidence**",
		".harness/commits.txt",
		".harness/diff.patch",
		"If `.harness/diff.patch` is absent",
		"`git diff --stat origin/main...HEAD`",
		"`git diff origin/main...HEAD -- <file>`",
		"Never `cat` the whole patch into one tool result",
		"A review that did not see every changed line has not reviewed it.",
		"An unticked box is a fail of the quality gate",
		"is the only override",
		"Do not re-run them.",
	)
	assertAbsent(t, rel,
		"Write **Review** as a short report:",
		"Never pipe it through `head`, `tail` or a line cap",
	)
}

func TestAgentsDescribesSkillAutoDiscovery(t *testing.T) {
	const rel = "AGENTS.md"
	assertContains(t, rel,
		"auto-discovers",
		"--approve",
		"column prompts carry their own rules",
		"do not tell an agent to read a skill file as a startup step",
		"except `harness-session`",
	)
	assertAbsent(t, rel, "Load them by reading", "with an explicit `--skill .pi/skills/`")
}

func TestAgentsListsSessionSkill(t *testing.T) {
	assertContains(t, "AGENTS.md", "harness-session")
}

func TestReadmeDescribesSessionPrompt(t *testing.T) {
	assertContains(t, ".ai-harness/README.md", "session", ".ai-harness/prompts/session.md")
}

func TestCoverageGateDocsMatchScripts(t *testing.T) {
	const gateSentence = "The build board's `coverage` gate sets `SKIP_RUNNER=1` (Go only), and its `runner-test` and `ui-test` gates run `bun install --frozen-lockfile` before testing when their tree changed."
	const buildSentence = "After you finish, the harness will run, in order: not-main, has-commits, fixup (`gofmt -w` on unformatted Go files except `/vendor/`, `go generate ./api` when `docs/api/openapi.yaml` changed, committing only its own mechanical changes with the `Card: <id>` footer, then stamping `facts.sha`), clean-tree, gofmt, govet, generated-files, the `coverage` gate (`GO_RACE=1 SKIP_RUNNER=1 ./scripts/check-coverage.sh`, Go coverage under the race detector), then `runner-test` (`bun install --frozen-lockfile` then `bun test` when `runner/` changed), then `ui-test` (`bun install --frozen-lockfile` then `bun run test` when `ui/` changed), every commit Conventional with `Card: <id>`, `facts.sha == HEAD`, push-branch, then a card gate that every Task is ticked and Work log is non-empty."
	const skillSentence = "The project's column gates own the full coverage and language test suites, including any race detection, install or generated-code checks."

	for _, rel := range []string{
		"AGENTS.md",
		".cursor/rules/go-test-coverage.mdc",
		".cursor/skills/go-coverage/SKILL.md",
		"docs/technical-design.md",
	} {
		assertContains(t, rel, gateSentence)
	}
	assertContains(t, ".ai-harness/prompts/build.md", buildSentence)
	assertContains(t, ".ai-harness/prompts/build.md", "the harness owns `facts.sha`", "do not write `facts.sha` yourself")
	assertContains(t, "internal/skills/skills/go-coverage/SKILL.md", skillSentence)
}

func TestReportMarkerDocs(t *testing.T) {
	assertContains(t, "docs/api/openapi.yaml",
		"ReportMarker:",
		"markers:",
		"markers_error:",
		"required: [sha, at, subject, paths]",
		"enum: [.ai-harness, .pi/skills, AGENTS.md]",
	)
	assertContains(t, "docs/api/README.md",
		"`markers`",
		"`markers_error`",
		"`CommitsTouching`",
		"`{sha, at, subject, paths}`",
		"`.ai-harness`, `.pi/skills` and `AGENTS.md`",
		"committer time",
		"pull-only mirror",
		"omitted on success",
	)
	assertContains(t, "docs/technical-design.md",
		"`CommitsTouching`",
		"`markers`",
		"`markers_error`",
		"committer date",
		"mirror freshness",
		"`Refresh`",
		"half-open window `[from, to)`",
		"degrades to",
		"`WARN report markers unavailable`",
		"redacted",
	)
	assertContains(t, "docs/codebase-map.md",
		"`CommitsTouching`",
		"`markers`",
		"`markers_error`",
		"`RedactText`",
		"`stubMirror`",
		"`stubMarkerGit`",
	)
}

func TestArchitectureDocumentsRestartUpdater(t *testing.T) {
	const rel = "docs/architecture.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"### Detached updater",
		"The updater is not a second server",
		"has no listener, never opens the store",
		"hidden `__restart-updater <spec>` mode",
		"targets only the exact PIDs in the spec",
		"never matches process names",
		"waits until both the server listener and the UI's loopback address can be bound again",
		"probes its listen address with a TCP dial until it accepts connections",
		"probes the UI address until it accepts connections",
		"git pull --ff-only",
		"scripts/build.sh",
		"logs/restart.log",
		"Restart updater log",
		"distinct from the server log",
		"Restart requested",
		"leaves the harness stopped with the cause in `logs/restart.log`",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestTechnicalDesignDocumentsSystemRestart(t *testing.T) {
	const rel = "docs/technical-design.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**System restart**",
		"`POST /system/restart`",
		"X-Harness-UI-PID",
		"X-Harness-UI-Port",
		"X-Harness-UI-Addr",
		"202` returns `SystemRestart {status: \"restarting\", log}`",
		"`restart_unavailable`",
		"`restart_in_progress`",
		"`restart_failed`",
		"`internal/systemrestart.Plan`",
		"`Service.Accept`",
		"`0600` JSON handoff spec",
		"`__restart-updater <spec-path>`",
		"before flag parsing",
		"`LoadSpec`",
		"`DefaultUpdaterDeps`",
		"injected signal, liveness, port-free, dial",
		"probes up to 10s for its listen address to accept connections with a TCP dial",
		"probes for the UI address to accept connections with a TCP dial",
		"`SIGTERM`, then `SIGKILL` after 3s",
		"`Setsid: true`",
		"bin/harness-ui",
		"`ui/handler.ts`",
		"`cache-control: no-store`",
		"`githubrepo.RedactText`",
		"`INFO restart requested`",
		"`INFO restart accepted`",
		"`WARN restart refused`",
		"`INFO server restarting`",
		"`ui_pid`, `ui_port`, `ui_addr`",
		"never log the handoff spec path, server argv or environment",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestUIUXDocumentsSystemRestart(t *testing.T) {
	const rel = "docs/ui-ux.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Restart and rebuild harness**",
		"immediately after **Show board** and before quick open",
		"**Restart and rebuild harness**",
		"**Stop the harness, pull, rebuild and start it again? Running cards and board sessions will be interrupted.**",
		"danger button **Restart and rebuild**",
		"cannot be dismissed by Escape or an outside click",
		"**Restarting harness…**",
		"**Waiting for the harness to stop.**",
		"**Pulling, rebuilding and starting the harness.**",
		"suppresses reconnect notices",
		"requires the outage before a healthy reply",
		"**Harness did not come back**",
		"**Check the restart log, then reload.**",
		"manual **Reload** button",
		"cache-control: no-store",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestRunnerProtocolPinsSkills(t *testing.T) {
	assertContains(t, "docs/runner/protocol.yaml",
		"version: 0.5.0",
		"skills:",
		"deployed_skills:",
		"Optional explicit skill paths passed as --skill verbatim (relative paths resolve",
		"deployed and workspace discovery; absent or empty keeps discovery. --no-skills is",
		"Optional absolute deployed skill directory paths from $SYSTEM_HOME/skills.",
		"Passed as --skill entries before workspace discovery.",
		"shadowed by a workspace skill (workspace wins the clash)",
		"skills replaces both. --no-skills is always passed.",
	)
	assertContains(t, "docs/runner/README.md",
		"One-shot `run` carries `prompt`, optional `model`, `cwd`, optional `skills` and optional `deployed_skills`.",
		"--no-skills",
		"when `skills` is present and non-empty the runner passes exactly one",
		"--skill <entry>",
		"passes deployed `deployed_skills` entries first",
		"except `harness-session`",
		"Protocol `0.5.0`",
	)
	technical := strings.Join(strings.Fields(read(t, "docs/technical-design.md")), " ")
	for _, needle := range []string{
		"`docs/runner/protocol.yaml` (version `0.5.0`)",
		"sync `run` (`prompt`, `model?`, `cwd`, `skills?`, `deployed_skills?`; explicit skills are passed as `--skill` verbatim and replace both deployed and workspace discovery; otherwise deployed skills are passed first, then workspace `.pi/skills/<name>` in name order except `harness-session`, and deployed names shadowed by workspace skills are skipped)",
	} {
		if !strings.Contains(technical, needle) {
			t.Errorf("docs/technical-design.md: missing %q", needle)
		}
	}
}

func TestUIUXSetupWizard(t *testing.T) {
	const rel = "docs/ui-ux.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Project setup wizard.**",
		"palette-only hand-off",
		"no header, page or empty-state setup button",
		"`#dlg-setup` sits after `#dlg-add-project`",
		"`#setup-title`",
		"`#setup-error` carrying `role=\"alert\"`",
		"`#setup-actions` in a `<menu>`",
		"`needs`, `prompts`, `inspecting`, `review` and `applied`",
		"defaults to board `build` and integration `branch`",
		"optional command overrides for `test`, `build`, `lint` and `format`",
		"**Inspect and propose**",
		"500ms timer",
		"**Try again**",
		"**Edit prompts** cancels the old session best-effort through `cancelSetup`",
		"`prefsFromProposal`",
		"`commandsHTML`",
		"`proposalFilesHTML`",
		"escaped read-only `<pre>` previews",
		"**Apply setup branch**",
		"**Check merge**",
		"**The setup branch is not on main yet. Merge the pull request, then check again.**",
		"`safeCompareURL` accepts the canonical",
		"`https://github.com/<owner>/<repo>/compare/main...harness-setup-<id>?expand=1`",
		"`target=\"_blank\" rel=\"noopener noreferrer\"`",
		"no-blue link style",
		"`Starting...`, `Applying...`, `Checking...`, `Cancelling...`",
		"Escape, double submits and repeated clicks are ignored while a request is pending",
		"**Cancel**, **Close**, Escape and the native dialog `cancel`",
		"never delete or modify a remote branch",
		"leaves the pushed branch on GitHub",
		"late poll, start, apply or finish responses for a closed, reopened or superseded dialog are ignored",
		"`#setup-board`",
		"focus returns to it or `#board-select` on close",
		"`replaceProjectBoards`",
		"`boardPopoverHTML`",
		"`registeredChoice`",
		"`mayLeave()`",
		"**No success notice is shown.**",
		"Styles use existing tokens only",
		"`#setup-board` on entering `prompts`",
		"with `main: true`, a missing or invalid harness closes `#dlg-add-project` and hands off to the project setup wizard",
		"`main: false` stays inline in `#dlg-add-project`",
		"**Project setup wizard shipped.**",
		"`ui/src/setupwizard.js`",
		"no DOM, fetch, timers, clock or storage",
		"`ui/src/api.js` owns `startSetup`, `setupSession`, `cancelSetup`, `applySetup` and `finishSetup`",
		"The command palette lists **Add project from GitHub**",
		"**Add project shipped.**",
		"**Preparing the setup workspace...**",
		"**Analysing the repository...**",
		"**Validating the setup proposal...**",
		"**Working on the setup proposal...**",
		"`Elapsed <duration>`",
		"**Waiting for the first activity...**",
		"**Last activity just now.**",
		"**Last activity <duration> ago.**",
		"**No new activity for <duration>.**",
		"`quiet` class on `.setup-status`",
		"aria-label=\"Setup activity\"",
		"`setupBodyHTML(state, Date.now())`",
		"`setupPhaseText`",
		"`setupElapsedText`",
		"`setupActivityStatus`",
		"`setupActivityHTML`",
		"pinned to the bottom when it was within 1px",
		"**Last activity**",
		"`.setup-status.quiet`",
		"`.setup-last-activity`",
		"with no DOM, fetch, timers, clock or storage",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestOnboardingSetupBranchDocs(t *testing.T) {
	technical := strings.Join(strings.Fields(read(t, "docs/technical-design.md")), " ")
	for _, needle := range []string{
		"**Setup publishing and registration**",
		"without widening `gitclient.Git`",
		"narrow `PublishGit` interface",
		"`git fetch --prune origin`",
		"`git check-ref-format --branch <branch>`",
		"`git checkout -b <branch> origin/main`",
		"`git add -- <paths...>`",
		"`git commit -q -m <message> -- <paths...>`",
		"`git rev-parse HEAD`",
		"`git push -u origin refs/heads/<branch>:refs/heads/<branch>`",
		"no `--force`, `--force-with-lease`, `--delete`, `--mirror` or forge API",
		"`git rev-parse --verify --quiet <ref>^{commit}`",
		"`git worktree add --detach -- <dest> <ref>`",
		"`git worktree remove --force -- <dest>`",
		"`harness-setup-<session-id>`",
		"`chore: add ai-harness project setup`",
		"`${canonical}/compare/main...harness-setup-<session-id>?expand=1`",
		"`main_changed`",
		"`invalid_proposal`",
		"`not_merged`",
		"`invalid_harness_config`",
		"`SetupApplyResult{branch, commit, compare_url}`",
		"`operationId: applySetup`",
		"`operationId: finishSetup`",
		"`POST /projects/setup/{id}/apply`",
		"`POST /projects/setup/{id}/finish`",
		"`409 invalid_state`",
		"`404 unknown_setup`",
		"`422 not_a_harness_project`",
		"`502 git_failed`",
		"`503 store_unavailable`",
		"`INFO onboarding applied` (`project`, `session`, `branch`, `commit`)",
		"`INFO onboarding registered` (`project`, `session`, `boards` count)",
		"`WARN onboarding apply failed`",
		"`WARN onboarding finish failed`",
		"`WARN onboarding not merged`",
		"every loaded board valid and every loaded template valid (no template is required)",
		"`WARN onboarding register failed`",
		"`WARN onboarding cleanup failed`",
		"`githubrepo.RedactText`",
		"never deleting or modifying a remote branch",
		"accepts squash and rebase merges",
		"`Registry.Register(ctx, url)`",
		"never logs request bodies",
		"**Project setup wizard**",
		"`safeCompareURL`",
		"`replaceProjectBoards`",
		"`boardPopoverHTML`",
		"`registeredChoice`",
		"`mayLeave()`",
		"blocks missing `main` inline; a repository with `main: true` and missing or invalid harness closes `#dlg-add-project` and hands off to `#dlg-setup`",
		"`TransientSpec.Activity`",
		"`tool_execution_start`",
		"`tool <name>: <argument>`",
		"up to 20 oldest-first `Activity` entries",
		"clipped to at most 160 runes",
		"`preparing` (`Starting setup`, `Cloning repository`)",
		"`proposing` (`Setup agent started` before `RunTransient`)",
		"`validating` (`Validating setup proposal` after the agent succeeds)",
		"`Setup proposal ready`",
		"`Setup failed`",
		"never logged or persisted",
		"plus `phase` (`preparing`, `proposing` or `validating`) only while `running`",
		"`activity` (always an array, `[]` when empty",
		"`setupPhaseText`",
		"`setupElapsedText`",
		"`setupActivityStatus`",
		"`setupActivityHTML`",
		"`setupBodyHTML(state, nowMs)`",
		"`Waiting for the first activity...`",
		"`No new activity for <duration>.`",
		"`quiet` at 30s",
		"preserve `.setup-activity` scroll offset",
		"`.setup-status.quiet`",
		"retaining the activity tail",
	} {
		if !strings.Contains(technical, needle) {
			t.Errorf("docs/technical-design.md: missing %q", needle)
		}
	}

	conceptual := strings.Join(strings.Fields(read(t, "docs/conceptual-design.md")), " ")
	for _, needle := range []string{
		"Project onboarding uses the same config.",
		"disposable setup workspace and harness-owned onboarding skill",
		"reviewed `.ai-harness/` changes to a unique setup branch without force",
		"never writes `main`, auto-merges or opens a pull request",
		"operator merges on GitHub",
		"re-checks latest `main` and registers the project only when that tree loads as a valid harness project through the existing registry",
		"repositories without `main` remain out of scope",
		"`harness-setup-<session-id>`",
		"`chore: add ai-harness project setup`",
		"squash and rebase merges are accepted without an ancestry test",
		"never writes `main`, auto-merges, opens a pull request through a forge API or deletes a remote branch",
		"setup wizard instead of registering",
		"stays inline with the missing-`main` message",
		"`POST /projects/setup`",
		"visible evidence of life",
		"phase (`preparing`, `proposing` or `validating`)",
		"liveness line with last-activity age",
		"turns quiet after 30 seconds",
		"safe tool-call starts",
		"on failure the tail is retained",
		"activity is never logged or persisted",
	} {
		if !strings.Contains(conceptual, needle) {
			t.Errorf("docs/conceptual-design.md: missing %q", needle)
		}
	}

	architecture := strings.Join(strings.Fields(read(t, "docs/architecture.md")), " ")
	for _, needle := range []string{
		"### Project onboarding setup",
		"Publication is a separate, operator-approved step",
		"`harness-setup-<session-id>`",
		"never merges the setup branch, never writes `main`, never force-pushes, never deletes a remote branch and never calls a forge API",
		"squash and rebase merges are accepted without an ancestry test",
		"reuses `Registry.Register`",
		"narrow `PublishGit` interface",
		"`Git` interface used by the registry and report fakes is not widened",
		"pull-only `repos/<project>/` mirror and card `land` are unchanged",
		"retained activity tail",
		"bounded in-memory activity list of at most 20",
		"`tool <name>: <argument>` start lines",
		"never logged or persisted",
		"polls the session every 500ms and shows the phase, elapsed time, liveness cue and recent activity",
		"preserving focus and the activity well's scroll position",
	} {
		if !strings.Contains(architecture, needle) {
			t.Errorf("docs/architecture.md: missing %q", needle)
		}
	}

	readme := strings.Join(strings.Fields(read(t, "docs/api/README.md")), " ")
	for _, needle := range []string{
		"**`POST /projects/setup/{id}/apply`**",
		"**`POST /projects/setup/{id}/finish`**",
		"`SetupApplyResult{branch, commit, compare_url}`",
		"`applied` with `branch`, `commit` and `compare_url`",
		"`main_changed`",
		"`invalid_proposal`",
		"`not_merged`",
		"`invalid_harness_config`",
		"never deletes or modifies a remote branch",
		"always includes UTC `started_at`",
		"`last_activity_at` and `activity` as a bounded oldest-first array",
		"`[]` when none, at most 20 entries",
		"RFC3339 UTC `at` and `text` clipped to 160 runes",
		"`preparing`, `proposing`, `validating`",
		"only while `running`",
		"terminal states omit `phase`",
		"never assistant prose, tool results, retries, raw events, logs or persisted state",
	} {
		if !strings.Contains(readme, needle) {
			t.Errorf("docs/api/README.md: missing %q", needle)
		}
	}

	adr := strings.Join(strings.Fields(read(t, "docs/adr/0011-project-onboarding-setup-branch.md")), " ")
	for _, needle := range []string{
		"**Status:** accepted",
		"disposable setup workspace",
		"harness-owned skill",
		"operator reviews",
		"explicitly approves",
		"reviewed `.ai-harness/` changes",
		"unique setup branch named `harness-setup-<session-id>`",
		"without force",
		"never merges the setup branch, never writes `main`, never force-pushes, never deletes a remote branch and never opens a pull request through the GitHub API",
		"squash and rebase merges",
		"existing `Registry.Register`",
		"Commit and fast-forward `main` directly",
		"Merge through the GitHub API",
		"Use commit ancestry as the merge test",
		"Auto-register from `POST /projects` when setup is needed",
		"fixed shared setup branch name",
		"Delete the pushed branch on cancel",
		"header or empty-state setup button",
		"Put wizard state, polling and markup in `ui/src/main.js`",
	} {
		if !strings.Contains(adr, needle) {
			t.Errorf("docs/adr/0011-project-onboarding-setup-branch.md: missing %q", needle)
		}
	}

	const mapRel = "docs/codebase-map.md"
	for _, needle := range []string{
		"`ui/src/setupwizard.js`",
		"`FetchOrigin`, `CheckoutNewBranch`, `CommitPaths`, `PushBranch`, `RefCommit`, `AddWorktree`, `RemoveWorktree`",
		"`Skill`, `New` (`Manager`), `Start`, `Get`, `Cancel`, `Shutdown`, `Apply`, `Finish`",
		"`PublishGit`",
		"`Registrar`",
		"`Register: reg`",
		"`POST /projects/setup/{id}/apply`, `POST /projects/setup/{id}/finish`",
		"`registeredChoice`",
		"`startSetup`, `setupSession`, `cancelSetup`, `applySetup`, `finishSetup`",
		"`docs/adr/0011-project-onboarding-setup-branch.md`",
		"`ActivityEntry`, `PhasePreparing`, `PhaseProposing`, `PhaseValidating`",
		"`TransientSpec.Activity`",
		"`tool_execution_start`",
		"safe transient activity",
		"`setupPhaseText`, `setupElapsedText`, `setupActivityStatus`, `setupActivityHTML`",
		"`toAPISetupSession` emits UTC",
		"preserving the focused control id and `.setup-activity` scroll position",
	} {
		assertContains(t, mapRel, needle)
	}
}

func TestOnboardingOpenAPISchemas(t *testing.T) {
	assertContains(t, "docs/api/openapi.yaml",
		"/projects/setup:",
		"operationId: startSetup",
		"/projects/setup/{id}:",
		"operationId: getSetup",
		"operationId: cancelSetup",
		"SetupStartRequest:",
		"SetupPreferences:",
		"SetupCommands:",
		"SetupSession:",
		"SetupActivityEntry:",
		"SetupPhase:",
		"SetupProposal:",
		"SetupFile:",
		"SetupCommand:",
		"required: [url]",
		"required: [board, integration, commands, files, notes]",
		"enum: [branch, main]",
		"enum: [running, ready, failed]",
		"enum: [preparing, proposing, validating]",
		"enum: [test, build, lint, format]",
		"maxItems: 20",
		"x-go-type-skip-optional-pointer: false",
		"invalid_request",
		"invalid_url",
		"already_registered",
		"no_main",
		"setup_in_progress",
		"git_failed",
		"store_unavailable",
		"unknown_setup",
		"internal",
	)
	openapi := strings.Join(strings.Fields(read(t, "docs/api/openapi.yaml")), " ")
	for _, needle := range []string{
		"one cardless onboarding agent run in a disposable setup workspace under `workspaces/<owner>/<repo>/setup/<session-id>/` with the embedded harness onboarding skill outside the clone",
		"repositories without `main` (probed read-only without cloning) and concurrent setup runs for the same project",
		"The server never commits, pushes, registers a project or writes the store for a setup session.",
		"The request body is limited to 64 KiB and unknown fields are rejected.",
		"Request bodies, prompt content, proposed file content, secret candidates and raw credentials are never logged.",
		"the validated proposal with full sorted `.ai-harness/` files and commands with static evidence",
		"`failed` carries only a fixed safe reason code in `error` and no proposal. Sessions vanish on restart.",
		"Cancels the setup run, waits for it to stop, removes its disposable setup and log directories, forgets the session, and returns 204.",
		"bounded oldest-first `activity` list (at most 20 entries of at most 160 runes each)",
		"running-only `phase` (`preparing`, `proposing` or `validating`)",
		"assistant prose, tool results, retries and raw events are never included",
		"activity is never logged or persisted",
		"terminal states omit `phase` and retain the bounded activity tail on failure",
		"`activity` (always an array, `[]` when empty, at most 20 oldest-first entries",
	} {
		if !strings.Contains(openapi, needle) {
			t.Errorf("docs/api/openapi.yaml: missing %q", needle)
		}
	}
	readme := strings.Join(strings.Fields(read(t, "docs/api/README.md")), " ")
	for _, needle := range []string{
		"**`POST /projects/setup`**",
		"**`GET /projects/setup/{id}`**",
		"**`DELETE /projects/setup/{id}`**",
		"`SetupStartRequest{url, preferences?}`",
		"`SetupPreferences{board?, integration?, commands?}`",
		"`SetupCommands{test?, build?, lint?, format?}`",
		"limited to 64 KiB and strict-decoded with unknown fields rejected",
		"202 `SetupSession` in `running` state with no proposal",
		"400 `invalid_request` or `invalid_url`",
		"409 `already_registered`, `no_main` or `setup_in_progress`",
		"502 `git_failed` with URL credentials removed",
		"503 `store_unavailable`",
		"500 `internal`",
		"never commits, pushes, registers or writes the store and never logs request bodies",
		"sorted full `.ai-harness/` files and commands with static evidence",
		"fixed safe reason code in `error`",
		"404 `unknown_setup`",
		"removing its disposable setup and log directories and returning 204 with no body",
		"always includes UTC `started_at`",
		"`last_activity_at` and `activity` as a bounded oldest-first array",
		"terminal states omit `phase`",
		"never assistant prose, tool results, retries, raw events, logs or persisted state",
	} {
		if !strings.Contains(readme, needle) {
			t.Errorf("docs/api/README.md: missing %q", needle)
		}
	}
}

func TestOnboardingDocsPinSafetyAndIsolation(t *testing.T) {
	skill := strings.Join(strings.Fields(read(t, "internal/onboarding/skill/SKILL.md")), " ")
	for _, needle := range []string{
		"Static inspection only. Do **not** execute repository scripts, task runners, package installs, builds, tests, formatters, linters or GitHub workflows.",
		"Never copy secret values, tokens, passwords, API keys or environment dumps from workflow files, configuration or anywhere else into generated files, manifest notes or logs.",
		"Never commit, push, create branches, register a project or write outside the temporary setup workspace.",
		"The proposal is reviewed by the operator before anything is committed, pushed or registered.",
		"`repo/.harness/setup-proposal.json`",
	} {
		if !strings.Contains(skill, needle) {
			t.Errorf("internal/onboarding/skill/SKILL.md: missing %q", needle)
		}
	}

	conceptual := strings.Join(strings.Fields(read(t, "docs/conceptual-design.md")), " ")
	for _, needle := range []string{
		"For a repository that is not ready to register, the harness can propose a setup through `POST /projects/setup`",
		"temporary inspection workspace with a harness-owned skill and returns a reviewed proposal of `.ai-harness/` files and commands",
		"Setup never writes the store, commits, pushes or registers anything, and never executes repository code or copies secrets.",
		"Setup workspaces and in-progress proposals are discarded on failure, cancel, shutdown or the next setup, and a server restart discards in-progress proposals.",
		"visible evidence of life",
		"bounded recent-activity list of phase notes and safe tool-call starts",
		"activity is never logged or persisted",
	} {
		if !strings.Contains(conceptual, needle) {
			t.Errorf("docs/conceptual-design.md: missing %q", needle)
		}
	}

	architecture := strings.Join(strings.Fields(read(t, "docs/architecture.md")), " ")
	for _, needle := range []string{
		"### Project onboarding setup",
		"one active cardless onboarding run per project in a disposable setup workspace at `workspaces/<project>/setup/<session-id>/`",
		"with a `main` clone in `repo/` and the embedded harness-owned skill outside the clone at `skill/harness-onboarding/SKILL.md`",
		"explicit skill path so target `.pi/skills` are never loaded",
		"A setup never uses `repos/<project>/`, card or session workspaces, never freshens, commits, pushes, registers or writes the store, and a server restart discards the in-memory setup sessions.",
		"removed on failure, cancel, shutdown or a new setup for the same project",
		"the workspace is not a sandbox",
		"validation never executes proposed scripts",
		"bounded to 10 minutes",
		"project inspect, project setup",
		"Disposable onboarding setup clone with the embedded harness-owned skill outside `repo/`. Never freshened, landed or used as a card or session workspace",
		"bounded in-memory activity list of at most 20",
		"never logged or persisted",
		"wizard polls the session every 500ms",
	} {
		if !strings.Contains(architecture, needle) {
			t.Errorf("docs/architecture.md: missing %q", needle)
		}
	}

	technical := strings.Join(strings.Fields(read(t, "docs/technical-design.md")), " ")
	for _, needle := range []string{
		"**Onboarding setup proposals**",
		"embedded from `internal/onboarding/skill/SKILL.md` with `//go:embed` and exposed as `Skill()`",
		"disposable setup workspace at `workspaces/<owner>/<repo>/setup/<session-id>/`, with the target `main` clone in `repo/` and the embedded skill outside the clone at `skill/harness-onboarding/SKILL.md`",
		"never uses `repos/<project>/`, card or session workspaces, never freshens, commits, pushes, registers or writes the store",
		"strict-decoded at most 64 KiB with unknown fields and trailing JSON rejected",
		"400 invalid_request",
		"400 invalid_url",
		"409 already_registered",
		"`RemoteHasMain` probes `git ls-remote --exit-code --heads -- <remote> refs/heads/main` before cloning (exit 2 with empty output is `409 no_main`)",
		"409 setup_in_progress",
		"502 git_failed",
		"503 store_unavailable",
		"500 internal",
		"runs `Hub.RunTransient` (`TransientSpec`) with the 10m budget",
		"the exact `Skills` list containing only the absolute skill directory",
		"transient runs touch no card row, seat status, card log or transcript",
		"`INFO onboarding agent started` (`project`, `run_id`, `model`)",
		"`INFO onboarding agent finished` (`project`, `run_id`, `outcome`)",
		"manifest at `repo/.harness/setup-proposal.json` is strict JSON at most 64 KiB with no extra fields or trailing value",
		"fixed safe reasons only",
		"clone_failed",
		"agent_failed",
		"manifest_invalid",
		"outside_allowlist",
		"invalid_file",
		"conflict_undeclared",
		"invalid_config",
		"bash_syntax",
		"secret_detected",
		"running `bash -n` on every proposed `.sh` file without executing it",
		"narrow workflow secret candidates in memory without ever logging or returning them",
		"the setup workspace is not a sandbox",
		"prompt and skill forbid repository code execution and copying secrets",
		"run is bounded to 10 minutes",
		"`INFO onboarding started` (`project`, `session`, `model`)",
		"`INFO onboarding proposal ready` (`project`, `session`, `board`, `files`)",
		"`INFO onboarding failed` (`project`, `session`, `reason`)",
		"`INFO onboarding cancelled` (`project`, `session`)",
		"`WARN onboarding rejected` (`project`, `session`, `reason`)",
		"request bodies, prompts, proposed file content, secret candidates and raw credentials are never logged",
		"`TransientSpec.Activity`",
		"lines in the renderer's existing `tool <name>: <argument>` format",
		"up to 20 oldest-first `Activity` entries",
		"at most 160 runes",
		"never logged or persisted",
		"phase sequence is `preparing`",
		"retaining the activity tail",
	} {
		if !strings.Contains(technical, needle) {
			t.Errorf("docs/technical-design.md: missing %q", needle)
		}
	}
}

func TestOnboardingCodebaseMapRows(t *testing.T) {
	const rel = "docs/codebase-map.md"
	for _, needle := range []string{
		"| `internal/onboarding` |",
		"internal/onboarding/skill/SKILL.md",
		"`Skill`, `New` (`Manager`), `Start`, `Get`, `Cancel`, `Shutdown`",
		"only one active setup per project",
		"never commits, pushes, registers, writes the store, freshens, uses `repos/<project>/` or card/session workspaces",
		"clears stale setup/log directories on a new start, on failure, cancel or shutdown",
		"`bash -n` without execution",
		"workflow secret candidates without logging them",
		"failure reasons are fixed safe codes",
		"`RemoteHasMain`",
		"ls-remote --exit-code --heads -- <remote> refs/heads/main",
		"treats exit 2 with empty output as no main",
		"Runs card agents, cardless transient onboarding agents and project sessions",
		"`RunTransient` (`TransientSpec`)",
		"transient runs touch no card status, card log, transcript or workspace",
		"transient runs log `onboarding agent started` / `finished`",
		"passes payload `skills` verbatim when non-empty",
		"except `harness-session`",
		"`POST /projects/setup`, `GET /projects/setup/{id}`, `DELETE /projects/setup/{id}`",
		"`Onboarder`, `SetOnboarder`",
		"`decodeStrictSetup`",
		"map `Onboarder` failures with redacted detail",
		"return `503 store_unavailable` when the onboarder is nil",
		"never log request bodies",
		"`newOnboarding` seam",
		"`PublishGit`",
		"`Registrar`",
		"`Register: reg`",
		"registers `SetOnboarder`",
		"calls `Shutdown()` before closing the runner hub on every exit",
		"`ActivityEntry`, `PhasePreparing`, `PhaseProposing`, `PhaseValidating`",
		"`TransientSpec.Activity`",
		"`tool_execution_start`",
		"safe transient activity",
		"`setupPhaseText`, `setupElapsedText`, `setupActivityStatus`, `setupActivityHTML`",
		"`toAPISetupSession` emits UTC",
		"preserving the focused control id and `.setup-activity` scroll position",
	} {
		assertContains(t, rel, needle)
	}
}

func TestUIUXTemplateViewTabs(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	for _, needle := range []string{
		"content sub-tabs derived from the card's `template_views`:",
		"one tab per declared view labelled from `view.label`, each rendering only the `##` body sections that view names, in view order, through the existing markdown/Mermaid path with escaped labels and headings, followed by the fixed Edit",
		"renders one `Card` tab with every `##` body section in card order",
		"`#d-deps` stays outside every pane and visible on every tab; a stale saved sub-tab that is not in the card's current tabs resolves to the first current tab",
		"template-view content tabs followed by the fixed Edit / Log / Raw tabs; a card without usable `template_views` gets one `Card` tab with every body section",
		"5. **View tabs (default: first view).**",
		"falls back to one `Card` tab with every `##` body section in card order when the field is missing, empty or malformed",
		"a stale saved sub-tab resolves through `cardTab(card, wanted)` to the first current tab",
		"6. **Fixed tabs.**",
		"`#card-tabs` and `#card-views` are the dynamic tab hosts",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertAbsent(t, "docs/ui-ux.md",
		"Plan (default tab)",
		"Plan / Body / Edit / Log / Raw",
		"planHTML",
		"PLAN_HEADINGS",
	)
	assertContains(t, "docs/technical-design.md",
		"`sections`, `cardViews`, `cardTabs`, `cardTab`, `cardTabsHTML`, `cardViewsHTML`)",
		"template-view card sub-tabs (declared view tabs followed by fixed Edit/Log/Raw, `Card` fallback, stale tab resolved to the first tab, `#d-deps` above the dynamic `#card-tabs`/`#card-views` hosts)",
	)
	assertAbsent(t, "docs/technical-design.md",
		"`planHTML`",
		"five card sub-tabs",
	)
	assertContains(t, "docs/codebase-map.md",
		"`cardViews`, `cardTabs`, `cardTab`, `cardTabsHTML`, `cardViewsHTML`",
		"`template_views` drives view tabs (`view-0`, `view-1`, …) followed by fixed Edit/Log/Raw",
		"one `Card` fallback tab over every body section",
		"`#d-deps` sits above the strip",
		"a stale tab resolves to the first current tab",
	)
	assertAbsent(t, "docs/codebase-map.md", "`planHTML`")
}

func TestUIUXDrawerDiagramsRenderOnTabShow(t *testing.T) {
	uiux := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	for _, needle := range []string{
		"The drawer renders each view pane's Mermaid when its pane is shown",
		"Mermaid renders only after its view pane is shown",
		"hidden panes keep their `pre.mermaid` source unparsed until the user switches to that tab, then the pane's diagrams render once",
	} {
		if !strings.Contains(uiux, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertAbsent(t, "docs/ui-ux.md", "Mermaid renders from `#card-views`")

	codebase := strings.Join(strings.Fields(read(t, "docs/codebase-map.md")), " ")
	for _, needle := range []string{
		"skips nodes with `data-processed` or a `hidden` ancestor",
		"claims accepted nodes synchronously so overlapping renders parse once",
		"Mermaid renders only once a view pane is shown",
		"drawer Mermaid rendering is triggered by `switchTab` after its view pane is shown",
	} {
		if !strings.Contains(codebase, needle) {
			t.Errorf("docs/codebase-map.md: missing %q", needle)
		}
	}
	assertAbsent(t, "docs/codebase-map.md", "Mermaid renders from `#card-views`")
}

func TestTemplatesDocumentDeclaredViews(t *testing.T) {
	readme := read(t, ".ai-harness/README.md")
	for _, row := range []struct {
		path  string
		views []string
	}{
		{"templates/story.md", []string{"Brief", "Plan", "Review"}},
		{"templates/idea.md", []string{"Shape", "Refine"}},
	} {
		var line string
		for _, l := range strings.Split(readme, "\n") {
			if strings.Contains(l, row.path) {
				line = l
				break
			}
		}
		if line == "" {
			t.Fatalf(".ai-harness/README.md: missing template row for %s", row.path)
		}
		for _, view := range row.views {
			if !strings.Contains(line, view) {
				t.Errorf(".ai-harness/README.md: %s row missing %q", row.path, view)
			}
		}
	}
	assertAbsent(t, "docs/ui-ux.md",
		"Plan / Body / Edit / Log / Raw",
		"Plan (default: Task graph",
	)
}

func TestTemplateViewsDocumented(t *testing.T) {
	assertContains(t, "docs/conceptual-design.md",
		"ordered `views` of `{id, label, sections}`",
		"ids and labels are non-empty and ids are unique",
		"each view lists at least one declared section",
		"every declared section appears in exactly one view",
		"A template with no `views` is valid and",
		"Card responses carry `template_views` resolved from the template, or `[]` when",
		"an invalid view still fails `CheckLand` just like",
	)
	assertContains(t, "docs/technical-design.md",
		"`fields`, `sections`, `views`; unknown keys are errors",
		"`Loaded.Views()` returns nil for an invalid or unknown template or one with no views",
		"deep copy for a valid template",
		"Every card response carries `template_views`, always an array",
		"resolved in `cards.Service.decorate`",
	)
	assertContains(t, "docs/codebase-map.md",
		"`Template.Views`, `Loaded.Views`",
		"`decorate` resolves `Card.TemplateViews`",
		"`toCard` emits `template_views` as an always-present array",
	)
	assertContains(t, "docs/api/openapi.yaml",
		"    TemplateView:",
		"required: [id, project, board, template, title, priority, created_by, created_at, fields, facts, body, file, position, awaiting, failed, attempts, running, revision, notes, waiting_on, waiting_reason, waiting_to_start, template_views, parent, children]",
		`$ref: "#/components/schemas/TemplateView"`,
	)
	assertContains(t, "api/api.gen.go",
		"type TemplateView struct",
		"TemplateViews []TemplateView `json:\"template_views\"`",
	)
}

func TestLandConfigWaitDocumented(t *testing.T) {
	assertContains(t, "docs/conceptual-design.md",
		"Before a land is dispatched,",
		"parked in `done` of its land column",
		"`INFO card waiting` with `reason: \"config_unloadable\"`",
		"skipped while parked so other cards keep moving",
		"it is re-checked when the card leaves and",
		"later re-enters `done`, not on later passes while it stays parked.",
		"After the operator rebuilds and restarts",
		"the first pass dispatches the land normally.",
		"As a backstop, before moving `main`, `land` loads",
		"the reason names the file, the error, and that the server must be",
		"parking a land whose branch head's",
	)
	assertAbsent(t, "docs/conceptual-design.md",
		"re-checked every pass",
		"re-checking each pass",
	)
	assertContains(t, "docs/architecture.md",
		"Before dispatching a land,",
		"parked in `done` of its land",
		"`INFO card waiting` with `reason: \"config_unloadable\"`",
		"while other cards keep moving.",
		"The parked card is skipped on later passes and re-checked only when it leaves and",
		"re-enters `done` or when a fresh server loop starts",
		"after the operator rebuilds and restarts the",
		"dispatches the land normally.",
		"As a backstop, before",
		"naming the file, the error, and that the server must be rebuilt",
		"never failed by the post-land reload.",
	)
	assertAbsent(t, "docs/architecture.md", "re-checking it on later passes")
	assertContains(t, "docs/technical-design.md",
		"`config_unloadable` on `land refused` or `card waiting`",
		"Before dispatching a land publish, `project` calls `LandConfigWait(ctx, card)`",
		"`true` parks the card id in the loop-goroutine-owned `parked` map",
		"an error fails the pass.",
		"prunes `parked` ids that are no longer a `done` card",
		"filters parked cards out of the flow passed to `nextMove`",
		"so a parked card is skipped on later passes and re-checked only when it leaves and re-enters `done` or when a fresh `Loop` starts",
		"a fresh `Loop` after a server restart has an empty `parked` map",
		"first pass re-checks and dispatches the land normally once the rebuilt server loads the config",
		"Before a land is dispatched, `cards.Service.LandConfigWait` runs `Executor.CheckLandConfig(ctx, dir, branch)`",
		"the coordinator parks the card in `done` of its land column",
		"logging `INFO card waiting` (`card`, `column`, `step`, `reason: \"config_unloadable\"`, `err`) once per parked entry",
		"the parked card is skipped on later passes and re-checked only when it leaves and re-enters `done` or when a fresh server loop starts",
		"after the operator rebuilds and restarts the server with the new code from that branch, the first pass dispatches the land normally",
		"a freshen or other non-config error falls through to normal dispatch",
		"The land-time refusal below remains the backstop.",
		"Before any git step moves `main`, `land` loads the branch head's `.ai-harness/`",
	)
	assertAbsent(t, "docs/technical-design.md", "re-checking it on later passes")
	assertContains(t, "docs/codebase-map.md",
		"`CheckLandConfig`, `ErrLandConfig`",
		"`SetLandConfig`/`LandConfigWait` over the `LandConfig` seam",
		"`landWorkspaceDir`",
		"`SetLandWait`, `landWaitCandidate`",
		"loop-goroutine-owned `parked` map",
	)
}

func TestADR0012DocumentsStructuralCardFamily(t *testing.T) {
	const rel = "docs/adr/0012-structural-card-family.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Status:** accepted",
		"`cards.parent_id` is the relation.",
		"nullable self-referencing `parent_id` foreign key",
		"Children are derived by query over `parent_id`; there is no `facts.emitted` key",
		"`delivering` is a declared ideation column.",
		"`card` gate `children-closed` that waits until every child of the idea is `closed`",
		"the three reserved holding columns (`draft`, `closed`, `stranded`) stay exactly as they are",
		"No close-on-emit.",
		"read-only `harness card show --json` while still forbidding mutating commands",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel, "**Status:** proposed")
	assertContains(t, "docs/README.md",
		"| [0012](adr/0012-structural-card-family.md) | Structural card family and the `delivering` column |",
	)
}

func TestConceptualDescribesDeliveringAndParentFamily(t *testing.T) {
	const rel = "docs/conceptual-design.md"
	raw := read(t, rel)
	text := strings.Join(strings.Fields(raw), " ")
	for _, needle := range []string{
		"capture ─► shape ─► refine ─► delivering ─► closed",
		"emits cards with parent_id",
		"does not close on emit",
		"declared `delivering` column until its `children-closed` gate sees every child `closed`",
		"the structural family is stored as a nullable `cards.parent_id` self-reference",
		"a card's children are derived by query",
		"`delivering` (a normal declared column after `refine`, unlimited WIP and keep publish, with a `children-closed` `card` gate that waits until every child is `closed`)",
		"one store write creates the children together with `cards.parent_id` naming the emitting card; the parent stays in its column and is not closed on emit",
		"Board agents may use the read-only `harness card show --json` to follow the Parent pointer",
	} {
		if !strings.Contains(text, needle) && !strings.Contains(raw, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel,
		"facts.emitted",
		"moves the parent to `closed`",
		"A card that emits moves to `closed`",
		"There is no card hierarchy",
	)
}

func TestArchitectureOwnsCardFamily(t *testing.T) {
	const rel = "docs/architecture.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"| Parent-child family (`cards.parent_id` nullable self-reference, children derived by query) | Server | `store/harness.db`, owned by the store |",
		"**The parent-child relation is store state.**",
		"The store owns it as the nullable `cards.parent_id` self-reference",
		"a card's children are derived by query over that column rather than from `facts.emitted`",
		"never closes the parent on emit",
		"an idea closes only through the `delivering` column's `children-closed` gate once every child is `closed`",
		"UI follows the relation by card id, switching board before opening a linked card tab",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestTechnicalDesignDocumentsCardFamilyAndReadOnlyShow(t *testing.T) {
	const rel = "docs/technical-design.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"`parent_id` (a nullable self-referencing foreign key to `cards.id` with `ON DELETE SET NULL`, indexed as `cards_parent`)",
		"a card's children are derived by query over `cards.parent_id`, there is no `facts.emitted` or stored child-id list",
		"ordinary content edits cannot change the parent",
		"`PUT /cards/{ref}/parent` sets or clears the parent",
		"`parent_id` (a nullable self-referencing foreign key to `cards.id` with `ON DELETE SET NULL`, indexed as `cards_parent`)",
		"a `parent` key in content is discarded with a note",
		"it does not bump `revision`, writes no `card_events` row and does not wake the coordinator",
		"`parent_not_found`, 404",
		"`parent_cycle`, 409",
		"A `delivering` idea waits at its `children-closed` `card` gate until every card whose `cards.parent_id` names it is `closed`",
		"the coordinator closes the idea only through that gate and never closes a parent on emit",
		"**Parent** (for any card with a parent, in every agent column: one read-only line naming the parent card's title, id, board and position, either `column` or `column/sub-column`, and ending with `harness card show <id> --json`; no parent body or Solution)",
		"mutating `harness` CLI commands are forbidden, while read-only `harness card show <card> [--json]` is allowed to follow the Parent pointer or a dependency",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestUIUXDocumentsCardFamily(t *testing.T) {
	const rel = "docs/ui-ux.md"
	raw := read(t, rel)
	text := strings.Join(strings.Fields(raw), " ")
	for _, needle := range []string{
		"clickable parent chip under the meta line when the card has a parent",
		"derived child chips, each showing `title · short id · position`",
		"**Family** block sits at the top when the card has a parent or children",
		"switches `#board-select` and the board stream to the linked card's owning board first",
		"then opens or focuses that card's tab by card id",
		"closed card's family chip opens its card tab",
		"A closed card that has a parent or children carries a quiet family chip (`parent` or `N children`) beside its title",
	} {
		if !strings.Contains(text, needle) && !strings.Contains(raw, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestUIUXFamilyLinksShipped(t *testing.T) {
	const rel = "docs/ui-ux.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Structural card family links shipped.**",
		"`ui/src/family.js` holds the pure family vocabulary (`familyWhere`, `familyLabel`, `familyTarget`)",
		"prefix the board only when it differs from the current board",
		"`familyTarget` returns `{id, board, switch}` or null",
		"`ui/src/html.js` exports `familyChipHTML` and `familyFaceHTML`",
		"parent chip then the child chips in API order on board and Closed faces",
		"emitting no family markup when a card has neither relative",
		"`ui/src/drawer.js` exports `familyBlockHTML`",
		"`#d-family` above `#d-deps` renders the labelled Parent and Children rows",
		"`openFamilyLink`, which opens same-board relatives directly",
		"runs `mayLeave()`, awaits `selectBoard`, verifies `state.boardEpoch === epoch + 1`",
		"`ui/public/style.css` keeps family chips on existing tokens",
		"the unsaved-edit guard and a superseded switch",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestAPIReadmeMatchesParentContract(t *testing.T) {
	const rel = "docs/api/README.md"
	assertContains(t, rel,
		"`PUT /cards/{ref}/parent`",
		"`CardParentRequest`",
		"optional top-level `parent`",
		"`CardSummary`: `id`, `title`, `board`, `column`, nullable `sub_column` and `position`",
		"required nullable `parent` and required `children`",
		"discarded with a note",
		"`parent_not_found`",
		"`parent_other_project`",
		"`parent_cycle`",
	)
	assertAbsent(t, rel, "facts.emitted", "parent_protected")
}

func TestTechnicalDesignDocumentsParentRelation(t *testing.T) {
	const rel = "docs/technical-design.md"
	assertContains(t, rel,
		"Down from 11 is refused while any `cards.parent_id` is non-null (`goose down from 11 would discard parent links: clear them, then retry`)",
		"`parent` is now a reserved card header key",
		"changes to `board`, `template`, `created_by`, `created_at`, `parent` and `facts` are discarded with a note",
		"A `parent` key is reserved and never a template field",
		"`cards` (migrations 2, 3 and 11)",
		"`parent_id` (a nullable self-referencing foreign key to `cards.id` with `ON DELETE SET NULL`, indexed as `cards_parent`)",
		"required nullable `parent` and required `children` summaries (`CardSummary`",
		"`SetParent` resolves and validates an optional parent under the mutex",
		"logs `INFO card parent set`",
		"card created, submitted, edited, parent set, answered",
	)
	assertAbsent(t, rel, "parent_protected", "tries to set, change or clear the parent is refused")
}

func TestConceptualDesignDropsFactsEmitted(t *testing.T) {
	const rel = "docs/conceptual-design.md"
	raw := read(t, rel)
	text := strings.Join(strings.Fields(raw), " ")
	for _, needle := range []string{
		"the structural family is stored as a nullable `cards.parent_id` self-reference",
		"children are derived by query, never written as a fact list",
		"`PUT /cards/{ref}/parent`",
		"a supplied content `parent` is discarded with a note",
	} {
		if !strings.Contains(text, needle) && !strings.Contains(raw, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel,
		"facts.emitted",
		"parent_protected",
		"moves the parent to `closed`",
		"A card that emits moves to `closed`",
		"There is no card hierarchy",
	)
}

func TestOpenAPIContainsParentContract(t *testing.T) {
	const rel = "docs/api/openapi.yaml"
	assertContains(t, rel,
		"/cards/{ref}/parent:",
		"operationId: setCardParent",
		"    CardSummary:",
		"    CardParentRequest:",
		"required: [id, title, board, column, sub_column, position]",
		`      description: "`+"`invalid_request`"+` (malformed body)"`,
		`      description: "`+"`card_not_found`"+` or `+"`parent_not_found`"+`"`,
		`      description: "`+"`ambiguous_card`"+`, `+"`ambiguous_parent`"+`, `+"`parent_other_project`"+`, `+"`parent_self`"+` or `+"`parent_cycle`"+`"`,
		"discarded with a note",
		`        parent:
          nullable: true
          x-go-type-skip-optional-pointer: false
          allOf:
            - $ref: "#/components/schemas/CardSummary"
          description: The parent card that emitted this card; null when it has none
        last_run:
          $ref: "#/components/schemas/CardRefRun"`,
		`        parent:
          nullable: true
          x-go-type-skip-optional-pointer: false
          allOf:
            - $ref: "#/components/schemas/CardSummary"
          description: The parent card that emitted this card; null when it has none
        children:
          type: array
          items:
            $ref: "#/components/schemas/CardSummary"
          description: Children derived by query over `+"`cards.parent_id`"+`; always an array, empty when it has none`,
		`        parent:
          type: string
          description: Optional parent card id or unique prefix to link on creation`,
	)
	assertAbsent(t, rel, "`parent_protected`", "Protected; a content edit that tries to change the parent is refused")
	assertContains(t, "api/api.gen.go",
		"type CardSummary struct",
		"Parent   *CardSummary",
		"Children []CardSummary",
		"SetCardParent",
	)
}

func TestBoardFreezeDocs(t *testing.T) {
	contains := func(rel string, needles ...string) {
		t.Helper()
		raw := read(t, rel)
		flat := strings.Join(strings.Fields(raw), " ")
		for _, needle := range needles {
			if !strings.Contains(flat, needle) && !strings.Contains(raw, needle) {
				t.Errorf("%s: missing %q", rel, needle)
			}
		}
	}
	contains("docs/conceptual-design.md",
		"**Board freeze**",
		"A board's freeze state is server-owned store state, never board YAML.",
		"seeds the boards already served at first rollout active, records later first-seen boards as frozen",
		"`GET /boards` and the board stream carry required `frozen`",
		"`POST /boards/freeze` and `POST /boards/resume` set one board or every served board and report each board's `in_flight` agent-run count",
		"On a frozen board the coordinator withholds `Start` into a column that needs an agent slot and withholds agent `Dispatch` at a card's current step",
		"`restart` is refused on a frozen board with `board frozen — resume the board first` before any card, fact or event write",
	)
	contains("docs/architecture.md",
		"| Board freeze state (`board_state` per project and board, seeded-active marker) | Server | `store/harness.db`, owned by the store | Server board-state resource on freeze/resume; never in board YAML or client state |",
		"**Board freeze state is store state.**",
		"The store owns one `frozen` flag per served board (`board_state` keyed by project and board) and a one-time seeded marker; board YAML never carries it.",
		"`GET /boards` and `/ws/board` serve required `frozen` (missing state defaults frozen)",
		"`POST /boards/freeze` / `POST /boards/resume` set flags through the server's board-state resource and log `INFO board frozen` / `board resumed` without card content or credentials.",
		"board freeze / resume",
	)
	contains("docs/technical-design.md",
		"Down from 12 is refused while any frozen board exists (`goose down from 12 would discard frozen boards: resume every frozen board, then retry`)",
		"| **Board freeze state** |",
		"`board_state (project_id TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE, board TEXT NOT NULL, frozen INTEGER NOT NULL CHECK (frozen IN (0, 1)), PRIMARY KEY (project_id, board))`",
		"`board_state_seeded (id INTEGER PRIMARY KEY CHECK (id = 1))`",
		"`internal/boardstate` is a deep module over the store",
		"`Seed(ctx, keys)` runs at the end of `Registry.Start` after `setOrder` has loaded every served project",
		"`Sync(ctx, projectID, boardIDs)` is called by the registry under its lock from `cacheBoards` on register, refresh and pull",
		"A `Sync` failure logs `WARN board state sync failed`",
		"`Set(ctx, keys, frozen)` upserts each key in one `Store.Mutate`",
		"counts each board's in-flight agent runs in the same transaction with `SELECT COUNT(*) FROM cards WHERE project_id = ? AND board = ? AND run_id IS NOT NULL`",
		"writes no `cards`, `runs` or `card_events` rows, and calls a configured `SetNotifier(func(projectID string))` once per affected project only after the `Store.Mutate` transaction commits",
		"Each served board in `GET /boards` and `/ws/board` also carries required `frozen`: the stored flag when a `board_state` row exists, else the safe frozen default `true`; a store read failure is `503 store_unavailable`.",
		"`POST /boards/freeze` (`operationId: freezeBoards`) and `POST /boards/resume` (`operationId: resumeBoards`)",
		"`BoardFreezeRequest{project?, board?}` must give both fields to target one served board or neither to target every currently served board",
		"BoardFreezeResponse{boards: []BoardFreezeState}",
		"log INFO `board frozen` or `board resumed` with `project`, `board`, `all`, `in_flight`",
		"The card service reads `Frozen` inside the active `Store.Mutate` transaction for `Start` into an agent-slot column, agent `Dispatch` and `Restart`",
		"The coordinator reads `Frozen` per board and withholds only agent starts and agent dispatches",
		"Board snapshots carry required `frozen`; freeze/resume changes wake the stream because `Store.Mutate` advances `seq`, without a card event, while the post-commit notifier wakes the coordinator.",
	)
	contains("docs/api/README.md",
		"each board carries required `frozen` (server-owned freeze state, not board YAML, default `true` when no state is stored)",
		"**`POST /boards/freeze`** and **`POST /boards/resume`**",
		"`BoardFreezeRequest{project?, board?}`",
		"`BoardFreezeResponse{boards}`",
		"`BoardFreezeState`",
		"`/ws/board`",
		"a frozen board withholds new agent starts and agent dispatches, never stops in-flight runs or blocks manual actions, and refuses `restart` with 409 `board_frozen`",
	)
	contains("docs/codebase-map.md",
		"| `internal/boardstate` |",
		"`internal/boardstate`",
		"`BoardLifecycle`",
		"`SetBoardLifecycle`",
		"`BoardFreezer`",
		"`SetBoardFreezer`",
		"migration 12 adds `board_state` and `board_state_seeded` and its down step refuses while any frozen board exists",
	)
	contains("docs/api/openapi.yaml",
		"/boards/freeze:",
		"operationId: freezeBoards",
		"/boards/resume:",
		"operationId: resumeBoards",
		"BoardFreezeRequest:",
		"BoardFreezeResponse:",
		"BoardFreezeState:",
		"required: [project, board, frozen, in_flight]",
		"required: [id, priority, state, errors, entry, columns, draft, closed, stranded, frozen]",
	)
	contains("api/api.gen.go",
		"type BoardFreezeRequest struct",
		"type BoardFreezeResponse struct",
		"type BoardFreezeState struct",
		"FreezeBoardsWithResponse",
		"ResumeBoardsWithResponse",
		"Frozen bool `json:\"frozen\"`",
	)
}

func TestCLIBoardFreezeDocs(t *testing.T) {
	contains := func(rel string, needles ...string) {
		t.Helper()
		raw := read(t, rel)
		flat := strings.Join(strings.Fields(raw), " ")
		for _, needle := range needles {
			if !strings.Contains(flat, needle) && !strings.Contains(raw, needle) {
				t.Errorf("%s: missing %q", rel, needle)
			}
		}
	}
	contains("cmd/harness/main.go",
		"board freeze <board>|--all [--project p]      freeze one served board or every served board",
		"board resume <board>|--all [--project p]      resume one served board or every served board",
		"Usage: harness board freeze <board> [--project owner/repo] [--addr host:port]",
		"       harness board freeze --all [--addr host:port]",
		"       harness board resume <board> [--project owner/repo] [--addr host:port]",
		"       harness board resume --all [--addr host:port]",
	)
	contains("docs/conceptual-design.md",
		"harness board freeze <board> [--project owner/repo]  # freeze one served board",
		"harness board freeze --all                         # freeze every currently served board",
		"harness board resume <board> [--project owner/repo]  # resume one served board",
		"harness board resume --all                         # resume every currently served board",
		"`board freeze|resume` are commands that set one served board's server-owned freeze state or, with `--all`, every currently served board",
		"a bare board id is resolved through the served snapshot and refused as unknown or ambiguous",
		"`status` marks frozen boards with ` (frozen)` and `--json` passes through each board's `frozen` field",
	)
	contains("docs/technical-design.md",
		"CLI: `harness board freeze|resume <board> [--project owner/repo]` and `harness board freeze|resume --all` call those endpoints",
		"a bare board id is resolved through `GET /boards`, refusing zero matches as `unknown_board` and multiple matches as `ambiguous_board` with the `--project owner/repo` hint without issuing a POST",
		"the confirmation prints one line per returned board with its in-flight agent count (`no served boards` when empty)",
		"`harness status` appends ` (frozen)` to frozen boards and `--json` passes through each board's `frozen` field",
	)
}

func TestConceptualDescribesBoardFreeze(t *testing.T) {
	const rel = "docs/conceptual-design.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"Freeze is per board: another board of the same project keeps admitting agent work.",
		"On a frozen board the coordinator withholds `Start` into a column that needs an agent slot and withholds agent `Dispatch` at a card's current step",
		"while command, land, human, check, finish, publish, pull and strand moves stay selectable in the same pass",
		"Existing runs are not stopped: `Complete` accepts their result and the card's checks, finish, publishes, pulls and manual actions keep working.",
		"`restart` is refused on a frozen board with `board frozen — resume the board first` before any card, fact or event write",
		"The card service re-reads freeze state inside the write transaction",
		"the coordinator treats that raced refusal as a quiet board-turn end and retries after resume or any wake",
		"A successful freeze or resume wakes the coordinator after commit without writing card events, runs or report/cycle-time rows; a failed mutation does not wake it.",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel, "agents do not pick up frozen-board work only once the next card enforces it")
}

func TestArchitectureDocumentsBoardFreeze(t *testing.T) {
	const rel = "docs/architecture.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Board freeze is enforced at the server boundary.**",
		"The card service reads freeze state inside its active `Store.Mutate` transaction before admitting an agent column (`Start`) or dispatching an agent step (`Dispatch`) and before `Restart`",
		"returning `ErrFrozen` (`board frozen — resume the board first`), which HTTP maps to 409 `board_frozen`",
		"the coordinator reads the same per-board flag to withhold only agent moves, treats a raced `ErrFrozen` as a quiet board-turn end",
		"a post-commit freeze/resume notifier calls `Wake` so resume starts promptly",
		"Existing runs are not stopped, command and manual actions keep working, and freeze/resume writes no card events or report rows.",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel, "agents do not pick up frozen-board work only once the next card enforces it")
}

func TestTechnicalDesignDocumentsBoardFreeze(t *testing.T) {
	const rel = "docs/technical-design.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"`Frozen(ctx, q store.Queryer, projectID, boardID)` reads the `board_state` row through the caller's `*sql.Tx` or `*sql.DB`, returning the safe frozen default `true` when no row exists",
		"calls a configured `SetNotifier(func(projectID string))` once per affected project only after the `Store.Mutate` transaction commits; a failed mutation does not notify and a nil notifier is a no-op",
		"The card service reads `Frozen` inside the active `Store.Mutate` transaction for `Start` into an agent-slot column, agent `Dispatch` and `Restart`",
		"`ErrFrozen` (`board frozen — resume the board first`) is returned before any card, slot, workspace, run or event write",
		"HTTP maps `ErrFrozen` to 409 `board_frozen`",
		"`nextBoardMove` reads the board's freeze state through `Cards.Frozen(ctx, projectID, boardID)` and passes `frozen` to `nextMove`",
		"while frozen, a ready card's `Start` is withheld only when `col.NeedsSlot()` and a `doing` card's `Dispatch` is withheld only for an agent step",
		"A service `ErrFrozen` from a raced freeze is treated like the other raced refusal breaks: it ends that board's turn with no `coordinator pass failed` log and is not fatal",
		"while a `Frozen` lookup error still fails the pass; a later pass after resume or any wake retries selection",
		"A successful freeze or resume mutation calls the board-state notifier after commit, wired to `Wake(projectID)` in `cmd/server`, so resume starts promptly without card events, runs or report/cycle-time rows; failed mutations do not wake.",
		"frozen `Start` (only when `col.NeedsSlot()`) and agent `Dispatch` (only when `st.Kind == board.Agent`) are refused with wrapped `ErrFrozen` before any slot, workspace, run or event write",
		"`Restart` is refused board-wide before updating, requeueing or writing restart events",
		"existing validation precedence stays ahead of the frozen refusal",
		"`Complete`, `Check`, `Finish`, `Publish`, `Pull`, `Answer`, `Move`, `Strand`, create/edit/submit/delete, diagnostics and command or land `Dispatch` make no freeze check.",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel, "the coordinator and card service do not enforce it")
}

func TestOpenAPIDocumentsBoardFrozen(t *testing.T) {
	const rel = "docs/api/openapi.yaml"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"A frozen board withholds new agent starts and agent dispatches while in-flight runs finish normally and command, land, human and card moves continue",
		"manual actions are not blocked and `restart` on that board is refused with 409 `board_frozen`",
		"A successful freeze wakes the coordinator after commit without creating card events or report rows.",
		"a successful resume wakes the coordinator after commit so withheld agent work starts promptly without creating card events or report rows",
		"A frozen board refuses restart with 409 `board_frozen` (`board frozen — resume the board first`) before changing any card, fact or event state, because restart can re-enter an agent action.",
		"`ambiguous_card`, `not_failed`, `wrong_position` (the column is gone; use `move`) or `board_frozen` (`board frozen — resume the board first`) — only a failed card can be restarted, and not while its board is frozen",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestCodebaseMapNamesBoardFreezeOwners(t *testing.T) {
	const rel = "docs/codebase-map.md"
	text := read(t, rel)
	for _, needle := range []string{
		"`svc.SetFreezeState(boardState)`",
		"`boardState.SetNotifier(loop.Wake)`",
		"`(*Service).Frozen`",
		"`(*Service).SetNotifier`",
		"reads through the active `*sql.Tx` or `*sql.DB` and defaults a missing row to frozen `true`",
		"`SetNotifier` runs once per affected project only after the `Store.Mutate` commit and failed mutations never notify",
		"freeze/resume touches no cards, runs or `card_events` and wakes the coordinator through the notifier",
		"`SetFreezeState`/`Frozen` over the `FreezeState` seam",
		"`Start` refuses a frozen agent-slot column, `Dispatch` refuses frozen agent steps and `Restart` refuses any frozen board with wrapped `ErrFrozen` before writes inside the active `Store.Mutate` transaction",
		"`Complete` and non-agent verbs stay unchanged and validation precedence stays ahead of the refusal",
		"`nextBoardMove` reads `Cards.Frozen` per board and `nextMove` withholds only agent-column `Start` and agent `Dispatch` while frozen",
		"a raced `ErrFrozen` ends that board's turn quietly and lookup errors fail the pass",
		"`ErrFrozen` to 409 `board_frozen`",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
}

func TestReworkQueuesIntoFullTargetDocs(t *testing.T) {
	conceptual := strings.Join(strings.Fields(read(t, "docs/conceptual-design.md")), " ")
	technical := strings.Join(strings.Fields(read(t, "docs/technical-design.md")), " ")
	docs := map[string]string{
		"docs/conceptual-design.md": conceptual,
		"docs/technical-design.md":  technical,
	}
	queued := "queues in the target's `ready` even when the target is at or over its `wip`, so the target total may temporarily exceed `wip`"
	for name, text := range docs {
		if !strings.Contains(text, queued) {
			t.Errorf("%s: missing queued rework wording %q", name, queued)
		}
		if !strings.Contains(text, "entry stays refused while total is at or over `wip`") {
			t.Errorf("%s: missing ordinary WIP entry refusal wording", name)
		}
	}
	if !strings.Contains(conceptual, "only reaching `rework.limit` marks the card `failed` in place") {
		t.Errorf("docs/conceptual-design.md: missing bound-only failure wording")
	}
	if !strings.Contains(technical, "Only reaching `rework.limit` fails the card in place") {
		t.Errorf("docs/technical-design.md: missing bound-only failure wording")
	}
	old := []string{
		"or when the target is full",
		"if the target is full",
		"a rework target was full",
		"WARN rework " + "refused",
		"the target has room under its WIP",
		"while a full " + "target fails the card in place",
	}
	for name, text := range docs {
		for _, needle := range old {
			if strings.Contains(text, needle) {
				t.Errorf("%s: still contains old rework wording %q", name, needle)
			}
		}
	}
}

func TestDesignDocsRefuseMissingTitle(t *testing.T) {
	assertContains(t, "docs/technical-design.md",
		"The body is guidance only and is not used as a default card body: `card new` takes the body from the supplied content.",
		"a card must keep a non-empty `title` after trimming whitespace",
		"`missing_title`, 422",
	)
	assertContains(t, "docs/conceptual-design.md",
		"Two things are refused. The first is frontmatter that is not valid YAML, apart from one recovery.",
		"The second is a missing `title`: a card must have a non-empty `title` after trimming whitespace,",
		"a titleless card already in the store is repaired only by an edit that adds a non-empty `title:`",
		"`missing_title`, 422",
		"never a default body for a new card.",
		"Only addressing errors, an existing id, a missing `title`, and frontmatter that is not valid YAML",
	)
	assertContains(t, "docs/api/openapi.yaml",
		"`missing_title`",
		"and the body is taken from the supplied content, not the template's skeleton",
	)
	assertContains(t, "ui/public/index.html",
		"markdown with frontmatter, including a <code>title:</code> line",
	)
	for _, rel := range []string{"docs/technical-design.md", "docs/conceptual-design.md"} {
		assertAbsent(t, rel,
			"Card content is never rejected",
			"a card created without content",
			"Nothing else about content is refused",
		)
		text := strings.Join(strings.Fields(read(t, rel)), " ")
		if strings.Contains(text, "with no content, the body starts as the template's body") {
			t.Errorf("%s: still contains old template-body wording", rel)
		}
	}
	assertAbsent(t, "ui/public/index.html", "empty uses the template")
}

func TestADR0013RecordsDocsEntry(t *testing.T) {
	const rel = "docs/adr/0013-documentation-entry-paths-and-shipped-skills.md"
	text := strings.Join(strings.Fields(read(t, rel)), " ")
	for _, needle := range []string{
		"**Status:** accepted",
		"Root `README.md` is an entry map",
		"`docs/agents.md` covers the human operator, the session agent and the board agent",
		"`docs/board-reference.md` documents the configurable board format from `internal/board`",
		"Board runs pass `--approve` and `--no-skills` with deployed `--skill $SYSTEM_HOME/skills/<name>` entries ahead of workspace `--skill .pi/skills/<name>` entries, denying `harness-session` to board agents",
		"workspace copies win name clashes with deployed skills",
		"Projects configure their own boards; the schema is not hard-coded",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	assertAbsent(t, rel, "**Status:** proposed", "TBD")
	assertContains(t, "docs/README.md",
		"| **[Agent entry guide](agents.md)** |",
		"| **[Board reference](board-reference.md)** |",
		"| [0013](adr/0013-documentation-entry-paths-and-shipped-skills.md) | Documentation entry paths and shipped skills |",
	)
}

func TestAgentsGuideListsEntryPathsAndShippedSkills(t *testing.T) {
	const rel = "docs/agents.md"
	raw := read(t, rel)
	text := strings.Join(strings.Fields(raw), " ")
	for _, needle := range []string{
		"## Human operator",
		"## Session agent",
		"## Board agent",
		"## Runner invocation and skill loading",
		"## Prompt ownership",
		"## Shipped skills",
		"`--approve` trusts the workspace's `.pi/skills/` and `AGENTS.md`",
		"`--no-skills` suppresses Pi's auto-discovered global skill locations",
		"passes deployed skill directories from `$SYSTEM_HOME/skills` first with `--skill <path>` in payload order",
		"then each directory under the workspace's `.pi/skills` explicitly with `--skill .pi/skills/<name>` in name order, except `harness-session`, which is denied to board runs",
		"An explicit skill list passed on the wire replaces both deployed and workspace discovery",
		"column prompts carry their own rules and do not tell an agent to read a skill file as a startup step",
		"Session agents discover `harness-session` and every other workspace skill",
		"Boards, templates, prompts and gates are project configuration, not hard-coded harness behaviour",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	for _, link := range []string{
		"(board-reference.md)",
		"(conceptual-design.md)",
		"(architecture.md)",
		"(technical-design.md)",
		"(README.md)",
		"(../.ai-harness/README.md)",
		"(../.ai-harness/prompts/)",
		"(../.ai-harness/gates/)",
		"(../.ai-harness/boards/)",
		"(runner/README.md)",
		"(codebase-map.md)",
		"(../README.md)",
	} {
		if !strings.Contains(raw, link) {
			t.Errorf("%s: missing link %q", rel, link)
		}
	}
	assertAbsent(t, rel, "TBD")

	want := append([]string(nil), skills.Names()...)
	repoOnly, err := filepath.Glob(filepath.Join("..", "..", ".pi", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob repo-only skills: %v", err)
	}
	if len(repoOnly) != 4 {
		t.Fatalf("found %d .pi/skills/*/SKILL.md, want 4", len(repoOnly))
	}
	for _, path := range repoOnly {
		want = append(want, filepath.Base(filepath.Dir(path)))
	}
	sort.Strings(want)

	start := strings.Index(raw, "## Shipped skills")
	if start < 0 {
		t.Fatal("docs/agents.md: missing Shipped skills section")
	}
	section := raw[start:]
	if end := strings.Index(section[len("## Shipped skills"):], "\n## "); end >= 0 {
		section = section[:len("## Shipped skills")+end]
	}
	var got []string
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cell := strings.TrimSpace(strings.Split(line, "|")[1])
		got = append(got, strings.Trim(cell, "`"))
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("docs/agents.md shipped skills = %v, want shipped and repo-only %v", got, want)
	}
}

func TestReadmeRoutesEveryEntryPath(t *testing.T) {
	const rel = "README.md"
	raw := read(t, rel)
	for _, needle := range []string{
		"./scripts/build.sh",
		"./scripts/start.sh",
		"`bin/harness`",
		"`bin/harness-server`",
		"`bin/harness-runner`",
		"`bin/harness-ui`",
		"`HARNESS_ADDR` defaults to `127.0.0.1:8741`",
		"`PORT` defaults to `8742`",
		"Boards are configurable",
		"the harness hard-codes no board",
		"`.ai-harness/`",
		"`.pi/skills/`",
		"`docs/`",
	} {
		if !strings.Contains(raw, needle) {
			t.Errorf("%s: missing %q", rel, needle)
		}
	}
	for _, link := range []string{
		"(docs/agents.md)",
		"(docs/board-reference.md)",
		"(docs/README.md)",
		"(docs/adr/0013-documentation-entry-paths-and-shipped-skills.md)",
		"(.ai-harness/README.md)",
		"(docs/codebase-map.md)",
	} {
		if !strings.Contains(raw, link) {
			t.Errorf("%s: missing link %q", rel, link)
		}
	}
	assertAbsent(t, rel, "harness server", "TBD")
}

func TestGuidesLinkEntryDocsAndSkills(t *testing.T) {
	guides := map[string][]string{
		"AGENTS.md": {
			"(README.md)",
			"(docs/agents.md)",
			"(docs/board-reference.md)",
			"(docs/README.md)",
			"(docs/adr/0013-documentation-entry-paths-and-shipped-skills.md)",
			"(.pi/skills/)",
			"(docs/codebase-map.md)",
			"(.ai-harness/README.md)",
		},
		".ai-harness/README.md": {
			"(../README.md)",
			"(../docs/agents.md)",
			"(../docs/board-reference.md)",
			"(../docs/README.md)",
			"(../docs/adr/0013-documentation-entry-paths-and-shipped-skills.md)",
			"(../.pi/skills/)",
		},
		"docs/codebase-map.md": {
			"(../README.md)",
			"(agents.md)",
			"(board-reference.md)",
			"(README.md)",
			"(adr/0013-documentation-entry-paths-and-shipped-skills.md)",
			"(../.pi/skills/)",
			"(../.ai-harness/README.md)",
		},
	}
	for rel, links := range guides {
		raw := read(t, rel)
		for _, link := range links {
			if !strings.Contains(raw, link) {
				t.Errorf("%s: missing entry link %q", rel, link)
			}
		}
		text := strings.Join(strings.Fields(raw), " ")
		for _, needle := range []string{
			"configurable",
			"shipped",
		} {
			if !strings.Contains(strings.ToLower(text), needle) {
				t.Errorf("%s: missing guide content %q", rel, needle)
			}
		}
		assertAbsent(t, rel, "TBD", "harness server")
	}
	mapText := strings.Join(strings.Fields(read(t, "docs/codebase-map.md")), " ")
	for _, needle := range []string{
		"Column prompts under `.ai-harness/prompts` are self-contained",
		"Board agents receive deployed `$SYSTEM_HOME/skills` directories ahead of one `--skill .pi/skills/<name>` per workspace skill directory, both except `harness-session`, with workspace copies winning name clashes",
		"session agents discover `harness-session` and every other workspace skill",
		"Keep the inventory and loading rules in `docs/agents.md` in step when adding or removing a skill",
	} {
		if !strings.Contains(mapText, needle) {
			t.Errorf("docs/codebase-map.md: missing prompt/skill recipe %q", needle)
		}
	}
}

func TestUIUXOverviewSurface(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/ui-ux.md")), " ")
	for _, needle := range []string{
		"The header wordmark is a two-state **Board ⇄ Overview** toggle.",
		"It reflects the current surface and clicking it switches surfaces; it keeps the board picker and freeze cues available in both states, and the always-visible compact live glyph shows the needs-you card count, boards working and a warning mark for estate health.",
		"Overview has its own URL route that carries the origin `project` and `board`, so it is deep-linkable",
		"**Back** or **Esc** returns to the origin board with its scroll and zoom restored.",
		"Opened with no origin, Back/Esc falls back to the default board.",
		"Drill-through from any board, attention item or search result opens that destination, and **Back** returns to Overview.",
		"Board strips open their board, and attention lines switch project/board and open the card tab in the panel.",
		"read-only links and column buttons only in v1",
		"**attention rail** across every served project",
		"**health strip** (`model_backoff`, `pull_failed` and `invalid_config` from the server; a client-synthesised `stream_disconnected` item while the stream is down)",
		"compact **status line**: the **health strip**",
		"or a quiet `All healthy` item when none apply",
		"seat capacity (`used` of `agents`, plus served project count)",
		"one inline per-project throughput headline (`closed_today`, including zero)",
		"every served board renders as a board strip under the owner → project → board hierarchy",
		"there is no `silent (N)`/`frozen:` quiet fold and no board name is hidden.",
		"five server-classified states — `working`, `needs_you`, `stalled`, `silent` and `frozen` — with `frozen` winning every other state.",
		"Frozen boards are deliberately parked and excluded from busy/silent judgement, and `stalled` is distinct from `silent`: a board with a card in `doing` and no recent run looks alive but is not.",
		"`moved_seconds` 600 / 10m, `stalled_seconds` 900 / 15m, `silent_seconds` 3600 / 1h",
		"the browser never hard-codes them.",
		"Silent and frozen strips set `data-inactive=\"true\"` and render grey with faint/muted tokens, while active boards keep an ink title",
		"the server activity word is always printed as text so state is never colour-only",
		"`stalled` keeps its ochre activity word.",
		"Each board strip shows every declared column in declared order in one wrapping flex row with no horizontal scroll.",
		"Each column cell shows the shared `displayName(col.id)` label",
		"one count computed from the server column's `ready + doing + done + published` (`occ / wip` for limited columns, plain `occ` for unlimited columns)",
		"with zero counts faint and the server `col.full` cue retained as an ochre-soft well with a rust fraction.",
		"Column state comes only from the server `col.state` — `blocked`, `human`, `waiting`, `ok` or `idle` — with missing or unknown states presented as `idle`; the browser never derives state from cards or verbs.",
		"`blocked` `x` bold rust, `human` `hand` bold tide, `waiting` `circle` bold ochre, `ok` `circle-dot` bold pine, `idle` muted normal weight with no icon",
		"A column with at least one in-flow card is a focusable button carrying `aria-haspopup=\"dialog\"`, `aria-expanded` and an accessible label naming the display name, count, state word and card count; an empty column is a non-interactive span and opens no popover.",
		"Cards are not rendered on the strips.",
		"Hovering, focusing or tapping a column button opens one fixed column popover (`#overview-col-pop`, `role=\"dialog\"`) listing that column's in-flow cards in snapshot order as compact link rows with verb chip, title, per-verb detail and age",
		"the popover stays open while the pointer or focus is in the cell or the popover, and closes on leaving both, focusout, Escape (returning focus to the column button), outside click, route change and stream repaint.",
		"Only one column popover is open at a time.",
		"Popover rows drill through to the card on click or Enter with Back returning to the overview, and they never open a stacked hover peek.",
		"Below the board strips, when any board has in-flow cards, a **Cards in progress** panel renders as a distinct card-surface section",
		"no heading row and no total count — only `aria-label=\"Cards in progress\"` on the section for assistive technology",
		"cards group owner → project → board with the owner in normal case (as served) styled like the strip owner heading only when non-empty",
		"each row orders the verb/state chip, the card's column display name from `displayName(card.column)` (`build` → `Build`, `menard-lang` → `Menard Lang`) as a neutral metadata chip, the title link taking all remaining horizontal space and ellipsizing only when exhausted, and a right-aligned nowrap tail grouping the optional per-verb detail (which ellipsizes before the timing) and the age so the age stays fully visible at the far right; a card with no column omits the column chip",
		"Persistent **Cards in progress** rows drill through to the card on click or Enter with Back returning to the overview.",
		"A persistent row whose snapshot verb is `running` shows the same rich `#seat-detail` agent-slot popover as a held board seat on hover or focus",
		"loading then ready with title, short id, project/board and position, live seat Pi status or `—` when unmatched, Step, Run, and card stage history, card-fetch failure `Details unavailable` keeping the row title, and report failure keeping card details with the history note",
		"using only the existing card and report fetch/cache and never passing the summary as a known card; it is placed under the row with `aria-describedby=\"seat-detail\"`, closes on leave, focusout, switching rows, outside click, column popover, Escape (before leaving the overview), route change, Back and stream repaint, and an agents repaint re-anchors and refreshes it.",
		"Non-running persistent rows and the attention rail keep the compact snapshot hover peek; a running row never opens both, column popover rows never open a stacked peek, and the rich detail and compact peek are mutually exclusive.",
		"exactly one server-derived verb: `running`, `waiting_on_dependency`, `waiting_for_seat`, `awaiting_human`, `failed` or `delivering`.",
		"the verb (`failed ×N` for failures, `awaiting_human` for humans)",
		"the human step only for awaiting-human items",
		"the overview never mixes verbs or recomputes classification in the browser.",
		"The attention rail keeps its **hover peek** built only from the snapshot's summary",
		"never fetches a card, body, run summary or log path and opens no subscription.",
		"command palette searches the whole estate — every project, board and card",
		"the single **`/ws/overview?since=<seq>`** stream, which sends only full snapshots when they change; there is no per-board or per-card subscription and no diff protocol.",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	assertAbsent(t, "docs/ui-ux.md",
		"one compact occupancy row per active board",
		"Silent boards fold into a quiet",
		"thin empty row",
		"Summary rows carry no cards",
		"occupancy tokens in declared column order",
		"frozen boards fold into a quiet",
	)
}
func TestOverviewWireDocs(t *testing.T) {
	openapi := read(t, "docs/api/openapi.yaml")
	for _, needle := range []string{
		"  /overview:",
		"      operationId: getOverview",
		"      tags: [overview]",
		"  - name: overview",
		"      required: [seq, thresholds, projects, attention, seats, health]",
		"    OverviewThresholds:",
		"      required: [moved_seconds, stalled_seconds, silent_seconds]",
		"    OverviewProject:",
		"      required: [id, name, url, throughput, boards]",
		"    OverviewBoard:",
		"      required: [id, name, project, frozen, empty, activity, last_activity_at, oldest_in_flow, columns, cards, seams]",
		"    OverviewColumn:",
		"      required: [id, name, state, wip, full, ready, doing, done, published]",
		"          enum: [blocked, human, waiting, ok, idle]",
		"    OverviewCard:",
		"      required: [id, title, kind, column, sub_column, step, verb, attempts, failed, waiting_on, waiting_reason, children_open, since, age_seconds, last_run]",
		"      enum: [working, needs_you, stalled, silent, frozen]",
		"      enum: [running, waiting_on_dependency, waiting_for_seat, awaiting_human, failed, delivering]",
		"      enum: [model_backoff, pull_failed, invalid_config, stream_disconnected]",
		"        \"403\":",
		"        \"503\":",
		"        default:",
		"      response:",
	} {
		if needle == "      response:" {
			continue
		}
		if !strings.Contains(openapi, needle) {
			t.Errorf("docs/api/openapi.yaml: missing %q", needle)
		}
	}
	for _, needle := range []string{"600", "900", "3600", "`store_unavailable`"} {
		if !strings.Contains(openapi, needle) {
			t.Errorf("docs/api/openapi.yaml: missing %q", needle)
		}
	}

	generated := read(t, "api/api.gen.go")
	assertContains(t, "api/api.gen.go",
		"func (c *Client) GetOverview(ctx context.Context",
		"type OverviewSnapshot struct",
		"type OverviewThresholds struct",
		"type OverviewBoardActivity string",
		"type OverviewColumnState string",
		"type OverviewCardVerb string",
		"type OverviewHealthItemKind string",
	)
	for _, v := range []string{"OverviewBoardActivityWorking", "OverviewColumnStateBlocked", "OverviewColumnStateOk", "OverviewCardVerbWaitingOnDependency", "OverviewHealthItemKindStreamDisconnected"} {
		if !strings.Contains(generated, v) {
			t.Errorf("api/api.gen.go: missing generated type value %q", v)
		}
	}

	assertContains(t, "docs/api/README.md",
		"**`GET /overview`**",
		"**`/ws/overview?since=`**",
		"one estate-wide stream",
		"never a diff or per-board/per-card message",
		"no `board_gone` because the snapshot is estate-wide",
		"each column carries required `state`",
		"(`blocked | human | waiting | ok | idle`; precedence `blocked > human > waiting > ok > idle`;",
		"`waiting_for_seat` counts as `waiting` only for a `doing` card in a workable column",
	)

	assertContains(t, "docs/api/asyncapi.yaml",
		"  overviewStream:",
		"    address: /overview",
		"  receiveOverview:",
		"      $ref: \"#/components/messages/overview\"",
		"      required: [type, ts, seq, data]",
		"          const: overview",
		"Same shape as OverviewSnapshot in openapi.yaml",
		"400 `invalid_request`",
		"503",
		"`store_unavailable`",
		"There is no `board_gone`",
		"never a diff",
		"poll",
	)
}

func TestTechnicalOverviewAggregate(t *testing.T) {
	text := strings.Join(strings.Fields(read(t, "docs/technical-design.md")), " ")
	for _, needle := range []string{
		"| **Overview** | `internal/overview` owns one estate-wide aggregate over every served project in registry serving order, plus the one server-side classification/threshold table: `Moved` 10m, `Stalled` 15m, `Silent` 1h",
		"shared by CLI (`harness status`, `harness status --watch`), server and UI — the browser and CLI never hard-code thresholds and always read the snapshot's table.",
		"The snapshot is built from existing resources (projects/boards, cards, agents, runner health and the store) with no new persistence, auth or mutation endpoint;",
		"frozen boards are excluded from busy/silent judgement, empty boards remain distinct from silent, and the overview UI renders every board as a column strip from the server classification without a quiet fold or a second classifier.",
		"declared columns with occupancy/WIP and server-derived `state` (`blocked \\| human \\| waiting \\| ok \\| idle`)",
		"`GET /overview` returns the full `OverviewSnapshot` (`seq`, `thresholds`, `projects`, `attention`, `seats`, `health`)",
		"`activity` (`working \\| needs_you \\| stalled \\| silent \\| frozen`, frozen winning)",
		"exactly one server-derived `verb` (`running \\| waiting_on_dependency \\| waiting_for_seat \\| awaiting_human \\| failed \\| delivering`)",
		"never a card body, run summary or log path.",
		"Invalid boards are omitted from `boards` and reported as `invalid_config` health items",
		"`stream_disconnected` is reserved for a client-synthesised strip item and is never server-emitted",
		"The v1 UI surface is read-only links and column buttons only",
		"declared columns render as wrapping cells showing shared display names, one occupancy count, server `state` colour/weight plus a state icon, and a button opening one fixed column card popover when the column has cards (empty columns are spans)",
		"estate-wide palette search",
		"hover peek uses the snapshot summary with no subscription.",
		"A header-less persistent **Cards in progress** panel below the strips (only `aria-label=\"Cards in progress\"`, no heading row or total count) lists every board's in-flow cards grouped owner → project → board on a card-surface block with normal-case owner headings matching the strip owner heading and hairline-divided rows",
		"each row carrying the verb chip, the shared column display name, a title taking all remaining horizontal space and ellipsizing only when exhausted, and a right-aligned nowrap tail of per-verb detail that ellipsizes before the age so the age stays fully visible at the far right",
		"presentation only, no wire change",
		"a running row shows the same card+report-backed `#seat-detail` agent-slot popover as a held seat on hover or focus (loading/ready/error, live Pi or `—` when unmatched, stage history, requests only the existing card and report endpoints via the shared cache, placed under the row with `aria-describedby=\"seat-detail\"`, closing on leave, focusout, switching rows, outside click, column popover, Escape, route change, Back and stream repaint, re-anchoring and refreshing on an agents repaint)",
		"while non-running persistent rows and the attention rail keep the snapshot-only compact hover peek (mutually exclusive with the rich detail) and column popover rows open none.",
		"**One stream:** `GET /ws/overview?since=<seq>`",
		"full snapshots only — never diffs and never per-board or per-card channels",
		"polling every 15s so threshold transitions emit without a store change.",
		"400 `invalid_request` for a missing, non-integer or negative `since`; 503 `store_unavailable`",
		"has no `board_gone`.",
		"These are derived evidence, not state changes: overview reads and streams write no card, event, fact or seq",
		"`INFO stream subscribed` with `stream: overview` and `since`, and `INFO stream closed` with `stream: overview`, `seq` (last sent) and `reason`.",
		"Each declared column also carries required server-derived `state` (`blocked \\| human \\| waiting \\| ok \\| idle`; precedence `blocked > human > waiting > ok > idle`, `waiting_for_seat` counts as `waiting` only for a `doing` card in a workable column, and empty or queued/finished-only columns are `idle`).",
		"board, agents or overview stream subscribed or closed",
		"`stream` (`board`, `agents`, `overview` or `session`)",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("docs/technical-design.md: missing %q", needle)
		}
	}
}

func TestOverviewVocabularyConsistency(t *testing.T) {
	states := []string{"working", "needs_you", "stalled", "silent", "frozen"}
	verbs := []string{"running", "waiting_on_dependency", "waiting_for_seat", "awaiting_human", "failed", "delivering"}
	thresholds := []string{"moved_seconds", "stalled_seconds", "silent_seconds"}
	flat := make(map[string]string)
	for _, rel := range []string{
		"docs/api/openapi.yaml",
		"docs/api/README.md",
		"docs/ui-ux.md",
		"docs/technical-design.md",
	} {
		text := strings.Join(strings.Fields(read(t, rel)), " ")
		flat[rel] = text
		for _, token := range append(append(append([]string{}, states...), verbs...), thresholds...) {
			if !strings.Contains(text, token) {
				t.Errorf("%s: missing overview vocabulary %q", rel, token)
			}
		}
	}
	for _, needle := range []string{
		"`working`, `needs_you`, `stalled`, `silent` and `frozen`",
		"`running`, `waiting_on_dependency`, `waiting_for_seat`, `awaiting_human`, `failed` or `delivering`",
		"`moved_seconds` 600 / 10m, `stalled_seconds` 900 / 15m, `silent_seconds` 3600 / 1h",
	} {
		if !strings.Contains(flat["docs/ui-ux.md"], needle) {
			t.Errorf("docs/ui-ux.md: missing %q", needle)
		}
	}
	for _, needle := range []string{
		"`Moved` 10m, `Stalled` 15m, `Silent` 1h",
		"`working \\| needs_you \\| stalled \\| silent \\| frozen`",
		"`running \\| waiting_on_dependency \\| waiting_for_seat \\| awaiting_human \\| failed \\| delivering`",
		"**One stream:** `GET /ws/overview?since=<seq>`",
		"polling every 15s",
	} {
		if !strings.Contains(flat["docs/technical-design.md"], needle) {
			t.Errorf("docs/technical-design.md: missing %q", needle)
		}
	}
	for _, needle := range []string{
		"`working | needs_you | stalled | silent | frozen`",
		"`running | waiting_on_dependency | waiting_for_seat | awaiting_human | failed | delivering`",
		"one estate-wide stream",
		"never a diff or per-board/per-card message",
	} {
		if !strings.Contains(flat["docs/api/README.md"], needle) {
			t.Errorf("docs/api/README.md: missing %q", needle)
		}
	}
	assertContains(t, "docs/api/openapi.yaml",
		"enum: [working, needs_you, stalled, silent, frozen]",
		"enum: [running, waiting_on_dependency, waiting_for_seat, awaiting_human, failed, delivering]",
	)
}

func TestDesignDocsDescribeWaitingReason(t *testing.T) {
	flat := func(rel string) string {
		t.Helper()
		return strings.Join(strings.Fields(read(t, rel)), " ")
	}
	checks := []struct {
		rel     string
		needles []string
	}{
		{
			rel: "docs/conceptual-design.md",
			needles: []string{
				"A failed dependency also keeps it waiting and is named in the resolver's required `waiting_reason` as `failed dependency <id>`",
				"cycle path or unknown/ambiguous ref",
				"an unknown, ambiguous or cyclic dependency is shown as the waiting reason, and a failed dependency is named `failed dependency <id>` in the required `waiting_reason` (which carries the resolver's cycle path or unknown/ambiguous ref and is empty when not waiting)",
			},
		},
		{
			rel: "docs/technical-design.md",
			needles: []string{
				"required `waiting_reason` (the resolver's cycle path, unknown or ambiguous ref, or `failed dependency <id>` sentence; empty when not waiting)",
				"Only a resolved card in `closed` that is not `failed` satisfies a reference",
				"a cycle in the dependency graph or a failed dependency adds a `reason` (naming `failed dependency <id>`) and keeps it waiting",
				"a hover-peek `last_run` summary plus required `waiting_reason` (the resolver's cycle path, unknown or ambiguous ref or `failed dependency <id>` sentence; empty when not waiting)",
			},
		},
		{
			rel: "docs/board-reference.md",
			needles: []string{
				"A resolved dependency whose card is `failed` keeps the card waiting too and is named `failed dependency <id>` in the required `waiting_reason` (the resolver's cycle path, unknown/ambiguous ref or failed-dependency sentence; empty when not waiting)",
				"which the card, `harness card show` and `harness status` show.",
			},
		},
		{
			rel: "docs/ui-ux.md",
			needles: []string{
				"Card chrome comes from `facts`, `running`, `awaiting`, `last_run`, `depends_on`, `waiting_on`, `waiting_reason`, and the card body",
				"with the escaped required `waiting_reason` above the Waiting on list when non-empty, and the resolver's cycle path, unknown/ambiguous ref or `failed dependency <id>` sentence; empty when not waiting",
				"`CardRef` carries `facts`, `depends_on`, `waiting_on`, `waiting_reason`, `running`, `awaiting`.",
				"a card's dependency wait prefers its required `waiting_reason` (the resolver's cycle path, unknown/ambiguous ref or `failed dependency <id>` sentence, escaped) over seam labels and `waiting_on` titles",
				"a dependency wait prefers the card's escaped `waiting_reason` (cycle path, unknown/ambiguous ref or `failed dependency <id>` sentence) over seam labels and `waiting_on` titles",
			},
		},
		{
			rel: "docs/api/README.md",
			needles: []string{
				"unresolved, ambiguous or cyclic), required `waiting_reason` (the resolver's cycle path, unknown or ambiguous ref, or `failed dependency <id>` sentence; empty when not waiting), required nullable `parent`",
				"step it is running, `waiting_on`, required `waiting_reason` (the resolver's cycle path, unknown or ambiguous ref, or `failed dependency <id>` sentence; empty when not waiting), required nullable `parent`",
				"required `waiting_reason` (the resolver's cycle path, unknown or ambiguous ref, or `failed dependency <id>` sentence; empty when not waiting) and a summary-only hover-peek `last_run`",
			},
		},
		{
			rel: "docs/api/asyncapi.yaml",
			needles: []string{
				"Its CardRef entries carry depends_on, waiting_on, waiting_reason and an optional last_run summary.",
			},
		},
		{
			rel: ".ai-harness/README.md",
			needles: []string{
				"failed dependencies keep it waiting with the reason shown on the card — the resolver's cycle path, unknown/ambiguous ref or `failed dependency <id>` sentence.",
			},
		},
		{
			rel: "docs/codebase-map.md",
			needles: []string{
				"`Card`, `CardRef` and `OverviewCard` carry required `waiting_reason`",
				"failed deps add `failed dependency <id>` to `waiting_reason`",
				"`hasLandRun` is the test seam for land-history lookup failure; `Card` and `Ref` carry required `WaitingReason` from the one resolver state",
				"`toCard` and `boards.refs` pass `WaitingReason` through as required `waiting_reason`",
				"`card show` and `status` print `waiting_reason` verbatim when it adds detail beyond `waiting on <ids>`",
				"snapshot cards carry required `waiting_reason` from the resolver's `State.Reason` (cycle path, unknown/ambiguous ref or `failed dependency <id>`",
				"`waitingHTML` renders escaped `waiting_reason` as `.dep-reason` above the Waiting on list",
				"`normalizeOverview` reads `waiting_reason` as a string and `waiting_on_dependency` rows prefer the escaped card `waiting_reason` over seam labels",
			},
		},
	}
	for _, check := range checks {
		text := flat(check.rel)
		for _, needle := range check.needles {
			if !strings.Contains(text, needle) {
				t.Errorf("%s: missing %q", check.rel, needle)
			}
		}
	}
}
