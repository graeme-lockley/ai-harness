package gitclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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

// landing is a workspace cloned from a bare remote, on branch card with one commit main lacks.
func landing(t *testing.T) (bare, dir string) {
	t.Helper()
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
		t.Setenv(k, v)
	}
	bare = testgit.Bare(t, "main", map[string]string{"README.md": "base\n"})
	dir = filepath.Join(t.TempDir(), "ws")
	if _, err := (Exec{}).Clone(context.Background(), bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, dir, "checkout", "-b", "card")
	testgit.Write(t, filepath.Join(dir, "CARD.md"), "card\n")
	testgit.Run(t, dir, "add", "-A")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "card work")
	return bare, dir
}

func rev(t *testing.T, dir, ref string) string {
	t.Helper()
	return strings.TrimSpace(testgit.Run(t, dir, "rev-parse", ref))
}

// stubGit routes every git call through fake, which returns handled=false to run git for real.
func stubGit(t *testing.T, fake func(args []string) (handled bool, out string, err error)) {
	orig := runGit
	t.Cleanup(func() { runGit = orig })
	runGit = func(ctx context.Context, log *slog.Logger, dir string, args ...string) (string, error) {
		if handled, out, err := fake(args); handled {
			return out, err
		}
		return orig(ctx, log, dir, args...)
	}
}

func TestLand_Clean(t *testing.T) {
	bare, dir := landing(t)
	var out bytes.Buffer
	got, err := (Exec{}).Land(context.Background(), dir, "card", &out)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Landing{Commit: rev(t, dir, "card"), Tries: 1}) || rev(t, bare, "main") != got.Commit {
		t.Errorf("landing = %+v, remote main = %s", got, rev(t, bare, "main"))
	}
	for _, want := range []string{"harness: push 1 of 3: card (" + got.Commit + ") to origin/main", "harness: landed card"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("log missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	again, err := (Exec{}).Land(context.Background(), dir, "card", &out)
	if err != nil || again != (Landing{Commit: got.Commit, Already: true}) {
		t.Errorf("second land = %+v, %v", again, err)
	}
	if !strings.Contains(out.String(), "is already on origin/main") {
		t.Errorf("log = %s", out.String())
	}
}

func TestLand_BetweenPushesIsIdempotent(t *testing.T) {
	ctx := context.Background()
	bare, dir := landing(t)
	mainBefore := rev(t, bare, "main")
	tip := rev(t, dir, "card")

	orig := runGit
	t.Cleanup(func() { runGit = orig })
	interrupted := false
	runGit = func(c context.Context, log *slog.Logger, d string, args ...string) (string, error) {
		atomic := false
		for _, a := range args {
			if a == "--atomic" {
				atomic = true
			}
		}
		if args[0] == "push" && atomic && !interrupted {
			interrupted = true
			return "", context.Canceled
		}
		return orig(c, log, d, args...)
	}
	if _, err := (Exec{}).Land(ctx, dir, "card", io.Discard); err == nil {
		t.Fatal("expected the interrupted land to fail")
	}
	if !interrupted {
		t.Fatal("the atomic push was never intercepted")
	}
	if got := rev(t, bare, "refs/heads/card"); got != tip {
		t.Errorf("remote card = %s, want %s", got, tip)
	}
	if got := rev(t, bare, "main"); got != mainBefore {
		t.Errorf("remote main = %s during the interrupted land, want %s", got, mainBefore)
	}
	if out := strings.TrimSpace(testgit.Run(t, dir, "ls-remote", "origin", "refs/harness/landed/card")); out != "" {
		t.Errorf("landed marker exists after the interrupted land: %s", out)
	}

	runGit = orig
	var out bytes.Buffer
	got, err := (Exec{}).Land(ctx, dir, "card", &out)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Landing{Commit: tip, Tries: 1}) {
		t.Errorf("second land = %+v, want commit %s, Tries 1, not already", got, tip)
	}
	if mainNow := rev(t, bare, "main"); mainNow != tip {
		t.Errorf("main = %s, want branch tip %s", mainNow, tip)
	}
	if marker := strings.Fields(testgit.Run(t, dir, "ls-remote", "origin", "refs/harness/landed/card")); len(marker) == 0 || marker[0] != tip {
		t.Errorf("landed marker = %v, want %s", marker, tip)
	}
	if n := strings.TrimSpace(testgit.Run(t, bare, "rev-list", "--count", mainBefore+"..main")); n != "1" {
		t.Errorf("new commits on main = %s, want 1", n)
	}

	again, err := (Exec{}).Land(ctx, dir, "card", io.Discard)
	if err != nil || again != (Landing{Commit: tip, Already: true}) {
		t.Errorf("third land = %+v, %v; want already at %s", again, err, tip)
	}
	if mainNow := rev(t, bare, "main"); mainNow != tip {
		t.Errorf("third land moved main to %s, want %s", mainNow, tip)
	}
}

func TestLand_PushesLandedMarker(t *testing.T) {
	bare, dir := landing(t)
	got, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if tip := rev(t, bare, "refs/harness/landed/card"); tip != got.Commit {
		t.Errorf("landed marker = %s, want %s", tip, got.Commit)
	}
	if main := rev(t, bare, "refs/heads/main"); main != got.Commit {
		t.Errorf("remote main = %s, want %s", main, got.Commit)
	}
	if out := testgit.Run(t, bare, "ls-remote", bare, "refs/harness/landed/card"); !strings.Contains(out, got.Commit+"\trefs/harness/landed/card") {
		t.Errorf("ls-remote landed marker = %q", out)
	}
}

func TestLand_AlreadySeesMarker(t *testing.T) {
	bare, dir := landing(t)
	first, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	before := rev(t, bare, "refs/heads/main")
	pushes := 0
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" {
			pushes++
		}
		return false, "", nil
	})
	again, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err != nil || again != (Landing{Commit: first.Commit, Already: true}) {
		t.Errorf("second land = %+v, %v", again, err)
	}
	if pushes != 0 || rev(t, bare, "refs/heads/main") != before {
		t.Errorf("second land pushed %d times, remote main = %s (was %s)", pushes, rev(t, bare, "refs/heads/main"), before)
	}
}

func TestLand_EmptyBranchRefused(t *testing.T) {
	bare := testgit.Bare(t, "main", map[string]string{"README.md": "base\n"})
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := (Exec{}).Clone(context.Background(), bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, dir, "checkout", "-b", "empty")
	before := rev(t, bare, "refs/heads/main")
	_, err := (Exec{}).Land(context.Background(), dir, "empty", io.Discard)
	want := "branch empty is already an ancestor of origin/main but no land pushed it: it has no commits of its own"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
	if rev(t, bare, "refs/heads/main") != before {
		t.Error("a refused empty branch moved main")
	}
}

func TestLand_MarkerAtAnotherCommit(t *testing.T) {
	bare, dir := landing(t)
	if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err != nil {
		t.Fatal(err)
	}
	other := rev(t, bare, "refs/heads/main~1")
	testgit.Run(t, bare, "update-ref", "refs/harness/landed/card", other)
	before := rev(t, bare, "refs/heads/main")
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	want := "branch card is already an ancestor of origin/main but no land pushed it: it has no commits of its own"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
	if rev(t, bare, "refs/heads/main") != before {
		t.Error("a marker mismatch moved main")
	}
}

func TestLand_MarkerLookupFails(t *testing.T) {
	_, dir := landing(t)
	if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err != nil {
		t.Fatal(err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-remote" {
			return true, "", errors.New("ls-remote failed")
		}
		return false, "", nil
	})
	if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err == nil || err.Error() != "ls-remote failed" {
		t.Errorf("err = %v", err)
	}
}

func TestLand_AtomicPushRejected(t *testing.T) {
	bare, dir := landing(t)
	before := rev(t, bare, "refs/heads/main")
	pushes := 0
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" && len(args) > 1 && args[1] == "--atomic" {
			pushes++
			return true, "", errors.New("! [rejected] card -> main (non-fast-forward)")
		}
		return false, "", nil
	})
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "push to main failed 3 times:") {
		t.Fatalf("err = %v", err)
	}
	if pushes != 3 {
		t.Errorf("atomic pushes = %d, want 3", pushes)
	}
	if rev(t, bare, "refs/heads/main") != before {
		t.Error("main moved after every atomic push was rejected")
	}
}

func TestLand_MainMoved(t *testing.T) {
	bare, dir := landing(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other")
	moved := rev(t, bare, "main")
	got, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if rev(t, bare, "main") != got.Commit || rev(t, bare, "main~1") != moved {
		t.Errorf("main was not fast-forwarded onto the rebased card: %+v", got)
	}
}

func TestLand_Conflict(t *testing.T) {
	bare, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "README.md"), "card side\n")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-am", "card readme")
	testgit.Commit(t, bare, "main", "README.md", "main side\n")
	before := rev(t, bare, "main")
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil || err.Error() != "rebase of card onto origin/main conflicts in: README.md" {
		t.Fatalf("err = %v", err)
	}
	if rev(t, bare, "main") != before {
		t.Error("a conflicted land moved main")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "rebase-merge")); !os.IsNotExist(err) {
		t.Errorf("rebase was not aborted: %v", err)
	}
}

func TestLand_RebaseFailsWithoutConflict(t *testing.T) {
	bare, dir := landing(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other")
	stubGit(t, func(args []string) (bool, string, error) {
		return args[0] == "rebase" && args[1] == "refs/remotes/origin/main", "", errors.New("no identity")
	})
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil || err.Error() != "rebase of card onto origin/main failed: no identity" {
		t.Fatalf("err = %v", err)
	}
}

func TestLand_NoGitIdentity(t *testing.T) {
	bare, dir := landing(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other")
	gitErr := errors.New("*** Please tell me who you are.\nfatal: no email was given and auto-detection is disabled")
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "rebase" && args[1] == "refs/remotes/origin/main" {
			return true, "", gitErr
		}
		return false, "", nil
	})
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "git identity is not configured on the host") ||
		!strings.Contains(err.Error(), "git config --global user.name") || !strings.Contains(err.Error(), "Please tell me who you are") {
		t.Fatalf("err = %v", err)
	}
}

func TestIdentityError(t *testing.T) {
	if err := identityError(nil); err != nil {
		t.Errorf("identityError(nil) = %v", err)
	}
	if err := identityError(errors.New("unrelated failure")); err != nil {
		t.Errorf("identityError(unrelated) = %v", err)
	}
	for _, text := range []string{
		"*** Please tell me who you are.",
		"fatal: unable to auto-detect email address",
		"fatal: no email was given and auto-detection is disabled",
	} {
		got := identityError(errors.New(text))
		if got == nil || !strings.Contains(got.Error(), "git identity is not configured on the host") || !strings.Contains(got.Error(), text) {
			t.Errorf("identityError(%q) = %v", text, got)
		}
	}
}

func TestLand_PushRace(t *testing.T) {
	bare, dir := landing(t)
	pushes := 0
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" {
			pushes++
			if pushes == 1 {
				testgit.Commit(t, bare, "main", "RACE.md", "race")
			}
		}
		return false, "", nil
	})
	var out bytes.Buffer
	got, err := (Exec{}).Land(context.Background(), dir, "card", &out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tries != 2 || rev(t, bare, "main") != got.Commit {
		t.Errorf("landing = %+v", got)
	}
	if !strings.Contains(out.String(), "harness: push rejected:") || !strings.Contains(out.String(), "push 2 of 3") {
		t.Errorf("log = %s", out.String())
	}
}

func TestLand_PushRejectedEveryTime(t *testing.T) {
	bare, dir := landing(t)
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" {
			testgit.Commit(t, bare, "main", "RACE.md", rev(t, bare, "main"))
		}
		return false, "", nil
	})
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	want := "push to main failed 3 times: git push --atomic origin refs/heads/card:refs/heads/main refs/heads/card:refs/harness/landed/card"
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("err = %v", err)
	}
}

func TestLand_PushArgv(t *testing.T) {
	_, dir := landing(t)
	var argv []string
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" {
			argv = append([]string(nil), args...)
		}
		return false, "", nil
	})
	if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(argv, " "), "push --atomic origin refs/heads/card:refs/heads/main refs/heads/card:refs/harness/landed/card"; got != want {
		t.Errorf("push argv = %q, want %q", got, want)
	}
}

func TestLand_PlusBranchCannotForceMain(t *testing.T) {
	bare := testgit.Bare(t, "main", map[string]string{"README.md": "base\n"})
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
		t.Setenv(k, v)
	}
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := (Exec{}).Clone(context.Background(), bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, dir, "checkout", "-b", "+x")
	testgit.Write(t, filepath.Join(dir, "CARD.md"), "card\n")
	testgit.Run(t, dir, "add", "-A")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "card work")
	testgit.Commit(t, bare, "main", "OTHER.md", "unrelated\n")
	before := rev(t, bare, "main")
	var argv []string
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" {
			argv = append([]string(nil), args...)
		}
		return false, "", nil
	})
	if _, err := (Exec{}).Land(context.Background(), dir, "+x", io.Discard); err != nil {
		t.Fatalf("land of +x = %v", err)
	}
	if got, want := strings.Join(argv, " "), "push --atomic origin refs/heads/+x:refs/heads/main refs/heads/+x:refs/harness/landed/+x"; got != want {
		t.Errorf("push argv = %q, want %q", got, want)
	}
	testgit.Run(t, bare, "merge-base", "--is-ancestor", before, "main")
	if rev(t, bare, "main") == before {
		t.Error("main did not move")
	}
}

func TestLand_InvalidBranchName(t *testing.T) {
	_, dir := landing(t)
	_, err := (Exec{}).Land(context.Background(), dir, "a..b", io.Discard)
	if err == nil || err.Error() != `invalid branch name "a..b"` {
		t.Fatalf("err = %v", err)
	}
}

func TestNonFastForward(t *testing.T) {
	if nonFastForward(nil) {
		t.Error("nil is not a non-fast-forward")
	}
	for _, tc := range []struct {
		msg  string
		want bool
	}{
		{"", false},
		{"! [rejected] card -> main (non-fast-forward)", true},
		{"! [rejected] card -> main (fetch first)", true},
		{"! [rejected] card -> main (stale info)", true},
		{"remote: Invalid username or password", false},
		{"remote: error: protected branch update failed", false},
		{"remote: error: pre-receive hook declined", false},
	} {
		if got := nonFastForward(errors.New(tc.msg)); got != tc.want {
			t.Errorf("nonFastForward(%q) = %v, want %v", tc.msg, got, tc.want)
		}
	}
}

func TestLand_PushRejectedNotRetried(t *testing.T) {
	_, dir := landing(t)
	pushes := 0
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" && strings.Contains(strings.Join(args, " "), "refs/heads/card:refs/heads/main") {
			pushes++
			return true, "", errors.New("remote: Invalid username or password")
		}
		return false, "", nil
	})
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "push to main rejected: remote: Invalid username or password") {
		t.Fatalf("err = %v", err)
	}
	if pushes != 1 {
		t.Errorf("pushes = %d, want 1", pushes)
	}
}

func TestLand_PushesCardBranch(t *testing.T) {
	bare, dir := landing(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other")
	before := rev(t, dir, "refs/heads/card")
	var logBuf bytes.Buffer
	var out bytes.Buffer
	got, err := (Exec{Log: slog.New(slog.NewJSONHandler(&logBuf, nil))}).Land(context.Background(), dir, "card", &out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Commit == before {
		t.Fatal("card branch was not rebased")
	}
	if remote := rev(t, bare, "refs/heads/card"); remote != got.Commit {
		t.Errorf("remote card = %s, want rebased tip %s (pre-rebase %s)", remote, got.Commit, before)
	}
	logs := logBuf.String()
	if !strings.Contains(logs, `"msg":"card branch pushed"`) || !strings.Contains(logs, `"branch":"card"`) || !strings.Contains(logs, `"commit":"`+got.Commit+`"`) || !strings.Contains(logs, `"dir":`) {
		t.Errorf("INFO log missing card branch pushed:\n%s", logs)
	}
	if !strings.Contains(out.String(), "harness: pushed card ("+got.Commit+") to origin/card") {
		t.Errorf("run log missing card branch push:\n%s", out.String())
	}
}

func TestLand_PushCardBranchFails(t *testing.T) {
	bare, dir := landing(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other")
	before := rev(t, bare, "main")
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "push" && strings.Contains(strings.Join(args, " "), ":refs/heads/card") {
			return true, "", errors.New("lease lost")
		}
		return false, "", nil
	})
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "push card branch card failed: lease lost") {
		t.Fatalf("err = %v", err)
	}
	if rev(t, bare, "main") != before {
		t.Error("main moved after the card branch push failed")
	}
}

func TestLand_Refusals(t *testing.T) {
	_, dir := landing(t)
	for branch, want := range map[string]string{
		"":     "no card branch to land: facts.branch is not set",
		"main": "no card branch to land: facts.branch is not set",
		"nope": "branch nope is not in the workspace",
	} {
		if _, err := (Exec{}).Land(context.Background(), dir, branch, io.Discard); err == nil || err.Error() != want {
			t.Errorf("%q: err = %v", branch, err)
		}
	}
	testgit.Write(t, filepath.Join(dir, "README.md"), "edited\n")
	testgit.Write(t, filepath.Join(dir, "new.txt"), "new\n")
	if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err == nil ||
		err.Error() != "workspace has uncommitted changes:  M README.md" {
		t.Errorf("dirty: err = %v", err)
	}
	if _, err := (Exec{}).Land(context.Background(), t.TempDir(), "card", io.Discard); err == nil {
		t.Error("expected land outside a repo to fail")
	}
}

func TestLand_DirtyStatusKeepsColumns(t *testing.T) {
	_, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "README.md"), "edited\n")
	testgit.Write(t, filepath.Join(dir, "new.txt"), "new\n")
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil {
		t.Fatal("expected a dirty workspace to be refused")
	}
	if !strings.Contains(err.Error(), " M README.md") || strings.Contains(err.Error(), "?? new.txt") {
		t.Errorf("dirty error = %q; want the tracked column and no untracked path", err.Error())
	}
}

func TestLand_IgnoresUntrackedFiles(t *testing.T) {
	bare, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "u.txt"), "new\n")
	testgit.Write(t, filepath.Join(dir, "d", "n"), "new\n")
	var out bytes.Buffer
	got, err := (Exec{}).Land(context.Background(), dir, "card", &out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Commit != rev(t, bare, "main") {
		t.Errorf("landed %s, remote main = %s", got.Commit, rev(t, bare, "main"))
	}
	if want := "harness: ignoring 2 untracked file(s): d/n, u.txt"; !strings.Contains(out.String(), want) {
		t.Errorf("run log missing %q:\n%s", want, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "u.txt")); err != nil {
		t.Errorf("land dropped untracked file: %v", err)
	}
}

func TestLand_RefusesModifiedTrackedFile(t *testing.T) {
	_, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "README.md"), "edited\n")
	_, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if err == nil || err.Error() != "workspace has uncommitted changes:  M README.md" {
		t.Fatalf("err = %v", err)
	}
}

func TestLand_UntrackedListFails(t *testing.T) {
	bare, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "u.txt"), "new\n")
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-files" {
			return true, "", errors.New("ls-files failed")
		}
		return false, "", nil
	})
	var out bytes.Buffer
	got, err := (Exec{}).Land(context.Background(), dir, "card", &out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Commit != rev(t, bare, "main") {
		t.Errorf("landed %s, remote main = %s", got.Commit, rev(t, bare, "main"))
	}
	if strings.Contains(out.String(), "ignoring") {
		t.Errorf("run log named untracked files after ls-files failed:\n%s", out.String())
	}
}

func TestLand_UntrackedListTruncated(t *testing.T) {
	_, dir := landing(t)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"} {
		testgit.Write(t, filepath.Join(dir, name+".txt"), "new\n")
	}
	var out bytes.Buffer
	if _, err := (Exec{}).Land(context.Background(), dir, "card", &out); err != nil {
		t.Fatal(err)
	}
	want := "harness: ignoring 11 untracked file(s): a.txt, b.txt, c.txt, d.txt, e.txt, f.txt, g.txt, h.txt, i.txt, j.txt, …"
	if !strings.Contains(out.String(), want) {
		t.Errorf("run log missing %q:\n%s", want, out.String())
	}
}

func TestLand_ClearsInterruptedRebase(t *testing.T) {
	bare, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "README.md"), "card side\n")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-am", "card readme")
	testgit.Commit(t, bare, "main", "README.md", "main side\n")
	testgit.Run(t, dir, "fetch", "origin")
	if _, err := run(context.Background(), nil, dir, "rebase", "refs/remotes/origin/main", "--", "card"); err == nil {
		t.Fatal("expected the manual rebase to conflict")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "rebase-merge")); err != nil {
		t.Fatalf("manual rebase left no rebase-merge: %v", err)
	}

	var logBuf bytes.Buffer
	var out bytes.Buffer
	_, err := (Exec{Log: slog.New(slog.NewJSONHandler(&logBuf, nil))}).Land(context.Background(), dir, "card", &out)
	if err == nil || !strings.Contains(err.Error(), "conflicts in: README.md") {
		t.Fatalf("land after interrupted rebase = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "rebase-merge")); !os.IsNotExist(err) {
		t.Errorf("land left rebase-merge behind: %v", err)
	}
	if !strings.Contains(out.String(), "harness: cleared interrupted rebase in "+dir) {
		t.Errorf("run log missing cleared rebase:\n%s", out.String())
	}
	logs := logBuf.String()
	if !strings.Contains(logs, `"msg":"cleared interrupted rebase"`) || !strings.Contains(logs, `"branch":"card"`) || !strings.Contains(logs, `"dir":`) {
		t.Errorf("INFO log missing cleared interrupted rebase:\n%s", logs)
	}

	_, again := (Exec{}).Land(context.Background(), dir, "card", io.Discard)
	if again == nil || strings.Contains(again.Error(), "uncommitted changes") {
		t.Errorf("second land = %v, want a conflict not uncommitted changes", again)
	}
}

func TestLand_ClearRebasePathError(t *testing.T) {
	_, dir := landing(t)
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "rev-parse" && len(args) > 1 && args[1] == "--git-path" {
			return true, "", errors.New("boom")
		}
		return false, "", nil
	})
	if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err != nil {
		t.Fatalf("land with an unreadable rebase path = %v", err)
	}
}

func TestLand_ConflictAbortsOnCancelledContext(t *testing.T) {
	bare, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "README.md"), "card side\n")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-am", "card readme")
	testgit.Commit(t, bare, "main", "README.md", "main side\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	orig := runGit
	t.Cleanup(func() { runGit = orig })
	runGit = func(c context.Context, log *slog.Logger, d string, args ...string) (string, error) {
		out, err := orig(c, log, d, args...)
		if args[0] == "rebase" && len(args) > 1 && args[1] == "refs/remotes/origin/main" {
			cancel()
		}
		return out, err
	}
	if _, err := (Exec{}).Land(ctx, dir, "card", io.Discard); err == nil {
		t.Fatal("expected a conflicted land to fail")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "rebase-merge")); !os.IsNotExist(err) {
		t.Errorf("rebase was not aborted on a cancelled context: %v", err)
	}
}

func TestLand_GitErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail func(args []string) bool
		move bool
	}{
		{"fetch", func(a []string) bool { return a[0] == "fetch" }, false},
		{"is-ancestor", func(a []string) bool { return a[0] == "merge-base" }, false},
		{"landed tip", func(a []string) bool { return a[0] == "rev-parse" && a[1] == "refs/heads/card" }, true},
		{"rebased tip", func(a []string) bool { return a[0] == "rev-parse" && a[1] == "refs/heads/card" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, dir := landing(t)
			if tc.move {
				if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err != nil {
					t.Fatal(err)
				}
			}
			stubGit(t, func(args []string) (bool, string, error) {
				if tc.fail(args) {
					return true, "", errors.New("boom")
				}
				return false, "", nil
			})
			if _, err := (Exec{}).Land(context.Background(), dir, "card", io.Discard); err == nil || err.Error() != "boom" {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestCurrentBranch(t *testing.T) {
	_, dir := landing(t)
	got, err := (Exec{}).CurrentBranch(context.Background(), dir)
	if err != nil || got != "card" {
		t.Errorf("CurrentBranch = %q, %v; want card", got, err)
	}
	if _, err := (Exec{}).CurrentBranch(context.Background(), t.TempDir()); err == nil {
		t.Error("expected CurrentBranch outside a repo to fail")
	}
}

func TestConflicts_Clean(t *testing.T) {
	bare, dir := landing(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other\n")
	files, err := (Exec{}).Conflicts(context.Background(), dir, "card")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("conflicts = %v, want none", files)
	}
}

func TestConflicts_ReportsFiles(t *testing.T) {
	bare, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "README.md"), "card side\n")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-am", "card readme")
	testgit.Commit(t, bare, "main", "README.md", "main side\n")
	before := rev(t, dir, "HEAD")
	files, err := (Exec{}).Conflicts(context.Background(), dir, "card")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "README.md" {
		t.Fatalf("conflicts = %v, want [README.md]", files)
	}
	if rev(t, dir, "HEAD") != before {
		t.Error("conflicts moved HEAD")
	}
	if status := strings.TrimSpace(testgit.Run(t, dir, "status", "--porcelain")); status != "" {
		t.Errorf("conflicts dirtied the work tree: %q", status)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(body) != "card side\n" {
		t.Errorf("README.md = %q, want the card's side untouched", body)
	}
}

func TestConflicts_UnknownBranch(t *testing.T) {
	_, dir := landing(t)
	if _, err := (Exec{}).Conflicts(context.Background(), dir, "nope"); err == nil || err.Error() != "branch nope is not in the workspace" {
		t.Fatalf("err = %v", err)
	}
}

func TestConflicts_RemoteGone(t *testing.T) {
	bare, dir := landing(t)
	if err := os.RemoveAll(bare); err != nil {
		t.Fatal(err)
	}
	if _, err := (Exec{}).Conflicts(context.Background(), dir, "card"); err == nil {
		t.Fatal("expected a missing remote to fail")
	}
}

func TestConflicts_MergeTreeErrors(t *testing.T) {
	_, dir := landing(t)
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "merge-tree" {
			return true, "", errors.New("boom")
		}
		return false, "", nil
	})
	if _, err := (Exec{}).Conflicts(context.Background(), dir, "card"); err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
}

func TestConflicts_MergeTreeNoPaths(t *testing.T) {
	_, dir := landing(t)
	exitErr := exec.Command("sh", "-c", "exit 1").Run()
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "merge-tree" {
			return true, "", exitErr
		}
		return false, "", nil
	})
	_, err := (Exec{}).Conflicts(context.Background(), dir, "card")
	if err == nil || err.Error() != "merge-tree of card onto origin/main reported no conflicted paths" {
		t.Fatalf("err = %v", err)
	}
}

func TestRebase_FastForwardsAndPushes(t *testing.T) {
	bare, dir := landing(t)
	testgit.Commit(t, bare, "main", "OTHER.md", "other\n")
	before := rev(t, dir, "refs/heads/card")
	var logBuf bytes.Buffer
	got, err := (Exec{Log: slog.New(slog.NewJSONHandler(&logBuf, nil))}).Rebase(context.Background(), dir, "card")
	if err != nil {
		t.Fatal(err)
	}
	if got == before {
		t.Fatal("card branch was not rebased")
	}
	if local := rev(t, dir, "refs/heads/card"); local != got {
		t.Errorf("local card = %s, want %s", local, got)
	}
	if remote := rev(t, bare, "refs/heads/card"); remote != got {
		t.Errorf("remote card = %s, want rebased tip %s", remote, got)
	}
	if ok, err := (Exec{}).IsAncestor(context.Background(), dir, "refs/remotes/origin/main", "refs/heads/card"); !ok || err != nil {
		t.Errorf("rebased card is not a descendant of origin/main: %v, %v", ok, err)
	}
	logs := logBuf.String()
	if !strings.Contains(logs, `"msg":"card branch rebased"`) || !strings.Contains(logs, `"branch":"card"`) || !strings.Contains(logs, `"commit":"`+got+`"`) || !strings.Contains(logs, `"dir":`) {
		t.Errorf("INFO log missing card branch rebased:\n%s", logs)
	}
}

func TestRebase_LeavesConflictForTheAgent(t *testing.T) {
	bare, dir := landing(t)
	testgit.Write(t, filepath.Join(dir, "README.md"), "card side\n")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-am", "card readme")
	testgit.Commit(t, bare, "main", "README.md", "main side\n")
	_, err := (Exec{}).Rebase(context.Background(), dir, "card")
	if err == nil || err.Error() != "rebase of card onto origin/main conflicts in: README.md" {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git", "rebase-merge")); statErr != nil {
		t.Fatalf("rebase was aborted, not left for the agent: %v", statErr)
	}
	_, err = (Exec{}).Rebase(context.Background(), dir, "card")
	if err == nil || !strings.Contains(err.Error(), "a rebase is already in progress") {
		t.Fatalf("second rebase = %v, want the interrupted rebase reported", err)
	}
}

func TestRebase_AlreadyUpToDate(t *testing.T) {
	_, dir := landing(t)
	before := rev(t, dir, "refs/heads/card")
	for i := 0; i < 2; i++ {
		got, err := (Exec{}).Rebase(context.Background(), dir, "card")
		if err != nil || got != before {
			t.Fatalf("rebase %d = %q, %v; want %q", i, got, err, before)
		}
	}
}

func TestRebase_RemoteGone(t *testing.T) {
	bare, dir := landing(t)
	if err := os.RemoveAll(bare); err != nil {
		t.Fatal(err)
	}
	if _, err := (Exec{}).Rebase(context.Background(), dir, "card"); err == nil {
		t.Fatal("expected a missing remote to fail")
	}
}

func TestRebase_FailsWithoutConflict(t *testing.T) {
	_, dir := landing(t)
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "rebase" || args[0] == "diff" {
			return true, "", errors.New("no identity")
		}
		return false, "", nil
	})
	_, err := (Exec{}).Rebase(context.Background(), dir, "card")
	if err == nil || err.Error() != "rebase of card onto origin/main failed: no identity" {
		t.Fatalf("err = %v", err)
	}
}

func TestRebase_NoGitIdentity(t *testing.T) {
	_, dir := landing(t)
	gitErr := errors.New("*** Please tell me who you are.\nfatal: no email was given and auto-detection is disabled")
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "rebase" {
			return true, "", gitErr
		}
		return false, "", nil
	})
	_, err := (Exec{}).Rebase(context.Background(), dir, "card")
	if err == nil || !strings.Contains(err.Error(), "git identity is not configured on the host") ||
		!strings.Contains(err.Error(), "git config --global user.name") || !strings.Contains(err.Error(), "Please tell me who you are") {
		t.Fatalf("err = %v", err)
	}
}

func TestRebase_TipError(t *testing.T) {
	_, dir := landing(t)
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "rev-parse" && len(args) == 2 && args[1] == "refs/heads/card" {
			return true, "", errors.New("boom")
		}
		return false, "", nil
	})
	if _, err := (Exec{}).Rebase(context.Background(), dir, "card"); err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
}

func TestRebase_LeaseLosesToAHumanPush(t *testing.T) {
	bare, dir := landing(t)
	if _, err := (Exec{}).Rebase(context.Background(), dir, "card"); err != nil {
		t.Fatal(err)
	}
	testgit.Commit(t, bare, "card", "HUMAN.md", "human\n")
	human := rev(t, bare, "refs/heads/card")
	_, err := (Exec{}).Rebase(context.Background(), dir, "card")
	if err == nil || !strings.HasPrefix(err.Error(), "push card branch card failed:") {
		t.Fatalf("err = %v, want a rejected lease", err)
	}
	if got := rev(t, bare, "refs/heads/card"); got != human {
		t.Errorf("remote card = %s, want the human's commit %s kept", got, human)
	}
}

func TestIsAncestor(t *testing.T) {
	_, dir := landing(t)
	ctx := context.Background()
	if ok, err := (Exec{}).IsAncestor(ctx, dir, "main", "card"); !ok || err != nil {
		t.Errorf("main in card = %v, %v", ok, err)
	}
	if ok, err := (Exec{}).IsAncestor(ctx, dir, "card", "main"); ok || err != nil {
		t.Errorf("card in main = %v, %v", ok, err)
	}
	if ok, err := (Exec{}).IsAncestor(ctx, dir, "nope", "main"); ok || err == nil {
		t.Errorf("unknown commit = %v, %v", ok, err)
	}
}

func TestStatus_CleanClone(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	got, err := (Exec{}).Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "main" || got.Detached || got.Commit != rev(t, dir, "HEAD") ||
		got.Upstream != "origin/main" || got.Ahead != 0 || got.Behind != 0 || len(got.Files) != 0 {
		t.Errorf("status = %+v", got)
	}
}

func TestStatus_DirtySet(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", map[string]string{"a b.txt": "a\n", "mod.txt": "m\n", "ren.txt": "r\n"})
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(dir, "mod.txt"), "changed\n")
	testgit.Write(t, filepath.Join(dir, "a b.txt"), "staged\n")
	testgit.Run(t, dir, "add", "a b.txt")
	testgit.Write(t, filepath.Join(dir, "added.txt"), "new\n")
	testgit.Run(t, dir, "add", "added.txt")
	testgit.Run(t, dir, "mv", "ren.txt", "renamed file.txt")
	testgit.Write(t, filepath.Join(dir, "untr.txt"), "u\n")
	testgit.Write(t, filepath.Join(dir, "newdir", "nested.txt"), "n\n")

	got, err := (Exec{}).Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []StatusFile{
		{Path: "a b.txt", XY: "M."},
		{Path: "added.txt", XY: "A."},
		{Path: "mod.txt", XY: ".M"},
		{Path: "renamed file.txt", XY: "R.", RenamedFrom: "ren.txt"},
		{Path: "newdir/nested.txt", XY: "??"},
		{Path: "untr.txt", XY: "??"},
	}
	if !reflect.DeepEqual(got.Files, want) {
		t.Errorf("files = %+v, want %+v", got.Files, want)
	}
}

func TestStatus_Detached(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, dir, "checkout", "--detach", "HEAD")
	got, err := (Exec{}).Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Detached || got.Branch != "" || got.Commit != rev(t, dir, "HEAD") ||
		got.Upstream != "" || got.Ahead != 0 || got.Behind != 0 {
		t.Errorf("status = %+v", got)
	}
}

func TestStatus_AheadBehind(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Commit(t, bare, "main", "REMOTE.md", "remote\n")
	testgit.Run(t, dir, "fetch", "origin")
	testgit.Write(t, filepath.Join(dir, "LOCAL.md"), "local\n")
	testgit.Run(t, dir, "add", "LOCAL.md")
	testgit.Run(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "local")

	got, err := (Exec{}).Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "main" || got.Upstream != "origin/main" || got.Ahead != 1 || got.Behind != 1 {
		t.Errorf("status = %+v", got)
	}
}

func TestStatus_NoUpstream(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, dir, "checkout", "-b", "local")
	got, err := (Exec{}).Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "local" || got.Detached || got.Upstream != "" || got.Ahead != 0 || got.Behind != 0 {
		t.Errorf("status = %+v", got)
	}
}

func TestStatus_Errors(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		fake func(args []string) (bool, string, error)
		want string
	}{
		{"status", func(args []string) (bool, string, error) {
			return args[0] == "status", "", errors.New("boom")
		}, "boom"},
		{"rev-list", func(args []string) (bool, string, error) {
			return args[0] == "rev-list", "", errors.New("boom")
		}, "boom"},
		{"bad counts", func(args []string) (bool, string, error) {
			return args[0] == "rev-list", "garbage", nil
		}, "parse ahead/behind"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubGit(t, tc.fake)
			if _, err := (Exec{}).Status(ctx, dir); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestStatus_MalformedRecordsSkipped(t *testing.T) {
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "status" {
			return true, "1 M.\x002 R. only\x00u UU\x00?\x00# branch.oid abc\x00# branch.head main\x00", nil
		}
		return false, "", nil
	})
	got, err := (Exec{}).Status(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "main" || got.Commit != "abc" || len(got.Files) != 0 {
		t.Errorf("status = %+v", got)
	}
}

func TestReset_ToMain(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(dir, ".ai-harness", "harness.yaml"), "dirty\n")
	testgit.Write(t, filepath.Join(dir, "scratch.txt"), "untracked\n")
	testgit.Commit(t, bare, "main", "NEW.md", "new\n")

	commit, err := (Exec{}).Reset(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := rev(t, bare, "main"); commit != want {
		t.Errorf("reset commit = %q, want %q", commit, want)
	}
	if rev(t, dir, "HEAD") != commit {
		t.Errorf("HEAD = %q, want %q", rev(t, dir, "HEAD"), commit)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, ".ai-harness", "harness.yaml")); strings.Contains(string(body), "dirty") {
		t.Errorf("local change survived reset: %q", body)
	}
	if _, err := os.Stat(filepath.Join(dir, "scratch.txt")); !os.IsNotExist(err) {
		t.Errorf("untracked file survived reset: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "NEW.md")); err != nil {
		t.Errorf("reset did not take origin's main: %v", err)
	}
	if branch, err := (Exec{}).CurrentBranch(ctx, dir); err != nil || branch != "main" {
		t.Errorf("branch after reset = %q, %v; want main", branch, err)
	}
}

func TestReset_ToSecondBranch(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	testgit.Run(t, bare, "branch", "feature", "main")
	testgit.Commit(t, bare, "feature", "FEATURE.md", "feature\n")
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	commit, err := (Exec{}).Reset(ctx, dir, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if want := rev(t, bare, "feature"); commit != want {
		t.Errorf("reset commit = %q, want %q", commit, want)
	}
	if branch, err := (Exec{}).CurrentBranch(ctx, dir); err != nil || branch != "feature" {
		t.Errorf("branch after reset = %q, %v; want feature", branch, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "FEATURE.md")); err != nil {
		t.Errorf("reset did not take origin's feature: %v", err)
	}
}

func TestReset_UnknownBranchLeavesTreeUntouched(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(dir, ".ai-harness", "harness.yaml"), "dirty\n")
	testgit.Write(t, filepath.Join(dir, "untracked.txt"), "kept\n")
	before := rev(t, dir, "HEAD")

	for _, branch := range []string{"nope", "a..b"} {
		_, err := (Exec{}).Reset(ctx, dir, branch)
		if err == nil || !strings.Contains(err.Error(), "is not on origin") {
			t.Errorf("reset %q: err = %v, want a missing-branch error", branch, err)
		}
		if rev(t, dir, "HEAD") != before {
			t.Errorf("reset %q moved HEAD", branch)
		}
		if body, _ := os.ReadFile(filepath.Join(dir, ".ai-harness", "harness.yaml")); string(body) != "dirty\n" {
			t.Errorf("reset %q touched the dirty file: %q", branch, body)
		}
		if body, _ := os.ReadFile(filepath.Join(dir, "untracked.txt")); string(body) != "kept\n" {
			t.Errorf("reset %q touched the untracked file: %q", branch, body)
		}
	}
}

func TestReset_GitErrors(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	dir := filepath.Join(t.TempDir(), "session")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		fail func(args []string) bool
	}{
		{"fetch", func(a []string) bool { return a[0] == "fetch" }},
		{"verify ref", func(a []string) bool { return a[0] == "rev-parse" && a[1] == "--verify" }},
		{"reset", func(a []string) bool { return a[0] == "reset" }},
		{"clean", func(a []string) bool { return a[0] == "clean" }},
		{"checkout", func(a []string) bool { return a[0] == "checkout" }},
		{"tip", func(a []string) bool { return a[0] == "rev-parse" && a[1] == "HEAD" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubGit(t, func(args []string) (bool, string, error) {
				if tc.fail(args) {
					return true, "", errors.New("boom")
				}
				return false, "", nil
			})
			if _, err := (Exec{}).Reset(ctx, dir, "main"); err == nil || !strings.Contains(err.Error(), "boom") {
				t.Errorf("err = %v, want boom", err)
			}
		})
	}
}

func TestReview_Branch(t *testing.T) {
	ctx := context.Background()
	_, dir := landing(t)
	diff, commits, err := (Exec{}).Review(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+card") {
		t.Errorf("diff missing the branch's added line:\n%s", diff)
	}
	if !strings.Contains(commits, "card work") || !strings.Contains(commits, "CARD.md | 1 +") {
		t.Errorf("commits missing subject or stat:\n%s", commits)
	}
}

func TestReview_NotARepo(t *testing.T) {
	if _, _, err := (Exec{}).Review(context.Background(), t.TempDir()); err == nil {
		t.Fatal("expected review outside a repo to fail")
	}
}

func TestReview_Errors(t *testing.T) {
	ctx := context.Background()
	_, dir := landing(t)
	for _, tc := range []struct {
		name string
		fail func(args []string) bool
	}{
		{"diff", func(a []string) bool { return a[0] == "diff" }},
		{"log", func(a []string) bool { return a[0] == "log" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubGit(t, func(args []string) (bool, string, error) {
				if tc.fail(args) {
					return true, "", errors.New("boom")
				}
				return false, "", nil
			})
			if _, _, err := (Exec{}).Review(ctx, dir); err == nil || !strings.Contains(err.Error(), "boom") {
				t.Errorf("err = %v, want boom", err)
			}
		})
	}
}

// commitAt writes files in dir and commits them with a fixed committer and author date.
func commitAt(t *testing.T, dir string, at time.Time, subject string, files map[string]string) string {
	t.Helper()
	for name, body := range files {
		testgit.Write(t, filepath.Join(dir, name), body)
	}
	testgit.Run(t, dir, "add", "-A")
	stamp := at.Format(time.RFC3339)
	cmd := exec.Command("git", "-c", "commit.gpgsign=false", "commit", "-m", subject)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("commit %q: %v: %s", subject, err, out)
	}
	return strings.TrimSpace(testgit.Run(t, dir, "rev-parse", "HEAD"))
}

func TestCommitsTouching_ReturnsInWindowInScopeCommits(t *testing.T) {
	ctx := context.Background()
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
		t.Setenv(k, v)
	}
	bare := testgit.Bare(t, "main", map[string]string{"README.md": "base\n"})
	dir := filepath.Join(t.TempDir(), "repos", "acme", "tools")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	inside := from.Add(time.Hour)

	commitAt(t, dir, from.Add(-time.Second), "before window", map[string]string{".ai-harness/old.yaml": "old\n"})
	shaFrom := commitAt(t, dir, from, "at from", map[string]string{".ai-harness/board.yaml": "board\n"})
	shaInside := commitAt(t, dir, inside, "inside all", map[string]string{
		"AGENTS.md": "agents\n", ".pi/skills/demo/SKILL.md": "skill\n",
		".ai-harness/a": "a\n", "sub/AGENTS.md": "sub\n",
	})
	commitAt(t, dir, from.Add(2*time.Hour), "unrelated", map[string]string{"docs/note.md": "note\n"})
	commitAt(t, dir, to, "at to", map[string]string{"AGENTS.md": "agents2\n"})
	commitAt(t, dir, to.Add(time.Second), "after to", map[string]string{".pi/skills/late/SKILL.md": "late\n"})

	got, err := (Exec{}).CommitsTouching(ctx, dir, from, to,
		":(top).ai-harness", ":(top).pi/skills", ":(top)AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("commits = %+v, want only the at-from and inside commits", got)
	}
	if got[0].SHA != shaFrom || !got[0].At.Equal(from) || got[0].At.Location() != time.UTC ||
		got[0].Subject != "at from" || !reflect.DeepEqual(got[0].Paths, []string{".ai-harness/board.yaml"}) {
		t.Errorf("at-from commit = %+v", got[0])
	}
	if got[1].SHA != shaInside || !got[1].At.Equal(inside) || got[1].At.Location() != time.UTC ||
		got[1].Subject != "inside all" {
		t.Errorf("inside commit = %+v", got[1])
	}
	wantPaths := map[string]bool{".ai-harness/a": true, ".pi/skills/demo/SKILL.md": true, "AGENTS.md": true}
	if len(got[1].Paths) != len(wantPaths) {
		t.Errorf("inside paths = %v, want %v", got[1].Paths, wantPaths)
	}
	for _, p := range got[1].Paths {
		if !wantPaths[p] {
			t.Errorf("inside paths include %q: %v", p, got[1].Paths)
		}
	}
}

func TestCommitsTouching_EmptyInputs(t *testing.T) {
	from := time.Unix(100, 0).UTC()
	to := time.Unix(200, 0).UTC()
	for name, tc := range map[string]struct {
		from, to time.Time
		paths    []string
	}{
		"no paths": {from: from, to: to},
		"equal":    {from: from, to: from, paths: []string{"AGENTS.md"}},
		"reversed": {from: to, to: from, paths: []string{"AGENTS.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := (Exec{}).CommitsTouching(context.Background(), t.TempDir(), tc.from, tc.to, tc.paths...)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || len(got) != 0 {
				t.Errorf("got = %#v, want non-nil empty", got)
			}
		})
	}
}

func TestCommitsTouching_GitFailure(t *testing.T) {
	var gotArgs []string
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "log" {
			gotArgs = append([]string{}, args...)
			return true, "git error with secret", errors.New("boom")
		}
		return false, "", nil
	})
	from := time.Unix(100, 0).UTC()
	to := time.Unix(200, 0).UTC()
	got, err := (Exec{}).CommitsTouching(context.Background(), t.TempDir(), from, to, "AGENTS.md")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want boom", err)
	}
	if got != nil {
		t.Errorf("commits = %+v, want nil on error", got)
	}
	wantArgs := []string{
		"log", "-z", "--no-renames", "--name-only", "--format=%x1e%H%x1f%ct%x1f%s",
		"--since=@100", "--until=@200", "refs/heads/main", "--", "AGENTS.md",
	}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("git args = %q, want %q", gotArgs, wantArgs)
	}
}

func TestCommitsTouching_ParseFailure(t *testing.T) {
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "log" {
			return true, "\x1emissing-fields\x00", nil
		}
		return false, "", nil
	})
	if _, err := (Exec{}).CommitsTouching(context.Background(), t.TempDir(),
		time.Unix(100, 0), time.Unix(200, 0), "AGENTS.md"); err == nil || !strings.Contains(err.Error(), "header") {
		t.Errorf("err = %v, want parse header error", err)
	}
}

func TestCommitsTouching_SortsTies(t *testing.T) {
	out := "\x1e" + strings.Repeat("b", 40) + "\x1f100\x1fsecond\x00\nAGENTS.md\x00" +
		"\x1e" + strings.Repeat("a", 40) + "\x1f100\x1ffirst\x00\nAGENTS.md\x00" +
		"\x1e" + strings.Repeat("c", 40) + "\x1f99\x1fearlier\x00\nAGENTS.md\x00"
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "log" {
			return true, out, nil
		}
		return false, "", nil
	})
	got, err := (Exec{}).CommitsTouching(context.Background(), t.TempDir(),
		time.Unix(50, 0), time.Unix(200, 0), "AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	var shas []string
	for _, c := range got {
		shas = append(shas, c.SHA)
	}
	want := []string{strings.Repeat("c", 40), strings.Repeat("a", 40), strings.Repeat("b", 40)}
	if !reflect.DeepEqual(shas, want) {
		t.Errorf("shas = %v, want %v", shas, want)
	}
}

func TestParsePathCommits(t *testing.T) {
	t.Run("valid records", func(t *testing.T) {
		out := "\x1e" + strings.Repeat("a", 40) + "\x1f60\x1ffirst subject\x00\n.ai-harness/a\x00AGENTS.md\x00" +
			"\x1e" + strings.Repeat("b", 40) + "\x1f30\x1fsecond\x1fwith separator\x00\n.pi/skills/s/SKILL.md\x00"
		got, err := parsePathCommits(out)
		if err != nil {
			t.Fatal(err)
		}
		want := []PathCommit{
			{SHA: strings.Repeat("a", 40), At: time.Unix(60, 0).UTC(), Subject: "first subject",
				Paths: []string{".ai-harness/a", "AGENTS.md"}},
			{SHA: strings.Repeat("b", 40), At: time.Unix(30, 0).UTC(), Subject: "second\x1fwith separator",
				Paths: []string{".pi/skills/s/SKILL.md"}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("parse = %+v, want %+v", got, want)
		}
	})
	t.Run("empty output", func(t *testing.T) {
		got, err := parsePathCommits("")
		if err != nil {
			t.Fatal(err)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("parse = %#v, want non-nil empty", got)
		}
	})
	t.Run("path before header is ignored", func(t *testing.T) {
		out := "stray\x00\x1e" + strings.Repeat("a", 40) + "\x1f60\x1fsubject\x00\nAGENTS.md\x00"
		got, err := parsePathCommits(out)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || !reflect.DeepEqual(got[0].Paths, []string{"AGENTS.md"}) {
			t.Errorf("parse = %+v, want the path after the header only", got)
		}
	})
	t.Run("malformed header", func(t *testing.T) {
		if _, err := parsePathCommits("\x1esha\x1f60\x00"); err == nil || !strings.Contains(err.Error(), "header") {
			t.Errorf("err = %v, want header error", err)
		}
	})
	t.Run("bad timestamp", func(t *testing.T) {
		if _, err := parsePathCommits("\x1esha\x1fnot-a-time\x1fsubject\x00"); err == nil || !strings.Contains(err.Error(), "time") {
			t.Errorf("err = %v, want timestamp error", err)
		}
	})
}

func TestRemoteMain(t *testing.T) {
	ctx := context.Background()
	present := testgit.Bare(t, "main", testgit.HarnessFiles)
	absent := testgit.Bare(t, "trunk", testgit.HarnessFiles)
	empty := filepath.Join(t.TempDir(), "empty.git")
	testgit.Run(t, filepath.Dir(empty), "init", "--bare", empty)

	if ok, err := (Exec{}).RemoteMain(ctx, present); err != nil || !ok {
		t.Errorf("present main = %v, %v; want true, nil", ok, err)
	}
	if ok, err := (Exec{}).RemoteMain(ctx, absent); err != nil || ok {
		t.Errorf("absent main = %v, %v; want false, nil", ok, err)
	}
	if ok, err := (Exec{}).RemoteMain(ctx, empty); err != nil || ok {
		t.Errorf("empty repo = %v, %v; want false, nil", ok, err)
	}
}

func TestRemoteMain_Argv(t *testing.T) {
	var got []string
	orig := runGit
	t.Cleanup(func() { runGit = orig })
	runGit = func(ctx context.Context, log *slog.Logger, dir string, args ...string) (string, error) {
		got = append([]string{}, args...)
		if dir != "" {
			t.Errorf("dir = %q, want empty", dir)
		}
		return "abc123\trefs/heads/main\n", nil
	}
	ok, err := (Exec{}).RemoteMain(context.Background(), "https://github.com/acme/tools")
	if err != nil || !ok {
		t.Fatalf("RemoteMain = %v, %v", ok, err)
	}
	want := []string{"ls-remote", "--heads", "--", "https://github.com/acme/tools", "refs/heads/main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
}

func TestRemoteHasMain(t *testing.T) {
	ctx := context.Background()
	present := testgit.Bare(t, "main", testgit.HarnessFiles)
	absent := testgit.Bare(t, "trunk", testgit.HarnessFiles)
	empty := filepath.Join(t.TempDir(), "empty.git")
	testgit.Run(t, filepath.Dir(empty), "init", "--bare", empty)

	if ok, err := (Exec{}).RemoteHasMain(ctx, present); err != nil || !ok {
		t.Errorf("present main = %v, %v; want true, nil", ok, err)
	}
	if ok, err := (Exec{}).RemoteHasMain(ctx, absent); err != nil || ok {
		t.Errorf("absent main = %v, %v; want false, nil", ok, err)
	}
	if ok, err := (Exec{}).RemoteHasMain(ctx, empty); err != nil || ok {
		t.Errorf("empty repo = %v, %v; want false, nil", ok, err)
	}
}

func TestRemoteHasMain_Argv(t *testing.T) {
	var got []string
	orig := runGit
	t.Cleanup(func() { runGit = orig })
	runGit = func(ctx context.Context, log *slog.Logger, dir string, args ...string) (string, error) {
		got = append([]string{}, args...)
		if dir != "" {
			t.Errorf("dir = %q, want empty", dir)
		}
		return "abc123\trefs/heads/main\n", nil
	}
	ok, err := (Exec{}).RemoteHasMain(context.Background(), "https://github.com/acme/tools")
	if err != nil || !ok {
		t.Fatalf("RemoteHasMain = %v, %v", ok, err)
	}
	want := []string{"ls-remote", "--exit-code", "--heads", "--", "https://github.com/acme/tools", "refs/heads/main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
}

func TestRemoteHasMain_Error(t *testing.T) {
	exitErr := func(code int) error {
		err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("not an exit error: %v", err)
		}
		return err
	}
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-remote" {
			return true, "", exitErr(2)
		}
		return false, "", nil
	})
	if ok, err := (Exec{}).RemoteHasMain(context.Background(), "unused"); err != nil || ok {
		t.Errorf("exit 2 = %v, %v; want false, nil", ok, err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-remote" {
			return true, "unexpected", exitErr(2)
		}
		return false, "", nil
	})
	if ok, err := (Exec{}).RemoteHasMain(context.Background(), "unused"); err == nil || ok {
		t.Errorf("exit 2 with output = %v, %v; want false, error", ok, err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-remote" {
			return true, "", exitErr(128)
		}
		return false, "", nil
	})
	if ok, err := (Exec{}).RemoteHasMain(context.Background(), "unused"); err == nil || ok {
		t.Errorf("exit 128 = %v, %v; want false, error", ok, err)
	}
}

func TestRemoteHasMain_RedactsURL(t *testing.T) {
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-remote" {
			return true, "", errors.New("git ls-remote: exit status 128: fatal: unable to access 'https://bot:ghp_secret@github.com/acme/a.git/': Could not resolve host")
		}
		return false, "", nil
	})
	ok, err := (Exec{}).RemoteHasMain(context.Background(), "https://bot:ghp_secret@github.com/acme/a")
	if ok || err == nil {
		t.Fatalf("error = %v, %v; want false, error", ok, err)
	}
	if strings.Contains(err.Error(), "ghp_secret") || !strings.Contains(err.Error(), "github.com/acme/a.git/") {
		t.Errorf("error not redacted: %v", err)
	}
}

func TestRemoteMain_MalformedAndError(t *testing.T) {
	ctx := context.Background()
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-remote" {
			return true, "junk\nabc123\trefs/heads/other\n", nil
		}
		return false, "", nil
	})
	if ok, err := (Exec{}).RemoteMain(ctx, "unused"); err != nil || ok {
		t.Errorf("malformed output = %v, %v; want false, nil", ok, err)
	}

	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "ls-remote" {
			return true, "", errors.New("git ls-remote: exit status 128: fatal: unable to access 'https://bot:ghp_secret@github.com/acme/a.git/': Could not resolve host")
		}
		return false, "", nil
	})
	ok, err := (Exec{}).RemoteMain(ctx, "https://bot:ghp_secret@github.com/acme/a")
	if ok || err == nil {
		t.Fatalf("error = %v, %v; want false, error", ok, err)
	}
	if strings.Contains(err.Error(), "ghp_secret") || !strings.Contains(err.Error(), "github.com/acme/a.git/") {
		t.Errorf("error not redacted: %v", err)
	}
}

func setGitIdentity(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com",
	} {
		t.Setenv(k, v)
	}
}

func TestGitPublishSetupBranch_Argv(t *testing.T) {
	ctx := context.Background()
	var calls [][]string
	stubGit(t, func(args []string) (bool, string, error) {
		calls = append(calls, append([]string(nil), args...))
		switch {
		case len(args) >= 2 && args[0] == "rev-parse":
			return true, "abc123", nil
		case args[0] == "commit" || args[0] == "push" || args[0] == "fetch" || args[0] == "checkout" ||
			args[0] == "check-ref-format" || args[0] == "worktree" || args[0] == "add":
			return true, "", nil
		}
		return false, "", nil
	})
	g := Exec{}
	if err := g.FetchOrigin(ctx, "dir"); err != nil {
		t.Fatal(err)
	}
	if err := g.CheckoutNewBranch(ctx, "dir", "harness-setup-1"); err != nil {
		t.Fatal(err)
	}
	sha, err := g.CommitPaths(ctx, "dir", "chore: add ai-harness project setup", ".ai-harness/harness.yaml", ".ai-harness/README.md")
	if err != nil || sha != "abc123" {
		t.Fatalf("CommitPaths = %q, %v", sha, err)
	}
	if err := g.PushBranch(ctx, "dir", "harness-setup-1"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := g.RefCommit(ctx, "dir", "refs/heads/harness-setup-1")
	if err != nil || !ok || got != "abc123" {
		t.Fatalf("RefCommit = %q, %v, %v", got, ok, err)
	}
	if err := g.AddWorktree(ctx, "dir", "origin/main", "/tmp/wt"); err != nil {
		t.Fatal(err)
	}
	if err := g.RemoveWorktree(ctx, "dir", "/tmp/wt"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"fetch --prune origin",
		"check-ref-format --branch harness-setup-1",
		"checkout -b harness-setup-1 origin/main",
		"add -- .ai-harness/harness.yaml .ai-harness/README.md",
		"commit -q -m chore: add ai-harness project setup -- .ai-harness/harness.yaml .ai-harness/README.md",
		"rev-parse HEAD",
		"check-ref-format --branch harness-setup-1",
		"push -u origin refs/heads/harness-setup-1:refs/heads/harness-setup-1",
		"rev-parse --verify --quiet refs/heads/harness-setup-1^{commit}",
		"worktree add --detach -- /tmp/wt origin/main",
		"worktree remove --force -- /tmp/wt",
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v", calls)
	}
	for i, w := range want {
		if got := strings.Join(calls[i], " "); got != w {
			t.Errorf("call %d = %q, want %q", i, got, w)
		}
	}
}

func TestGitPublishSetupBranch_ErrorsAndArgs(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	if _, err := (Exec{}).CommitPaths(ctx, "dir", "msg"); err == nil {
		t.Error("CommitPaths accepted no paths")
	}
	if err := (Exec{}).AddWorktree(ctx, "dir", "ref", ""); err == nil {
		t.Error("AddWorktree accepted empty dest outside a repo")
	}
	stubGit(t, func(args []string) (bool, string, error) {
		return true, "", boom
	})
	if err := (Exec{}).FetchOrigin(ctx, "dir"); !errors.Is(err, boom) {
		t.Errorf("FetchOrigin err = %v", err)
	}
	if err := (Exec{}).CheckoutNewBranch(ctx, "dir", "bad..name"); err == nil || err.Error() != `invalid branch name "bad..name"` {
		t.Errorf("CheckoutNewBranch invalid = %v", err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "check-ref-format" {
			return true, "", nil
		}
		return true, "", boom
	})
	if err := (Exec{}).CheckoutNewBranch(ctx, "dir", "good"); !errors.Is(err, boom) {
		t.Errorf("CheckoutNewBranch err = %v", err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		return true, "", boom
	})
	if _, err := (Exec{}).CommitPaths(ctx, "dir", "msg", "a"); !errors.Is(err, boom) {
		t.Errorf("CommitPaths add err = %v", err)
	}
	calls := 0
	stubGit(t, func(args []string) (bool, string, error) {
		calls++
		if calls == 1 {
			return true, "", nil
		}
		if calls == 2 {
			return true, "", boom
		}
		return true, "sha", nil
	})
	if _, err := (Exec{}).CommitPaths(ctx, "dir", "msg", "a"); !errors.Is(err, boom) {
		t.Errorf("CommitPaths commit err = %v", err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "check-ref-format" {
			return true, "", boom
		}
		return true, "", nil
	})
	if err := (Exec{}).PushBranch(ctx, "dir", "bad"); err == nil || err.Error() != `invalid branch name "bad"` {
		t.Errorf("PushBranch invalid = %v", err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		if args[0] == "check-ref-format" {
			return true, "", nil
		}
		return true, "", boom
	})
	if err := (Exec{}).PushBranch(ctx, "dir", "good"); !errors.Is(err, boom) {
		t.Errorf("PushBranch err = %v", err)
	}
	stubGit(t, func(args []string) (bool, string, error) {
		return true, "", boom
	})
	if _, ok, err := (Exec{}).RefCommit(ctx, "dir", "x"); ok || !errors.Is(err, boom) {
		t.Errorf("RefCommit err = %v, ok=%v", err, ok)
	}
	if err := (Exec{}).AddWorktree(ctx, "dir", "ref", "dest"); !errors.Is(err, boom) {
		t.Errorf("AddWorktree err = %v", err)
	}
	if err := (Exec{}).RemoveWorktree(ctx, "dir", "dest"); !errors.Is(err, boom) {
		t.Errorf("RemoveWorktree err = %v", err)
	}
	// CommitPaths rev-parse failure.
	calls = 0
	stubGit(t, func(args []string) (bool, string, error) {
		calls++
		if calls == 3 {
			return true, "", boom
		}
		return true, "", nil
	})
	if _, err := (Exec{}).CommitPaths(ctx, "dir", "msg", "a"); !errors.Is(err, boom) {
		t.Errorf("CommitPaths rev-parse err = %v", err)
	}
}

func TestGitPublishSetupBranch(t *testing.T) {
	setGitIdentity(t)
	ctx := context.Background()
	bare := testgit.Bare(t, "main", map[string]string{"README.md": "base\n"})
	dir := filepath.Join(t.TempDir(), "setup", "repo")
	if _, err := (Exec{}).Clone(ctx, bare, dir); err != nil {
		t.Fatal(err)
	}

	t.Run("fetch", func(t *testing.T) {
		testgit.Commit(t, bare, "main", "UPSTREAM.md", "upstream\n")
		if err := (Exec{}).FetchOrigin(ctx, dir); err != nil {
			t.Fatal(err)
		}
		if rev(t, dir, "origin/main") != rev(t, bare, "main") {
			t.Error("fetch did not update origin/main")
		}
		if _, err := os.Stat(filepath.Join(dir, "UPSTREAM.md")); !os.IsNotExist(err) {
			t.Errorf("fetch touched the working tree: %v", err)
		}
	})

	t.Run("checkout new branch", func(t *testing.T) {
		if err := (Exec{}).CheckoutNewBranch(ctx, dir, "a..b"); err == nil {
			t.Error("accepted invalid branch")
		}
		if err := (Exec{}).CheckoutNewBranch(ctx, dir, "harness-setup-x"); err != nil {
			t.Fatal(err)
		}
		if got := rev(t, dir, "HEAD"); got != rev(t, dir, "origin/main") {
			t.Errorf("branch base = %s, want origin/main %s", got, rev(t, dir, "origin/main"))
		}
		if err := (Exec{}).CheckoutNewBranch(ctx, dir, "harness-setup-x"); err == nil {
			t.Error("reused existing branch")
		}
	})

	t.Run("commit only named paths", func(t *testing.T) {
		testgit.Write(t, filepath.Join(dir, ".ai-harness", "harness.yaml"), "harness\n")
		testgit.Write(t, filepath.Join(dir, "other.txt"), "other\n")
		testgit.Run(t, dir, "add", "other.txt")
		sha, err := (Exec{}).CommitPaths(ctx, dir, "chore: add ai-harness project setup", ".ai-harness/harness.yaml")
		if err != nil {
			t.Fatal(err)
		}
		if sha != rev(t, dir, "HEAD") || len(sha) != 40 {
			t.Errorf("commit = %q", sha)
		}
		files := testgit.Run(t, dir, "show", "--name-only", "--format=", "HEAD")
		if strings.TrimSpace(files) != ".ai-harness/harness.yaml" {
			t.Errorf("committed files = %q", files)
		}
		status := testgit.Run(t, dir, "status", "--porcelain")
		if !strings.Contains(status, "A  other.txt") {
			t.Errorf("staged other path changed status: %q", status)
		}
		// A no-change commit fails.
		if _, err := (Exec{}).CommitPaths(ctx, dir, "noop", ".ai-harness/harness.yaml"); err == nil {
			t.Error("no-change commit succeeded")
		}
	})

	t.Run("ref commit", func(t *testing.T) {
		if _, ok, err := (Exec{}).RefCommit(ctx, dir, "refs/heads/missing"); err != nil || ok {
			t.Errorf("missing ref = %v, %v", ok, err)
		}
		sha, ok, err := (Exec{}).RefCommit(ctx, dir, "refs/heads/harness-setup-x")
		if err != nil || !ok || sha != rev(t, dir, "HEAD") {
			t.Errorf("ref commit = %q, %v, %v", sha, ok, err)
		}
	})

	t.Run("push branch and reject non-fast-forward", func(t *testing.T) {
		if err := (Exec{}).PushBranch(ctx, dir, "harness-setup-x"); err != nil {
			t.Fatal(err)
		}
		if rev(t, bare, "refs/heads/harness-setup-x") != rev(t, dir, "harness-setup-x") {
			t.Error("branch not pushed")
		}
		// Move the remote branch independently, then push a divergent local commit.
		work := filepath.Join(t.TempDir(), "other")
		testgit.Run(t, "", "clone", "--branch", "harness-setup-x", bare, work)
		testgit.Write(t, filepath.Join(work, "remote.txt"), "remote\n")
		testgit.Run(t, work, "add", "-A")
		testgit.Run(t, work, "-c", "commit.gpgsign=false", "commit", "-m", "remote")
		testgit.Run(t, work, "push", "origin", "harness-setup-x")
		remoteTip := rev(t, bare, "refs/heads/harness-setup-x")
		testgit.Write(t, filepath.Join(dir, ".ai-harness", "harness.yaml"), "changed\n")
		if _, err := (Exec{}).CommitPaths(ctx, dir, "update", ".ai-harness/harness.yaml"); err != nil {
			t.Fatal(err)
		}
		if err := (Exec{}).PushBranch(ctx, dir, "harness-setup-x"); err == nil {
			t.Fatal("non-fast-forward push succeeded")
		}
		if rev(t, bare, "refs/heads/harness-setup-x") != remoteTip {
			t.Error("failed push moved the remote branch")
		}
	})

	t.Run("hook refusal leaves remote untouched", func(t *testing.T) {
		testgit.Run(t, dir, "checkout", "-b", "harness-setup-y")
		testgit.Write(t, filepath.Join(dir, "hook.txt"), "value\n")
		if _, err := (Exec{}).CommitPaths(ctx, dir, "hook test", "hook.txt"); err != nil {
			t.Fatal(err)
		}
		hook := filepath.Join(bare, "hooks", "pre-receive")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\necho refused\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := (Exec{}).PushBranch(ctx, dir, "harness-setup-y"); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Fatalf("hook refusal err = %v", err)
		}
		if out := testgit.Run(t, bare, "branch", "--list", "harness-setup-y"); strings.TrimSpace(out) != "" {
			t.Errorf("hook-refused branch exists: %q", out)
		}
	})

	t.Run("worktree add and remove", func(t *testing.T) {
		dest := filepath.Join(filepath.Dir(dir), "wt")
		if err := (Exec{}).AddWorktree(ctx, dir, "origin/main", dest); err != nil {
			t.Fatal(err)
		}
		if rev(t, dest, "HEAD") != rev(t, dir, "origin/main") {
			t.Error("worktree not at origin/main")
		}
		if err := (Exec{}).AddWorktree(ctx, dir, "no-such-ref", filepath.Join(filepath.Dir(dir), "badwt")); err == nil {
			t.Error("worktree accepted missing ref")
		}
		if err := (Exec{}).RemoveWorktree(ctx, dir, dest); err != nil {
			t.Fatal(err)
		}
		if err := (Exec{}).RemoveWorktree(ctx, dir, dest); err == nil {
			t.Error("removing missing worktree succeeded")
		}
	})
}
