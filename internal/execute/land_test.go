package execute

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

// mirror pulls a real `repos/` clone, or fails with err.
type mirror struct {
	dir      string
	err      error
	checkErr error
	asked    []string
	checked  []string
}

func (m *mirror) CheckLand(_ context.Context, dir string) error {
	m.checked = append(m.checked, dir)
	return m.checkErr
}

func (m *mirror) Refresh(ctx context.Context, project string) (string, error) {
	m.asked = append(m.asked, project)
	if m.err != nil {
		return "", m.err
	}
	if _, _, err := (gitclient.Exec{}).Pull(ctx, m.dir); err != nil {
		return "", err
	}
	return m.dir, nil
}

func landJob(t *testing.T) Job {
	j := job(t, "")
	j.Kind, j.Step, j.Branch = KindLand, "publish", "card"
	return j
}

func TestRun_LandReal(t *testing.T) {
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com"} {
		t.Setenv(k, v)
	}
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	repos := filepath.Join(t.TempDir(), "repos")
	if _, err := (gitclient.Exec{}).Clone(ctx, bare, repos); err != nil {
		t.Fatal(err)
	}
	log, buf := logger()
	e := New(ExecGit{}, "/h", log)
	m := &mirror{dir: repos}
	e.SetMirror(m)

	j := landJob(t)
	j.Remote = bare
	if _, err := (gitclient.Exec{}).Clone(ctx, bare, j.Dir); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, j.Dir, "checkout", "-b", "card")
	testgit.Write(t, filepath.Join(j.Dir, "CARD.md"), "card\n")
	testgit.Run(t, j.Dir, "add", "-A")
	testgit.Run(t, j.Dir, "-c", "commit.gpgsign=false", "commit", "-m", "card work")
	tip := strings.TrimSpace(testgit.Run(t, j.Dir, "rev-parse", "card"))

	res, ok := e.run(ctx, j)
	if !ok || res.Outcome != OK || res.ExitCode != 0 || res.Summary != "landed card at "+tip {
		t.Fatalf("result = %+v\n%s", res, readLog(t, j))
	}
	if strings.TrimSpace(testgit.Run(t, repos, "rev-parse", "HEAD")) != tip || m.asked[0] != "acme/tools" {
		t.Errorf("repos/ was not pulled to the landed commit: %v", m.asked)
	}
	out := readLog(t, j)
	if !strings.Contains(out, "harness: landed card ("+tip+") on origin/main") ||
		!strings.Contains(out, "harness: evidence: "+tip+" is on origin/main and on main in "+repos) {
		t.Errorf("log =\n%s", out)
	}
	landed := `"msg":"card landed","project":"acme/tools","card":"card-1","run_id":"r1","branch":"card","commit":"` + tip + `","tries":1,"already":false,"marker":"refs/harness/landed/card"`
	if !strings.Contains(buf.String(), landed) {
		t.Errorf("server log missing %s:\n%s", landed, buf.String())
	}
	if res.Facts["sha"] != tip {
		t.Errorf("land facts = %v, want sha %s", res.Facts, tip)
	}

	j.RunID = "r2"
	if res, _ := e.run(ctx, j); res.Outcome != OK || res.Summary != "card was already on main at "+tip {
		t.Errorf("second land = %+v", res)
	}
}

func TestRun_LandRecordsShaFact(t *testing.T) {
	log, _ := logger()
	g := &fakeGit{landing: Landing{Commit: "c9", Tries: 1}, onMain: true}
	e := New(g, "/h", log)
	e.SetMirror(stubMirror{&mirror{}})
	res, _ := e.run(context.Background(), landJob(t))
	if res.Outcome != OK || res.Facts["sha"] != "c9" {
		t.Errorf("landed result = %+v, facts = %v", res, res.Facts)
	}

	g = &fakeGit{landErr: errors.New("rebase conflicts")}
	e = New(g, "/h", log)
	e.SetMirror(stubMirror{&mirror{}})
	res, _ = e.run(context.Background(), landJob(t))
	if res.Outcome != Stuck || res.Facts != nil {
		t.Errorf("failed land result = %+v, facts = %v", res, res.Facts)
	}
}

func TestRun_LandDoesNotStageTheCardFile(t *testing.T) {
	log, _ := logger()
	g := &fakeGit{landing: Landing{Commit: "c9", Tries: 1}, onMain: true}
	e := New(g, "/h", log)
	e.SetMirror(stubMirror{&mirror{}})
	j := landJob(t)
	testgit.Write(t, filepath.Join(j.Dir, HarnessDir, OutputFile), `{"summary":"bogus","facts":{"sha":"bogus"}}`)
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != OK || res.Facts["sha"] != "c9" || res.Summary != "landed card at c9" || res.Content != "" {
		t.Errorf("result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(j.Dir, HarnessDir, CardFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a land must not write card.md: %v", err)
	}
}

func TestCheckLandConfigFreshensThenChecksMirror(t *testing.T) {
	log, _ := logger()
	g := &fakeGit{}
	m := &mirror{}
	e := New(g, "/h", log)
	e.SetMirror(m)
	if err := e.CheckLandConfig(context.Background(), "/ws", "card"); err != nil {
		t.Fatalf("CheckLandConfig = %v", err)
	}
	if len(g.freshens) != 1 || g.freshens[0] != "card" || len(g.freshenDirs) != 1 || g.freshenDirs[0] != "/ws" {
		t.Errorf("freshens = %v dirs = %v, want card at /ws", g.freshens, g.freshenDirs)
	}
	if len(m.checked) != 1 || m.checked[0] != "/ws" {
		t.Errorf("checked = %v, want /ws", m.checked)
	}
}

func TestCheckLandConfigWrapsUnloadableConfig(t *testing.T) {
	log, _ := logger()
	g := &fakeGit{}
	m := &mirror{checkErr: errors.New("boards/build.board.yaml: unknown field views")}
	e := New(g, "/h", log)
	e.SetMirror(m)
	err := e.CheckLandConfig(context.Background(), "/ws", "card-x")
	if !errors.Is(err, ErrLandConfig) {
		t.Fatalf("CheckLandConfig = %v, want ErrLandConfig", err)
	}
	want := "branch harness config unloadable: boards/build.board.yaml: unknown field views; " +
		"rebuild and restart the server with the new code from branch card-x"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestCheckLandConfigFreshenErrorIsNotConfigWait(t *testing.T) {
	log, _ := logger()
	freshErr := errors.New("fetch origin: network down")
	g := &fakeGit{freshErr: freshErr}
	m := &mirror{}
	e := New(g, "/h", log)
	e.SetMirror(m)
	err := e.CheckLandConfig(context.Background(), "/ws", "card")
	if err != freshErr || errors.Is(err, ErrLandConfig) {
		t.Errorf("CheckLandConfig = %v, want unwrapped freshen error", err)
	}
	if len(m.checked) != 0 {
		t.Errorf("mirror was checked after a freshen error: %v", m.checked)
	}
}

func TestCheckLandConfigWithoutMirrorPasses(t *testing.T) {
	log, _ := logger()
	g := &fakeGit{}
	e := New(g, "/h", log)
	if err := e.CheckLandConfig(context.Background(), "/ws", "card"); err != nil {
		t.Errorf("CheckLandConfig without mirror = %v", err)
	}
	if len(g.freshens) != 1 || g.freshens[0] != "card" {
		t.Errorf("freshens = %v, want card", g.freshens)
	}
}

func TestRun_LandRefusesUnloadableConfig(t *testing.T) {
	log, buf := logger()
	g := &fakeGit{landing: Landing{Commit: "c9", Tries: 1}, onMain: true}
	e := New(g, "/h", log)
	m := &mirror{checkErr: errors.New("boards/build.board.yaml: entry nope is not a column")}
	e.SetMirror(m)
	j := landJob(t)
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != -1 {
		t.Fatalf("result = %+v", res)
	}
	want := "refusing to land: this server cannot load the branch head's harness config: " +
		"boards/build.board.yaml: entry nope is not a column; main is untouched — rebuild and restart " +
		"the server with the new code from branch card, then retry `harness restart card-1`"
	if res.Summary != want {
		t.Errorf("summary = %q, want %q", res.Summary, want)
	}
	if len(m.checked) != 1 || m.checked[0] != j.Dir {
		t.Errorf("checked = %v, want %s", m.checked, j.Dir)
	}
	if g.lands != 0 || len(g.ancestry) != 0 {
		t.Errorf("git.Land ran %d times, ancestry %v; want none", g.lands, g.ancestry)
	}
	if out := readLog(t, j); !strings.Contains(out, "harness: land failed: "+want+"\n") {
		t.Errorf("log =\n%s", out)
	}
	if !strings.Contains(buf.String(), `"level":"WARN","msg":"land refused","project":"acme/tools","card":"card-1","run_id":"r1","branch":"card","reason":"config_unloadable","err":"boards/build.board.yaml: entry nope is not a column"`) {
		t.Errorf("server log =\n%s", buf.String())
	}
	if strings.Contains(buf.String(), "body") {
		t.Errorf("server log leaked card content:\n%s", buf.String())
	}
}

func TestRun_LandFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		git     *fakeGit
		mirror  *mirror
		summary string
	}{
		{"land", &fakeGit{landErr: errors.New("rebase of card onto origin/main conflicts in: a.go")}, &mirror{},
			"rebase of card onto origin/main conflicts in: a.go"},
		{"no mirror", &fakeGit{landing: Landing{Commit: "c9"}}, nil,
			"no project mirror is configured to confirm the land"},
		{"pull", &fakeGit{landing: Landing{Commit: "c9"}}, &mirror{err: errors.New("offline")},
			"pull repos/acme/tools: offline"},
		{"ancestry", &fakeGit{landing: Landing{Commit: "c9"}, ancestorErr: errors.New("bad object")}, &mirror{},
			"bad object"},
		{"not on main", &fakeGit{landing: Landing{Commit: "c9"}}, &mirror{},
			"c9 is not on main in /repos/acme/tools after the pull"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log, buf := logger()
			e := New(tc.git, "/h", log)
			if tc.mirror != nil {
				e.SetMirror(stubMirror{tc.mirror})
			}
			j := landJob(t)
			res, ok := e.run(context.Background(), j)
			if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary != tc.summary {
				t.Errorf("result = %+v", res)
			}
			if out := readLog(t, j); !strings.Contains(out, "harness: land failed: "+tc.summary+"\n") {
				t.Errorf("log =\n%s", out)
			}
			if !strings.Contains(buf.String(), `"msg":"land failed","project":"acme/tools","card":"card-1","run_id":"r1","branch":"card","err":`) {
				t.Errorf("server log =\n%s", buf.String())
			}
		})
	}
}

func TestRun_LandOnMainChecksTheMirror(t *testing.T) {
	g := &fakeGit{landing: Landing{Commit: "c9", Tries: 2}, onMain: true}
	log, _ := logger()
	e := New(g, "/h", log)
	e.SetMirror(stubMirror{&mirror{}})
	if res, _ := e.run(context.Background(), landJob(t)); res.Outcome != OK || len(g.ancestry) != 1 || g.ancestry[0] != "/repos/acme/tools c9 HEAD" {
		t.Errorf("result = %+v, ancestry = %v", res, g.ancestry)
	}
}

func TestRun_LandShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	g := &fakeGit{landHook: func(context.Context) { cancel() }, landErr: context.Canceled}
	log, _ := logger()
	if _, ok := New(g, "/h", log).run(ctx, landJob(t)); ok {
		t.Error("a land cut short by shutdown must not report")
	}
}

func TestRun_LandMirrorPullOutlivesLandTimeout(t *testing.T) {
	log, _ := logger()
	g := &fakeGit{landing: Landing{Commit: "c9", Tries: 1}, onMain: true}
	e := New(g, "/h", log)
	m := &slowMirror{dir: "/repos/acme/tools", started: make(chan struct{}), release: make(chan struct{})}
	e.SetMirror(m)
	j := landJob(t)
	j.Timeout = 100 * time.Millisecond

	results := make(chan Result, 1)
	go func() {
		res, _ := e.run(context.Background(), j)
		results <- res
	}()
	select {
	case <-m.started:
	case <-time.After(time.Second):
		t.Fatal("mirror was never pulled")
	}
	// Let the land's own timeout expire while the pull is still running.
	time.Sleep(150 * time.Millisecond)
	close(m.release)
	res := <-results
	if res.Outcome != OK || res.Summary != "landed card at c9" {
		t.Fatalf("result = %+v", res)
	}
	if len(g.ancestry) != 1 {
		t.Errorf("ancestry = %v", g.ancestry)
	}
}

func TestRun_LandTimedOut(t *testing.T) {
	log, buf := logger()
	g := &fakeGit{
		landHook: func(ctx context.Context) { <-ctx.Done() },
		landErr:  errors.New("git push: signal: killed"),
	}
	j := landJob(t)
	j.Timeout = 100 * time.Millisecond
	res, ok := New(g, "/h", log).run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary != "timed out after 100ms" {
		t.Fatalf("result = %+v", res)
	}
	if out := readLog(t, j); !strings.Contains(out, "harness: timed out after 100ms\n") {
		t.Errorf("log =\n%s", out)
	}
	if !strings.Contains(buf.String(), `"msg":"land failed","project":"acme/tools","card":"card-1","run_id":"r1","branch":"card","err":`) {
		t.Errorf("server log =\n%s", buf.String())
	}
}

// slowMirror blocks Refresh until release is closed, then reports success.
type slowMirror struct {
	dir     string
	started chan struct{}
	release chan struct{}
}

func (m *slowMirror) CheckLand(context.Context, string) error { return nil }

func (m *slowMirror) Refresh(ctx context.Context, _ string) (string, error) {
	close(m.started)
	select {
	case <-m.release:
		return m.dir, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// lateMirror lets the land's own timeout expire before Refresh returns, so any later failure
// arrives with tctx already expired.
type lateMirror struct {
	dir   string
	delay time.Duration
	err   error
}

func (m lateMirror) CheckLand(context.Context, string) error { return nil }

func (m lateMirror) Refresh(context.Context, string) (string, error) {
	time.Sleep(m.delay)
	return m.dir, m.err
}

func TestRun_LandPullFailsAfterLandTimeout(t *testing.T) {
	log, buf := logger()
	g := &fakeGit{landing: Landing{Commit: "c9"}, onMain: true}
	e := New(g, "/h", log)
	e.SetMirror(lateMirror{delay: 150 * time.Millisecond, err: errors.New("offline")})
	j := landJob(t)
	j.Timeout = 50 * time.Millisecond
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary != "pull repos/acme/tools: offline" {
		t.Fatalf("result = %+v", res)
	}
	if out := readLog(t, j); !strings.Contains(out, "harness: land failed: pull repos/acme/tools: offline\n") {
		t.Errorf("log =\n%s", out)
	}
	if !strings.Contains(buf.String(), `"msg":"land failed","project":"acme/tools","card":"card-1","run_id":"r1","branch":"card","err":`) {
		t.Errorf("server log =\n%s", buf.String())
	}
}

func TestRun_LandAncestryFailsAfterLandTimeout(t *testing.T) {
	log, _ := logger()
	g := &fakeGit{landing: Landing{Commit: "c9"}, ancestorErr: errors.New("bad object")}
	e := New(g, "/h", log)
	e.SetMirror(lateMirror{dir: "/repos/acme/tools", delay: 150 * time.Millisecond})
	j := landJob(t)
	j.Timeout = 50 * time.Millisecond
	res, ok := e.run(context.Background(), j)
	if !ok || res.Outcome != Stuck || res.ExitCode != -1 || res.Summary != "bad object" {
		t.Fatalf("result = %+v", res)
	}
	if out := readLog(t, j); !strings.Contains(out, "harness: land failed: bad object\n") {
		t.Errorf("log =\n%s", out)
	}
}

// stubMirror answers Refresh and CheckLand from m without touching git: its error, or
// "/repos/<project>".
type stubMirror struct{ m *mirror }

func (s stubMirror) CheckLand(ctx context.Context, dir string) error { return s.m.CheckLand(ctx, dir) }

func (s stubMirror) Refresh(_ context.Context, project string) (string, error) {
	if s.m.err != nil {
		return "", s.m.err
	}
	return s.m.dir + "/repos/" + project, nil
}
