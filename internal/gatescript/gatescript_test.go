// Package gatescript holds the tests that pin the behaviour of the board gate shell scripts.
// It has no non-test file, so it adds no statements to the coverage gate.
package gatescript

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// goStub logs the call, writes a 100%-coverage profile for `go test`, and prints a
// passing total for `go tool cover -func`.
const goStub = `#!/usr/bin/env bash
printf 'go %s: %s\n' "$(basename "$PWD")" "$*" >> "$FAKE_LOG"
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
const gitStub = `#!/usr/bin/env bash
printf 'git %s: %s\n' "$(basename "$PWD")" "$*" >> "$FAKE_LOG"
if [ "${1:-}" = "diff" ]; then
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
		".ai-harness/gates/runner-test.sh",
		".ai-harness/gates/ui-test.sh",
		".ai-harness/gates/harness-env.sh",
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
		if strings.Contains(call, ": test ./...") {
			foundTest = true
		}
	}
	if !foundTest {
		t.Fatalf("coverage gate did not run go test ./...; go calls: %v", goCalls)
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
