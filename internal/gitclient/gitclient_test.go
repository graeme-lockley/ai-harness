package gitclient

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

func TestCloneAndPull(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "repos", "acme", "tools")

	var buf bytes.Buffer
	var g Git = Exec{Log: slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	commit, err := g.Clone(ctx, bare, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit) != 40 {
		t.Errorf("clone commit = %q", commit)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ai-harness", "harness.yaml")); err != nil {
		t.Fatalf("clone missing files: %v", err)
	}

	from, to, err := g.Pull(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if from != commit || to != commit {
		t.Errorf("up-to-date pull from=%q to=%q, want %q", from, to, commit)
	}

	testgit.Commit(t, bare, "main", "NEW.md", "new")
	from, to, err = g.Pull(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if from != commit || to == commit || len(to) != 40 {
		t.Errorf("changed pull from=%q to=%q", from, to)
	}
	if _, err := os.Stat(filepath.Join(dir, "NEW.md")); err != nil {
		t.Fatalf("pull did not fast-forward: %v", err)
	}

	out := buf.String()
	for _, want := range []string{`"msg":"git"`, `"level":"DEBUG"`, "clone --branch main -- " + bare, "pull --ff-only origin main", "rev-parse HEAD"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
}

func TestClone_NoMainBranch(t *testing.T) {
	bare := testgit.Bare(t, "trunk", testgit.HarnessFiles)
	if _, err := (Exec{}).Clone(context.Background(), bare, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("expected clone of a repo without main to fail")
	}
}

func TestPull_NotARepo(t *testing.T) {
	if _, _, err := (Exec{}).Pull(context.Background(), t.TempDir()); err == nil {
		t.Fatal("expected pull outside a repo to fail")
	}
}

func TestPull_RemoteGone(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "clone")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(bare); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (Exec{}).Pull(ctx, dir); err == nil {
		t.Fatal("expected pull from a missing remote to fail")
	}
}

// failRevParse makes the nth rev-parse call fail.
func failRevParse(t *testing.T, n int) {
	orig := runGit
	t.Cleanup(func() { runGit = orig })
	calls := 0
	runGit = func(ctx context.Context, log *slog.Logger, dir string, args ...string) (string, error) {
		if args[0] == "rev-parse" {
			calls++
			if calls == n {
				return "", errors.New("rev-parse failed")
			}
		}
		return orig(ctx, log, dir, args...)
	}
}

func TestFreshen(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "ws1")
	g := Exec{}
	if _, err := g.Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(dir, ".ai-harness", "harness.yaml"), "dirty")
	testgit.Write(t, filepath.Join(dir, "scratch.txt"), "untracked")
	testgit.Commit(t, bare, "main", "NEW.md", "new")
	testgit.Run(t, bare, "branch", "feature", "main")
	testgit.Commit(t, bare, "feature", "FEATURE.md", "feature")

	commit, err := g.Freshen(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(testgit.Run(t, bare, "rev-parse", "main")); commit != want {
		t.Errorf("freshen main = %q, want %q", commit, want)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, ".ai-harness", "harness.yaml")); string(body) == "dirty" {
		t.Error("local change survived freshen")
	}
	if _, err := os.Stat(filepath.Join(dir, "scratch.txt")); !os.IsNotExist(err) {
		t.Errorf("untracked file survived freshen: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "NEW.md")); err != nil {
		t.Errorf("freshen did not take origin's main: %v", err)
	}

	commit, err = g.Freshen(ctx, dir, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(testgit.Run(t, bare, "rev-parse", "feature")); commit != want {
		t.Errorf("freshen feature = %q, want %q", commit, want)
	}
	if _, err := g.Freshen(ctx, dir, "missing"); err == nil {
		t.Error("expected freshen of a missing branch to fail")
	}
}

func TestFreshen_RevParseError(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "x")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	failRevParse(t, 1)
	if _, err := (Exec{}).Freshen(ctx, dir, "main"); err == nil {
		t.Fatal("expected error")
	}
}

func TestClone_RevParseError(t *testing.T) {
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	failRevParse(t, 1)
	if _, err := (Exec{}).Clone(context.Background(), bare, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("expected error")
	}
}

func TestPull_RevParseAfterError(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "x")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	failRevParse(t, 2)
	if _, _, err := (Exec{}).Pull(ctx, dir); err == nil {
		t.Fatal("expected error")
	}
}
