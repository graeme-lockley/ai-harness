// Package testgit builds local bare git repositories for tests. Production code never imports it.
package testgit

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// HarnessFiles is a minimal ai-harness project tree.
var HarnessFiles = map[string]string{
	".ai-harness/harness.yaml":            "integration: branch\nboards:\n  - { id: build, priority: 1 }\n",
	".ai-harness/boards/build.board.yaml": "id: build\nversion: 1\nentry: intake\ncolumns:\n  - id: intake\n    wip: unlimited\n    action: { type: human }\n",
	".ai-harness/templates/story.md":      "---\nid: story\nversion: 1\nfields:\n  - { name: estimate, type: enum, values: [s, m, l] }\nsections:\n  - { heading: Scope }\n---\n## Scope\n\n",
}

// Bare creates a bare repository whose branch holds files, and returns its path.
func Bare(t testing.TB, branch string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	bare := filepath.Join(root, "remote.git")
	Run(t, root, "init", "-b", branch, work)
	for name, body := range files {
		Write(t, filepath.Join(work, name), body)
	}
	Run(t, work, "add", "-A")
	Run(t, work, "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "init")
	Run(t, root, "clone", "--bare", work, bare)
	return bare
}

// Commit pushes a new file to branch of the bare repository.
func Commit(t testing.TB, bare, branch, name, body string) {
	t.Helper()
	work := filepath.Join(t.TempDir(), "work")
	Run(t, "", "clone", "--branch", branch, bare, work)
	Write(t, filepath.Join(work, name), body)
	Run(t, work, "add", "-A")
	Run(t, work, "-c", "commit.gpgsign=false", "commit", "-m", "update")
	Run(t, work, "push", "origin", branch)
}

// Write writes a file, creating parent directories.
func Write(t testing.TB, path, body string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(body), 0o644))
}

// Run runs git in dir with a fixed identity, failing the test on error.
func Run(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%v", err)
	}
}
