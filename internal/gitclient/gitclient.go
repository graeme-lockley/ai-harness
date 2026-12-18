// Package gitclient runs the git commands the server needs on `repos/` clones.
package gitclient

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Git is the subset of git the project registry uses.
type Git interface {
	// Clone clones remote's main branch into dir. It fails if the remote has no main.
	Clone(ctx context.Context, remote, dir string) error
	// Pull fast-forwards dir's main from origin.
	Pull(ctx context.Context, dir string) error
}

// Exec runs the git binary on the host, using the host's credentials.
type Exec struct{}

func (Exec) Clone(ctx context.Context, remote, dir string) error {
	return run(ctx, "", "clone", "--branch", "main", "--", remote, dir)
}

func (Exec) Pull(ctx context.Context, dir string) error {
	return run(ctx, dir, "pull", "--ff-only", "origin", "main")
}

func run(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
