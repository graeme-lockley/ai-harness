package board

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const validBoard = `
id: delivery
version: 1
entry: intake
columns:
  - id: intake
    description: "Take in the card."
    wip: unlimited
    action: { type: human, description: "A person confirms.", prompt: "Confirm." }
  - id: build
    description: >-
      Build the card
      to green.
    wip: 2
    action:
      type: agent
      description: "The build agent works the tasks."
      prompt: prompts/build.md
      budget: 45m
      escalation:
        - { attempts: 3, model: cheap, description: "Fast model first." }
        - { attempts: 1, model: strong }
    gates:
      - { id: unit, type: command, description: "Tests pass.", run: go test ./..., timeout: 10m }
      - { id: fidelity, type: llm, model: strong, prompt: prompts/verify.md }
      - { id: signoff, type: human, description: "A person signs off.", prompt: "Does it match the design?" }
    publish:
      type: keep
      description: "Publish the card and land nothing."
  - id: review
    description: "Check the card."
    wip: 1
    action: { type: command, description: "Run the checks.", run: make check, timeout: 5m, attempts: 2 }
    next:
      - { column: build, when: "{{facts.needs_rework}}" }
      - { column: closed }
  - id: archive
    description: "Keep the card out of play."
`

func TestParseBoard_Valid(t *testing.T) {
	b, errs := ParseBoard("delivery", []byte(validBoard))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if b.ID != "delivery" || b.Entry != "intake" || len(b.Columns) != 4 {
		t.Fatalf("board = %+v", b)
	}
	if !b.Columns[0].WIP.Unlimited || b.Columns[1].WIP.Limit != 2 || b.Columns[3].WIP != nil {
		t.Errorf("wip = %+v %+v %+v", b.Columns[0].WIP, b.Columns[1].WIP, b.Columns[3].WIP)
	}
	if got := b.Columns[2].Next[0]; got.Column != "build" || got.When != "{{facts.needs_rework}}" {
		t.Errorf("next = %+v", got)
	}
	if b.Columns[0].Description != "Take in the card." || b.Columns[1].Description != "Build the card to green." ||
		b.Columns[2].Description != "Check the card." || b.Columns[3].Description != "Keep the card out of play." {
		t.Errorf("column descriptions = %q %q %q %q", b.Columns[0].Description, b.Columns[1].Description,
			b.Columns[2].Description, b.Columns[3].Description)
	}
	if b.Columns[0].Action.Description != "A person confirms." ||
		b.Columns[1].Action.Description != "The build agent works the tasks." ||
		b.Columns[2].Action.Description != "Run the checks." {
		t.Errorf("action descriptions = %q %q %q", b.Columns[0].Action.Description,
			b.Columns[1].Action.Description, b.Columns[2].Action.Description)
	}
	escalation := b.Columns[1].Action.Escalation
	if len(escalation) != 2 || escalation[0].Description != "Fast model first." || escalation[1].Description != "" {
		t.Errorf("escalation = %+v", escalation)
	}
	gates := b.Columns[1].Gates
	if gates[0].Description != "Tests pass." || gates[1].Description != "" || gates[2].Description != "A person signs off." {
		t.Errorf("gate descriptions = %q %q %q", gates[0].Description, gates[1].Description, gates[2].Description)
	}
	if b.Columns[1].Publish.Description != "Publish the card and land nothing." {
		t.Errorf("publish description = %q", b.Columns[1].Publish.Description)
	}
}

func TestParseBoard_DescriptionErrors(t *testing.T) {
	cases := []struct {
		name, yaml, want string
	}{
		{"misspelt column key", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    descripton: typo\n",
			"field descripton not found"},
		{"wrong type", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    description: [a]\n",
			"yaml:"},
		{"rework description", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: a, description: no }\n",
			"field description not found in type board.Rework"},
	}
	for _, tc := range cases {
		_, errs := ParseBoard("b", []byte(tc.yaml))
		if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %q, want one containing %q", tc.name, errs, tc.want)
		}
	}
	const bare = "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    wip: 1\n    action: { type: human }\n"
	_, errs := ParseBoard("b", []byte(bare))
	if len(errs) != 0 {
		t.Errorf("board without descriptions: errors = %v", errs)
	}
}

func readBoard(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".ai-harness", "boards", "build.board.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestParseBoard_ThisRepo(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".ai-harness", "boards", "build.board.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	b, errs := ParseBoard("build", data)
	if len(errs) != 0 {
		t.Fatalf("this repo's build board is invalid: %v", errs)
	}
	var ids []string
	for _, c := range b.Columns {
		ids = append(ids, c.ID)
	}
	if !reflect.DeepEqual(ids, []string{"plan", "release", "deps", "branch", "build", "rebase", "review", "pr", "land"}) {
		t.Errorf("columns = %v", ids)
	}
	if b.Entry != "plan" {
		t.Errorf("entry = %q", b.Entry)
	}
	deps := b.Columns[2]
	if deps.Action != nil || len(deps.Gates) != 1 || deps.Gates[0].ID != "dependencies" || deps.Gates[0].Require == nil ||
		!reflect.DeepEqual(deps.Gates[0].Require.Closed, []string{"depends_on"}) || deps.Publish == nil || deps.Publish.Type != "keep" {
		t.Errorf("deps column = %+v", deps)
	}
	plan := b.Columns[0]
	if plan.Gates[0].ID != "shape" || plan.Gates[0].Require == nil || !reflect.DeepEqual(plan.Gates[0].Require.Resolved, []string{"depends_on"}) {
		t.Errorf("plan shape gate = %+v", plan.Gates[0])
	}
	for _, c := range b.Columns {
		if !c.Workable() {
			t.Errorf("column %q is not workable", c.ID)
		}
		to, limit, ok := c.ReworkTarget()
		want := map[string]struct {
			to    string
			limit int
			ok    bool
		}{"rebase": {"build", 2, true}, "review": {"build", 2, true}, "pr": {"build", 2, true}, "land": {"build", 3, true}}[c.ID]
		if to != want.to || limit != want.limit || ok != want.ok {
			t.Errorf("column %q rework = %q %d %v, want %+v", c.ID, to, limit, ok, want)
		}
	}
	release := b.Columns[1]
	if release.Action != nil || len(release.Gates) != 0 || release.Rework != nil || release.Publish == nil || release.Publish.Type != "keep" {
		t.Errorf("release column = %+v, want auto-approve with no action, gates or rework and a keep publish", release)
	}
}

func TestBuildBoardPutsRebaseBeforeReview(t *testing.T) {
	b, errs := ParseBoard("build", []byte(readBoard(t)))
	if len(errs) != 0 {
		t.Fatalf("this repo's build board is invalid: %v", errs)
	}
	index := map[string]int{}
	byID := map[string]Column{}
	for i, c := range b.Columns {
		index[c.ID] = i
		byID[c.ID] = c
	}
	for _, id := range []string{"build", "rebase", "review", "pr"} {
		if _, ok := index[id]; !ok {
			t.Fatalf("column %q missing", id)
		}
	}
	if !(index["build"] < index["rebase"] && index["rebase"] < index["review"] && index["review"] < index["pr"]) {
		t.Errorf("column order build=%d rebase=%d review=%d pr=%d", index["build"], index["rebase"], index["review"], index["pr"])
	}
	rebase := byID["rebase"]
	if rebase.Action == nil || rebase.Action.Type != "command" ||
		rebase.Action.Run != "bash .ai-harness/gates/rebase-before-review.sh" || rebase.Action.Timeout != "2m" {
		t.Errorf("rebase action = %+v", rebase.Action)
	}
	if len(rebase.Gates) != 0 {
		t.Errorf("rebase gates = %+v, want none", rebase.Gates)
	}
	if rebase.Publish == nil || rebase.Publish.Type != "keep" {
		t.Errorf("rebase publish = %+v", rebase.Publish)
	}
	if !rebase.Workable() || !rebase.NeedsWorkspace() {
		t.Errorf("rebase workable=%v needsWorkspace=%v, want both true", rebase.Workable(), rebase.NeedsWorkspace())
	}
	if to, limit, ok := rebase.ReworkTarget(); !ok || to != "build" || limit != 2 {
		t.Errorf("rebase rework = %q %d %v, want build 2 true", to, limit, ok)
	}
	review := byID["review"]
	if to, limit, ok := review.ReworkTarget(); !ok || to != "build" || limit != 2 {
		t.Errorf("review rework = %q %d %v, want build 2 true", to, limit, ok)
	}
	if review.Action == nil || review.Action.Prompt != ".ai-harness/prompts/review.md" {
		t.Errorf("review action prompt = %+v", review.Action)
	}
	for _, id := range []string{"review", "pr"} {
		c := byID[id]
		if len(c.Gates) == 0 || c.Gates[0].ID != "conflict-free" ||
			!strings.Contains(c.Gates[0].Run, "conflict-free.sh") {
			t.Errorf("%s first gate = %+v, want conflict-free with conflict-free.sh", id, c.Gates)
		}
	}
}

func TestBuildBoardReworksPRConflictToBuild(t *testing.T) {
	b, errs := ParseBoard("build", []byte(readBoard(t)))
	if len(errs) != 0 {
		t.Fatalf("this repo's build board is invalid: %v", errs)
	}
	var pr *Column
	for i := range b.Columns {
		if b.Columns[i].ID == "pr" {
			pr = &b.Columns[i]
			break
		}
	}
	if pr == nil {
		t.Fatal("pr column missing")
	}
	if to, limit, ok := pr.ReworkTarget(); !ok || to != "build" || limit != 2 {
		t.Errorf("pr rework = %q %d %v, want build 2 true", to, limit, ok)
	}
	if len(pr.Gates) == 0 || pr.Gates[0].ID != "conflict-free" {
		t.Fatalf("pr first gate = %+v, want conflict-free", pr.Gates)
	}
	description := pr.Gates[0].Description
	if !strings.Contains(description, "no longer rebases onto `origin/main`") ||
		!strings.Contains(description, "reworks the card to `build`") {
		t.Errorf("pr conflict-free description = %q, want it to say a conflict no longer rebases onto origin/main and reworks the card to build", description)
	}
}

func TestParseBoard_Rework(t *testing.T) {
	const src = `id: delivery
version: 1
entry: a
columns:
  - id: a
    wip: 1
    action: { type: human }
  - id: b
    wip: 1
    action: { type: human }
    rework: { column: a, limit: 2 }
  - id: c
    wip: 1
    rework: { column: a }
`
	b, errs := ParseBoard("delivery", []byte(src))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if b.Columns[1].Rework == nil || b.Columns[1].Rework.Column != "a" || b.Columns[1].Rework.Limit != 2 {
		t.Errorf("rework = %+v", b.Columns[1].Rework)
	}
	if b.Columns[2].Rework == nil || b.Columns[2].Rework.Column != "a" || b.Columns[2].Rework.Limit != 0 {
		t.Errorf("rework = %+v", b.Columns[2].Rework)
	}
	if to, limit, ok := b.Columns[1].ReworkTarget(); !ok || to != "a" || limit != 2 {
		t.Errorf("ReworkTarget = %q %d %v", to, limit, ok)
	}
	if to, limit, ok := b.Columns[2].ReworkTarget(); !ok || to != "a" || limit != 1 {
		t.Errorf("default ReworkTarget = %q %d %v", to, limit, ok)
	}
}

func TestParseBoard_ReworkErrors(t *testing.T) {
	cases := []struct {
		name, yaml, want string
	}{
		{"unknown column", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: z }\n",
			`column "a": rework column "z" does not exist`},
		{"self", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: a }\n",
			`column "a": rework column must not be itself`},
		{"closed", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: closed }\n",
			`column "a": rework column "closed" is a holding column`},
		{"stranded", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: stranded }\n",
			`column "a": rework column "stranded" is a holding column`},
		{"limit zero", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: a, limit: 0 }\n",
			`column "a": rework limit must be at least 1, not 0`},
		{"limit word", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: a, limit: lots }\n",
			`column "a": rework limit must be a positive integer, not "lots"`},
		{"unknown key", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: a, limt: 2 }\n",
			"field limt not found"},
		{"not a mapping", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: a\n",
			"rework must be a mapping"},
		{"column not a string", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    rework: { column: [a] }\n",
			"yaml:"},
	}
	for _, tc := range cases {
		_, errs := ParseBoard("b", []byte(tc.yaml))
		if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %q, want one containing %q", tc.name, errs, tc.want)
		}
	}
	const many = `id: b
version: 1
entry: a
columns:
  - id: a
    rework: { column: a }
  - id: b
    rework: { column: missing }
  - id: c
    rework: { column: closed }
  - id: d
    rework: { column: a, limit: 0 }
`
	_, errs := ParseBoard("b", []byte(many))
	want := []string{
		`column "a": rework column must not be itself`,
		`column "b": rework column "missing" does not exist`,
		`column "c": rework column "closed" is a holding column`,
		`column "d": rework limit must be at least 1, not 0`,
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("collective errors = %q\nwant %q", errs, want)
	}
}

func TestColumnReworkTarget(t *testing.T) {
	cases := []struct {
		name  string
		col   Column
		want  string
		limit int
		ok    bool
	}{
		{"none", Column{}, "", 0, false},
		{"empty", Column{Rework: &Rework{}}, "", 0, false},
		{"blank", Column{Rework: &Rework{Column: "  "}}, "", 0, false},
		{"default", Column{Rework: &Rework{Column: "plan"}}, "plan", 1, true},
		{"zero", Column{Rework: &Rework{Column: "plan", Limit: 0}}, "plan", 1, true},
		{"explicit", Column{Rework: &Rework{Column: "plan", Limit: 3}}, "plan", 3, true},
	}
	for _, tc := range cases {
		got, limit, ok := tc.col.ReworkTarget()
		if got != tc.want || limit != tc.limit || ok != tc.ok {
			t.Errorf("%s: ReworkTarget = %q %d %v, want %q %d %v", tc.name, got, limit, ok, tc.want, tc.limit, tc.ok)
		}
	}
}

func TestParseBoard_Rejects(t *testing.T) {
	cases := []struct {
		name, id, yaml, want string
	}{
		{"missing wip", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    action: { type: human }\n",
			`column "a": wip is required when the column has an action`},
		{"unknown entry", "b", "id: b\nversion: 1\nentry: nope\ncolumns:\n  - id: a\n",
			`entry "nope" is not a column of this board`},
		{"duplicate column", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n  - id: a\n",
			`column "a": duplicate column id`},
		{"id mismatch", "b", "id: c\nversion: 1\nentry: a\ncolumns:\n  - id: a\n",
			`id "c" does not match the file name b.board.yaml`},
		{"version", "b", "id: b\nversion: 2\nentry: a\ncolumns:\n  - id: a\n", "version must be 1, not 2"},
		{"no columns", "b", "id: b\nversion: 1\nentry: a\n", "at least one column is required"},
		{"empty column id", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n  - wip: 1\n", "columns[1]: id is required"},
		{"reserved closed", "b", "id: b\nversion: 1\nentry: closed\ncolumns:\n  - id: closed\n",
			`column "closed": closed is a reserved holding column`},
		{"entry stranded", "b", "id: b\nversion: 1\nentry: stranded\ncolumns:\n  - id: stranded\n",
			`entry "stranded" is not a column of this board`},
		{"wip zero", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    wip: 0\n",
			`column "a": wip must be a positive integer or unlimited, not "0"`},
		{"wip word", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    wip: lots\n",
			`wip must be a positive integer or unlimited, not "lots"`},
		{"action type", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    wip: 1\n    action: { type: robot }\n",
			`action type must be human, agent or command, not "robot"`},
		{"gate id", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { type: command }\n",
			`column "a": gates[0]: id is required`},
		{"gate duplicate", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: command }\n      - { id: g, type: command }\n",
			`duplicate gate id "g"`},
		{"gate type", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: vibes }\n",
			`gate "g" type must be command, human, llm or card, not "vibes"`},
		{"card gate without require", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card }\n",
			`gate "g": a card gate needs require with at least one field, section, checklist, header, closed, resolved or children_closed requirement`},
		{"card gate with an empty require", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: {} }\n",
			`a card gate needs require with at least one field, section, checklist, header, closed, resolved or children_closed requirement`},
		{"card gate with children_closed false only", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { children_closed: false } }\n",
			`a card gate needs require with at least one field, section, checklist, header, closed, resolved or children_closed requirement`},
		{"require on a command gate", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: command, run: x, require: { sections: [S] } }\n",
			`gate "g": require is only for a card gate`},
		{"require repeats a name", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { checklists: [Tasks, Tasks] } }\n",
			`gate "g": require checklists: "Tasks" is listed twice`},
		{"require has an empty name", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { fields: [\" \"] } }\n",
			`gate "g": require fields: a name is empty`},
		{"require header not title", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { header: [board] } }\n",
			`gate "g": require header: only "title" can be required`},
		{"require header empty name", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { header: [\" \"] } }\n",
			`gate "g": require header: a name is empty`},
		{"require header duplicate", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { header: [title, title] } }\n",
			`gate "g": require header: "title" is listed twice`},
		{"require unknown key", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { headings: [S] } }\n",
			"field headings not found"},
		{"publish type", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    publish: { type: ship }\n",
			`publish type must be keep, land, command, agent or human, not "ship"`},
		{"next missing", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    next:\n      - { column: z }\n",
			`column "a": next column "z" does not exist`},
		{"unknown key", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    wpi: 2\n", "field wpi not found"},
		{"bad yaml", "b", "id: [b\n", "yaml:"},
		{"empty file", "b", "", "file is empty"},
	}
	for _, tc := range cases {
		_, errs := ParseBoard(tc.id, []byte(tc.yaml))
		if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %q, want one containing %q", tc.name, errs, tc.want)
		}
	}
}

func TestParseConfig(t *testing.T) {
	cfg, err := ParseConfig([]byte("integration: main\nboards:\n  - { id: a, priority: 1 }\n  - { id: b, priority: 2 }\n"))
	if err != nil || cfg.Integration != "main" || len(cfg.Boards) != 2 {
		t.Fatalf("cfg = %+v err = %v", cfg, err)
	}
	for yaml, want := range map[string]string{
		"integration: trunk\nboards:\n  - { id: a, priority: 1 }\n": `integration must be branch or main, not "trunk"`,
		"integration: branch\n":                               "boards must list at least one board",
		"integration: branch\nboards:\n  - { priority: 1 }\n": "boards[0]: id is required",
		"integration: branch\nboards:\n  - { id: a, priority: 1 }\n  - { id: a, priority: 2 }\n": `boards[1]: duplicate board id "a"`,
		"integration: branch\nproject: x\nboards:\n  - { id: a, priority: 1 }\n":                 "field project not found",
		"integration: branch\nboards:\n  - { id: a, priority: high }\n":                          "harness.yaml:",
	} {
		if _, err := ParseConfig([]byte(yaml)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err %v, want %q", yaml, err, want)
		}
	}
}

func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, ".ai-harness", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoadProject(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"harness.yaml":               "integration: branch\nboards:\n  - { id: low, priority: 1 }\n  - { id: delivery, priority: 3 }\n  - { id: missing, priority: 2 }\n  - { id: bad, priority: 1 }\n",
		"boards/delivery.board.yaml": validBoard,
		"boards/low.board.yaml":      "id: low\nversion: 1\nentry: a\ncolumns:\n  - id: a\n",
		"boards/bad.board.yaml":      "id: bad\nversion: 1\nentry: z\ncolumns:\n  - id: a\n",
		"boards/unlisted.board.yaml": "id: unlisted\n",
	})
	cfg, loaded, err := LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Integration != "branch" {
		t.Errorf("cfg = %+v", cfg)
	}
	var order []string
	for _, l := range loaded {
		order = append(order, l.Ref.ID)
	}
	if !reflect.DeepEqual(order, []string{"delivery", "missing", "low", "bad"}) {
		t.Fatalf("order = %v", order)
	}
	if !loaded[0].Valid() || !loaded[2].Valid() {
		t.Errorf("valid boards reported invalid: %v %v", loaded[0].Errors, loaded[2].Errors)
	}
	if loaded[1].Valid() || loaded[1].Board.ID != "missing" ||
		!strings.Contains(loaded[1].Errors[0], "read boards/missing.board.yaml: no such file or directory") {
		t.Errorf("missing = %+v", loaded[1])
	}
	if loaded[3].Valid() || !strings.Contains(loaded[3].Errors[0], `entry "z"`) {
		t.Errorf("bad = %+v", loaded[3])
	}
}

func TestLoadProject_LandNeedsBranchIntegration(t *testing.T) {
	landBoard := "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    publish: { type: keep }\n  - id: ship\n    publish: { type: land }\n"
	for integration, valid := range map[string]bool{"branch": true, "main": false} {
		dir := writeProject(t, map[string]string{
			"harness.yaml":        "integration: " + integration + "\nboards:\n  - { id: b, priority: 1 }\n",
			"boards/b.board.yaml": landBoard,
		})
		_, loaded, err := LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		if loaded[0].Valid() != valid {
			t.Errorf("%s: errors = %v", integration, loaded[0].Errors)
		}
		if !valid && !reflect.DeepEqual(loaded[0].Errors, []string{"columns.ship.publish: land needs integration: branch"}) {
			t.Errorf("%s: errors = %v", integration, loaded[0].Errors)
		}
	}
}

func TestLoadProject_ConfigErrors(t *testing.T) {
	if _, _, err := LoadProject(t.TempDir()); err == nil || !strings.Contains(err.Error(), "read harness.yaml") {
		t.Errorf("missing: %v", err)
	}
	dir := writeProject(t, map[string]string{"harness.yaml": "integration: nope\nboards: []\n"})
	if _, _, err := LoadProject(dir); err == nil || !strings.Contains(err.Error(), "integration") {
		t.Errorf("invalid: %v", err)
	}
}

func TestRootCause(t *testing.T) {
	if got := rootCause(os.ErrNotExist); got != os.ErrNotExist.Error() {
		t.Errorf("rootCause = %q", got)
	}
}

func TestParseBoard_RequireClosed(t *testing.T) {
	b, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { closed: [depends_on] } }\n"))
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	if got := b.Columns[0].Gates[0].Require.Closed; len(got) != 1 || got[0] != "depends_on" {
		t.Errorf("closed = %v", got)
	}
}

func TestParseBoard_RequireClosedOnlyIsEnough(t *testing.T) {
	_, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { closed: [depends_on] } }\n"))
	if len(errs) != 0 {
		t.Errorf("errors = %v", errs)
	}
}

func TestParseBoard_RequireClosedEmptyName(t *testing.T) {
	_, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { closed: [\" \"] } }\n"))
	want := `gate "g": require closed: a name is empty`
	if !strings.Contains(strings.Join(errs, "\n"), want) {
		t.Errorf("errors = %v, want %q", errs, want)
	}
}

func TestParseBoard_RequireClosedDuplicate(t *testing.T) {
	_, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { closed: [depends_on, depends_on] } }\n"))
	want := `gate "g": require closed: "depends_on" is listed twice`
	if !strings.Contains(strings.Join(errs, "\n"), want) {
		t.Errorf("errors = %v, want %q", errs, want)
	}
}

func TestParseBoard_RequireResolved(t *testing.T) {
	b, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { resolved: [depends_on] } }\n"))
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	if got := b.Columns[0].Gates[0].Require.Resolved; len(got) != 1 || got[0] != "depends_on" {
		t.Errorf("resolved = %v", got)
	}
}

func TestParseBoard_RequireChildrenClosed(t *testing.T) {
	b, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { children_closed: true } }\n"))
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	req := b.Columns[0].Gates[0].Require
	if req == nil || !req.ChildrenClosed {
		t.Errorf("require = %+v", req)
	}
}

func TestParseBoard_RequireHeader(t *testing.T) {
	b, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { header: [title] } }\n"))
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	if got := b.Columns[0].Gates[0].Require.Header; len(got) != 1 || got[0] != "title" {
		t.Errorf("header = %v", got)
	}
}

func TestValidate_RequireResolvedOnly(t *testing.T) {
	_, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { resolved: [depends_on] } }\n"))
	if len(errs) != 0 {
		t.Errorf("errors = %v", errs)
	}
}

func TestValidate_RequireResolvedEmptyAndDuplicate(t *testing.T) {
	_, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { resolved: [\" \", depends_on, depends_on] } }\n"))
	got := strings.Join(errs, "\n")
	for _, want := range []string{
		`gate "g": require resolved: a name is empty`,
		`gate "g": require resolved: "depends_on" is listed twice`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("errors = %v, want %q", errs, want)
		}
	}
}

func TestBoardWaitValidation(t *testing.T) {
	valid, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    wait: { published: [depends_on, blocks] }\n"))
	if len(errs) != 0 {
		t.Fatalf("valid errors = %v", errs)
	}
	if got := valid.Columns[0].Wait; !reflect.DeepEqual(got, []string{"depends_on", "blocks"}) {
		t.Errorf("wait = %v", got)
	}
	absent, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n"))
	if len(errs) != 0 || absent.Columns[0].Wait != nil {
		t.Errorf("absent wait = %v errors = %v", absent.Columns[0].Wait, errs)
	}
	cases := []struct {
		name, yaml, want string
	}{
		{"empty wait", "wait: {}", "wait.published must list at least one field"},
		{"empty list", "wait: { published: [] }", "wait.published must list at least one field"},
		{"blank name", `wait: { published: [" "] }`, "wait.published: a name is empty"},
		{"duplicate name", "wait: { published: [depends_on, depends_on] }", `wait.published: "depends_on" is listed twice`},
		{"unknown nested key", "wait: { published: [depends_on], other: x }", "field other not found"},
		{"not a mapping", "wait: [depends_on]", "yaml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    "+tc.yaml+"\n"))
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors = %v, want one containing %q", errs, tc.want)
			}
		})
	}
}

func TestColumnWaitsOnPublished(t *testing.T) {
	cases := []struct {
		name  string
		wait  []string
		field string
		want  bool
	}{
		{"declared", []string{"depends_on"}, "depends_on", true},
		{"second field", []string{"depends_on", "blocks"}, "blocks", true},
		{"other field", []string{"blocks"}, "depends_on", false},
		{"empty name", []string{""}, "", true},
		{"absent", nil, "depends_on", false},
	}
	for _, tc := range cases {
		if got := (Column{Wait: tc.wait}).WaitsOnPublished(tc.field); got != tc.want {
			t.Errorf("%s: WaitsOnPublished = %v, want %v", tc.name, got, tc.want)
		}
	}
}
