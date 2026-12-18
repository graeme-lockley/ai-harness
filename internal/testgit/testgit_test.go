package testgit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBareAndCommit(t *testing.T) {
	bare := Bare(t, "main", HarnessFiles)
	Commit(t, bare, "main", "README.md", "hi")
	out := Run(t, bare, "log", "--oneline", "main")
	if n := len(strings.Split(strings.TrimSpace(out), "\n")); n != 2 {
		t.Fatalf("commits = %d, want 2\n%s", n, out)
	}
}

type fakeTB struct {
	testing.TB
	failed bool
}

func (f *fakeTB) Helper()                       {}
func (f *fakeTB) Fatalf(string, ...interface{}) { f.failed = true }

func TestRunFailureFailsTest(t *testing.T) {
	f := &fakeTB{}
	Run(f, t.TempDir(), "not-a-git-command")
	if !f.failed {
		t.Fatal("expected Fatalf")
	}
}

func TestMustFailureFailsTest(t *testing.T) {
	f := &fakeTB{}
	must(f, errors.New("x"))
	if !f.failed {
		t.Fatal("expected Fatalf")
	}
}

func TestWrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "b.txt")
	Write(t, p, "x")
	if b, err := os.ReadFile(p); err != nil || string(b) != "x" {
		t.Fatalf("read %q, %v", b, err)
	}
}
