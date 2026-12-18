package gitclient

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

func TestCloneAndPull(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "repos", "acme", "tools")

	var g Git = Exec{}
	if err := g.Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ai-harness", "harness.yaml")); err != nil {
		t.Fatalf("clone missing files: %v", err)
	}

	testgit.Commit(t, bare, "main", "NEW.md", "new")
	if err := g.Pull(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "NEW.md")); err != nil {
		t.Fatalf("pull did not fast-forward: %v", err)
	}
}

func TestClone_NoMainBranch(t *testing.T) {
	bare := testgit.Bare(t, "trunk", testgit.HarnessFiles)
	err := Exec{}.Clone(context.Background(), bare, filepath.Join(t.TempDir(), "x"))
	if err == nil {
		t.Fatal("expected clone of a repo without main to fail")
	}
}

func TestPull_NotARepo(t *testing.T) {
	if err := (Exec{}).Pull(context.Background(), t.TempDir()); err == nil {
		t.Fatal("expected pull outside a repo to fail")
	}
}
