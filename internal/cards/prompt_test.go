package cards

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
	"github.com/graeme-lockley/ai-harness/internal/serverconfig"
)

// promptBoard has an agent column with card, command and human gates, and an agent column
// whose model is not defined.
const promptBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: build
    wip: unlimited
    action: { type: agent, prompt: prompts/implement.md, budget: 45m, escalation: [{ model: cheap, attempts: 9 }] }
    gates:
      - { id: shape, type: card, require: { fields: [estimate, owner], sections: [Scope], checklists: [Tasks] } }
      - { id: unit, type: command, run: go test }
      - { id: sign, type: human }
  - id: fix
    wip: unlimited
    action: { type: agent, prompt: prompts/fix.md, escalation: [{ model: missing }] }
  - id: plan
    wip: unlimited
    action: { type: agent, prompt: prompts/plan.md }
  - id: review
    wip: unlimited
    action: { type: agent, prompt: prompts/review.md }
`

func promptFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, promptBoard)
	f.svc.SetWorkspaces(Workspaces{Agents: 9, Dir: t.TempDir(), RunLogs: t.TempDir()})
	f.svc.SetServerConfig(serverconfig.Config{Models: map[string]string{"cheap": "litellm/deepseek-v4-flash"}})
	return f
}

// doing places a new card in column's doing at step.
func (f *fixture) doing(t *testing.T, column string, step int) string {
	t.Helper()
	id := f.at(t, column)
	f.exec(t, `UPDATE cards SET sub_column = 'doing', step = ? WHERE id = ?`, step, id)
	return id
}

func contains(t *testing.T, what, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("%s lacks %q:\n%s", what, w, s)
		}
	}
}

func TestDispatch_AgentJob(t *testing.T) {
	f := promptFixture(t)
	id := f.doing(t, "build", 0)
	job := f.dispatch(t, id)
	if job.Kind != execute.KindAgent || job.PromptPath != "prompts/implement.md" || job.Model != "litellm/deepseek-v4-flash" ||
		job.ModelError != "" || job.Timeout != 45*time.Minute || job.Slot != 0 || job.Run != "" || job.Requirements == "" {
		t.Errorf("job = %+v", job)
	}
	contains(t, "appendix", job.Appendix,
		"## Card requirements\n\nThe card must meet these before it leaves build.\n",
		"### Gate shape\n\n- Field `estimate` (enum: s, m, l)\n- Field `owner` (not declared by template story)\n",
		"- Section `## Scope`\n",
		"- Checklist `## Tasks`, every item ticked (not declared by template story)\n",
		"## Harness contract", "`$HARNESS_CARD`", "`$HARNESS_OUTPUT`", `{"outcome": "stuck", "summary": "why"}`,
		"Do not run mutating `harness` CLI commands; read-only `harness card show <card> [--json]` is allowed to follow the Parent pointer or a dependency. The card file, `$HARNESS_FACTS`, `$HARNESS_OUTPUT` and this appendix are your whole I/O contract.")
	if strings.Contains(job.Appendix, "Previous attempt") || strings.Contains(job.Appendix, "cannot be checked") {
		t.Errorf("a first attempt carries no evidence:\n%s", job.Appendix)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE id = ? AND model = 'litellm/deepseek-v4-flash'`, job.RunID); n != 1 {
		t.Error("the run records its model")
	}

	fix := f.dispatch(t, f.doing(t, "fix", 0))
	if fix.Model != "" || fix.ModelError != `model "missing" is not defined in server.yaml` || fix.Timeout != 30*time.Minute {
		t.Errorf("unknown model job = %+v", fix)
	}
	if strings.Contains(fix.Appendix, "Card requirements") || !strings.Contains(fix.Appendix, "## The card") ||
		!strings.Contains(fix.Appendix, "## Harness contract") {
		t.Errorf("a column without card gates has no requirements but carries the card:\n%s", fix.Appendix)
	}

	ghost := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET template = 'ghost' WHERE id = ?`, ghost)
	contains(t, "template problem", f.dispatch(t, ghost).Appendix, `The requirements cannot be checked yet: template "ghost" is not defined.`)
}

func TestDispatch_RetryEvidence(t *testing.T) {
	ctx := context.Background()
	f := promptFixture(t)
	retry := func(id string) string {
		t.Helper()
		return f.dispatch(t, id).Appendix
	}

	stuck := f.doing(t, "build", 0)
	job := f.dispatch(t, stuck)
	var log strings.Builder
	for i := range 400 {
		log.WriteString(strings.Repeat("x", 10) + " line " + string(rune('a'+i%26)) + "\n")
	}
	log.WriteString("FAIL: TestLast\n")
	must(t, os.MkdirAll(filepath.Dir(job.Log), 0o755))
	must(t, os.WriteFile(job.Log, []byte(log.String()), 0o644))
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, Summary: "budget 45m exceeded"})
	got := retry(stuck)
	contains(t, "stuck evidence", got, "## Previous attempt\n\nThe action run was stuck: budget 45m exceeded\n",
		"The end of its log:\n\n```\n", "FAIL: TestLast\n```\n")
	if start := strings.Index(got, "```\n") + 4; !strings.HasPrefix(got[start:], "xxxxxxxxxx line ") {
		t.Errorf("the tail starts at a line: %q", got[start:start+20])
	}
	if strings.Count(got, " line ") > LogTail/10 {
		t.Error("the tail is bounded")
	}

	gate := f.doing(t, "build", 0)
	job = f.dispatch(t, gate)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	must(t, f.svc.Check(ctx, gate))
	contains(t, "card gate evidence", retry(gate), "The card gate shape found these unmet:\n\n- ")

	command := f.doing(t, "build", 2)
	job = f.dispatch(t, command)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck})
	got = retry(command)
	contains(t, "command gate evidence", got, "The unit run was stuck: no summary\n")
	if strings.Contains(got, "end of its log") {
		t.Errorf("a missing log is left out:\n%s", got)
	}

	multi := f.doing(t, "build", 2)
	job = f.dispatch(t, multi)
	must(t, os.MkdirAll(filepath.Dir(job.Log), 0o755))
	must(t, os.WriteFile(job.Log, []byte("line one\nline two\n"), 0o644))
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, Summary: "line one\nline two"})
	got = retry(multi)
	contains(t, "multi-line evidence", got,
		"The unit run was stuck:\n\n```\nline one\nline two\n```\n",
		"The end of its log:\n\n```\nline one\nline two\n```\n")

	human := f.doing(t, "build", 3)
	_, err := f.svc.Answer(ctx, human, AnswerRequest{Note: "needs tests\nand docs"})
	must(t, err)
	contains(t, "answer evidence", retry(human), "The human step sign failed the card with this note:\n\n> needs tests\n> and docs\n")
	silent := f.doing(t, "build", 3)
	_, err = f.svc.Answer(ctx, silent, AnswerRequest{})
	must(t, err)
	contains(t, "silent answer evidence", retry(silent), "> (no note)\n")

	quiet := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET attempts = 1 WHERE id = ?`, quiet)
	if got := retry(quiet); strings.Contains(got, "Previous attempt") {
		t.Errorf("no failure in the column, no evidence:\n%s", got)
	}

	broken := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET attempts = 1 WHERE id = ?`, broken)
	f.exec(t, `ALTER TABLE card_events RENAME TO events_gone`)
	if _, err := f.svc.Dispatch(ctx, broken); err == nil {
		t.Error("unreadable events must fail the dispatch")
	}
}

// parentOf sets id's parent_id to parent.
func (f *fixture) parentOf(t *testing.T, id, parent string) {
	t.Helper()
	f.exec(t, `UPDATE cards SET parent_id = ? WHERE id = ?`, parent, id)
}

func TestAppendix_ParentPointer(t *testing.T) {
	f := promptFixture(t)
	parent := f.mustNew(t, NewRequest{Submit: true, Content: withTitle("---\ntitle: Parent title\n---\n\n## Solution\n\nparent solution secret\n")})
	f.exec(t, `UPDATE cards SET column_id = 'plan', sub_column = 'ready' WHERE id = ?`, parent.ID)
	for _, col := range []string{"plan", "build", "review", "fix"} {
		id := f.doing(t, col, 0)
		f.parentOf(t, id, parent.ID)
		got := f.dispatch(t, id).Appendix
		contains(t, col+" parent pointer", got,
			"## Parent\n\nParent title (`"+parent.ID+"`) · board `build` · plan/ready · `harness card show "+parent.ID+" --json`\n\n")
		if n := strings.Count(got, "## Parent"); n != 1 {
			t.Errorf("%s appendix has %d Parent sections:\n%s", col, n, got)
		}
		if strings.Contains(got, "parent solution secret") {
			t.Errorf("%s appendix leaks the parent body:\n%s", col, got)
		}
	}

	// A cross-board parent in a holding column renders just its column.
	f.exec(t, `UPDATE cards SET board = 'ideas', column_id = 'closed', sub_column = NULL WHERE id = ?`, parent.ID)
	child := f.doing(t, "build", 0)
	f.parentOf(t, child, parent.ID)
	contains(t, "holding parent pointer", f.dispatch(t, child).Appendix,
		"Parent title (`"+parent.ID+"`) · board `ideas` · closed · `harness card show "+parent.ID+" --json`")
}

func TestAppendix_NoParentOmitsParentPointer(t *testing.T) {
	f := promptFixture(t)
	id := f.doing(t, "build", 0)
	got := f.dispatch(t, id).Appendix
	if strings.Contains(got, "## Parent") {
		t.Errorf("a card without a parent has a Parent section:\n%s", got)
	}
}

func TestAppendix_ParentPointerStaysOnOneLine(t *testing.T) {
	f := promptFixture(t)
	parent := f.mustNew(t, NewRequest{Submit: true, Content: withTitle("---\ntitle: Parent\n---\nbody\n")})
	f.exec(t, `UPDATE cards SET title = ? WHERE id = ?`, "  Parent\n\ttitle   here  ", parent.ID)
	id := f.doing(t, "build", 0)
	f.parentOf(t, id, parent.ID)
	got := f.dispatch(t, id).Appendix
	start := strings.Index(got, "## Parent\n\n")
	if start < 0 {
		t.Fatalf("missing Parent section:\n%s", got)
	}
	body := got[start+len("## Parent\n\n"):]
	end := strings.Index(body, "\n")
	if end < 0 {
		t.Fatalf("unterminated Parent pointer:\n%s", body)
	}
	line := body[:end]
	want := "Parent title here (`" + parent.ID + "`) · board `build` · intake/ready · `harness card show " + parent.ID + " --json`"
	if line != want {
		t.Errorf("Parent pointer line = %q, want %q", line, want)
	}
	if !strings.HasPrefix(body[end:], "\n\n") {
		t.Errorf("Parent pointer must be one line followed by a blank line: %q", body[end:])
	}
}

func TestAppendix_OtherOpenCards(t *testing.T) {
	ctx := context.Background()
	f := promptFixture(t)
	closed := f.planDep(t, "Closed card", "closed", "", "## Scope\n\nclosed body secret\n")
	other := f.planDep(t, "Zeta review card", "review", "ready", "## Scope\n\nother body secret\n")
	id := f.doing(t, "plan", 0)
	f.exec(t, `UPDATE cards SET body = ? WHERE id = ?`, "## Scope\n\ncurrent body secret\n", id)
	alpha := f.planDep(t, "Alpha build card", "build", "ready", "## Scope\n\nalpha body secret\n")
	appendix := f.dispatch(t, id).Appendix
	contains(t, "other open cards", appendix,
		"## Other open cards\n\n",
		"- Zeta review card (`"+other+"`) · review\n",
		"- Alpha build card (`"+alpha+"`) · build\n",
		"## The card")
	start := strings.Index(appendix, "## Other open cards")
	end := strings.Index(appendix, "## The card")
	if start < 0 || end < start {
		t.Fatalf("Other open cards must precede The card:\n%s", appendix)
	}
	section := appendix[start:end]
	for _, unwanted := range []string{closed, id, "Closed card", "body secret", "SCOPE"} {
		if strings.Contains(section, unwanted) {
			t.Errorf("Other open cards leaks %q:\n%s", unwanted, section)
		}
	}
	// Only the plan column carries the section.
	for _, col := range []string{"build", "review", "fix"} {
		if got := f.dispatch(t, f.doing(t, col, 0)).Appendix; strings.Contains(got, "## Other open cards") {
			t.Errorf("%s appendix must not carry Other open cards:\n%s", col, got)
		}
	}
	// A board with only this card renders nothing.
	only := promptFixture(t)
	one := only.doing(t, "plan", 0)
	if got, err := only.svc.otherOpenCards(ctx, only.position(t, one)); err != nil || got != "" {
		t.Errorf("otherOpenCards alone = %q, %v; want empty nil", got, err)
	}
	// A board read error fails the plan dispatch from otherOpenCards.
	broken := promptFixture(t)
	plan := broken.doing(t, "plan", 0)
	bad := broken.planDep(t, "Bad fields", "build", "ready", "## Scope\n\nBad.\n")
	broken.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, bad)
	if _, err := broken.svc.Dispatch(ctx, plan); err == nil || !strings.Contains(err.Error(), "fields") {
		t.Errorf("corrupt fields error = %v", err)
	}
}

func TestAppendix_CarriesReworkEvidence(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	id := f.at(t, "release")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	_, err := f.svc.Answer(ctx, id, AnswerRequest{Note: "split the story\nand add tests"})
	must(t, err)
	must(t, f.svc.Start(ctx, id))
	next := f.dispatch(t, id)
	contains(t, "rework evidence", next.Appendix,
		"## Sent back from release\n\nThe human step sign failed the card with this note:\n\n> split the story\n> and add tests\n")
	if strings.Contains(next.Appendix, "Previous attempt") {
		t.Errorf("the reworked card starts a fresh attempt:\n%s", next.Appendix)
	}
}

func TestAppendix_CarriesReworkedRebaseEvidence(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	f.svc.SetWorkspaces(Workspaces{Agents: 3, Dir: "/ws", RunLogs: t.TempDir()})
	id := f.at(t, "rebase")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	must(t, os.MkdirAll(filepath.Dir(job.Log), 0o755))
	must(t, os.WriteFile(job.Log, []byte("rebase of card onto origin/main conflicts in: docs/ui-ux.md\n"), 0o644))
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, Summary: "rebase failed"})
	c := f.position(t, id)
	if c.Position != (Position{"build", Ready}) || c.Failed {
		t.Fatalf("reworked card = %+v", c)
	}
	if c.Facts["rework_from"] != "rebase" || c.Facts["rework_count"] != float64(1) {
		t.Errorf("facts = %v", c.Facts)
	}
	must(t, f.svc.Start(ctx, id))
	next := f.dispatch(t, id)
	contains(t, "rebase rework evidence", next.Appendix,
		"## Sent back from rebase",
		"The end of its log:",
		"rebase of card onto origin/main conflicts in: docs/ui-ux.md",
	)
}

func TestAppendix_ReworkEvidenceMissing(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	id := f.at(t, "plan")
	f.exec(t, `UPDATE cards SET facts = '{"rework_from":"release"}' WHERE id = ?`, id)
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	if strings.Contains(job.Appendix, "Sent back from") || strings.Contains(job.Appendix, "Previous attempt") {
		t.Errorf("no failure event, no evidence section:\n%s", job.Appendix)
	}

	broken := f.doing(t, "plan", 0)
	f.exec(t, `UPDATE cards SET facts = '{"rework_from":"release"}' WHERE id = ?`, broken)
	f.exec(t, `ALTER TABLE card_events RENAME TO events_gone`)
	if _, err := f.svc.Dispatch(ctx, broken); err == nil {
		t.Error("an unreadable rework evidence query must fail the dispatch")
	}
	f.exec(t, `ALTER TABLE events_gone RENAME TO card_events`)

	// A non-string or empty fact is ignored.
	quiet := f.doing(t, "plan", 0)
	f.exec(t, `UPDATE cards SET facts = '{"rework_from": 7}' WHERE id = ?`, quiet)
	if job := f.dispatch(t, quiet); strings.Contains(job.Appendix, "Sent back from") {
		t.Errorf("a non-string rework_from has no section:\n%s", job.Appendix)
	}
	empty := f.doing(t, "plan", 0)
	f.exec(t, `UPDATE cards SET facts = '{"rework_from": ""}' WHERE id = ?`, empty)
	if job := f.dispatch(t, empty); strings.Contains(job.Appendix, "Sent back from") {
		t.Errorf("an empty rework_from has no section:\n%s", job.Appendix)
	}
}

func TestDeclared_Guidance(t *testing.T) {
	if got := declared(true, "", "Say why it matters.", "story"); got != ": Say why it matters." {
		t.Errorf("guidance = %q", got)
	}
	if got := declared(true, "string", "", "story"); got != " (string)" {
		t.Errorf("kind = %q", got)
	}
}

func TestWriteRequirements_Header(t *testing.T) {
	var b strings.Builder
	col := board.Column{ID: "shape"}
	req := requirements.Requirements{Template: "story", Gates: []requirements.Gate{{
		ID:     "shape",
		Header: []string{"title"},
	}}}
	writeRequirements(&b, col, req)
	want := "- Header `title` must not be blank\n"
	if !strings.Contains(b.String(), want) {
		t.Errorf("requirements =\n%s\nwant %q", b.String(), want)
	}
}

func TestWriteRequirements_Closed(t *testing.T) {
	var b strings.Builder
	col := board.Column{ID: "deps"}
	req := requirements.Requirements{Template: "story", Gates: []requirements.Gate{{
		ID:     "dependencies",
		Closed: []requirements.Field{{Name: "depends_on", Declared: true, Type: "list"}},
	}}}
	writeRequirements(&b, col, req)
	want := "- Field `depends_on` (list): every card it names must be closed before the card leaves deps\n"
	if !strings.Contains(b.String(), want) {
		t.Errorf("requirements =\n%s\nwant %q", b.String(), want)
	}
}

func TestWriteRequirements_Resolved(t *testing.T) {
	var b strings.Builder
	col := board.Column{ID: "plan"}
	req := requirements.Requirements{Template: "story", Gates: []requirements.Gate{{
		ID:       "shape",
		Resolved: []requirements.Field{{Name: "depends_on", Declared: true, Type: "list"}},
	}}}
	writeRequirements(&b, col, req)
	want := "- Field `depends_on` (list): every entry must name exactly one existing card\n"
	if !strings.Contains(b.String(), want) {
		t.Errorf("requirements =\n%s\nwant %q", b.String(), want)
	}
}

// planDep creates a card on the prompt fixture with the given title, position and body.
func (f *fixture) planDep(t *testing.T, title, column, sub, body string) string {
	t.Helper()
	c, err := f.svc.New(context.Background(), NewRequest{
		Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\ntitle: " + title + "\n---\n" + body),
	})
	must(t, err)
	var subCol any
	if sub != "" {
		subCol = sub
	}
	f.exec(t, `UPDATE cards SET title = ?, body = ?, column_id = ?, sub_column = ? WHERE id = ?`, title, body, column, subCol, c.ID)
	return c.ID
}

func TestAppendix_Dependencies(t *testing.T) {
	ctx := context.Background()
	f := promptFixture(t)
	closed := f.planDep(t, "Closed plan", "closed", "",
		"## Scope\n\nDone.\n\n## Solution\n\nBase solution.\n\n## Task graph\n\n```mermaid\nflowchart TD\n  A --> B\n```\n")
	open := f.planDep(t, "Open plan", "build", Ready,
		"## Solution\n\nOpen solution.\n\n## Task graph\n\n```mermaid\nflowchart TD\n  C --> D\n```\n")
	id := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":["`+closed[:8]+`","`+open+`"]}`, id)
	appendix := f.dispatch(t, id).Appendix
	contains(t, "dependencies", appendix,
		"## Dependencies\n\n",
		"### Closed plan\n\n`"+closed+"` · closed · closed\n\n",
		"#### Solution\n\nBase solution.\n\n#### Task graph\n\n```mermaid\nflowchart TD\n  A --> B\n```\n",
		"### Open plan\n\n`"+open+"` · build/ready · open\n\n",
		"#### Solution\n\nOpen solution.\n\n#### Task graph\n\n```mermaid\nflowchart TD\n  C --> D\n```\n",
		"## Harness contract")
	if strings.Contains(appendix, "Done.") || strings.Contains(appendix, "CLOSED plan") {
		t.Errorf("dependency body outside plan sections leaked:\n%s", appendix)
	}

	// A closed dependency may have no Solution or Task graph; the headings stay empty.
	bare := f.planDep(t, "Bare plan", "closed", "", "## Scope\n\nOnly scope.\n")
	next := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":["`+bare+`"]}`, next)
	contains(t, "bare dependency", f.dispatch(t, next).Appendix,
		"### Bare plan\n\n`"+bare+"` · closed · closed\n\n#### Solution\n\n\n\n#### Task graph\n\n\n\n")

	// A read error on the dependency's body fails the dispatch.
	nobody := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":["`+bare+`"]}`, nobody)
	broken := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":["`+bare+`"]}`, broken)
	brokenCard := f.position(t, broken)
	f.exec(t, `ALTER TABLE cards RENAME COLUMN body TO body_gone`)
	if _, err := f.svc.dependencies(ctx, brokenCard); err == nil {
		t.Error("a missing body column must fail the dependencies appendix")
	}
	if _, err := f.svc.cardBody(ctx, bare); err == nil {
		t.Error("reading a body after the body column is gone must fail")
	}
}

func TestAppendix_DependencyUnresolved(t *testing.T) {
	f := promptFixture(t)
	dep := f.planDep(t, "Other", "build", Ready, "## Solution\n\nOther.\n")
	id := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":["nope","0"]}`, id)
	appendix := f.dispatch(t, id).Appendix
	contains(t, "unresolved dependencies", appendix,
		"## Dependencies\n\n",
		"### `nope` (unknown)\n\nunknown dependency `nope`.\n",
		"### `0` (ambiguous)\n\nambiguous dependency `0`.\n")
	if strings.Contains(appendix, dep) || strings.Contains(appendix, "Other.") {
		t.Errorf("unresolved entries must not include another card's plan:\n%s", appendix)
	}

	// A depState read error fails the dispatch.
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, dep)
	other := f.doing(t, "build", 0)
	if _, err := f.svc.Dispatch(context.Background(), other); err == nil || !strings.Contains(err.Error(), "fields") {
		t.Errorf("corrupt fields error = %v", err)
	}
}

func TestAppendix_NoDependencies(t *testing.T) {
	f := promptFixture(t)
	id := f.doing(t, "build", 0)
	appendix := f.dispatch(t, id).Appendix
	if strings.Contains(appendix, "## Dependencies") {
		t.Errorf("a card with no depends_on has no Dependencies section:\n%s", appendix)
	}
	if !strings.Contains(appendix, "## Harness contract") {
		t.Errorf("appendix lacks the contract:\n%s", appendix)
	}
}

func TestAppendix_CardInPrompt(t *testing.T) {
	f := promptFixture(t)
	// Every agent column carries the whole card file except build, whose subset is below.
	for _, col := range []string{"plan", "review", "fix"} {
		id := f.doing(t, col, 0)
		f.exec(t, `UPDATE cards SET body = ? WHERE id = ?`, "## Scope\n\nWhole card scope.\n\n## Risks\n\nWhole card risk.\n", id)
		got := f.dispatch(t, id).Appendix
		contains(t, col+" card", got, "## The card\n\n", "id: "+id, "## Scope\n\nWhole card scope.", "## Risks\n\nWhole card risk.",
			"do not `cat` `$HARNESS_CARD`", "do not `echo` `$HARNESS_*`", `echo "$HARNESS_FACTS"`,
			"## Harness contract",
			"Do not run mutating `harness` CLI commands; read-only `harness card show <card> [--json]` is allowed to follow the Parent pointer or a dependency. The card file, `$HARNESS_FACTS`, `$HARNESS_OUTPUT` and this appendix are your whole I/O contract.")
		if strings.Index(got, "## The card") > strings.Index(got, "## Harness contract") {
			t.Errorf("%s: The card must come before Harness contract:\n%s", col, got)
		}
	}

	body := "## Context\n\nctx\n\n## Solution\n\nsol\n\n## Task graph\n\ngraph\n\n" +
		"## Tasks\n\n- [ ] task\n\n## Acceptance criteria\n\nacc\n\n## Work log\n\nlog\n\n" +
		"## Review\n\nrev\n\n## Sent back from review\n\nsb-review\n\n## Sent back from rebase\n\nsb-rebase\n\n## Risks\n\nrisk\n"
	id := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET body = ? WHERE id = ?`, body, id)
	got := f.dispatch(t, id).Appendix
	contains(t, "build card", got,
		"## The card\n\n",
		"## Solution\n\nsol\n", "## Task graph\n\ngraph\n", "## Tasks\n\n- [ ] task\n",
		"## Acceptance criteria\n\nacc\n", "## Work log\n\nlog\n", "## Review\n\nrev\n",
		"## Sent back from review\n\nsb-review\n", "## Sent back from rebase\n\nsb-rebase\n",
		"do not `cat` `$HARNESS_CARD`", "do not `echo` `$HARNESS_*`", `echo "$HARNESS_FACTS"`)
	if strings.Contains(got, "## Context") || strings.Contains(got, "ctx") || strings.Contains(got, "## Risks") || strings.Contains(got, "risk") {
		t.Errorf("build card carried sections outside its subset:\n%s", got)
	}

	fallback := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET body = ? WHERE id = ?`, "## Context\n\nctx only.\n\n## Risks\n\nrisk only.\n", fallback)
	got = f.dispatch(t, fallback).Appendix
	contains(t, "build fallback", got, "## The card\n\n", "id: "+fallback, "## Context\n\nctx only.", "## Risks\n\nrisk only.")
}

func TestAppendix_HarnessContractAllowsReadOnlyCardShow(t *testing.T) {
	f := promptFixture(t)
	want := "Do not run mutating `harness` CLI commands; read-only `harness card show <card> [--json]` is allowed to follow the Parent pointer or a dependency. The card file, `$HARNESS_FACTS`, `$HARNESS_OUTPUT` and this appendix are your whole I/O contract."
	for _, col := range []string{"plan", "build", "review", "fix"} {
		got := f.dispatch(t, f.doing(t, col, 0)).Appendix
		contains(t, col+" contract", got, want, "## Harness contract", `{"outcome": "stuck", "summary": "why"}`)
		if strings.Contains(got, "Do not run the `harness` CLI") {
			t.Errorf("%s keeps the old blanket CLI prohibition:\n%s", col, got)
		}
	}
}

func TestDispatch_ReviewEvidence(t *testing.T) {
	f := promptFixture(t)
	build := f.dispatch(t, f.doing(t, "build", 0))
	if build.ReviewArtifacts {
		t.Error("a build agent job must not request review artifacts")
	}
	if strings.Contains(build.Appendix, "## Review evidence") {
		t.Errorf("a build agent job has no review evidence:\n%s", build.Appendix)
	}
	review := f.dispatch(t, f.doing(t, "review", 0))
	if !review.ReviewArtifacts {
		t.Error("a review agent job must request review artifacts")
	}
	contains(t, "review evidence", review.Appendix,
		"## Review evidence\n\n",
		".harness/diff.patch", ".harness/commits.txt",
		"git diff origin/main...HEAD", "git log --stat --decorate=no origin/main..HEAD",
		"## Harness contract")
	for _, col := range []string{"plan", "fix"} {
		job := f.dispatch(t, f.doing(t, col, 0))
		if job.ReviewArtifacts || strings.Contains(job.Appendix, "## Review evidence") {
			t.Errorf("%s job must not carry review evidence: %+v\n%s", col, job.ReviewArtifacts, job.Appendix)
		}
	}
}
