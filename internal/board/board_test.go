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
    wip: unlimited
    action: { type: human, prompt: "Confirm." }
  - id: build
    wip: 2
    action:
      type: agent
      prompt: prompts/build.md
      budget: 45m
      escalation:
        - { attempts: 3, model: cheap }
    gates:
      - { id: unit, type: command, run: go test ./..., timeout: 10m }
      - { id: fidelity, type: llm, model: strong, prompt: prompts/verify.md }
      - { id: signoff, type: human, prompt: "Does it match the design?" }
    publish: { type: keep }
  - id: review
    wip: 1
    action: { type: command, run: make check, timeout: 5m, attempts: 2 }
    next:
      - { column: build, when: "{{facts.needs_rework}}" }
      - { column: closed }
  - id: archive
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
	if !reflect.DeepEqual(ids, []string{"plan", "release", "branch", "build", "review", "pr", "land"}) {
		t.Errorf("columns = %v", ids)
	}
	if b.Entry != "plan" {
		t.Errorf("entry = %q", b.Entry)
	}
	for _, c := range b.Columns {
		if !c.Workable() {
			t.Errorf("column %q is not workable", c.ID)
		}
	}
}

func TestParseBoard_Invalid(t *testing.T) {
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
			`gate "g": a card gate needs require with at least one field, section or checklist`},
		{"card gate with an empty require", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: {} }\n",
			`a card gate needs require`},
		{"require on a command gate", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: command, run: x, require: { sections: [S] } }\n",
			`gate "g": require is only for a card gate`},
		{"require repeats a name", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { checklists: [Tasks, Tasks] } }\n",
			`gate "g": require checklists: "Tasks" is listed twice`},
		{"require has an empty name", "b", "id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n    gates:\n      - { id: g, type: card, require: { fields: [\" \"] } }\n",
			`gate "g": require fields: a name is empty`},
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
