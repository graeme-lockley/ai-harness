// Package gatescript holds the tests that pin the behaviour of the board gate shell scripts.
// It has no non-test file, so it adds no statements to the coverage gate.
package gatescript

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// goStub logs the call, writes a 100%-coverage profile for `go test`, and prints a
// passing total for `go tool cover -func`.
const goStub = `#!/usr/bin/env bash
printf 'go %s: %s\n' "$(basename "$PWD")" "$*" >> "$FAKE_LOG"
if [ "${FAKE_GO_FAIL:-}" = "1" ]; then
  echo "fake go: failed" >&2
  exit 7
fi
if [ "${1:-}" = "test" ]; then
  profile=""
  for arg in "$@"; do
    case "$arg" in
      -coverprofile=*) profile="${arg#-coverprofile=}" ;;
    esac
  done
  if [ -n "$profile" ]; then
    printf 'mode: atomic\nfake.go:1.1,1.2 1 1\n' > "$profile"
  fi
  exit 0
fi
if [ "${1:-}" = "tool" ] && [ "${2:-}" = "cover" ]; then
  echo "total: (statements) 100.0%"
  exit 0
fi
exit 0
`

// bunStub logs the call and fails an install with 42 when FAKE_BUN_FAIL_INSTALL=1.
const bunStub = `#!/usr/bin/env bash
printf 'bun %s: %s\n' "$(basename "$PWD")" "$*" >> "$FAKE_LOG"
if [ "${FAKE_BUN_FAIL_INSTALL:-}" = "1" ] && [ "${1:-}" = "install" ]; then
  echo "fake bun: install failed" >&2
  exit 42
fi
exit 0
`

// gitStub logs the call and lists the changed paths named by FAKE_GIT_CHANGED.
// It also answers the generated and facts-sha verifier calls.
const gitStub = `#!/usr/bin/env bash
printf 'git %s: %s\n' "$(basename "$PWD")" "$*" >> "$FAKE_LOG"
if [ "${1:-}" = "rev-parse" ] && [ "${2:-}" = "HEAD" ]; then
  printf '%s\n' "${FAKE_GIT_HEAD:-}"
  exit 0
fi
if [ "${1:-}" = "rev-parse" ] && [ "${2:-}" = "--verify" ] && [ "${3:-}" = "origin/main" ]; then
  if [ "${FAKE_GIT_NO_ORIGIN_MAIN:-}" = "1" ]; then
    exit 1
  fi
  exit 0
fi
if [ "${1:-}" = "rev-list" ] && [ "${2:-}" = "--count" ] && [ "${3:-}" = "origin/main..HEAD" ]; then
  printf '%s\n' "${FAKE_GIT_AHEAD:-1}"
  exit 0
fi
if [ "${1:-}" = "diff" ]; then
  case "${2:-}" in
    --name-only)
      printf '%s\n' "${FAKE_GIT_CHANGED:-}"
      exit 0
      ;;
    --quiet)
      if [ "${FAKE_GIT_GEN_DIRTY:-}" = "1" ]; then
        exit 1
      fi
      exit 0
      ;;
  esac
  if [ "$*" = "diff origin/main...HEAD -- *.gen.go" ]; then
    printf '%s\n' "${FAKE_GIT_GEN_DIFF:-}"
    exit 0
  fi
  printf '%s\n' "${FAKE_GIT_CHANGED:-}"
fi
exit 0
`

type fixture struct {
	root string
	bin  string
	log  string
}

// newFixture copies the gate scripts and the coverage script into a temp repo and writes
// stub go, bun and git binaries that log their cwd and argv.
func newFixture(t *testing.T) fixture {
	t.Helper()
	tmp := t.TempDir()
	f := fixture{
		root: filepath.Join(tmp, "repo"),
		bin:  filepath.Join(tmp, "bin"),
		log:  filepath.Join(tmp, "calls.log"),
	}
	for _, rel := range []string{
		".ai-harness/gates/coverage.sh",
		".ai-harness/gates/task-graph.sh",
		".ai-harness/gates/has-commits.sh",
		".ai-harness/gates/pr-title.sh",
		".ai-harness/gates/named-tests.sh",
		".ai-harness/gates/runner-test.sh",
		".ai-harness/gates/ui-test.sh",
		".ai-harness/gates/gofmt.sh",
		".ai-harness/gates/generated.sh",
		".ai-harness/gates/facts-sha.sh",
		".ai-harness/gates/rebase-onto-main.sh",
		".ai-harness/gates/rebase-before-review.sh",
		".ai-harness/gates/harness-env.sh",
		".ai-harness/gates/questions-answered.sh",
		".ai-harness/gates/children-ready.sh",
		".ai-harness/gates/emit-children.sh",
		".ai-harness/gates/create-branch.sh",
		"scripts/check-coverage.sh",
	} {
		src, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		write(t, filepath.Join(f.root, filepath.FromSlash(rel)), string(src), 0o755)
	}
	for _, dir := range []string{"runner", "ui"} {
		if err := os.MkdirAll(filepath.Join(f.root, dir), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	write(t, f.log, "", 0o644)
	write(t, filepath.Join(f.bin, "go"), goStub, 0o755)
	write(t, filepath.Join(f.bin, "bun"), bunStub, 0o755)
	write(t, filepath.Join(f.bin, "git"), gitStub, 0o755)
	return f
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// run executes a script inside the temp repo with stubs and a minimal environment.
func (f fixture) run(t *testing.T, script string, extraEnv ...string) (stdout, stderr string, exit int) {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(f.root, filepath.FromSlash(script)))
	cmd.Dir = f.root
	cmd.Env = append([]string{
		"PATH=" + f.bin + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"FAKE_LOG=" + f.log,
	}, extraEnv...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	exit = 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run %s: %v", script, err)
		}
		exit = exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), exit
}

// calls returns the logged calls made by tool, with the tool and cwd basename stripped.
func (f fixture) calls(t *testing.T, tool string) []string {
	t.Helper()
	data, err := os.ReadFile(f.log)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	var out []string
	prefix := tool + " "
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.HasPrefix(line, prefix) {
			out = append(out, strings.TrimPrefix(line, prefix))
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNamedTestsGateAcceptsTestLocks(t *testing.T) {
	cases := []struct {
		name     string
		approach string
	}{
		{"go test", "Lock it with TestNamedTestsGateAcceptsTestLocks."},
		{"it call", `it("rejects missing locks", () => {})`},
		{"test call", `test("rejects missing locks", () => {})`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			card := filepath.Join(f.root, "card.md")
			write(t, card, "## Approach\n\n"+tc.approach+"\n", 0o644)
			stdout, stderr, exit := f.run(t, ".ai-harness/gates/named-tests.sh", "HARNESS_CARD="+card)
			if exit != 0 {
				t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
			}
			if !strings.Contains(stdout, "named-tests ok: ") {
				t.Errorf("stdout missing success line:\n%s", stdout)
			}
		})
	}
}

func TestNamedTestsGateRejectsNoTestLock(t *testing.T) {
	cases := []struct {
		name string
		card string
		msg  string
	}{
		{
			"prose only",
			"## Approach\n\nVerify manually; testing and iterator are not locks.\n",
			"Approach names no test lock",
		},
		{
			"test outside approach",
			"## Solution\n\nTestFoo locks it.\n\n## Approach\n\nDo it by hand.\n",
			"Approach names no test lock",
		},
		{
			"missing approach",
			"## Solution\n\nTestFoo locks it.\n",
			"no ## Approach section",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			card := filepath.Join(f.root, "card.md")
			write(t, card, tc.card, 0o644)
			_, stderr, exit := f.run(t, ".ai-harness/gates/named-tests.sh", "HARNESS_CARD="+card)
			if exit != 1 {
				t.Fatalf("exit = %d, want 1; stderr:\n%s", exit, stderr)
			}
			if !strings.Contains(stderr, tc.msg) {
				t.Errorf("stderr missing %q:\n%s", tc.msg, stderr)
			}
			if lines := strings.Split(strings.TrimSpace(stderr), "\n"); len(lines) != 1 {
				t.Errorf("stderr should be one line, got %d:\n%s", len(lines), stderr)
			}
		})
	}
}

func taskGraphCard(labels []string) string {
	var graph, tasks strings.Builder
	graph.WriteString("## Task graph\n\n```mermaid\nflowchart TD\n")
	tasks.WriteString("## Tasks\n\n")
	for i, label := range labels {
		node := string(rune('A' + i))
		graph.WriteString("  " + node + `["` + label + `"]` + "\n")
		tasks.WriteString("- [ ] " + label + "\n")
	}
	graph.WriteString("```\n\n")
	return graph.String() + tasks.String()
}

func TestTaskGraphGateCapsNodesAtEight(t *testing.T) {
	t.Run("eight nodes pass", func(t *testing.T) {
		f := newFixture(t)
		labels := make([]string, 8)
		for i := range labels {
			labels[i] = fmt.Sprintf("feat(gates): node %d", i+1)
		}
		card := filepath.Join(f.root, "card.md")
		write(t, card, taskGraphCard(labels), 0o644)
		stdout, stderr, exit := f.run(t, ".ai-harness/gates/task-graph.sh", "HARNESS_CARD="+card)
		if exit != 0 {
			t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		if !strings.Contains(stdout, "task graph ok: 8 quoted nodes match Tasks") {
			t.Errorf("stdout missing success line:\n%s", stdout)
		}
	})
	t.Run("nine nodes fail with the cap", func(t *testing.T) {
		f := newFixture(t)
		labels := make([]string, 9)
		for i := range labels {
			labels[i] = fmt.Sprintf("feat(gates): node %d", i+1)
		}
		card := filepath.Join(f.root, "card.md")
		write(t, card, taskGraphCard(labels), 0o644)
		_, stderr, exit := f.run(t, ".ai-harness/gates/task-graph.sh", "HARNESS_CARD="+card)
		if exit != 1 {
			t.Fatalf("exit = %d, want 1; stderr:\n%s", exit, stderr)
		}
		if !strings.Contains(stderr, "Task graph has 9 nodes; the cap is 8 (split into two cards)") {
			t.Errorf("stderr missing cap message:\n%s", stderr)
		}
		if lines := strings.Split(strings.TrimSpace(stderr), "\n"); len(lines) != 1 {
			t.Errorf("stderr should be one line, got %d:\n%s", len(lines), stderr)
		}
	})
}

func TestTaskGraphGateStillRejectsUnquotedLabelsAndMismatchedTasks(t *testing.T) {
	t.Run("unquoted label", func(t *testing.T) {
		f := newFixture(t)
		card := filepath.Join(f.root, "card.md")
		write(t, card, "## Task graph\n\n```mermaid\nflowchart TD\n  A[feat(a): x]\n```\n\n## Tasks\n\n- [ ] feat(a): x\n", 0o644)
		_, stderr, exit := f.run(t, ".ai-harness/gates/task-graph.sh", "HARNESS_CARD="+card)
		if exit != 1 {
			t.Fatalf("exit = %d, want 1; stderr:\n%s", exit, stderr)
		}
		if !strings.Contains(stderr, `unquoted or non-["…"] node labels`) {
			t.Errorf("stderr missing quoted-label failure:\n%s", stderr)
		}
	})
	t.Run("mismatched tasks", func(t *testing.T) {
		f := newFixture(t)
		card := filepath.Join(f.root, "card.md")
		write(t, card, "## Task graph\n\n```mermaid\nflowchart TD\n  A[\"feat(a): x\"]\n```\n\n## Tasks\n\n- [ ] feat(a): y\n", 0o644)
		_, stderr, exit := f.run(t, ".ai-harness/gates/task-graph.sh", "HARNESS_CARD="+card)
		if exit != 1 {
			t.Fatalf("exit = %d, want 1; stderr:\n%s", exit, stderr)
		}
		if !strings.Contains(stderr, "in Task graph, not in Tasks: feat(a): x") ||
			!strings.Contains(stderr, "in Tasks, not in Task graph: feat(a): y") {
			t.Errorf("stderr missing Tasks mismatch:\n%s", stderr)
		}
	})
}

func TestHasCommitsGateSkipsFetchWhenOriginMainPresent(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/has-commits.sh")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if !strings.Contains(stdout, "1 commit(s) ahead of origin/main") {
		t.Errorf("stdout missing ahead line:\n%s", stdout)
	}
	for _, call := range f.calls(t, "git") {
		if strings.HasPrefix(call, "repo: fetch ") {
			t.Errorf("present origin/main should skip fetch, git calls: %v", f.calls(t, "git"))
		}
	}
}

func TestHasCommitsGateFetchesWhenOriginMainMissing(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/has-commits.sh", "FAKE_GIT_NO_ORIGIN_MAIN=1")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if !strings.Contains(stdout, "1 commit(s) ahead of origin/main") {
		t.Errorf("stdout missing ahead line:\n%s", stdout)
	}
	foundFetch := false
	for _, call := range f.calls(t, "git") {
		if call == "repo: fetch -q origin main" {
			foundFetch = true
		}
	}
	if !foundFetch {
		t.Errorf("missing origin/main should fetch, git calls: %v", f.calls(t, "git"))
	}
}

func TestHasCommitsGateFailsWhenNotAhead(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/has-commits.sh", "FAKE_GIT_AHEAD=0")
	if exit != 1 {
		t.Fatalf("exit = %d, want 1; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if !strings.Contains(stderr, "HEAD has no commits ahead of origin/main") {
		t.Errorf("stderr missing not-ahead message:\n%s", stderr)
	}
	for _, call := range f.calls(t, "git") {
		if strings.HasPrefix(call, "repo: fetch ") {
			t.Errorf("present origin/main should skip fetch, git calls: %v", f.calls(t, "git"))
		}
	}
}

func TestPrTitleGateAcceptsConventionalTitles(t *testing.T) {
	cases := []struct {
		name  string
		title string
	}{
		{"quoted scoped title", `'feat(cards): recover unquoted pr_title'`},
		{"bare type", "fix: stop fetching when origin/main exists"},
		{"double-quoted docs title", `"docs(gates): pin the pr-title gate"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			card := filepath.Join(f.root, "card.md")
			write(t, card, "---\nid: x\npr_title: "+tc.title+"\n---\n\n## Scope\n\nBody.\n", 0o644)
			stdout, stderr, exit := f.run(t, ".ai-harness/gates/pr-title.sh", "HARNESS_CARD="+card)
			if exit != 0 {
				t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
			}
			if strings.TrimSpace(stdout) != "pr-title ok" {
				t.Errorf("stdout = %q, want only pr-title ok", stdout)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
		})
	}
}

func TestPrTitleGateRejectsMissingLongOrNonConventional(t *testing.T) {
	long := "feat(gates): " + strings.Repeat("a", 81-len("feat(gates): "))
	cases := []struct {
		name string
		card string
		msg  string
	}{
		{
			"missing field ignores body line",
			"---\nid: x\n---\n\n## Scope\n\npr_title: feat: body-only-secret\n",
			"pr_title is missing from frontmatter",
		},
		{
			"empty value",
			"---\nid: x\npr_title: \"\"\n---\n\n## Scope\n\n",
			"pr_title is empty",
		},
		{
			"empty single-quoted value",
			"---\nid: x\npr_title: ''\n---\n\n## Scope\n\n",
			"pr_title is empty",
		},
		{
			"long value",
			"---\nid: x\npr_title: " + long + "\n---\n\n## Scope\n\n",
			"pr_title is 81 chars; max is 80",
		},
		{
			"non-conventional value",
			"---\nid: x\npr_title: 'update the gate'\n---\n\n## Scope\n\n",
			"pr_title is not a Conventional Commits title (<=80 chars)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			card := filepath.Join(f.root, "card.md")
			write(t, card, tc.card, 0o644)
			stdout, stderr, exit := f.run(t, ".ai-harness/gates/pr-title.sh", "HARNESS_CARD="+card)
			if exit != 1 {
				t.Fatalf("exit = %d, want 1; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("failure printed stdout: %q", stdout)
			}
			if strings.TrimSpace(stderr) != tc.msg {
				t.Errorf("stderr = %q, want %q", strings.TrimSpace(stderr), tc.msg)
			}
			if lines := strings.Split(strings.TrimSpace(stderr), "\n"); len(lines) != 1 {
				t.Errorf("stderr should be one line, got %d:\n%s", len(lines), stderr)
			}
			if strings.Contains(stderr, long) || strings.Contains(stderr, "update the gate") ||
				strings.Contains(stderr, "body-only-secret") {
				t.Errorf("stderr leaked the card value or body:\n%s", stderr)
			}
		})
	}
}

func TestCreateBranchReportsMissingTitle(t *testing.T) {
	const id = "12345678-0000-0000-0000-000000000000"
	cases := []struct {
		name string
		card string
	}{
		{"missing title line", "---\nid: " + id + "\nboard: build\n---\n"},
		{"empty double-quoted title", "---\nid: " + id + "\ntitle: \"\"\n---\n"},
		{"empty single-quoted title", "---\nid: " + id + "\ntitle: ''\n---\n"},
		{"blank unquoted title", "---\nid: " + id + "\ntitle:\nboard: build\n---\n"},
		{"null title", "---\nid: " + id + "\ntitle: null\n---\n"},
		{"missing id line", "---\ntitle: Fix the thing\n---\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			card := filepath.Join(f.root, "card.md")
			out := filepath.Join(f.root, "output.json")
			write(t, card, tc.card, 0o644)
			stdout, stderr, exit := f.run(t, ".ai-harness/gates/create-branch.sh",
				"HARNESS_CARD="+card, "HARNESS_OUTPUT="+out)
			if exit != 1 {
				t.Fatalf("exit = %d, want 1; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("failure printed stdout: %q", stdout)
			}
			if strings.TrimSpace(stderr) != "card frontmatter needs id and title" {
				t.Errorf("stderr = %q, want %q", strings.TrimSpace(stderr), "card frontmatter needs id and title")
			}
			if lines := strings.Split(strings.TrimSpace(stderr), "\n"); len(lines) != 1 {
				t.Errorf("stderr should be one line, got %d:\n%s", len(lines), stderr)
			}
			if strings.Contains(stderr, "unbound variable") {
				t.Errorf("stderr carried an unbound variable error:\n%s", stderr)
			}
			if got := f.calls(t, "git"); len(got) != 0 {
				t.Errorf("git calls = %v, want none", got)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("HARNESS_OUTPUT exists after failure (err = %v)", err)
			}
		})
	}
}

func TestCreateBranchNamesTheBranchFromTitle(t *testing.T) {
	f := newFixture(t)
	card := filepath.Join(f.root, "card.md")
	out := filepath.Join(f.root, "output.json")
	write(t, card, "---\nid: 12345678-0000-0000-0000-000000000000\ntitle: Fix the thing!\n---\n", 0o644)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/create-branch.sh",
		"HARNESS_CARD="+card, "HARNESS_OUTPUT="+out)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if stdout != "created card/fix-the-thing-12345678\n" {
		t.Errorf("stdout = %q, want created card/fix-the-thing-12345678", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	wantGit := []string{
		"repo: fetch -q origin main",
		"repo: checkout -B card/fix-the-thing-12345678 origin/main",
		"repo: push -u origin HEAD:refs/heads/card/fix-the-thing-12345678",
	}
	if got := f.calls(t, "git"); !equal(got, wantGit) {
		t.Errorf("git calls = %v, want %v", got, wantGit)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	var got struct {
		Summary string            `json:"summary"`
		Facts   map[string]string `json:"facts"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode output %q: %v", raw, err)
	}
	if got.Summary != "created card/fix-the-thing-12345678" {
		t.Errorf("summary = %q", got.Summary)
	}
	if len(got.Facts) != 1 || got.Facts["branch"] != "card/fix-the-thing-12345678" {
		t.Errorf("facts = %v, want branch card/fix-the-thing-12345678", got.Facts)
	}
}

func TestCoverageGateRunsGoOnly(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/coverage.sh")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if got := f.calls(t, "bun"); len(got) != 0 {
		t.Fatalf("coverage gate invoked bun: %v", got)
	}
	goCalls := f.calls(t, "go")
	foundTest := false
	for _, call := range goCalls {
		if strings.Contains(call, ": test -race ./... -covermode=atomic -coverprofile=") {
			foundTest = true
		}
	}
	if !foundTest {
		t.Fatalf("coverage gate did not run go test -race ./... with coverage; go calls: %v", goCalls)
	}
	if !strings.Contains(stdout, "coverage: 100% of statements") {
		t.Errorf("stdout missing coverage summary:\n%s", stdout)
	}
}

func TestCheckCoverageScriptStillRunsBunUnlessSkipped(t *testing.T) {
	t.Run("without SKIP_RUNNER", func(t *testing.T) {
		f := newFixture(t)
		stdout, stderr, exit := f.run(t, "scripts/check-coverage.sh")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		want := []string{"runner: test", "ui: run test"}
		if got := f.calls(t, "bun"); !equal(got, want) {
			t.Fatalf("bun calls = %v, want %v", got, want)
		}
		for _, call := range f.calls(t, "go") {
			if strings.Contains(call, " -race ") {
				t.Errorf("default check-coverage ran with -race: %s", call)
			}
		}
	})
	t.Run("with SKIP_RUNNER=1", func(t *testing.T) {
		f := newFixture(t)
		stdout, stderr, exit := f.run(t, "scripts/check-coverage.sh", "SKIP_RUNNER=1")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		if got := f.calls(t, "bun"); len(got) != 0 {
			t.Fatalf("bun calls = %v, want none", got)
		}
		if got := f.calls(t, "go"); len(got) == 0 {
			t.Fatal("SKIP_RUNNER=1 skipped the go calls too")
		}
	})
	t.Run("with GO_RACE=1", func(t *testing.T) {
		f := newFixture(t)
		stdout, stderr, exit := f.run(t, "scripts/check-coverage.sh", "GO_RACE=1")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		foundRace := false
		for _, call := range f.calls(t, "go") {
			if strings.Contains(call, ": test -race ./... -covermode=atomic -coverprofile=") {
				foundRace = true
			}
		}
		if !foundRace {
			t.Errorf("GO_RACE=1 did not run go test -race ./...; go calls: %v", f.calls(t, "go"))
		}
		want := []string{"runner: test", "ui: run test"}
		if got := f.calls(t, "bun"); !equal(got, want) {
			t.Fatalf("bun calls = %v, want %v", got, want)
		}
	})
}

func TestRunnerTestInstallsThenTestsWhenRunnerChanged(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/runner-test.sh", "FAKE_GIT_CHANGED=runner/src/session.ts")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	want := []string{"runner: install --frozen-lockfile", "runner: test"}
	if got := f.calls(t, "bun"); !equal(got, want) {
		t.Fatalf("bun calls = %v, want %v", got, want)
	}
	if !strings.Contains(stdout, "runner tests ok") {
		t.Errorf("stdout missing success line:\n%s", stdout)
	}
}

func TestRunnerTestSkipsWhenRunnerUnchanged(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/runner-test.sh", "FAKE_GIT_CHANGED=ui/src/main.js")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if got := f.calls(t, "bun"); len(got) != 0 {
		t.Fatalf("bun calls = %v, want none", got)
	}
	if !strings.Contains(stdout, "runner/ unchanged; skip") {
		t.Errorf("stdout missing skip line:\n%s", stdout)
	}
}

func TestUITestInstallsThenTestsWhenUIChanged(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/ui-test.sh", "FAKE_GIT_CHANGED=ui/src/main.js")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	want := []string{"ui: install --frozen-lockfile", "ui: run test"}
	if got := f.calls(t, "bun"); !equal(got, want) {
		t.Fatalf("bun calls = %v, want %v", got, want)
	}
	if !strings.Contains(stdout, "ui tests ok") {
		t.Errorf("stdout missing success line:\n%s", stdout)
	}
}

func TestUITestSkipsWhenUIUnchanged(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/ui-test.sh", "FAKE_GIT_CHANGED=runner/src/session.ts")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if got := f.calls(t, "bun"); len(got) != 0 {
		t.Fatalf("bun calls = %v, want none", got)
	}
	if !strings.Contains(stdout, "ui/ unchanged; skip") {
		t.Errorf("stdout missing skip line:\n%s", stdout)
	}
}

func TestRunnerTestStopsWhenInstallFails(t *testing.T) {
	f := newFixture(t)
	_, stderr, exit := f.run(t, ".ai-harness/gates/runner-test.sh",
		"FAKE_GIT_CHANGED=runner/src/session.ts", "FAKE_BUN_FAIL_INSTALL=1")
	if exit != 42 {
		t.Fatalf("exit = %d, want 42; stderr:\n%s", exit, stderr)
	}
	want := []string{"runner: install --frozen-lockfile"}
	if got := f.calls(t, "bun"); !equal(got, want) {
		t.Fatalf("bun calls = %v, want %v (install failure must stop before test)", got, want)
	}
}

func newVerifierFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	write(t, filepath.Join(f.bin, "gofmt"), gofmtStub, 0o755)
	return f
}

func TestGofmtGateStillFailsUnformattedGo(t *testing.T) {
	t.Run("unformatted", func(t *testing.T) {
		f := newVerifierFixture(t)
		stdout, stderr, exit := f.run(t, ".ai-harness/gates/gofmt.sh", "FAKE_GOFMT_LIST=./bad.go\n")
		if exit != 1 {
			t.Fatalf("exit = %d, want 1; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		if !strings.Contains(stderr, "gofmt needed:") || !strings.Contains(stderr, "./bad.go") {
			t.Errorf("stderr missing gofmt failure:\n%s", stderr)
		}
	})
	t.Run("clean", func(t *testing.T) {
		f := newVerifierFixture(t)
		stdout, stderr, exit := f.run(t, ".ai-harness/gates/gofmt.sh")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		if !strings.Contains(stdout, "gofmt clean") {
			t.Errorf("stdout missing clean line:\n%s", stdout)
		}
	})
}

func TestGeneratedGateStillFailsStaleOrHandEdited(t *testing.T) {
	t.Run("stale api.gen.go after openapi change", func(t *testing.T) {
		f := newVerifierFixture(t)
		stdout, stderr, exit := f.run(t, ".ai-harness/gates/generated.sh",
			"FAKE_GIT_CHANGED=docs/api/openapi.yaml", "FAKE_GIT_GEN_DIRTY=1")
		if exit != 1 {
			t.Fatalf("exit = %d, want 1; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		if !strings.Contains(stderr, "api/api.gen.go is out of date with docs/api/openapi.yaml") {
			t.Errorf("stderr missing stale generated warning:\n%s", stderr)
		}
		if got := f.calls(t, "go"); len(got) == 0 || !strings.Contains(got[0], ": generate ./api") {
			t.Errorf("go calls = %v, want generate ./api", got)
		}
	})
	t.Run("hand-edited gen file without openapi change", func(t *testing.T) {
		f := newVerifierFixture(t)
		stdout, stderr, exit := f.run(t, ".ai-harness/gates/generated.sh",
			"FAKE_GIT_CHANGED=", "FAKE_GIT_GEN_DIFF=api/api.gen.go")
		if exit != 1 {
			t.Fatalf("exit = %d, want 1; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		if !strings.Contains(stderr, "generated files changed without docs/api/openapi.yaml; do not hand-edit *.gen.go") {
			t.Errorf("stderr missing hand-edit warning:\n%s", stderr)
		}
		if got := f.calls(t, "go"); len(got) != 0 {
			t.Errorf("go calls = %v, want none", got)
		}
	})
}

func TestFactsSHAGateStillFailsEmptyShortOrMismatched(t *testing.T) {
	const head = "0123456789abcdef0123456789abcdef01234567"
	const other = "fedcba9876543210fedcba9876543210fedcba98"
	cases := []struct {
		name  string
		facts string
		want  int
		msg   string
	}{
		{"unset", `{}`, 1, "facts.sha is not set"},
		{"empty", `{"sha":""}`, 1, "facts.sha is not set"},
		{"short", `{"sha":"0123456"}`, 1, "facts.sha is 0123456, HEAD is " + head},
		{"mismatched", `{"sha":"` + other + `"}`, 1, "facts.sha is " + other + ", HEAD is " + head},
		{"matching", `{"sha":"` + head + `"}`, 0, "facts.sha is HEAD"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newVerifierFixture(t)
			stdout, stderr, exit := f.run(t, ".ai-harness/gates/facts-sha.sh",
				"FAKE_GIT_HEAD="+head, "HARNESS_FACTS="+tc.facts)
			if exit != tc.want {
				t.Fatalf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s", exit, tc.want, stdout, stderr)
			}
			combined := stdout + stderr
			if !strings.Contains(combined, tc.msg) {
				t.Errorf("output missing %q:\n%s", tc.msg, combined)
			}
		})
	}
}

// fixupFixture is a real temporary git repo with a card, a .harness/ directory excluded
// from git, an origin/main ref, and stub gofmt and go binaries on PATH.
type fixupFixture struct {
	root string
	bin  string
	log  string
	card string
	out  string
	path string
}

const fixupCardID = "11111111-2222-3333-4444-555555555555"

const gofmtStub = `#!/usr/bin/env bash
printf 'gofmt %s: %s\n' "$(basename "$PWD")" "$*" >> "$FAKE_LOG"
case "${1:-}" in
  -l) printf '%s' "${FAKE_GOFMT_LIST:-}" ;;
  -w)
    if [ -n "${2:-}" ]; then
      printf '// gofmt fixed\n' > "$2"
    fi
    ;;
esac
exit 0
`

const fixupGoStub = `#!/usr/bin/env bash
printf 'go %s: %s\n' "$(basename "$PWD")" "$*" >> "$FAKE_LOG"
if [ "${1:-}" = "generate" ] && [ -n "${FAKE_GO_GENERATE_TARGET:-}" ]; then
  printf '// generated\n' > "$FAKE_GO_GENERATE_TARGET"
fi
exit 0
`

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newFixupFixture(t *testing.T, files map[string]string) fixupFixture {
	t.Helper()
	tmp := t.TempDir()
	f := fixupFixture{
		root: filepath.Join(tmp, "repo"),
		bin:  filepath.Join(tmp, "bin"),
		log:  filepath.Join(tmp, "calls.log"),
	}
	f.card = filepath.Join(f.root, ".harness", "card.md")
	f.out = filepath.Join(f.root, ".harness", "output.json")
	src, err := os.ReadFile(filepath.Join("..", "..", ".ai-harness", "gates", "fixup.sh"))
	if err != nil {
		t.Fatalf("read fixup.sh: %v", err)
	}
	write(t, filepath.Join(f.root, ".ai-harness", "gates", "fixup.sh"), string(src), 0o755)
	write(t, f.log, "", 0o644)
	write(t, filepath.Join(f.bin, "gofmt"), gofmtStub, 0o755)
	write(t, filepath.Join(f.bin, "go"), fixupGoStub, 0o755)

	runGit(t, f.root, "init", "-b", "main")
	runGit(t, f.root, "config", "user.name", "test")
	runGit(t, f.root, "config", "user.email", "test@example.com")
	runGit(t, f.root, "config", "commit.gpgsign", "false")
	for name, body := range files {
		write(t, filepath.Join(f.root, filepath.FromSlash(name)), body, 0o644)
	}
	runGit(t, f.root, "add", "-A")
	runGit(t, f.root, "commit", "-m", "base")
	base := runGit(t, f.root, "rev-parse", "HEAD")
	runGit(t, f.root, "update-ref", "refs/remotes/origin/main", base)
	runGit(t, f.root, "checkout", "-b", "card/test")
	write(t, filepath.Join(f.root, ".git", "info", "exclude"), ".harness/\n", 0o644)
	write(t, f.card, "---\nid: "+fixupCardID+"\ntitle: Fixup test card\n---\n\n## Scope\n\nCARD-BODY-SECRET\n", 0o644)

	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("lookpath git: %v", err)
	}
	pyPath, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("lookpath python3: %v", err)
	}
	f.path = f.bin + ":" + filepath.Dir(gitPath) + ":" + filepath.Dir(pyPath) + ":/usr/bin:/bin:/usr/sbin:/sbin"
	return f
}

func (f fixupFixture) run(t *testing.T, extraEnv ...string) (stdout, stderr string, exit int) {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(f.root, ".ai-harness", "gates", "fixup.sh"))
	cmd.Dir = f.root
	cmd.Env = append([]string{
		"PATH=" + f.path,
		"FAKE_LOG=" + f.log,
		"HARNESS_CARD=" + f.card,
		"HARNESS_OUTPUT=" + f.out,
	}, extraEnv...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	exit = 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run fixup.sh: %v", err)
		}
		exit = exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), exit
}

func (f fixupFixture) calls(t *testing.T, tool string) []string {
	t.Helper()
	data, err := os.ReadFile(f.log)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	var out []string
	prefix := tool + " "
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.HasPrefix(line, prefix) {
			out = append(out, strings.TrimPrefix(line, prefix))
		}
	}
	return out
}

func hasCall(calls []string, suffix string) bool {
	for _, call := range calls {
		if strings.HasSuffix(call, suffix) {
			return true
		}
	}
	return false
}

func (f fixupFixture) output(t *testing.T) (summary string, sha string) {
	t.Helper()
	data, err := os.ReadFile(f.out)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	var parsed struct {
		Summary string            `json:"summary"`
		Facts   map[string]string `json:"facts"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("output JSON %q: %v", data, err)
	}
	return parsed.Summary, parsed.Facts["sha"]
}

func assertFullSHA(t *testing.T, label, sha, head string) {
	t.Helper()
	if sha != head {
		t.Errorf("%s sha = %q, HEAD = %q", label, sha, head)
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(sha) {
		t.Errorf("%s sha = %q, want full 40-hex hash", label, sha)
	}
}

func TestFixupGateFormatsCommitsAndStampsSHA(t *testing.T) {
	f := newFixupFixture(t, map[string]string{
		"main.go":               "package main\n",
		"vendor/lib.go":         "package vendor\n",
		"api/api.gen.go":        "// old gen\n",
		"docs/api/openapi.yaml": "openapi: 3.0.3\n",
	})
	before := runGit(t, f.root, "rev-parse", "HEAD")
	stdout, stderr, exit := f.run(t, "FAKE_GOFMT_LIST=./main.go\n./vendor/lib.go\n")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	gofmtCalls := f.calls(t, "gofmt")
	if !hasCall(gofmtCalls, ": -l .") || !hasCall(gofmtCalls, ": -w ./main.go") {
		t.Errorf("gofmt calls = %v, want -l . and -w ./main.go", gofmtCalls)
	}
	if hasCall(gofmtCalls, ": -w ./vendor/lib.go") {
		t.Errorf("gofmt formatted a vendor file: %v", gofmtCalls)
	}
	if got := f.calls(t, "go"); len(got) != 0 {
		t.Errorf("go calls = %v, want none", got)
	}
	head := runGit(t, f.root, "rev-parse", "HEAD")
	if head == before {
		t.Fatal("fixup did not commit its mechanical edit")
	}
	if subject := runGit(t, f.root, "log", "-1", "--format=%s"); subject != "chore(build): apply mechanical fixup" {
		t.Errorf("subject = %q", subject)
	}
	body := runGit(t, f.root, "log", "-1", "--format=%B")
	if !strings.HasSuffix(body, "Card: "+fixupCardID) {
		t.Errorf("commit body missing Card footer:\n%s", body)
	}
	if strings.Contains(body, "CARD-BODY-SECRET") {
		t.Errorf("commit body leaked card content:\n%s", body)
	}
	if status := runGit(t, f.root, "status", "--porcelain"); status != "" {
		t.Errorf("tree not clean after fixup: %q", status)
	}
	summary, sha := f.output(t)
	if summary != "fixup: stamped facts.sha" {
		t.Errorf("summary = %q", summary)
	}
	assertFullSHA(t, "output", sha, head)
	if strings.Contains(stdout+stderr, "CARD-BODY-SECRET") {
		t.Errorf("script output leaked card content:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
}

func TestFixupGateRegeneratesAPIGenAndCommits(t *testing.T) {
	f := newFixupFixture(t, map[string]string{
		"api/api.gen.go":        "// old gen\n",
		"docs/api/openapi.yaml": "openapi: 3.0.3\n",
	})
	write(t, filepath.Join(f.root, "docs", "api", "openapi.yaml"), "openapi: 3.0.3\n# changed\n", 0o644)
	runGit(t, f.root, "add", "docs/api/openapi.yaml")
	runGit(t, f.root, "commit", "-m", "change spec")
	before := runGit(t, f.root, "rev-parse", "HEAD")
	stdout, stderr, exit := f.run(t, "FAKE_GO_GENERATE_TARGET=api/api.gen.go")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if !hasCall(f.calls(t, "go"), ": generate ./api") {
		t.Errorf("go calls = %v, want generate ./api", f.calls(t, "go"))
	}
	head := runGit(t, f.root, "rev-parse", "HEAD")
	if head == before {
		t.Fatal("fixup did not commit regenerated api/api.gen.go")
	}
	if subject := runGit(t, f.root, "log", "-1", "--format=%s"); subject != "chore(build): apply mechanical fixup" {
		t.Errorf("subject = %q", subject)
	}
	if body := runGit(t, f.root, "log", "-1", "--format=%B"); !strings.HasSuffix(body, "Card: "+fixupCardID) {
		t.Errorf("commit body missing Card footer:\n%s", body)
	}
	if changed := runGit(t, f.root, "show", "--name-only", "--format=", "HEAD"); changed != "api/api.gen.go" {
		t.Errorf("fixup commit changed %q, want only api/api.gen.go", changed)
	}
	if status := runGit(t, f.root, "status", "--porcelain"); status != "" {
		t.Errorf("tree not clean after fixup: %q", status)
	}
	if count := runGit(t, f.root, "rev-list", "--count", "origin/main..HEAD"); count != "2" {
		t.Errorf("commits ahead of origin/main = %s, want 2", count)
	}
	_, sha := f.output(t)
	assertFullSHA(t, "output", sha, head)
}

func TestFixupGateCleanNoChangeStillStampsSHA(t *testing.T) {
	f := newFixupFixture(t, map[string]string{
		"main.go":               "package main\n",
		"api/api.gen.go":        "// gen\n",
		"docs/api/openapi.yaml": "openapi: 3.0.3\n",
	})
	before := runGit(t, f.root, "rev-parse", "HEAD")
	stdout, stderr, exit := f.run(t)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if got := f.calls(t, "go"); len(got) != 0 {
		t.Errorf("go calls = %v, want none", got)
	}
	if got := f.calls(t, "gofmt"); len(got) != 1 || !hasCall(got, ": -l .") {
		t.Errorf("gofmt calls = %v, want only -l .", got)
	}
	head := runGit(t, f.root, "rev-parse", "HEAD")
	if head != before {
		t.Errorf("HEAD moved from %s to %s without changes", before, head)
	}
	summary, sha := f.output(t)
	if summary != "fixup: stamped facts.sha" {
		t.Errorf("summary = %q", summary)
	}
	assertFullSHA(t, "output", sha, head)
}

func TestFixupGateSkipsDirtyTreeWithoutMutating(t *testing.T) {
	f := newFixupFixture(t, map[string]string{
		"main.go":               "package main\n",
		"api/api.gen.go":        "// old gen\n",
		"docs/api/openapi.yaml": "openapi: 3.0.3\n",
	})
	write(t, filepath.Join(f.root, "docs", "api", "openapi.yaml"), "openapi: 3.0.3\n# changed\n", 0o644)
	runGit(t, f.root, "add", "docs/api/openapi.yaml")
	runGit(t, f.root, "commit", "-m", "change spec")
	before := runGit(t, f.root, "rev-parse", "HEAD")
	write(t, filepath.Join(f.root, "main.go"), "package main // dirty\n", 0o644)
	write(t, filepath.Join(f.root, "extra.txt"), "untracked\n", 0o644)
	dirtyStatus := runGit(t, f.root, "status", "--porcelain")
	stdout, stderr, exit := f.run(t, "FAKE_GOFMT_LIST=./main.go\n", "FAKE_GO_GENERATE_TARGET=api/api.gen.go")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if got := f.calls(t, "gofmt"); len(got) != 0 {
		t.Errorf("gofmt calls = %v, want none on a dirty tree", got)
	}
	if got := f.calls(t, "go"); len(got) != 0 {
		t.Errorf("go calls = %v, want none on a dirty tree", got)
	}
	head := runGit(t, f.root, "rev-parse", "HEAD")
	if head != before {
		t.Errorf("HEAD moved from %s to %s on a dirty tree", before, head)
	}
	if got := runGit(t, f.root, "status", "--porcelain"); got != dirtyStatus {
		t.Errorf("dirty tree changed:\nbefore:\n%s\nafter:\n%s", dirtyStatus, got)
	}
	if got, err := os.ReadFile(filepath.Join(f.root, "main.go")); err != nil || string(got) != "package main // dirty\n" {
		t.Errorf("main.go content = %q (err %v), want untouched dirty content", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(f.root, "api", "api.gen.go")); err != nil || string(got) != "// old gen\n" {
		t.Errorf("api/api.gen.go content = %q (err %v), want old gen", got, err)
	}
	_, sha := f.output(t)
	assertFullSHA(t, "output", sha, head)
}

func TestFixupGateFailsWhenCommitFails(t *testing.T) {
	f := newFixupFixture(t, map[string]string{
		"main.go":               "package main\n",
		"api/api.gen.go":        "// gen\n",
		"docs/api/openapi.yaml": "openapi: 3.0.3\n",
	})
	write(t, filepath.Join(f.root, ".git", "hooks", "pre-commit"), "#!/usr/bin/env bash\nexit 1\n", 0o755)
	before := runGit(t, f.root, "rev-parse", "HEAD")
	stdout, stderr, exit := f.run(t, "FAKE_GOFMT_LIST=./main.go\n")
	if exit == 0 {
		t.Fatalf("exit = 0, want non-zero; stdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
	if _, err := os.Stat(f.out); !os.IsNotExist(err) {
		t.Errorf("output file exists after failed commit (err = %v)", err)
	}
	if head := runGit(t, f.root, "rev-parse", "HEAD"); head != before {
		t.Errorf("HEAD moved from %s to %s after failed commit", before, head)
	}
	if !strings.Contains(stderr, "commit failed") {
		t.Errorf("stderr missing commit failure note:\n%s", stderr)
	}
}

func TestRebaseBeforeReviewAbortsConflict(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/rebase-before-review.sh", "FAKE_GO_FAIL=1")
	if exit != 7 {
		t.Fatalf("exit = %d, want 7; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	wantGo := []string{"repo: run ./cmd/harness branch rebase"}
	if got := f.calls(t, "go"); !equal(got, wantGo) {
		t.Errorf("go calls = %v, want %v", got, wantGo)
	}
	wantGit := []string{"repo: rebase --abort"}
	if got := f.calls(t, "git"); !equal(got, wantGit) {
		t.Errorf("git calls = %v, want %v", got, wantGit)
	}
	if !strings.Contains(stderr, "fake go: failed") {
		t.Errorf("stderr missing original failure:\n%s", stderr)
	}
}

func TestRebaseBeforeReviewCleanDoesNotAbort(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/rebase-before-review.sh")
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	wantGo := []string{"repo: run ./cmd/harness branch rebase"}
	if got := f.calls(t, "go"); !equal(got, wantGo) {
		t.Errorf("go calls = %v, want %v", got, wantGo)
	}
	if got := f.calls(t, "git"); len(got) != 0 {
		t.Errorf("git calls = %v, want none", got)
	}
}

func TestQuestionsAnsweredGate(t *testing.T) {
	f := newFixture(t)
	card := filepath.Join(f.root, "card.md")
	write(t, card, "## Questions\n\n- [x] What changes?\n  Answer: The navigator uses the laid-out size.\n", 0o644)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/questions-answered.sh", "HARNESS_CARD="+card)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	write(t, card, "## Questions\n\n- [ ] What changes?\n  Answer:\n", 0o644)
	_, stderr, exit = f.run(t, ".ai-harness/gates/questions-answered.sh", "HARNESS_CARD="+card)
	if exit == 0 || !strings.Contains(stderr, "still unticked") || !strings.Contains(stderr, "Answer is empty") {
		t.Fatalf("unanswered question: exit %d stderr %s", exit, stderr)
	}
}

func TestChildrenReadyGate(t *testing.T) {
	f := newFixture(t)
	card := filepath.Join(f.root, "card.md")
	write(t, card, `## Documents

None.

## Children

### Size the navigator
kind: defect
docs: no
depends_on: none
scope: Use the laid-out board size.
context: ui/src/navigator.js
`, 0o644)
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/children-ready.sh", "HARNESS_CARD="+card)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	write(t, card, `## Documents

docs/ui-ux.md gains the navigator rule.

## Children

### Size the navigator
kind: defect
docs: no
depends_on: none
scope: Use the laid-out board size.
context: ui/src/navigator.js
`, 0o644)
	_, stderr, exit = f.run(t, ".ai-harness/gates/children-ready.sh", "HARNESS_CARD="+card)
	if exit == 0 || !strings.Contains(stderr, "exactly one child must have docs: yes") {
		t.Fatalf("missing docs child: exit %d stderr %s", exit, stderr)
	}
	write(t, card, `## Documents

docs/ui-ux.md gains the navigator rule.

## Children

### Document the navigator rule
kind: gap
docs: yes
depends_on: none
scope: Write the navigator rule.
context: docs/ui-ux.md

### Size the navigator
kind: defect
docs: no
depends_on: Document the navigator rule
scope: Use the laid-out board size.
context: ui/src/navigator.js
`, 0o644)
	stdout, stderr, exit = f.run(t, ".ai-harness/gates/children-ready.sh", "HARNESS_CARD="+card)
	if exit != 0 || stdout != "children-ready ok: 2\n" {
		t.Fatalf("docs-first children: exit %d stdout %q stderr %s", exit, stdout, stderr)
	}
}

func TestChildrenReadyGateRejectsDocsChildDependency(t *testing.T) {
	f := newFixture(t)
	card := filepath.Join(f.root, "card.md")
	write(t, card, `## Documents

docs/ui-ux.md gains the navigator rule.

## Children

### Document the navigator rule
kind: gap
docs: yes
depends_on: Size the navigator
scope: Write the navigator rule.
context: docs/ui-ux.md

### Size the navigator
kind: defect
docs: no
depends_on: Document the navigator rule
scope: Use the laid-out board size.
context: ui/src/navigator.js
`, 0o644)
	_, stderr, exit := f.run(t, ".ai-harness/gates/children-ready.sh", "HARNESS_CARD="+card)
	if exit == 0 || !strings.Contains(stderr, "Document the navigator rule: a docs child must have depends_on: none") {
		t.Fatalf("docs child dependency: exit %d stderr %s", exit, stderr)
	}
}

func TestChildrenReadyGateRejectsSiblingCycle(t *testing.T) {
	f := newFixture(t)
	card := filepath.Join(f.root, "card.md")
	write(t, card, `## Documents

None.

## Children

### Size the navigator
kind: defect
docs: no
depends_on: Draw the navigator
scope: Use the laid-out board size.
context: ui/src/navigator.js

### Draw the navigator
kind: defect
docs: no
depends_on: Size the navigator
scope: Draw the navigator.
context: ui/src/navigator.js
`, 0o644)
	_, stderr, exit := f.run(t, ".ai-harness/gates/children-ready.sh", "HARNESS_CARD="+card)
	if exit == 0 || !strings.Contains(stderr, "children dependency cycle: Size the navigator → Draw the navigator → Size the navigator") {
		t.Fatalf("sibling cycle: exit %d stderr %s", exit, stderr)
	}
}

func TestEmitChildrenCreatesAndReuses(t *testing.T) {
	f := newFixture(t)
	const parent = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	type stored struct {
		id, title, column, parent string
		fields                    map[string]any
		revision                  int
	}
	var mu sync.Mutex
	cards := map[string]*stored{}
	posts, relationLookups := 0, 0
	postParent, postContent := "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		writeJSON := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		cardJSON := func(c *stored) map[string]any {
			out := map[string]any{
				"id": c.id, "title": c.title, "revision": c.revision, "fields": c.fields,
				"position": map[string]string{"column": c.column}, "children": []any{},
			}
			if c.parent != "" {
				out["parent"] = map[string]any{
					"id": c.parent, "title": "Idea", "board": "ideation",
					"column": "refine", "sub_column": "ready",
					"position": map[string]any{"column": "refine", "sub_column": "ready"},
				}
			} else {
				out["parent"] = nil
			}
			return out
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/boards":
			draft := []map[string]string{}
			plan := []map[string]string{}
			for _, c := range cards {
				ref := map[string]string{"id": c.id}
				if c.column == "draft" {
					draft = append(draft, ref)
				} else {
					plan = append(plan, ref)
				}
			}
			writeJSON(map[string]any{
				"projects": []any{
					map[string]any{
						"name": "acme/tools",
						"boards": []any{
							map[string]any{
								"id": "ideation",
								"columns": []any{
									map[string]any{"ready": []map[string]string{{"id": parent}}},
								},
							},
							map[string]any{
								"id":    "build",
								"draft": draft,
								"columns": []any{
									map[string]any{"ready": plan},
								},
							},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/cards/"+parent:
			relationLookups++
			kids := []map[string]any{}
			for _, c := range cards {
				if c.parent == parent {
					kids = append(kids, map[string]any{
						"id": c.id, "title": c.title, "board": "build", "column": c.column,
						"sub_column": "ready", "position": map[string]any{"column": c.column, "sub_column": "ready"},
					})
				}
			}
			writeJSON(map[string]any{"id": parent, "title": "Idea", "parent": nil, "children": kids})
		case r.Method == http.MethodPost && r.URL.Path == "/cards":
			var req struct{ Content, Parent string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode new card: %v", err)
			}
			posts++
			postParent, postContent = req.Parent, req.Content
			id := fmt.Sprintf("11111111-2222-3333-4444-%012d", posts)
			title := "Size the navigator"
			cards[id] = &stored{id: id, title: title, column: "draft", parent: req.Parent, revision: 1, fields: map[string]any{}}
			writeJSON(cardJSON(cards[id]))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/cards/"):
			id := strings.TrimPrefix(r.URL.Path, "/cards/")
			c := cards[id]
			if c == nil {
				http.NotFound(w, r)
				return
			}
			writeJSON(cardJSON(c))
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/content"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/cards/"), "/content")
			c := cards[id]
			c.revision++
			writeJSON(cardJSON(c))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/submit"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/cards/"), "/submit")
			c := cards[id]
			c.column = "plan"
			writeJSON(cardJSON(c))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	card := filepath.Join(f.root, "card.md")
	out := filepath.Join(f.root, "output.json")
	write(t, card, "---\nid: "+parent+"\n---\n\n## Children\n\n### Size the navigator\nkind: defect\ndocs: no\ndepends_on: none\nscope: Use the laid-out board size.\ncontext: ui/src/navigator.js\n", 0o644)
	addr := strings.TrimPrefix(srv.URL, "http://")
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/emit-children.sh", "HARNESS_CARD="+card, "HARNESS_OUTPUT="+out, "HARNESS_ADDR="+addr)
	if exit != 0 {
		t.Fatalf("first emit exit = %d; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var outJSON map[string]any
	if err := json.Unmarshal(raw, &outJSON); err != nil {
		t.Fatalf("decode output: %v: %s", err, raw)
	}
	if outJSON["summary"] != "emitted 1 children to build" || len(outJSON) != 1 {
		t.Fatalf("output = %s, want summary only with no facts.emitted", raw)
	}
	if postParent != parent {
		t.Errorf("POST parent = %q, want %q", postParent, parent)
	}
	if strings.Contains(postContent, "parent:") || strings.Contains(postContent, "Builds on:") {
		t.Errorf("rendered content carries parent or Builds on line:\n%s", postContent)
	}
	stdout, stderr, exit = f.run(t, ".ai-harness/gates/emit-children.sh", "HARNESS_CARD="+card, "HARNESS_OUTPUT="+out, "HARNESS_ADDR="+addr)
	if exit != 0 {
		t.Fatalf("retry emit exit = %d; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if posts != 1 {
		t.Fatalf("posts = %d, want 1", posts)
	}
	if relationLookups != 2 {
		t.Errorf("relation lookups = %d, want 2 (one per emit)", relationLookups)
	}
}

func TestEmitChildrenUsesTopLevelParent(t *testing.T) {
	f := newFixture(t)
	const parent = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	const childID = "11111111-2222-3333-4444-555555555555"
	var mu sync.Mutex
	gotParent, gotContent, revision, column := "", "", 1, "draft"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		writeJSON := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		card := map[string]any{
			"id": childID, "title": "Size the navigator", "revision": revision,
			"fields": map[string]any{}, "position": map[string]string{"column": column},
			"children": []any{},
			"parent": map[string]any{
				"id": parent, "title": "Idea", "board": "ideation",
				"column": "refine", "sub_column": "ready",
				"position": map[string]any{"column": "refine", "sub_column": "ready"},
			},
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/boards":
			writeJSON(map[string]any{"projects": []any{map[string]any{
				"name": "acme/tools",
				"boards": []any{
					map[string]any{"id": "ideation", "columns": []any{map[string]any{"ready": []map[string]string{{"id": parent}}}}},
					map[string]any{"id": "build", "draft": []map[string]string{}, "columns": []any{map[string]any{"ready": []map[string]string{}}}},
				},
			}}})
		case r.Method == http.MethodGet && r.URL.Path == "/cards/"+parent:
			writeJSON(map[string]any{"id": parent, "title": "Idea", "parent": nil, "children": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/cards":
			var req struct{ Content, Parent string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode new card: %v", err)
			}
			gotParent, gotContent = req.Parent, req.Content
			writeJSON(card)
		case r.Method == http.MethodGet && r.URL.Path == "/cards/"+childID:
			writeJSON(card)
		case r.Method == http.MethodPut && r.URL.Path == "/cards/"+childID+"/content":
			var req struct{ Content string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode edit: %v", err)
			}
			gotContent = req.Content
			revision++
			card["revision"] = revision
			writeJSON(card)
		case r.Method == http.MethodPost && r.URL.Path == "/cards/"+childID+"/submit":
			column = "plan"
			card["position"] = map[string]string{"column": column}
			writeJSON(card)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	card := filepath.Join(f.root, "card.md")
	out := filepath.Join(f.root, "output.json")
	write(t, card, "---\nid: "+parent+"\n---\n\n## Children\n\n### Size the navigator\nkind: defect\ndocs: no\ndepends_on: none\nscope: Use the laid-out board size.\ncontext: ui/src/navigator.js\n", 0o644)
	addr := strings.TrimPrefix(srv.URL, "http://")
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/emit-children.sh", "HARNESS_CARD="+card, "HARNESS_OUTPUT="+out, "HARNESS_ADDR="+addr)
	if exit != 0 {
		t.Fatalf("emit exit = %d; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if gotParent != parent {
		t.Errorf("POST parent = %q, want %q", gotParent, parent)
	}
	if strings.Contains(gotContent, "parent:") || strings.Contains(gotContent, "Builds on:") {
		t.Errorf("rendered content still carries parent or Builds on line:\n%s", gotContent)
	}
	if !strings.Contains(gotContent, "kind: defect") || !strings.Contains(gotContent, "depends_on: []") {
		t.Errorf("rendered content = %q", gotContent)
	}
}

func TestEmitChildrenOmitsFactsEmitted(t *testing.T) {
	f := newFixture(t)
	const parent = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	const childID = "11111111-2222-3333-4444-555555555555"
	var mu sync.Mutex
	revision, column, posts, updates, submits, relationLookups := 1, "closed", 0, 0, 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		writeJSON := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		card := map[string]any{
			"id": childID, "title": "Size the navigator", "revision": revision,
			"fields": map[string]any{}, "position": map[string]string{"column": column},
			"children": []any{},
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/boards":
			writeJSON(map[string]any{"projects": []any{map[string]any{
				"name": "acme/tools",
				"boards": []any{
					map[string]any{"id": "ideation", "columns": []any{map[string]any{"ready": []map[string]string{{"id": parent}}}}},
					map[string]any{"id": "build", "draft": []map[string]string{}, "columns": []any{map[string]any{"ready": []map[string]string{}}}},
				},
			}}})
		case r.Method == http.MethodGet && r.URL.Path == "/cards/"+parent:
			relationLookups++
			writeJSON(map[string]any{"id": parent, "title": "Idea", "parent": nil, "children": []any{map[string]any{
				"id": childID, "title": "Size the navigator", "board": "build", "column": column,
				"sub_column": "ready", "position": map[string]any{"column": column, "sub_column": "ready"},
			}}})
		case r.Method == http.MethodPost && r.URL.Path == "/cards":
			posts++
			http.Error(w, "must reuse relation child", http.StatusInternalServerError)
		case r.Method == http.MethodGet && r.URL.Path == "/cards/"+childID:
			writeJSON(card)
		case r.Method == http.MethodPut && r.URL.Path == "/cards/"+childID+"/content":
			updates++
			revision++
			card["revision"] = revision
			writeJSON(card)
		case r.Method == http.MethodPost && r.URL.Path == "/cards/"+childID+"/submit":
			submits++
			column = "plan"
			card["position"] = map[string]string{"column": column}
			writeJSON(card)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	card := filepath.Join(f.root, "card.md")
	out := filepath.Join(f.root, "output.json")
	write(t, card, "---\nid: "+parent+"\n---\n\n## Children\n\n### Size the navigator\nkind: defect\ndocs: no\ndepends_on: none\nscope: Use the laid-out board size.\ncontext: ui/src/navigator.js\n", 0o644)
	addr := strings.TrimPrefix(srv.URL, "http://")
	stdout, stderr, exit := f.run(t, ".ai-harness/gates/emit-children.sh", "HARNESS_CARD="+card, "HARNESS_OUTPUT="+out, "HARNESS_ADDR="+addr)
	if exit != 0 {
		t.Fatalf("emit exit = %d; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
	}
	if posts != 0 {
		t.Errorf("posts = %d, want 0 (relation child reused)", posts)
	}
	if relationLookups != 1 || updates != 0 || submits != 0 {
		t.Errorf("relation lookups = %d, updates = %d, submits = %d; want 1, 0, 0 (closed child is untouched)", relationLookups, updates, submits)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode output: %v: %s", err, raw)
	}
	if !reflect.DeepEqual(got, map[string]any{"summary": "emitted 1 children to build"}) {
		t.Errorf("output = %s, want summary only with no facts.emitted", raw)
	}
}

func TestRunnerTestAndUITestFailWithoutBun(t *testing.T) {
	cases := []struct {
		name    string
		script  string
		changed string
		msg     string
	}{
		{"runner", ".ai-harness/gates/runner-test.sh", "runner/src/session.ts", "runner/ changed but bun is not on PATH"},
		{"ui", ".ai-harness/gates/ui-test.sh", "ui/src/main.js", "ui/ changed but bun is not on PATH"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if err := os.Remove(filepath.Join(f.bin, "bun")); err != nil {
				t.Fatalf("remove bun stub: %v", err)
			}
			_, stderr, exit := f.run(t, tc.script, "FAKE_GIT_CHANGED="+tc.changed)
			if exit != 1 {
				t.Fatalf("exit = %d, want 1; stderr:\n%s", exit, stderr)
			}
			if !strings.Contains(stderr, tc.msg) {
				t.Errorf("stderr missing %q:\n%s", tc.msg, stderr)
			}
		})
	}
}
