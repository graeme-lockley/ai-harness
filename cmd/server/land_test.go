package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

// landBoard is intake (human) then ship: a command action that commits on branch card-x, then
// a land.
const landBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: ship
    wip: unlimited
    action: { type: command, run: sh work.sh }
    publish: { type: land }
`

// workScript commits CARD.txt on card-x and records the branch. With LAND_SCENARIO=conflict
// it first pushes a different CARD.txt straight to main, so the land conflicts. With
// LAND_SCENARIO=nobranch its first run records no branch, so the land fails.
const workScript = `set -e
if [ "$LAND_SCENARIO" = nobranch ] && [ ! -f "$SYSTEM_HOME/ran" ]; then
  touch "$SYSTEM_HOME/ran"
  echo '{"summary":"no branch recorded"}' > "$HARNESS_OUTPUT"
  exit 0
fi
git checkout -q -b card-x
echo card > CARD.txt
git add CARD.txt
git commit -qm "card work"
if [ "$LAND_SCENARIO" = conflict ]; then
  git checkout -q -b racer origin/main
  echo main > CARD.txt
  git add CARD.txt
  git commit -qm "main work"
  git push -q origin racer:main
  git checkout -q card-x
fi
echo '{"facts":{"branch":"card-x"}}' > "$HARNESS_OUTPUT"
`

// landServer serves a repository with landBoard and returns the server, its home, the bare
// remote and a restart that serves the same home and remote again.
func landServer(t *testing.T, scenario string) (r *running, home, remote string, restart func() *running) {
	t.Helper()
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.com",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.com", "LAND_SCENARIO": scenario} {
		t.Setenv(k, v)
	}
	files := map[string]string{"work.sh": workScript}
	for k, v := range testgit.HarnessFiles {
		files[k] = v
	}
	files[".ai-harness/boards/build.board.yaml"] = landBoard
	remote = testgit.Bare(t, "main", files)
	home = t.TempDir()
	restart = func() *running {
		t.Helper()
		d, addrs := testDeps(map[string]string{"acme/tools": remote})
		return start(t, []string{"-home", home, "-agents", "1", "-log-format", "json", "-repos", "https://github.com/acme/tools"}, d, addrs)
	}
	return restart(), home, remote, restart
}

func submitLandCard(t *testing.T, addr string) string {
	t.Helper()
	id := postCard(t, addr, "/cards", `{"board":"build","template":"story","submit":true,"content":"---\ntitle: t\n---\nShip it.\n"}`, http.StatusCreated).Id
	waitCard(t, addr, id, func(c api.Card) bool { return c.Awaiting == "action" })
	postCard(t, addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"go"}`, http.StatusOK)
	return id
}

func onRemoteMain(t *testing.T, remote, file string) string {
	t.Helper()
	return testgit.Run(t, remote, "show", "main:"+file)
}

func records(t *testing.T, r *running, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, rec := range jsonRecords(t, r.stderr.String()) {
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func TestRun_LandOntoMain(t *testing.T) {
	r, home, remote, restart := landServer(t, "")
	id := submitLandCard(t, r.addr)
	c := waitCard(t, r.addr, id, closed)
	tip := strings.TrimSpace(testgit.Run(t, remote, "rev-parse", "main"))
	if c.LastRun == nil || c.LastRun.Kind != api.CardRunKindLand || c.LastRun.Outcome != "ok" || c.LastRun.Summary != "landed card-x at "+tip {
		t.Fatalf("last run = %+v", c.LastRun)
	}
	if onRemoteMain(t, remote, "CARD.txt") != "card\n" {
		t.Error("the card's commit is not on remote main")
	}
	if b, err := os.ReadFile(filepath.Join(home, "repos", "acme", "tools", "CARD.txt")); err != nil || string(b) != "card\n" {
		t.Errorf("repos/ was not pulled: %q %v", b, err)
	}
	log, _ := os.ReadFile(c.LastRun.Log)
	if !strings.Contains(string(log), "harness: evidence: "+tip+" is on origin/main and on main in ") {
		t.Errorf("run log =\n%s", log)
	}
	if rec := records(t, r, "card landed"); len(rec) != 1 || rec[0]["card"] != id || rec[0]["commit"] != tip || rec[0]["branch"] != "card-x" {
		t.Errorf("card landed = %v", rec)
	}
	r.stop(t)

	// The server stopped after the push but before the land was recorded: the land is still in
	// flight in the store. The restarted server runs it again and git says it already happened.
	st, err := store.Open(context.Background(), filepath.Join(home, "store", "harness.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE cards SET column_id = 'ship', sub_column = 'done', run_id = 'r-crash' WHERE id = '` + id + `'`,
		`UPDATE workspaces SET card_id = '` + id + `'`,
		`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
		 SELECT 'r-crash', id, project_id, 'ship', 'publish', 'land', 1, '` + time.Now().UTC().Format(time.RFC3339Nano) + `', '' FROM cards WHERE id = '` + id + `'`,
	} {
		if _, err := st.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()

	r = restart()
	defer r.stop(t)
	c = waitCard(t, r.addr, id, closed)
	if c.LastRun.Kind != api.CardRunKindLand || c.LastRun.Summary != "card-x was already on main at "+tip {
		t.Fatalf("re-run land = %+v", c.LastRun)
	}
	if strings.TrimSpace(testgit.Run(t, remote, "rev-parse", "main")) != tip {
		t.Error("a re-run land moved main")
	}
	if rec := records(t, r, "run interrupted"); len(rec) != 1 || rec[0]["kind"] != "land" {
		t.Errorf("run interrupted = %v", rec)
	}
}

func TestRun_LandConflictRestartsAtPublish(t *testing.T) {
	r, home, remote, _ := landServer(t, "conflict")
	defer r.stop(t)
	id := submitLandCard(t, r.addr)
	c := waitCard(t, r.addr, id, func(c api.Card) bool { return c.Failed })
	if c.Position.Column != "ship" || c.Position.SubColumn == nil || *c.Position.SubColumn != api.CardPositionSubColumnDone ||
		c.LastRun.Kind != api.CardRunKindLand || c.LastRun.Summary != "rebase of card-x onto origin/main conflicts in: CARD.txt" {
		t.Fatalf("conflicted card = %+v %+v", c.Position, c.LastRun)
	}
	if onRemoteMain(t, remote, "CARD.txt") != "main\n" {
		t.Error("a conflicted land moved main")
	}

	// The human fixes the branch in the card's workspace, then restarts the card: only the land
	// runs again.
	ws := filepath.Join(home, "workspaces", "acme", "tools", "ws1")
	testgit.Run(t, ws, "reset", "-q", "--hard", "origin/main")
	testgit.Write(t, filepath.Join(ws, "FIX.txt"), "fixed\n")
	testgit.Run(t, ws, "add", "FIX.txt")
	testgit.Run(t, ws, "-c", "commit.gpgsign=false", "commit", "-qm", "fix")
	if c := postCard(t, r.addr, "/cards/"+id+"/restart", "", http.StatusOK); c.Failed || c.Position.Column != "ship" {
		t.Errorf("restarted = %+v", c)
	}
	c = waitCard(t, r.addr, id, closed)
	if c.LastRun.Outcome != "ok" || onRemoteMain(t, remote, "FIX.txt") != "fixed\n" {
		t.Errorf("fixed land = %+v", c.LastRun)
	}
	actions := 0
	for _, rec := range records(t, r, "run started") {
		if rec["card"] == id && rec["step"] == "action" {
			actions++
		}
	}
	if actions != 1 {
		t.Errorf("the action ran %d times", actions)
	}
}

func TestRun_LandWithoutBranchRestartsToAction(t *testing.T) {
	r, _, remote, _ := landServer(t, "nobranch")
	defer r.stop(t)
	id := submitLandCard(t, r.addr)
	c := waitCard(t, r.addr, id, func(c api.Card) bool { return c.Failed })
	if c.Position.Column != "ship" || c.Position.SubColumn == nil || *c.Position.SubColumn != api.CardPositionSubColumnDone ||
		c.LastRun == nil || c.LastRun.Kind != api.CardRunKindLand || !strings.Contains(c.LastRun.Summary, "no card branch to land") {
		t.Fatalf("failed land = %+v %+v", c.Position, c.LastRun)
	}
	c = postCard(t, r.addr, "/cards/"+id+"/restart", `{"to":"action"}`, http.StatusOK)
	if c.Failed || c.Position.Column != "ship" || c.Position.SubColumn == nil || *c.Position.SubColumn != api.CardPositionSubColumnReady {
		t.Fatalf("restart to action = %+v", c.Position)
	}
	c = waitCard(t, r.addr, id, closed)
	if c.LastRun == nil || c.LastRun.Outcome != "ok" || onRemoteMain(t, remote, "CARD.txt") != "card\n" {
		t.Fatalf("second action and land = %+v", c.LastRun)
	}
	actions := 0
	for _, rec := range records(t, r, "run started") {
		if rec["card"] == id && rec["step"] == "action" {
			actions++
		}
	}
	if actions != 2 {
		t.Errorf("the action ran %d times", actions)
	}
	if rec := records(t, r, "card restarted"); len(rec) != 1 || rec[0]["to"] != "action" {
		t.Errorf("card restarted = %v", rec)
	}
}
