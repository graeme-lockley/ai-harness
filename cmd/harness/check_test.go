package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const checkRequirements = `{"template":"story","gates":[
 {"id":"shape","fields":[{"name":"estimate","declared":true,"type":"enum","values":["s","m"]}],
  "sections":[{"heading":"Scope","declared":true}],"checklists":[]},
 {"id":"done","fields":[],"sections":[],"checklists":[{"heading":"Tasks","declared":true,"checklist":true}]}],
 "unmet":["shape: section \"Scope\" is empty"]}`

func writeTemp(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runCheck(env map[string]string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"card", "check"}, args...), nil, &stdout, &stderr, func(k string) string { return env[k] }, nil)
	return code, stdout.String(), stderr.String()
}

func TestCardCheck(t *testing.T) {
	dir := t.TempDir()
	reqs := writeTemp(t, dir, "requirements.json", checkRequirements)
	met := writeTemp(t, dir, "met.md", "---\nid: x\nestimate: m\n---\n## Scope\nThe change.\n## Tasks\n- [x] one\n")
	unmet := writeTemp(t, dir, "unmet.md", "---\nestimate: xl\n---\n## Scope\n\n## Tasks\n- [x] one\n- [ ] two\n")
	env := map[string]string{"HARNESS_REQUIREMENTS": reqs, "HARNESS_CARD": met}

	if code, out, errOut := runCheck(env); code != 0 || out != "ok\n" {
		t.Errorf("met = %d %q %q", code, out, errOut)
	}
	want := "shape: field \"estimate\" must be one of s, m, not \"xl\"\nshape: section \"Scope\" is empty\ndone: checklist \"Tasks\": 1 of 2 boxes not ticked\n"
	if code, out, _ := runCheck(env, "--file", unmet); code != 1 || out != want {
		t.Errorf("unmet = %d %q", code, out)
	}
}

func TestCardCheck_CannotCheck(t *testing.T) {
	dir := t.TempDir()
	reqs := writeTemp(t, dir, "requirements.json", checkRequirements)
	card := writeTemp(t, dir, "card.md", "## Scope\nx\n")
	cases := []struct {
		name string
		env  map[string]string
		args []string
		msg  string
	}{
		{"no requirements", map[string]string{"HARNESS_CARD": card}, nil, "HARNESS_REQUIREMENTS is not set"},
		{"no card", map[string]string{"HARNESS_REQUIREMENTS": reqs}, nil, "no card file"},
		{"requirements missing", map[string]string{"HARNESS_REQUIREMENTS": filepath.Join(dir, "nope")}, []string{"--file", card}, "read requirements"},
		{"requirements not JSON", map[string]string{"HARNESS_REQUIREMENTS": card}, []string{"--file", card}, "read requirements"},
		{"card missing", map[string]string{"HARNESS_REQUIREMENTS": reqs}, []string{"--file", filepath.Join(dir, "nope")}, "read card"},
		{"card not parsable", map[string]string{"HARNESS_REQUIREMENTS": reqs}, []string{"--file", writeTemp(t, dir, "bad.md", "---\na: [\n---\n")}, "read card"},
		{"extra argument", map[string]string{}, []string{"x"}, "Usage: harness card new"},
	}
	for _, tc := range cases {
		if code, _, errOut := runCheck(tc.env, tc.args...); code != 2 || !strings.Contains(errOut, tc.msg) {
			t.Errorf("%s: %d %q", tc.name, code, errOut)
		}
	}
}

const headerRequirements = `{"template":"story","gates":[
 {"id":"shape","fields":[],"sections":[],"checklists":[],"header":["title"]}]}`

func TestCardCheckReportsMissingTitle(t *testing.T) {
	dir := t.TempDir()
	reqs := writeTemp(t, dir, "requirements.json", headerRequirements)
	met := writeTemp(t, dir, "met.md", "---\ntitle: Card\n---\nbody\n")
	unmet := writeTemp(t, dir, "unmet.md", "---\ntitle: \"  \"\n---\nbody\n")
	env := map[string]string{"HARNESS_REQUIREMENTS": reqs, "HARNESS_CARD": met}
	if code, out, errOut := runCheck(env); code != 0 || out != "ok\n" {
		t.Errorf("titled = %d %q %q", code, out, errOut)
	}
	if code, out, errOut := runCheck(env, "--file", unmet); code != 1 || out != "shape: title: missing\n" {
		t.Errorf("blank title = %d %q %q", code, out, errOut)
	}
}

const resolvedRequirements = `{"template":"story","gates":[
 {"id":"shape","fields":[{"name":"estimate","declared":true,"type":"enum","values":["s","m"]}],
  "sections":[{"heading":"Scope","declared":true}],"checklists":[],
  "resolved":[{"name":"depends_on","declared":true,"type":"list"}]}]}`

func TestCardCheck_ResolvedNote(t *testing.T) {
	dir := t.TempDir()
	reqs := writeTemp(t, dir, "requirements.json", resolvedRequirements)
	met := writeTemp(t, dir, "met.md", "---\nid: x\nestimate: m\n---\n## Scope\nThe change.\n")
	unmet := writeTemp(t, dir, "unmet.md", "---\nestimate: xl\n---\n## Scope\n\nThe change.\n")
	env := map[string]string{"HARNESS_REQUIREMENTS": reqs, "HARNESS_CARD": met}
	want := `note: gate "shape" requires resolved: depends_on, which the server checks against the board` + "\n"

	if code, out, errOut := runCheck(env); code != 0 || out != "ok\n" || errOut != want {
		t.Errorf("met = %d %q %q", code, out, errOut)
	}
	if code, out, errOut := runCheck(env, "--file", unmet); code != 1 || !strings.HasPrefix(out, `shape: field "estimate"`) || errOut != want {
		t.Errorf("unmet = %d %q %q", code, out, errOut)
	}
}
