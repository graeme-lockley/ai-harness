package execute

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

func logger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewJSONHandler(&buf, nil)), &buf
}

// fakeGit clones by running setup on the directory, and freshens by returning commit or err.
type fakeGit struct {
	setup       func(dir string)
	cloneErr    error
	freshErr    error
	freshens    []string
	freshenDirs []string

	landing     Landing
	landErr     error
	landHook    func(ctx context.Context)
	lands       int
	onMain      bool
	ancestorErr error
	ancestry    []string

	reviewDiff    string
	reviewCommits string
	reviewErr     error
	reviews       int
}

func (f *fakeGit) Clone(_ context.Context, _, dir string) (string, error) {
	if f.cloneErr != nil {
		return "", f.cloneErr
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if f.setup != nil {
		f.setup(dir)
	}
	return "c0", nil
}

func (f *fakeGit) Freshen(_ context.Context, dir, branch string) (string, error) {
	f.freshens = append(f.freshens, branch)
	f.freshenDirs = append(f.freshenDirs, dir)
	return "c1", f.freshErr
}

func (f *fakeGit) Land(ctx context.Context, _, _ string, out io.Writer) (Landing, error) {
	f.lands++
	if f.landHook != nil {
		f.landHook(ctx)
	}
	fmt.Fprintln(out, "harness: fake land")
	return f.landing, f.landErr
}

func (f *fakeGit) IsAncestor(_ context.Context, dir, commit, of string) (bool, error) {
	f.ancestry = append(f.ancestry, dir+" "+commit+" "+of)
	return f.onMain, f.ancestorErr
}

func (f *fakeGit) Review(_ context.Context, _ string) (string, string, error) {
	f.reviews++
	return f.reviewDiff, f.reviewCommits, f.reviewErr
}

func job(t *testing.T, run string) Job {
	root := t.TempDir()
	return Job{
		RunID: "r1", Project: "acme/tools", Card: "card-1", Step: "action", Run: run, Timeout: 5 * time.Second,
		Workspace: "ws1", Dir: filepath.Join(root, "workspaces", "acme", "tools", "ws1"), Remote: "remote",
		Branch: "main", Content: "---\nid: card-1\n---\nbody\n", Facts: map[string]any{"a": "1"},
		Log: filepath.Join(root, "runs", "acme", "tools", "card-1", "r1.log"),
	}
}

func readLog(t *testing.T, j Job) string {
	t.Helper()
	b, err := os.ReadFile(j.Log)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRun_RealWorkspace(t *testing.T) {
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	log, buf := logger()
	e := New(ExecGit{}, "/sys/home", log)
	j := job(t, `printf '%s|%s|%s|%s\n' "$PROJECT_HOME" "$SYSTEM_HOME" "$HARNESS_FACTS" "$(pwd -P)"
cat "$HARNESS_CARD"
echo "edited" >> "$HARNESS_CARD"
echo '{"summary":"all good","facts":{"branch":"main","n":2}}' > "$HARNESS_OUTPUT"
git status --porcelain`)
	j.Remote, j.Freshen = bare, true

	var got Result
	e.Run(context.Background(), j, func(r Result) { got = r })
	e.Wait()

	if got.RunID != "r1" || got.Outcome != OK || got.ExitCode != 0 || got.Summary != "all good" || !got.Freshened {
		t.Errorf("result = %+v", got)
	}
	if got.Facts["branch"] != "main" || got.Facts["n"] != float64(2) {
		t.Errorf("facts = %v", got.Facts)
	}
	if !strings.HasSuffix(got.Content, "body\nedited\n") {
		t.Errorf("content = %q", got.Content)
	}
	out := readLog(t, j)
	real, _ := filepath.EvalSymlinks(j.Dir)
	if !strings.Contains(out, j.Dir+"|/sys/home|{\"a\":\"1\"}|"+real+"\n") || !strings.Contains(out, "id: card-1") {
		t.Errorf("log =\n%s", out)
	}
	if strings.Contains(out, ".harness") {
		t.Errorf(".harness is not excluded from git:\n%s", out)
	}
	created := `"msg":"workspace created","project":"acme/tools","card":"card-1","workspace":"ws1","dir":"` + j.Dir + `"`
	freshened := `"msg":"workspace freshened","project":"acme/tools","card":"card-1","workspace":"ws1","branch":"main"`
	for _, want := range []string{created, freshened} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("server log missing %s:\n%s", want, buf.String())
		}
	}

	j.Run, j.Freshen, j.RunID = `test ! -e "$HARNESS_OUTPUT" && exit 3`, false, "r2"
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != 3 || res.Summary != "" || res.Facts != nil || res.Freshened {
		t.Errorf("a later step must not clone, freshen or see the old output: %+v %v", res, ok)
	}
	if b, _ := os.ReadFile(filepath.Join(j.Dir, ".git", "info", "exclude")); strings.Count(string(b), ".harness/") != 1 {
		t.Errorf("exclude = %q", b)
	}

	if _, err := os.Stat(j.Dir + ".clone"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the clone was not moved into place: %v", err)
	}

	testgit.Run(t, bare, "branch", "feat", "main")
	testgit.Commit(t, bare, "feat", "feat.txt", "x")
	testgit.Write(t, filepath.Join(j.Dir, "scratch.txt"), "left over")
	j.Run, j.Freshen, j.Branch, j.RunID = `test "$(git rev-parse --abbrev-ref HEAD)" = feat && test -f feat.txt && test ! -e scratch.txt`, true, "feat", "r3"
	if res, _ := e.run(context.Background(), j); res.Outcome != OK || !res.Freshened {
		t.Errorf("freshen onto feat = %+v\n%s", res, readLog(t, j))
	}
}

func TestRun_FailedCommandHarvestsLogTail(t *testing.T) {
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	j := job(t, `i=1; while [ $i -le 20 ]; do echo "  line $i  "; i=$((i+1)); done; echo; echo "   "; exit 2`)
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != 2 {
		t.Fatalf("result = %+v", res)
	}
	var want []string
	for i := 6; i <= 20; i++ {
		want = append(want, fmt.Sprintf("line %d", i))
	}
	if got := strings.Join(want, "\n"); res.Summary != got {
		t.Errorf("summary = %q, want %q", res.Summary, got)
	}

	j.RunID, j.Run = "r2", `echo boom; echo '{"summary":"own summary"}' > "$HARNESS_OUTPUT"; exit 4`
	res, ok = e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != 4 || res.Summary != "own summary" {
		t.Errorf("output summary must win: %+v", res)
	}

	if got := lastLines(filepath.Join(t.TempDir(), "missing.log"), summaryLines); got != "" {
		t.Errorf("missing log lastLines = %q", got)
	}
}

func TestRun_ReviewArtifacts(t *testing.T) {
	log, buf := logger()
	g := &fakeGit{reviewDiff: "diff body", reviewCommits: "commits body"}
	e := New(g, "/h", log)
	j := job(t, "true")
	j.ReviewArtifacts = true
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != OK {
		t.Fatalf("result = %+v", res)
	}
	if g.reviews != 1 {
		t.Errorf("Review calls = %d, want 1", g.reviews)
	}
	dir := filepath.Join(j.Dir, HarnessDir)
	for name, want := range map[string]string{DiffFile: "diff body", CommitsFile: "commits body"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	var rec map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var one map[string]any
		if err := json.Unmarshal([]byte(line), &one); err == nil && one["msg"] == "review artifacts written" {
			rec = one
		}
	}
	if rec == nil || rec["project"] != "acme/tools" || rec["card"] != "card-1" || rec["run_id"] != "r1" ||
		rec["dir"] != j.Dir || len(rec) != 7 {
		t.Errorf("review record = %v; server log = %s", rec, buf.String())
	}
	if strings.Contains(buf.String(), "diff body") || strings.Contains(buf.String(), "commits body") {
		t.Errorf("review content was logged: %s", buf.String())
	}

	j.RunID, j.ReviewArtifacts = "r2", false
	j.Run = "test ! -e .harness/" + DiffFile + " && test ! -e .harness/" + CommitsFile
	if res, ok := e.run(context.Background(), j); !ok || res.Outcome != OK || g.reviews != 1 {
		t.Errorf("a non-review job must clear both files without calling Review: %+v reviews=%d", res, g.reviews)
	}
}

func TestRun_ReviewArtifactsFail(t *testing.T) {
	log, _ := logger()
	j := job(t, "true")
	j.ReviewArtifacts = true
	g := &fakeGit{reviewErr: errors.New("bad revision origin/main")}
	res, ok := New(g, "/h", log).run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.Summary != "bad revision origin/main" {
		t.Errorf("result = %+v", res)
	}
	if !strings.Contains(readLog(t, j), "harness: bad revision origin/main") {
		t.Errorf("log = %q", readLog(t, j))
	}
}

func TestRun_ReviewArtifactsRealGitIsClean(t *testing.T) {
	log, _ := logger()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	j := job(t, "true")
	j.Remote, j.Branch, j.ReviewArtifacts = bare, "main", true
	res, ok := New(ExecGit{}, "/h", log).run(context.Background(), j)
	if !ok || res.Outcome != OK {
		t.Fatalf("result = %+v\n%s", res, readLog(t, j))
	}
	for _, name := range []string{DiffFile, CommitsFile} {
		if _, err := os.Stat(filepath.Join(j.Dir, HarnessDir, name)); err != nil {
			t.Errorf("%s not written: %v", name, err)
		}
	}
	if got := testgit.Run(t, j.Dir, "status", "--porcelain"); got != "" {
		t.Errorf("git status not clean:\n%s", got)
	}
}

func TestRun_BadOutputAndNoFacts(t *testing.T) {
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	j := job(t, `echo 'not json' > "$HARNESS_OUTPUT"; rm "$HARNESS_CARD"`)
	j.Facts = nil
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != OK || res.Content != "" || res.Summary != "" {
		t.Errorf("result = %+v", res)
	}
	if out := readLog(t, j); !strings.Contains(out, "harness: ignoring output.json") {
		t.Errorf("log = %s", out)
	}

	j.Run = `echo "$HARNESS_FACTS"`
	if _, ok := e.run(context.Background(), j); !ok || !strings.Contains(readLog(t, j), "{}") {
		t.Errorf("nil facts not passed as {}: %s", readLog(t, j))
	}
}

func TestRun_Requirements(t *testing.T) {
	t.Setenv("HARNESS_REQUIREMENTS", "/leaked.json")
	t.Setenv("PROJECT_HOME", "/leaked")
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	j := job(t, `test "$HARNESS_REQUIREMENTS" = "$PROJECT_HOME/.harness/requirements.json" && test "$(cat "$HARNESS_REQUIREMENTS")" = '{"gates":[]}'`)
	j.Requirements = `{"gates":[]}`
	if res, _ := e.run(context.Background(), j); res.Outcome != OK {
		t.Errorf("with requirements = %+v\n%s", res, readLog(t, j))
	}
	j.Requirements, j.Run = "", `test -z "${HARNESS_REQUIREMENTS+set}" && test ! -e .harness/requirements.json`
	if res, _ := e.run(context.Background(), j); res.Outcome != OK {
		t.Errorf("a column without card gates must not see earlier requirements = %+v\n%s", res, readLog(t, j))
	}
}

func TestRun_InheritedEnvIsStripped(t *testing.T) {
	t.Setenv("PROJECT_HOME", "/leaked")
	t.Setenv("HARNESS_CARD", "/leaked/card.md")
	t.Setenv("HARNESS_ADDR", "127.0.0.1:1")
	log, _ := logger()
	e := New(&fakeGit{}, "/sys/home", log)
	j := job(t, `printf '%s|%s|%s\n' "$PROJECT_HOME" "$HARNESS_CARD" "$HARNESS_ADDR"`)
	if res, _ := e.run(context.Background(), j); res.Outcome != OK {
		t.Errorf("run = %+v\n%s", res, readLog(t, j))
	}
	want := j.Dir + "|" + filepath.Join(j.Dir, ".harness", "card.md") + "|127.0.0.1:1"
	if got := strings.TrimSpace(readLog(t, j)); got != want {
		t.Errorf("child env = %q, want %q", got, want)
	}
}

func TestChildEnv(t *testing.T) {
	t.Setenv("PROJECT_HOME", "/leaked")
	t.Setenv("HARNESS_REQUIREMENTS", "/leaked.json")
	t.Setenv("HARNESS_ADDR", "127.0.0.1:1")
	got := ChildEnv([]string{"HARNESS_CARD=/c"})
	has := func(prefix string) bool {
		for _, kv := range got {
			if strings.HasPrefix(kv, prefix) {
				return true
			}
		}
		return false
	}
	if has("PROJECT_HOME=") || has("HARNESS_REQUIREMENTS=") {
		t.Errorf("ChildEnv kept an inherited run variable: %v", got)
	}
	if !has("HARNESS_ADDR=") {
		t.Errorf("ChildEnv dropped HARNESS_ADDR: %v", got)
	}
	if !has("PATH=") {
		t.Errorf("ChildEnv dropped PATH: %v", got)
	}
	if len(got) == 0 || got[len(got)-1] != "HARNESS_CARD=/c" {
		t.Errorf("ChildEnv must end with env: %v", got)
	}
}

// background starts a sleep in the background of a command, recording its pid in the
// workspace's bg.pid.
const background = `sleep 30 & echo $! > "$PROJECT_HOME/bg.pid"; `

// waitDead fails unless the process whose pid the command recorded is gone within a few seconds.
func waitDead(t *testing.T, j Job) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(j.Dir, "bg.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("background process %d outlived its run", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRun_Timeout(t *testing.T) {
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	j := job(t, background+`sleep 30`)
	j.Timeout = 500 * time.Millisecond
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary != "timed out after 500ms" {
		t.Errorf("result = %+v", res)
	}
	waitDead(t, j)
	if !strings.Contains(readLog(t, j), "harness: timed out after 500ms") {
		t.Error("timeout not in log")
	}
}

func TestRun_BackgroundOfASuccessfulCommandIsKilled(t *testing.T) {
	log, _ := logger()
	j := job(t, background+`exit 0`)
	res, ok := New(&fakeGit{}, "/h", log).run(context.Background(), j)
	if !ok || res.Outcome != OK {
		t.Errorf("result = %+v", res)
	}
	waitDead(t, j)
}

func TestRun_Shutdown(t *testing.T) {
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	ctx, cancel := context.WithCancel(context.Background())
	j := job(t, background+`sleep 30`)
	called := false
	e.Run(ctx, j, func(Result) { called = true })
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(j.Dir, "bg.pid")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the command never started")
		}
	}
	cancel()
	e.Wait()
	if called {
		t.Error("a run cancelled by shutdown reported a result")
	}
	waitDead(t, j)

	// Cancelled before setup: git fails because of the cancel, and nothing is reported.
	g := &fakeGit{cloneErr: context.Canceled}
	if _, ok := New(g, "/h", log).run(ctx, job(t, "true")); ok {
		t.Error("setup failure during shutdown reported a result")
	}

	// Cancelled before staging: the stage failure also reports nothing.
	staged := &fakeGit{setup: func(dir string) { testgit.Write(t, filepath.Join(dir, HarnessDir), "x") }}
	if _, ok := New(staged, "/h", log).run(ctx, job(t, "true")); ok {
		t.Error("stage failure during shutdown reported a result")
	}
}

func TestRun_ShellMissing(t *testing.T) {
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	e.shell = filepath.Join(t.TempDir(), "no-shell")
	j := job(t, "true")
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary == "" {
		t.Errorf("result = %+v", res)
	}
	if !strings.Contains(readLog(t, j), "harness: ") {
		t.Error("start failure not in log")
	}
}

func TestRun_SetupFailures(t *testing.T) {
	writeFile := func(rel string) func(string) {
		return func(dir string) { testgit.Write(t, filepath.Join(dir, rel), "x") }
	}
	mkdir := func(rel string) func(string) {
		return func(dir string) {
			if err := os.MkdirAll(filepath.Join(dir, rel), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	cases := []struct {
		name      string
		git       *fakeGit
		freshened bool
	}{
		{"clone", &fakeGit{cloneErr: errors.New("clone refused")}, false},
		{"workspace appears during the clone", &fakeGit{setup: func(tmp string) {
			testgit.Write(t, filepath.Join(strings.TrimSuffix(tmp, ".clone"), "x"), "x")
		}}, false},
		{"git is a file", &fakeGit{setup: writeFile(".git")}, false},
		{"exclude is a directory", &fakeGit{setup: mkdir(".git/info/exclude")}, false},
		{"freshen", &fakeGit{freshErr: errors.New("fetch refused")}, false},
		{"harness is a file", &fakeGit{setup: writeFile(HarnessDir)}, true},
		{"output is a directory", &fakeGit{setup: writeFile(HarnessDir + "/" + OutputFile + "/x")}, true},
		{"card is a directory", &fakeGit{setup: mkdir(HarnessDir + "/" + CardFile)}, true},
		{"diff.patch is a directory", &fakeGit{setup: writeFile(HarnessDir + "/" + DiffFile + "/x")}, true},
	}
	for _, tc := range cases {
		log, _ := logger()
		j := job(t, "true")
		j.Freshen = true
		res, ok := New(tc.git, "/h", log).run(context.Background(), j)
		if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary == "" || res.Freshened != tc.freshened {
			t.Errorf("%s: result = %+v", tc.name, res)
			continue
		}
		if !strings.Contains(readLog(t, j), "harness: "+res.Summary) {
			t.Errorf("%s: error not in log", tc.name)
		}
	}
}

func TestRun_ExcludeAppends(t *testing.T) {
	log, _ := logger()
	j := job(t, "true")
	g := &fakeGit{setup: writeExclude(t, "*.tmp")}
	if _, ok := New(g, "/h", log).run(context.Background(), j); !ok {
		t.Fatal("no result")
	}
	b, _ := os.ReadFile(filepath.Join(j.Dir, ".git", "info", "exclude"))
	if string(b) != "*.tmp\n.harness/\n" {
		t.Errorf("exclude = %q", b)
	}
	if len(g.freshens) != 0 {
		t.Errorf("freshened without being asked: %v", g.freshens)
	}
}

func TestRun_InterruptedCloneIsRedone(t *testing.T) {
	log, _ := logger()
	j := job(t, "test -f cloned")
	testgit.Write(t, filepath.Join(j.Dir+".clone", "partial"), "x")
	g := &fakeGit{setup: func(dir string) {
		if _, err := os.Stat(filepath.Join(dir, "partial")); err == nil {
			t.Error("the partial clone was not cleared")
		}
		testgit.Write(t, filepath.Join(dir, "cloned"), "x")
	}}
	if res, ok := New(g, "/h", log).run(context.Background(), j); !ok || res.Outcome != OK {
		t.Errorf("result = %+v", res)
	}
}

func writeExclude(t *testing.T, body string) func(string) {
	return func(dir string) { testgit.Write(t, filepath.Join(dir, ".git", "info", "exclude"), body) }
}

func TestRun_LogUnavailable(t *testing.T) {
	for name, at := range map[string]func(root string) string{
		"parent is a file": func(root string) string {
			testgit.Write(t, filepath.Join(root, "runs"), "x")
			return filepath.Join(root, "runs", "r.log")
		},
		"log is a directory": func(root string) string {
			if err := os.MkdirAll(filepath.Join(root, "r.log"), 0o755); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(root, "r.log")
		},
	} {
		log, buf := logger()
		j := job(t, "true")
		j.Log = at(t.TempDir())
		res, ok := New(&fakeGit{}, "/h", log).run(context.Background(), j)
		if !ok || res.Outcome != Stuck || res.Summary == "" {
			t.Errorf("%s: result = %+v", name, res)
		}
		var rec map[string]any
		if err := json.Unmarshal(buf.Bytes(), &rec); err != nil || rec["msg"] != "run log unavailable" || rec["run_id"] != "r1" {
			t.Errorf("%s: server log = %s", name, buf.String())
		}
	}
}
