package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

// branchRepo is a bare remote whose main has f, and a clone on branch card with one commit.
func branchRepo(t *testing.T) (bare, dir string) {
	t.Helper()
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
		t.Setenv(k, v)
	}
	bare = testgit.Bare(t, "main", map[string]string{"f": "base\n"})
	dir = filepath.Join(t.TempDir(), "ws")
	testgit.Run(t, "", "clone", bare, dir)
	testgit.Run(t, dir, "checkout", "-b", "card")
	testgit.Write(t, filepath.Join(dir, "CARD.md"), "card\n")
	testgit.Run(t, dir, "add", "-A")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "card work")
	return bare, dir
}

func runBranch(env map[string]string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"branch"}, args...), nil, &stdout, &stderr, func(k string) string { return env[k] }, nil)
	return code, stdout.String(), stderr.String()
}

func TestRun_BranchCheck(t *testing.T) {
	bare, dir := branchRepo(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other\n")
	env := map[string]string{"HARNESS_FACTS": `{"branch":"card"}`}
	if code, out, errOut := runBranch(env, "check", "--dir", dir); code != 0 || out != "" {
		t.Errorf("clean check = %d %q %q", code, out, errOut)
	}
	// With no facts the branch comes from the clone's checked-out branch.
	if code, out, errOut := runBranch(nil, "check", "--dir", dir); code != 0 || out != "" {
		t.Errorf("clean check with current branch = %d %q %q", code, out, errOut)
	}
}

func TestRun_BranchCheckConflicts(t *testing.T) {
	bare, dir := branchRepo(t)
	testgit.Write(t, filepath.Join(dir, "f"), "card side\n")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-am", "card f")
	testgit.Commit(t, bare, "main", "f", "main side\n")
	env := map[string]string{"HARNESS_FACTS": `{"branch":"card"}`}
	want := "conflicts with origin/main in: f\n"
	if code, out, errOut := runBranch(env, "check", "--dir", dir); code != 1 || out != want {
		t.Errorf("conflicting check = %d %q %q", code, out, errOut)
	}
	if code, out, errOut := runBranch(nil, "check", "--branch", "card", "--dir", dir); code != 1 || out != want {
		t.Errorf("conflicting check with --branch = %d %q %q", code, out, errOut)
	}
}

func TestRun_BranchRebase(t *testing.T) {
	bare, dir := branchRepo(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other\n")
	env := map[string]string{"HARNESS_FACTS": `{"branch":"card"}`}
	code, out, errOut := runBranch(env, "rebase", "--dir", dir)
	if code != 0 {
		t.Fatalf("rebase = %d %q %q", code, out, errOut)
	}
	tip := strings.TrimSpace(testgit.Run(t, bare, "rev-parse", "refs/heads/card"))
	if want := "rebased card onto origin/main at " + tip + "\n"; out != want {
		t.Errorf("rebase output = %q, want %q", out, want)
	}
	if got := strings.TrimSpace(testgit.Run(t, bare, "rev-parse", "refs/heads/card~1")); got != strings.TrimSpace(testgit.Run(t, bare, "rev-parse", "refs/heads/main")) {
		t.Error("rebased card is not on top of origin/main")
	}
}

func TestRun_BranchRebaseConflict(t *testing.T) {
	bare, dir := branchRepo(t)
	testgit.Write(t, filepath.Join(dir, "f"), "card side\n")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-am", "card f")
	testgit.Commit(t, bare, "main", "f", "main side\n")
	env := map[string]string{"HARNESS_FACTS": `{"branch":"card"}`}
	code, out, errOut := runBranch(env, "rebase", "--dir", dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "conflicts in: f") {
		t.Errorf("conflicting rebase = %d %q %q", code, out, errOut)
	}
}

func TestRun_BranchRefusesMain(t *testing.T) {
	for _, sub := range []string{"check", "rebase"} {
		env := map[string]string{"HARNESS_FACTS": `{"branch":"main"}`}
		code, _, errOut := runBranch(env, sub, "--dir", t.TempDir())
		if code != 2 || !strings.Contains(errOut, "refusing to run branch "+sub+" on main") {
			t.Errorf("%s on main = %d %q", sub, code, errOut)
		}
	}
}

func TestRun_BranchUnknownFlag(t *testing.T) {
	if code, _, errOut := runBranch(nil, "check", "--nope"); code != 2 || !strings.Contains(errOut, "unknown argument: --nope") {
		t.Errorf("unknown flag = %d %q", code, errOut)
	}
}

func TestRun_BranchNoFacts(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		args []string
		msg  string
	}{
		{"no repo", nil, []string{"check", "--dir", t.TempDir()}, "cannot be read"},
		{"facts not JSON", map[string]string{"HARNESS_FACTS": "not json"}, []string{"check", "--dir", t.TempDir()}, "cannot be read"},
		{"facts without branch", map[string]string{"HARNESS_FACTS": "{}"}, []string{"check", "--dir", t.TempDir()}, "cannot be read"},
		{"no subcommand", nil, nil, "Usage: harness branch"},
		{"unknown subcommand", nil, []string{"nope"}, "Usage: harness branch"},
		{"extra argument", nil, []string{"check", "extra"}, "Usage: harness branch"},
	}
	for _, tc := range cases {
		if code, _, errOut := runBranch(tc.env, tc.args...); code != 2 || !strings.Contains(errOut, tc.msg) {
			t.Errorf("%s: %d %q", tc.name, code, errOut)
		}
	}
}

func TestRun_BranchNotFound(t *testing.T) {
	_, dir := branchRepo(t)
	env := map[string]string{"HARNESS_FACTS": `{"branch":"nope"}`}
	if code, _, errOut := runBranch(env, "check", "--dir", dir); code != 2 || !strings.Contains(errOut, "branch nope is not in the workspace") {
		t.Errorf("unknown branch check = %d %q", code, errOut)
	}
}
