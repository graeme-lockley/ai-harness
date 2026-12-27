// Package gitclient runs the git commands the server needs on `repos/` clones.
package gitclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
)

// Git is the subset of git the project registry and report service use.
type Git interface {
	// Clone clones remote's main branch into dir and returns the commit checked out.
	// It fails if the remote has no main.
	Clone(ctx context.Context, remote, dir string) (commit string, err error)
	// Pull fast-forwards dir's main from origin and returns HEAD before and after.
	Pull(ctx context.Context, dir string) (from, to string, err error)
	// RemoteMain reports whether remote has a refs/heads/main branch. It only reads.
	RemoteMain(ctx context.Context, remote string) (bool, error)
	// CommitsTouching lists commits on refs/heads/main in [from, to) touching paths.
	CommitsTouching(ctx context.Context, dir string, from, to time.Time, paths ...string) ([]PathCommit, error)
}

// PathCommit is one commit on main and the changed paths a history query selected.
type PathCommit struct {
	SHA     string
	At      time.Time
	Subject string
	Paths   []string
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

// RemoteMain reports whether remote has a refs/heads/main branch, using git ls-remote so the
// repository is never cloned. An empty repository or missing ref is false with no error.
func (e Exec) RemoteMain(ctx context.Context, remote string) (bool, error) {
	out, err := runGit(ctx, e.Log, "", "ls-remote", "--heads", "--", remote, "refs/heads/main")
	if err != nil {
		return false, errors.New(githubrepo.RedactText(err.Error()))
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "refs/heads/main" {
			return true, nil
		}
	}
	return false, nil
}

// RemoteHasMain reports whether remote has refs/heads/main using git ls-remote --exit-code, so
// the repository is neither cloned nor fetched.
func (e Exec) RemoteHasMain(ctx context.Context, remote string) (bool, error) {
	out, err := runGit(ctx, e.Log, "", "ls-remote", "--exit-code", "--heads", "--", remote, "refs/heads/main")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 2 && strings.TrimSpace(out) == "" {
			return false, nil
		}
		return false, errors.New(githubrepo.RedactText(err.Error()))
	}
	return true, nil
}

// FetchOrigin fetches and prunes origin without touching the working tree or local branches.
func (e Exec) FetchOrigin(ctx context.Context, dir string) error {
	_, err := runGit(ctx, e.Log, dir, "fetch", "--prune", "origin")
	return err
}

// CheckoutNewBranch creates branch at origin/main in the clone at dir. It rejects invalid ref
// names and never resets an existing branch.
func (e Exec) CheckoutNewBranch(ctx context.Context, dir, branch string) error {
	if _, err := runGit(ctx, e.Log, dir, "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	_, err := runGit(ctx, e.Log, dir, "checkout", "-b", branch, "origin/main")
	return err
}

// CommitPaths stages and commits only the named paths from the working tree and returns the
// commit. Other staged changes are left untouched.
func (e Exec) CommitPaths(ctx context.Context, dir, message string, paths ...string) (string, error) {
	if len(paths) == 0 {
		return "", errors.New("commit needs at least one path")
	}
	addArgs := append([]string{"add", "--"}, paths...)
	if _, err := runGit(ctx, e.Log, dir, addArgs...); err != nil {
		return "", err
	}
	commitArgs := append([]string{"commit", "-q", "-m", message, "--"}, paths...)
	if _, err := runGit(ctx, e.Log, dir, commitArgs...); err != nil {
		return "", err
	}
	return runGit(ctx, e.Log, dir, "rev-parse", "HEAD")
}

// PushBranch pushes branch to origin under the same name without force or deletion, setting
// its upstream.
func (e Exec) PushBranch(ctx context.Context, dir, branch string) error {
	if _, err := runGit(ctx, e.Log, dir, "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	_, err := runGit(ctx, e.Log, dir, "push", "-u", "origin", ref(branch)+":"+ref(branch))
	return err
}

// RefCommit resolves ref to a commit in the clone at dir. A missing ref is ("", false, nil).
func (e Exec) RefCommit(ctx context.Context, dir, name string) (string, bool, error) {
	out, err := runGit(ctx, e.Log, dir, "rev-parse", "--verify", "--quiet", name+"^{commit}")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", false, nil
		}
		return "", false, err
	}
	return out, true, nil
}

// AddWorktree adds a detached worktree at dest checked out at ref.
func (e Exec) AddWorktree(ctx context.Context, dir, refName, dest string) error {
	_, err := runGit(ctx, e.Log, dir, "worktree", "add", "--detach", "--", dest, refName)
	return err
}

// RemoveWorktree force-removes the worktree at dest.
func (e Exec) RemoveWorktree(ctx context.Context, dir, dest string) error {
	_, err := runGit(ctx, e.Log, dir, "worktree", "remove", "--force", "--", dest)
	return err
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

// CommitsTouching lists commits on refs/heads/main in the half-open window [from, to) that
// touch any of paths. It only reads: the clone is never fetched or written.
func (e Exec) CommitsTouching(ctx context.Context, dir string, from, to time.Time, paths ...string) ([]PathCommit, error) {
	if len(paths) == 0 || !from.Before(to) {
		return []PathCommit{}, nil
	}
	args := []string{
		"log", "-z", "--no-renames", "--name-only",
		"--format=%x1e%H%x1f%ct%x1f%s",
		"--since=@" + strconv.FormatInt(from.Unix(), 10),
		"--until=@" + strconv.FormatInt(to.Unix(), 10),
		"refs/heads/main", "--",
	}
	args = append(args, paths...)
	out, err := runGit(ctx, e.Log, dir, args...)
	if err != nil {
		return nil, err
	}
	commits, err := parsePathCommits(out)
	if err != nil {
		return nil, err
	}
	// Git's --since and --until are inclusive at both edges, so re-filter to [from, to).
	filtered := make([]PathCommit, 0, len(commits))
	for _, c := range commits {
		if c.At.Before(from) || !c.At.Before(to) {
			continue
		}
		filtered = append(filtered, c)
	}
	slices.SortFunc(filtered, func(a, b PathCommit) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.SHA, b.SHA)
	})
	return filtered, nil
}

// parsePathCommits reads the NUL-delimited records of CommitsTouching's git log: each commit
// starts with an \x1e-prefixed header carrying sha, committer epoch and subject separated by
// \x1f, followed by its changed paths until the next header.
func parsePathCommits(out string) ([]PathCommit, error) {
	if out == "" {
		return []PathCommit{}, nil
	}
	var commits []PathCommit
	var cur *PathCommit
	firstPath := false
	for _, field := range strings.Split(out, "\x00") {
		if field == "" {
			continue
		}
		if strings.HasPrefix(field, "\x1e") {
			header := strings.TrimPrefix(field, "\x1e")
			parts := strings.SplitN(header, "\x1f", 3)
			if len(parts) != 3 {
				return nil, fmt.Errorf("parse git log header %q", header)
			}
			sec, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("parse commit time %q: %w", parts[1], err)
			}
			if cur != nil {
				commits = append(commits, *cur)
			}
			cur = &PathCommit{SHA: parts[0], At: time.Unix(sec, 0).UTC(), Subject: parts[2], Paths: []string{}}
			firstPath = true
			continue
		}
		if cur == nil {
			continue
		}
		if firstPath {
			field = strings.TrimPrefix(field, "\n")
			firstPath = false
		}
		cur.Paths = append(cur.Paths, field)
	}
	if cur != nil {
		commits = append(commits, *cur)
	}
	return commits, nil
}

// Freshen discards everything local in the clone at dir — changes, untracked and ignored
// files — and checks out origin's branch as it is now, returning the commit.
func (e Exec) Freshen(ctx context.Context, dir, branch string) (string, error) {
	for _, args := range [][]string{
		{"fetch", "--prune", "origin"},
		{"reset", "--hard"},
		{"clean", "-fdx"},
		{"checkout", "-B", branch, "refs/remotes/origin/" + branch},
	} {
		if _, err := runGit(ctx, e.Log, dir, args...); err != nil {
			return "", err
		}
	}
	return runGit(ctx, e.Log, dir, "rev-parse", "HEAD")
}

// StatusFile is one dirty path of a clone, in `git status --porcelain=v2` order.
type StatusFile struct {
	Path        string
	XY          string // index/worktree code: ".M", "M.", "R.", "??" for untracked, …
	RenamedFrom string // the original path of a rename or copy; empty otherwise
}

// Status is what a clone looks like: its checked-out branch (or detached HEAD), the commit,
// the upstream and its ahead/behind counts, and the dirty set.
type Status struct {
	Branch   string
	Detached bool // Branch is empty exactly when Detached
	Commit   string
	Upstream string // empty when the branch has no upstream
	Ahead    int    // 0 when there is no upstream
	Behind   int    // 0 when there is no upstream
	Files    []StatusFile
}

// Status reads the clone's branch, commit, upstream and dirty set. It only reads: nothing is
// written and no ref is fetched.
func (e Exec) Status(ctx context.Context, dir string) (Status, error) {
	out, err := runGit(ctx, e.Log, dir, "status", "--porcelain=v2", "--branch", "--untracked-files=all", "-z")
	if err != nil {
		return Status{}, err
	}
	st := parseStatus(out)
	if st.Upstream == "" {
		return st, nil
	}
	counts, err := runGit(ctx, e.Log, dir, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if err != nil {
		return Status{}, err
	}
	if _, err := fmt.Sscanf(counts, "%d %d", &st.Ahead, &st.Behind); err != nil {
		return Status{}, fmt.Errorf("parse ahead/behind: %w", err)
	}
	return st, nil
}

// parseStatus reads `git status --porcelain=v2 --branch -z`: NUL-terminated records, where the
// path of a `1`, `2`, `u` or `?` record is the remainder after its fixed fields, so spaces in a
// path survive, and a `2` record's original path is the following NUL field.
func parseStatus(out string) Status {
	var st Status
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		rec := records[i]
		if rec == "" {
			continue
		}
		switch rec[0] {
		case '#':
			parseStatusHeader(&st, rec)
		case '1', '2', 'u':
			n := 9
			switch rec[0] {
			case '2':
				n = 10
			case 'u':
				n = 11
			}
			fields := strings.SplitN(rec, " ", n)
			if len(fields) < n {
				continue
			}
			f := StatusFile{XY: fields[1], Path: fields[n-1]}
			if rec[0] == '2' && i+1 < len(records) {
				i++
				f.RenamedFrom = records[i]
			}
			st.Files = append(st.Files, f)
		case '?':
			fields := strings.SplitN(rec, " ", 2)
			if len(fields) < 2 {
				continue
			}
			st.Files = append(st.Files, StatusFile{XY: "??", Path: fields[1]})
		}
	}
	return st
}

// parseStatusHeader reads one `# branch.*` header record.
func parseStatusHeader(st *Status, rec string) {
	switch {
	case strings.HasPrefix(rec, "# branch.oid "):
		st.Commit = strings.TrimPrefix(rec, "# branch.oid ")
	case strings.HasPrefix(rec, "# branch.head "):
		head := strings.TrimPrefix(rec, "# branch.head ")
		if head == "(detached)" {
			st.Detached = true
		} else {
			st.Branch = head
		}
	case strings.HasPrefix(rec, "# branch.upstream "):
		st.Upstream = strings.TrimPrefix(rec, "# branch.upstream ")
	}
}

// Reset discards everything local in the clone at dir — changes, untracked and ignored files —
// and checks out origin's branch as it is now, returning the commit. It fetches first and checks
// the remote ref exists before discarding anything, so an unknown branch leaves the tree and
// HEAD untouched.
func (e Exec) Reset(ctx context.Context, dir, branch string) (string, error) {
	if _, err := runGit(ctx, e.Log, dir, "fetch", "--prune", "origin"); err != nil {
		return "", err
	}
	remote := "refs/remotes/origin/" + branch
	if _, err := runGit(ctx, e.Log, dir, "rev-parse", "--verify", remote); err != nil {
		return "", fmt.Errorf("branch %s is not on origin: %w", branch, err)
	}
	for _, args := range [][]string{
		{"reset", "--hard"},
		{"clean", "-fdx"},
		{"checkout", "-B", branch, remote},
	} {
		if _, err := runGit(ctx, e.Log, dir, args...); err != nil {
			return "", err
		}
	}
	return runGit(ctx, e.Log, dir, "rev-parse", "HEAD")
}

// LandTries bounds how many times Land fetches, rebases and pushes when main moves under it.
const LandTries = 3

// abortTimeout bounds the best-effort rebase abort, which must run even when the land's
// context is already cancelled by a timeout or shutdown.
const abortTimeout = 30 * time.Second

// Landing is what a successful Land did.
type Landing struct {
	// Commit is the card branch's tip, now an ancestor of origin's main.
	Commit string
	// Already is set when the tip was on main before this land pushed anything.
	Already bool
	// Tries is how many pushes were made.
	Tries int
}

// Land puts the commits of branch in the clone at dir onto origin's main as a fast-forward:
// it fetches, rebases branch onto origin/main when main has moved, and pushes branch to main
// together with its landed marker ref atomically, fetching and rebasing again when the push
// loses a race, up to LandTries pushes. A branch already on main is left alone only when the
// landed marker names its tip, so landing twice is harmless while a branch that merely looks
// landed is refused. It refuses `main` itself, a
// clone with uncommitted tracked changes and a branch the clone does not have; a rebase
// that conflicts is aborted and its conflicted files named. Untracked files are ignored and
// noted in out. Each step is written to out.
func (e Exec) Land(ctx context.Context, dir, branch string, out io.Writer) (Landing, error) {
	if branch == "" || branch == "main" {
		return Landing{}, errors.New("no card branch to land: facts.branch is not set")
	}
	if _, err := runGit(ctx, e.Log, dir, "check-ref-format", ref(branch)); err != nil {
		return Landing{}, fmt.Errorf("invalid branch name %q", branch)
	}
	e.clearRebase(ctx, dir, branch, out)
	status, err := runGit(ctx, e.Log, dir, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return Landing{}, err
	}
	if status != "" {
		lines := strings.Split(status, "\n")
		for i, line := range lines {
			lines[i] = strings.TrimRight(line, " \t\r")
		}
		return Landing{}, fmt.Errorf("workspace has uncommitted changes: %s", strings.Join(lines, ", "))
	}
	if others, err := runGit(ctx, e.Log, dir, "ls-files", "--others", "--exclude-standard"); err == nil && others != "" {
		paths := strings.Split(others, "\n")
		n := len(paths)
		if n > 10 {
			paths = append(paths[:10], "…")
		}
		fmt.Fprintf(out, "harness: ignoring %d untracked file(s): %s\n", n, strings.Join(paths, ", "))
	}
	if _, err := runGit(ctx, e.Log, dir, "rev-parse", "--verify", ref(branch)); err != nil {
		return Landing{}, fmt.Errorf("branch %s is not in the workspace", branch)
	}
	var pushErr error
	for try := 1; try <= LandTries; try++ {
		if _, err := runGit(ctx, e.Log, dir, "fetch", "origin"); err != nil {
			return Landing{}, err
		}
		landed, err := e.IsAncestor(ctx, dir, ref(branch), "refs/remotes/origin/main")
		if err != nil {
			return Landing{}, err
		}
		if landed {
			tip, err := runGit(ctx, e.Log, dir, "rev-parse", ref(branch))
			if err != nil {
				return Landing{}, err
			}
			marker, err := e.landedMarker(ctx, dir, branch)
			if err != nil {
				return Landing{}, err
			}
			if marker != tip {
				return Landing{}, fmt.Errorf("branch %s is already an ancestor of origin/main but no land pushed it: it has no commits of its own", branch)
			}
			fmt.Fprintf(out, "harness: %s (%s) is already on origin/main\n", branch, tip)
			return Landing{Commit: tip, Already: try == 1, Tries: try - 1}, nil
		}
		if _, err := runGit(ctx, e.Log, dir, "rebase", "refs/remotes/origin/main", "--", branch); err != nil {
			return Landing{}, e.conflict(ctx, dir, branch, err)
		}
		tip, err := runGit(ctx, e.Log, dir, "rev-parse", ref(branch))
		if err != nil {
			return Landing{}, err
		}
		oldRemote, err := runGit(ctx, e.Log, dir, "rev-parse", "refs/remotes/origin/"+branch)
		if err != nil {
			oldRemote = ""
		}
		if _, err := runGit(ctx, e.Log, dir, "push", "--force-with-lease="+ref(branch)+":"+oldRemote, "origin", "--", ref(branch)+":"+ref(branch)); err != nil {
			return Landing{}, fmt.Errorf("push card branch %s failed: %w", branch, err)
		}
		if e.Log != nil {
			e.Log.InfoContext(ctx, "card branch pushed", "dir", dir, "branch", branch, "commit", tip)
		}
		fmt.Fprintf(out, "harness: pushed %s (%s) to origin/%s\n", branch, tip, branch)
		fmt.Fprintf(out, "harness: push %d of %d: %s (%s) to origin/main\n", try, LandTries, branch, tip)
		if _, pushErr = runGit(ctx, e.Log, dir, "push", "--atomic", "origin",
			ref(branch)+":refs/heads/main", ref(branch)+":"+markerRef(branch)); pushErr != nil {
			fmt.Fprintf(out, "harness: push rejected: %v\n", pushErr)
			if !nonFastForward(pushErr) {
				return Landing{}, fmt.Errorf("push to main rejected: %w", pushErr)
			}
			continue
		}
		fmt.Fprintf(out, "harness: landed %s (%s) on origin/main\n", branch, tip)
		return Landing{Commit: tip, Tries: try}, nil
	}
	return Landing{}, fmt.Errorf("push to main failed %d times: %w", LandTries, pushErr)
}

// Review returns the branch's full diff against origin/main and its commit log with stat
// lines, for a review agent to read from disk instead of dumping them into a tool result.
func (e Exec) Review(ctx context.Context, dir string) (diff, commits string, err error) {
	if diff, err = runGit(ctx, e.Log, dir, "diff", "origin/main...HEAD"); err != nil {
		return "", "", err
	}
	if commits, err = runGit(ctx, e.Log, dir, "log", "--stat", "--decorate=no", "origin/main..HEAD"); err != nil {
		return "", "", err
	}
	return strings.TrimSpace(diff), strings.TrimSpace(commits), nil
}

// CurrentBranch reports the branch checked out in the clone at dir.
func (e Exec) CurrentBranch(ctx context.Context, dir string) (string, error) {
	return runGit(ctx, e.Log, dir, "symbolic-ref", "--short", "HEAD")
}

// Conflicts fetches origin and reports the paths that conflict when branch is rebased onto
// origin/main, without touching the work tree. Empty means the branch rebases cleanly.
func (e Exec) Conflicts(ctx context.Context, dir, branch string) ([]string, error) {
	if _, err := runGit(ctx, e.Log, dir, "rev-parse", "--verify", ref(branch)); err != nil {
		return nil, fmt.Errorf("branch %s is not in the workspace", branch)
	}
	if _, err := runGit(ctx, e.Log, dir, "fetch", "origin"); err != nil {
		return nil, err
	}
	out, err := runGit(ctx, e.Log, dir, "merge-tree", "--write-tree", "--name-only", "refs/remotes/origin/main", ref(branch))
	if err == nil {
		return nil, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return nil, err
	}
	files := mergeTreePaths(out)
	if len(files) == 0 {
		return nil, fmt.Errorf("merge-tree of %s onto origin/main reported no conflicted paths", branch)
	}
	return files, nil
}

// mergeTreePaths reads the conflicted paths git merge-tree prints after its tree oid line,
// stopping at the blank line before git's own Auto-merging and CONFLICT messages.
func mergeTreePaths(out string) []string {
	var paths []string
	for _, line := range strings.Split(out, "\n")[1:] {
		if line == "" {
			break
		}
		paths = append(paths, line)
	}
	return paths
}

// Rebase fetches origin, rebases branch onto refs/remotes/origin/main in the clone at dir and
// pushes the result to origin/<branch> with a lease, returning the new tip. A rebase that
// conflicts is left in place for a human or agent to resolve, and the conflicted paths are
// returned in the error; an interrupted rebase already in the clone is reported, not continued.
func (e Exec) Rebase(ctx context.Context, dir, branch string) (string, error) {
	if path := e.rebasePath(ctx, dir); path != "" {
		return "", fmt.Errorf("a rebase is already in progress in %s (%s): resolve it or run git rebase --abort", dir, path)
	}
	// Pin the lease to the remote tip this clone last knew, before the fetch: a commit pushed to
	// the branch meanwhile moves origin/<branch> under the fetch, and the lease then fails
	// instead of overwriting it.
	oldRemote, err := runGit(ctx, e.Log, dir, "rev-parse", "refs/remotes/origin/"+branch)
	if err != nil {
		oldRemote = ""
	}
	if _, err := runGit(ctx, e.Log, dir, "fetch", "origin"); err != nil {
		return "", err
	}
	if _, err := runGit(ctx, e.Log, dir, "rebase", "refs/remotes/origin/main", "--", branch); err != nil {
		files := e.unmerged(ctx, dir)
		if files == "" {
			if idErr := identityError(err); idErr != nil {
				return "", idErr
			}
		}
		return "", conflicted(branch, files, err)
	}
	tip, err := runGit(ctx, e.Log, dir, "rev-parse", ref(branch))
	if err != nil {
		return "", err
	}
	if _, err := runGit(ctx, e.Log, dir, "push", "--force-with-lease="+ref(branch)+":"+oldRemote, "origin", "--", ref(branch)+":"+ref(branch)); err != nil {
		return "", fmt.Errorf("push card branch %s failed: %w", branch, err)
	}
	if e.Log != nil {
		e.Log.InfoContext(ctx, "card branch rebased", "dir", dir, "branch", branch, "commit", tip)
	}
	return tip, nil
}

// nonFastForward reports whether err is git refusing a push because main moved under it,
// the one rejection a fetch, rebase and retry can fix. Auth, protected-branch and hook
// rejections are not retried.
func nonFastForward(err error) bool {
	if err == nil {
		return false
	}
	for _, reason := range []string{"non-fast-forward", "fetch first", "stale info"} {
		if strings.Contains(err.Error(), reason) {
			return true
		}
	}
	return false
}

// ref is branch's fully qualified ref, so a branch name can never be read as an option or a tag.
func ref(branch string) string { return "refs/heads/" + branch }

// markerRef is the remote ref a land pushes with main to prove it landed this branch tip.
func markerRef(branch string) string { return "refs/harness/landed/" + branch }

// landedMarker is the commit the remote's landed marker names for branch, or "" when the marker
// is absent.
func (e Exec) landedMarker(ctx context.Context, dir, branch string) (string, error) {
	out, err := runGit(ctx, e.Log, dir, "ls-remote", "origin", markerRef(branch))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], nil
}

// rebasePath returns the path of a rebase git left in the clone at dir, or "" when none is in
// progress or git cannot say where it would live.
func (e Exec) rebasePath(ctx context.Context, dir string) string {
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		path, err := runGit(ctx, e.Log, dir, "rev-parse", "--git-path", name)
		if err != nil {
			return ""
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// clearRebase aborts a rebase a killed land left behind, which would otherwise make every
// later land see uncommitted changes. Both rebase backends are checked; a failure to ask git
// where they live is treated as no rebase in progress.
func (e Exec) clearRebase(ctx context.Context, dir, branch string, out io.Writer) {
	if e.rebasePath(ctx, dir) == "" {
		return
	}
	abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortTimeout)
	_, _ = runGit(abortCtx, e.Log, dir, "rebase", "--abort")
	cancel()
	if e.Log != nil {
		e.Log.InfoContext(ctx, "cleared interrupted rebase", "dir", dir, "branch", branch)
	}
	fmt.Fprintf(out, "harness: cleared interrupted rebase in %s\n", dir)
}

// unmerged lists the paths a failed rebase left unmerged, one per line; a failed diff leaves
// none.
func (e Exec) unmerged(ctx context.Context, dir string) string {
	files, err := runGit(ctx, e.Log, dir, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return ""
	}
	return files
}

// conflicted is the error for a failed rebase of branch: the conflicted paths when git listed
// any, else the rebase's own cause.
func conflicted(branch, files string, cause error) error {
	if files == "" {
		return fmt.Errorf("rebase of %s onto origin/main failed: %w", branch, cause)
	}
	return fmt.Errorf("rebase of %s onto origin/main conflicts in: %s", branch, strings.Join(strings.Split(files, "\n"), ", "))
}

// conflict aborts a failed rebase of branch and describes it by its conflicted files. A rebase
// that failed before starting (no identity, say) has nothing to list or abort, so both are best
// effort and the rebase's own error is the description.
func (e Exec) conflict(ctx context.Context, dir, branch string, rebaseErr error) error {
	files := e.unmerged(ctx, dir)
	abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortTimeout)
	defer cancel()
	_, _ = runGit(abortCtx, e.Log, dir, "rebase", "--abort")
	if files == "" {
		if idErr := identityError(rebaseErr); idErr != nil {
			return idErr
		}
	}
	return conflicted(branch, files, rebaseErr)
}

// identityError reports whether err is git refusing to act because the host has no committer
// identity, and wraps it with how to fix it on the host.
func identityError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, needle := range []string{"Please tell me who you are", "unable to auto-detect email address", "no email was given"} {
		if strings.Contains(msg, needle) {
			return fmt.Errorf("git identity is not configured on the host: run git config --global user.name \"…\" and git config --global user.email \"…\" for the account running the server: %w", err)
		}
	}
	return nil
}

// IsAncestor reports whether commit is an ancestor of (or is) of in the clone at dir.
func (e Exec) IsAncestor(ctx context.Context, dir, commit, of string) (bool, error) {
	_, err := runGit(ctx, e.Log, dir, "merge-base", "--is-ancestor", commit, of)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

func run(ctx context.Context, log *slog.Logger, dir string, args ...string) (string, error) {
	if log != nil {
		log.DebugContext(ctx, "git", "dir", dir, "args", strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return strings.TrimRight(string(out), "\r\n"), fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}
