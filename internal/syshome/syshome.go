// Package syshome resolves $SYSTEM_HOME and its directory layout (Conceptual Topology).
package syshome

import (
	"fmt"
	"os"
	"path/filepath"
)

var (
	userHomeDir = os.UserHomeDir
	mkdirAll    = os.MkdirAll
)

// Layout is the harness root and the paths beneath it.
type Layout struct {
	Root string
}

func (l Layout) StoreDir() string      { return filepath.Join(l.Root, "store") }
func (l Layout) StoreDB() string       { return filepath.Join(l.StoreDir(), "harness.db") }
func (l Layout) ReposDir() string      { return filepath.Join(l.Root, "repos") }
func (l Layout) WorkspacesDir() string { return filepath.Join(l.Root, "workspaces") }
func (l Layout) RunsDir() string       { return filepath.Join(l.Root, "runs") }
func (l Layout) SkillsDir() string     { return filepath.Join(l.Root, "skills") }
func (l Layout) LogsDir() string       { return filepath.Join(l.Root, "logs") }
func (l Layout) ServerLog() string     { return filepath.Join(l.LogsDir(), "server.log") }
func (l Layout) RestartLog() string    { return filepath.Join(l.LogsDir(), "restart.log") }

// Resolve picks the root: explicit flag, else $SYSTEM_HOME, else ~/.ai-harness.
func Resolve(flag string, getenv func(string) string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	if v := getenv("SYSTEM_HOME"); v != "" {
		return v, nil
	}
	home, err := userHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve SYSTEM_HOME: %w", err)
	}
	return filepath.Join(home, ".ai-harness"), nil
}

// Ensure creates the layout directories under root.
func Ensure(root string) (Layout, error) {
	l := Layout{Root: root}
	for _, dir := range []string{l.StoreDir(), l.ReposDir(), l.WorkspacesDir(), l.RunsDir(), l.SkillsDir(), l.LogsDir()} {
		if err := mkdirAll(dir, 0o755); err != nil {
			return Layout{}, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return l, nil
}
