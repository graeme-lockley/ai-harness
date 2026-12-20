package execute

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

func logger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewJSONHandler(&buf, nil)), &buf
}

// fakeGit clones by running setup on the directory, and freshens by returning commit or err.
type fakeGit struct {
	setup    func(dir string)
	cloneErr error
	freshErr error
	freshens []string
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

func (f *fakeGit) Freshen(_ context.Context, _, branch string) (string, error) {
	f.freshens = append(f.freshens, branch)
	return "c1", f.freshErr
}

func job(t *testing.T, run string) Job {
	root := t.TempDir()
	return Job{
		RunID: "r1", Card: "card-1", Step: "action", Run: run, Timeout: 5 * time.Second,
		Workspace: filepath.Join(root, "workspaces", "acme", "tools", "ws1"), Remote: "remote",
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
	e := New(gitclient.Exec{}, "/sys/home", log)
	j := job(t, `printf '%s|%s|%s|%s\n' "$PROJECT_HOME" "$SYSTEM_HOME" "$HARNESS_FACTS" "$(pwd -P)"
cat "$HARNESS_CARD"
echo "edited" >> "$HARNESS_CARD"
echo '{"summary":"all good","facts":{"branch":"main","n":2}}' > "$HARNESS_OUTPUT"
git status --porcelain`)
	j.Remote, j.Freshen = bare, true

	var got Result
	e.Run(context.Background(), j, func(r Result) { got = r })
	e.Wait()

	if got.RunID != "r1" || got.Outcome != OK || got.ExitCode != 0 || got.Summary != "all good" {
		t.Errorf("result = %+v", got)
	}
	if got.Facts["branch"] != "main" || got.Facts["n"] != float64(2) {
		t.Errorf("facts = %v", got.Facts)
	}
	if !strings.HasSuffix(got.Content, "body\nedited\n") {
		t.Errorf("content = %q", got.Content)
	}
	out := readLog(t, j)
	real, _ := filepath.EvalSymlinks(j.Workspace)
	if !strings.Contains(out, j.Workspace+"|/sys/home|{\"a\":\"1\"}|"+real+"\n") || !strings.Contains(out, "id: card-1") {
		t.Errorf("log =\n%s", out)
	}
	if strings.Contains(out, ".harness") {
		t.Errorf(".harness is not excluded from git:\n%s", out)
	}
	for _, want := range []string{`"msg":"workspace created"`, `"msg":"workspace freshened"`, `"branch":"main"`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("server log missing %s:\n%s", want, buf.String())
		}
	}

	// A second step in the same workspace: no clone, no freshen, and the old output is gone.
	j.Run, j.Freshen, j.RunID = `test ! -e "$HARNESS_OUTPUT" && exit 3`, false, "r2"
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != 3 || res.Summary != "" || res.Facts != nil {
		t.Errorf("second run = %+v %v", res, ok)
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

func TestRun_Timeout(t *testing.T) {
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	j := job(t, `sleep 30 & sleep 30`)
	j.Timeout = 200 * time.Millisecond
	begin := time.Now()
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary != "timed out after 200ms" {
		t.Errorf("result = %+v", res)
	}
	if time.Since(begin) > 10*time.Second {
		t.Error("timeout did not kill the process group")
	}
	if !strings.Contains(readLog(t, j), "harness: timed out after 200ms") {
		t.Error("timeout not in log")
	}
}

func TestRun_Shutdown(t *testing.T) {
	log, _ := logger()
	e := New(&fakeGit{}, "/h", log)
	ctx, cancel := context.WithCancel(context.Background())
	j := job(t, `sleep 30`)
	called := false
	e.Run(ctx, j, func(Result) { called = true })
	time.Sleep(200 * time.Millisecond)
	cancel()
	e.Wait()
	if called {
		t.Error("a run cancelled by shutdown reported a result")
	}

	// Cancelled before setup: git fails because of the cancel, and nothing is reported.
	g := &fakeGit{cloneErr: context.Canceled}
	if _, ok := New(g, "/h", log).run(ctx, job(t, "true")); ok {
		t.Error("setup failure during shutdown reported a result")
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
		name string
		git  *fakeGit
	}{
		{"clone", &fakeGit{cloneErr: errors.New("clone refused")}},
		{"git is a file", &fakeGit{setup: writeFile(".git")}},
		{"exclude is a directory", &fakeGit{setup: mkdir(".git/info/exclude")}},
		{"freshen", &fakeGit{freshErr: errors.New("fetch refused")}},
		{"harness is a file", &fakeGit{setup: writeFile(HarnessDir)}},
		{"output is a directory", &fakeGit{setup: writeFile(HarnessDir + "/" + OutputFile + "/x")}},
		{"card is a directory", &fakeGit{setup: mkdir(HarnessDir + "/" + CardFile)}},
	}
	for _, tc := range cases {
		log, _ := logger()
		j := job(t, "true")
		j.Freshen = true
		res, ok := New(tc.git, "/h", log).run(context.Background(), j)
		if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary == "" {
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
	b, _ := os.ReadFile(filepath.Join(j.Workspace, ".git", "info", "exclude"))
	if string(b) != "*.tmp\n.harness/\n" {
		t.Errorf("exclude = %q", b)
	}
	if len(g.freshens) != 0 {
		t.Errorf("freshened without being asked: %v", g.freshens)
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
