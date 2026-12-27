package syshome

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "SYSTEM_HOME" {
				return v
			}
			return ""
		}
	}

	if got, _ := Resolve("/flag", env("/env")); got != "/flag" {
		t.Errorf("flag: got %q", got)
	}
	if got, _ := Resolve("", env("/env")); got != "/env" {
		t.Errorf("env: got %q", got)
	}

	orig := userHomeDir
	t.Cleanup(func() { userHomeDir = orig })

	userHomeDir = func() (string, error) { return "/home/op", nil }
	if got, _ := Resolve("", env("")); got != filepath.Join("/home/op", ".ai-harness") {
		t.Errorf("default: got %q", got)
	}

	userHomeDir = func() (string, error) { return "", errors.New("no home") }
	if _, err := Resolve("", env("")); err == nil {
		t.Error("expected error when home is unknown")
	}
}

func TestEnsure(t *testing.T) {
	root := t.TempDir()
	l, err := Ensure(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{l.StoreDir(), l.ReposDir(), l.WorkspacesDir(), l.RunsDir(), l.SkillsDir(), l.LogsDir()} {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Errorf("%s not created: %v", dir, err)
		}
	}
	if l.SkillsDir() != filepath.Join(root, "skills") {
		t.Errorf("SkillsDir = %q", l.SkillsDir())
	}
	if l.StoreDB() != filepath.Join(root, "store", "harness.db") {
		t.Errorf("StoreDB = %q", l.StoreDB())
	}
	if l.ServerLog() != filepath.Join(root, "logs", "server.log") {
		t.Errorf("ServerLog = %q", l.ServerLog())
	}
	if l.RestartLog() != filepath.Join(root, "logs", "restart.log") {
		t.Errorf("RestartLog = %q", l.RestartLog())
	}
}

func TestEnsure_Error(t *testing.T) {
	orig := mkdirAll
	t.Cleanup(func() { mkdirAll = orig })
	mkdirAll = func(string, os.FileMode) error { return errors.New("denied") }
	if _, err := Ensure(t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}
