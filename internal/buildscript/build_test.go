// Package buildscript holds the tests that pin the behaviour of scripts/build.sh. It has no
// non-test file, so it adds no statements to the coverage gate.
package buildscript

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// goStub writes a placeholder at -o <path> and succeeds.
const goStub = `#!/usr/bin/env bash
while [ $# -gt 0 ]; do
  if [ "$1" = "-o" ]; then
    shift
    mkdir -p "$(dirname "$1")"
    : > "$1"
    exit 0
  fi
  shift
done
exit 0
`

// bunStub leaves a Bun-shaped compile temp file in the current directory, then writes the
// outfile or fails with 42 when FAKE_BUN_FAIL_DIR names the current directory.
const bunStub = `#!/usr/bin/env bash
if [ "${1:-}" = "build" ] && [ "${2:-}" = "--compile" ]; then
  shift 2
  outfile=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --outfile) outfile="$2"; shift 2 ;;
      *) shift ;;
    esac
  done
  : > ".deadbeefdeadbeef-00000000.bun-build"
  if [ "${FAKE_BUN_FAIL_DIR:-}" = "$(basename "$PWD")" ]; then
    echo "fake bun: compile failed in $PWD" >&2
    exit 42
  fi
  mkdir -p "$(dirname "$outfile")"
  : > "$outfile"
  exit 0
fi
exit 0
`

type fixture struct {
	root    string
	out     string
	outside string
	bin     string
	script  string
}

// newFixture copies scripts/build.sh into a temp repo with cmd/, runner/ and ui/ trees,
// sentinel files and a sibling directory outside the repo root.
func newFixture(t *testing.T) fixture {
	t.Helper()
	tmp := t.TempDir()
	root := filepath.Join(tmp, "repo")
	f := fixture{
		root:    root,
		out:     filepath.Join(tmp, "out"),
		outside: filepath.Join(tmp, "outside"),
		bin:     filepath.Join(tmp, "bin"),
		script:  filepath.Join(root, "scripts", "build.sh"),
	}
	src, err := os.ReadFile(filepath.Join("..", "..", "scripts", "build.sh"))
	if err != nil {
		t.Fatalf("read build.sh: %v", err)
	}
	write(t, f.script, string(src), 0o755)
	for _, dir := range []string{"cmd/harness", "cmd/server", "runner", "ui/src"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	write(t, filepath.Join(root, "runner", "keep.bun-build"), "keep", 0o644)
	write(t, filepath.Join(root, "runner", ".keep"), "keep", 0o644)
	write(t, filepath.Join(root, "ui", "src", "app.js"), "// app", 0o644)
	write(t, filepath.Join(f.outside, ".outside-00000000.bun-build"), "outside", 0o644)
	write(t, filepath.Join(f.bin, "go"), goStub, 0o755)
	write(t, filepath.Join(f.bin, "bun"), bunStub, 0o755)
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

// run executes the copied build script with stubbed go/bun and a minimal environment.
func (f fixture) run(t *testing.T, extraEnv ...string) (stdout, stderr string, exit int) {
	t.Helper()
	cmd := exec.Command("bash", f.script, f.out)
	cmd.Dir = f.root
	cmd.Env = append([]string{
		"PATH=" + f.bin + ":/usr/bin:/bin:/usr/sbin:/sbin",
	}, extraEnv...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	exit = 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run build script: %v", err)
		}
		exit = exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), exit
}

// temps lists any hidden bun-build temp files directly inside dir.
func temps(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".*.bun-build"))
	if err != nil {
		t.Fatalf("glob %s: %v", dir, err)
	}
	return matches
}

func (f fixture) assertClean(t *testing.T) {
	t.Helper()
	for _, dir := range []string{filepath.Join(f.root, "runner"), filepath.Join(f.root, "ui")} {
		if got := temps(t, dir); len(got) != 0 {
			t.Errorf("bun temp files left in %s: %v", dir, got)
		}
	}
	if _, err := os.Stat(filepath.Join(f.outside, ".outside-00000000.bun-build")); err != nil {
		t.Errorf("outside temp file was removed: %v", err)
	}
	for _, keep := range []string{
		filepath.Join(f.root, "runner", "keep.bun-build"),
		filepath.Join(f.root, "runner", ".keep"),
		filepath.Join(f.root, "ui", "src", "app.js"),
	} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("sentinel %s was removed: %v", keep, err)
		}
	}
}

func TestBuildRemovesBunTempFilesOnSuccess(t *testing.T) {
	f := newFixture(t)
	stdout, stderr, exit := f.run(t)
	if exit != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", exit, stderr)
	}
	for _, name := range []string{"harness", "harness-server", "harness-runner", "harness-ui"} {
		want := filepath.Join(f.out, name)
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
		if _, err := os.Stat(want); err != nil {
			t.Errorf("missing output binary %s: %v", want, err)
		}
	}
	f.assertClean(t)
}

func TestBuildCleansStaleTempsAndLeavesOthers(t *testing.T) {
	t.Run("stale temps", func(t *testing.T) {
		f := newFixture(t)
		write(t, filepath.Join(f.root, "runner", ".aaaaaaaaaaaaaaaa-00000000.bun-build"), "stale", 0o755)
		write(t, filepath.Join(f.root, "ui", ".bbbbbbbbbbbbbbbb-00000000.bun-build"), "stale", 0o755)
		stdout, stderr, exit := f.run(t)
		if exit != 0 {
			t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		f.assertClean(t)
	})
	t.Run("fresh tree", func(t *testing.T) {
		f := newFixture(t)
		stdout, stderr, exit := f.run(t)
		if exit != 0 {
			t.Fatalf("exit = %d, want 0; stdout:\n%s\nstderr:\n%s", exit, stdout, stderr)
		}
		f.assertClean(t)
	})
}

func TestBuildPreservesExitCodeAndCleansWhenRunnerCompileFails(t *testing.T) {
	f := newFixture(t)
	_, stderr, exit := f.run(t, "FAKE_BUN_FAIL_DIR=runner")
	if exit != 42 {
		t.Fatalf("exit = %d, want 42; stderr:\n%s", exit, stderr)
	}
	if !strings.Contains(stderr, "fake bun: compile failed in "+filepath.Join(f.root, "runner")) {
		t.Errorf("stderr missing stub failure message:\n%s", stderr)
	}
	if _, err := os.Stat(filepath.Join(f.out, "harness-runner")); !os.IsNotExist(err) {
		t.Errorf("harness-runner should not exist when its compile fails (err=%v)", err)
	}
	f.assertClean(t)
}

func TestBuildCleansEarlierTempsWhenUIFails(t *testing.T) {
	f := newFixture(t)
	_, stderr, exit := f.run(t, "FAKE_BUN_FAIL_DIR=ui")
	if exit != 42 {
		t.Fatalf("exit = %d, want 42; stderr:\n%s", exit, stderr)
	}
	if !strings.Contains(stderr, "fake bun: compile failed in "+filepath.Join(f.root, "ui")) {
		t.Errorf("stderr missing UI stub failure message:\n%s", stderr)
	}
	if _, err := os.Stat(filepath.Join(f.out, "harness-ui")); !os.IsNotExist(err) {
		t.Errorf("harness-ui should not exist when its compile fails (err=%v)", err)
	}
	f.assertClean(t)
}
