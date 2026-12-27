package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

// postFreeze calls a freeze or resume endpoint and returns the decoded response.
func postFreeze(t *testing.T, addr, path, body string) api.BoardFreezeResponse {
	t.Helper()
	resp, err := http.Post("http://"+addr+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got api.BoardFreezeResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s = %d", path, resp.StatusCode)
	}
	return got
}

// getReport reads the board report for a window covering the test.
func getReport(t *testing.T, addr string, now time.Time) api.Report {
	t.Helper()
	from := now.Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	to := now.Add(time.Hour).UTC().Format(time.RFC3339Nano)
	resp, err := http.Get(fmt.Sprintf("http://%s/report?project=acme/tools&board=build&from=%s&to=%s", addr, from, to))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got api.Report
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /report = %d %+v", resp.StatusCode, got)
	}
	return got
}

func TestRun_FreezeResumeWakesCoordinatorWithoutCardEventsOrReportRows(t *testing.T) {
	r, _ := agentServer(t, "ok", "1")
	defer r.stop(t)
	const board = `{"project":"acme/tools","board":"build"}`

	if got := postFreeze(t, r.addr, "/boards/freeze", board); len(got.Boards) != 1 || !got.Boards[0].Frozen {
		t.Fatalf("freeze = %+v", got)
	}
	id := submitAgentCard(t, r.addr)
	waitBoards(t, r.addr, func(s api.BoardsSnapshot) bool {
		return len(s.Projects) == 1 && len(s.Projects[0].Boards) == 1 &&
			containsCard(s.Projects[0].Boards[0].Columns[1].Ready, id)
	})
	// While frozen, the agent step stays in ready and no run starts.
	time.Sleep(2200 * time.Millisecond)
	if c := getCard(t, r.addr, id); c.Running != "" || c.LastRun != nil || c.Position.Column != "build" ||
		c.Position.SubColumn == nil || *c.Position.SubColumn != "ready" {
		t.Fatalf("frozen card = %+v", c.Position)
	}
	// Resuming wakes the loop now instead of waiting out its idle backoff.
	resumedAt := time.Now()
	if got := postFreeze(t, r.addr, "/boards/resume", board); len(got.Boards) != 1 || got.Boards[0].Frozen {
		t.Fatalf("resume = %+v", got)
	}
	started := false
	for time.Now().Before(resumedAt.Add(2500 * time.Millisecond)) {
		c := getCard(t, r.addr, id)
		if c.Running != "" || c.LastRun != nil {
			started = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !started {
		t.Fatalf("card did not start within 2.5s of resume: %+v", getCard(t, r.addr, id))
	}
	waitCard(t, r.addr, id, closed)

	// Freezing and resuming a quiet board mutates only board state: no card revision,
	// card events, runs or report rows change.
	cardBefore := getCard(t, r.addr, id)
	reportBefore := getReport(t, r.addr, time.Now())
	if got := postFreeze(t, r.addr, "/boards/freeze", board); len(got.Boards) != 1 || !got.Boards[0].Frozen {
		t.Fatalf("second freeze = %+v", got)
	}
	if got := postFreeze(t, r.addr, "/boards/resume", board); len(got.Boards) != 1 || got.Boards[0].Frozen {
		t.Fatalf("second resume = %+v", got)
	}
	time.Sleep(200 * time.Millisecond)
	cardAfter := getCard(t, r.addr, id)
	reportAfter := getReport(t, r.addr, time.Now())
	if cardAfter.Revision != cardBefore.Revision || !reflect.DeepEqual(cardAfter.LastRun, cardBefore.LastRun) {
		t.Errorf("card changed by freeze/resume: before %+v after %+v", cardBefore, cardAfter)
	}
	if !reflect.DeepEqual(reportAfter.Cards, reportBefore.Cards) {
		t.Errorf("report changed by freeze/resume:\nbefore %+v\nafter %+v", reportBefore.Cards, reportAfter.Cards)
	}
}
