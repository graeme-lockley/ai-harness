// Package gitclient runs the git commands the server needs on `repos/` clones.
package gitclient

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
)

// Git is the subset of git the project registry uses.
type Git interface {
	// Clone clones remote's main branch into dir and returns the commit checked out.
	// It fails if the remote has no main.
	Clone(ctx context.Context, remote, dir string) (commit string, err error)
	// Pull fast-forwards dir's main from origin and returns HEAD before and after.
	Pull(ctx context.Context, dir string) (from, to string, err error)
}

// Exec runs the git binary on the host, using the host's credentials.
// Log, when set, receives each git command line at DEBUG.
type Exec struct {
	Log *slog.Logger
}

var runGit = run

func (e Exec) Clone(ctx context.Context, remote, dir string) (string, error) {
	if _, err := runGit(ctx, e.Log, "", "clone", "--branch", "main", "--", remote, dir); err != nil {
		return "", err
	}
	return runGit(ctx, e.Log, dir, "rev-parse", "HEAD")
}

func (e Exec) Pull(ctx context.Context, dir string) (string, string, error) {
	from, err := runGit(ctx, e.Log, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", "", err
	}
	if _, err := runGit(ctx, e.Log, dir, "pull", "--ff-only", "origin", "main"); err != nil {
		return "", "", err
	}
	to, err := runGit(ctx, e.Log, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", "", err
	}
	return from, to, nil
}

// Freshen discards everything local in the clone at dir — changes, untracked and ignored
// files — and checks out origin's branch as it is now, returning the commit.
func (e Exec) Freshen(ctx context.Context, dir, branch string) (string, error) {
	for _, args := range [][]string{
		{"fetch", "--prune", "origin"},
		{"reset", "--hard"},
		{"clean", "-fdx"},
		{"checkout", "-B", branch, "origin/" + branch},
	} {
		if _, err := runGit(ctx, e.Log, dir, args...); err != nil {
			return "", err
		}
	}
	return runGit(ctx, e.Log, dir, "rev-parse", "HEAD")
}

func run(ctx context.Context, log *slog.Logger, dir string, args ...string) (string, error) {
	if log != nil {
		log.DebugContext(ctx, "git", "dir", dir, "args", strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
