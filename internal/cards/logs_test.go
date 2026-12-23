package cards

import (
	"context"
	"errors"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

func TestRunLog(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 2)
	a, b := f.at(t, "build"), f.at(t, "build")
	must(t, f.svc.Start(ctx, a))
	must(t, f.svc.Start(ctx, b))

	zero, one, nine := 0, 1, 9
	if _, err := f.svc.RunLog(ctx, "", &zero); !errors.Is(err, ErrNoRunLog) {
		t.Errorf("a slot whose card has not run: %v", err)
	}
	if _, err := f.svc.RunLog(ctx, "", &nine); !errors.Is(err, ErrSlotFree) {
		t.Errorf("a free slot: %v", err)
	}
	if _, err := f.svc.RunLog(ctx, "ffff", nil); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("no such card: %v", err)
	}

	job := f.dispatch(t, b)
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
	           VALUES ('gate', ?, ?, 'build', 'shape', 'gate', 1, '9999', '')`, b, projectID)
	want := LogRun{Card: b, Run: job.RunID, Step: "action", Path: job.Log, Transcript: execute.TranscriptFile(job.Log),
		StartedAt: "2026-12-20T09:00:00Z", Running: true}
	if got, err := f.svc.RunLog(ctx, "", &one); err != nil || got != want {
		t.Errorf("by slot = %+v %v, want %+v", got, err, want)
	}
	if got, err := f.svc.RunLog(ctx, b[:8], nil); err != nil || got != want {
		t.Errorf("by card = %+v %v", got, err)
	}
	if outcome, ended, err := f.svc.RunEnded(ctx, job.RunID); err != nil || ended || outcome != "" {
		t.Errorf("in flight: %q %v %v", outcome, ended, err)
	}

	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck})
	if got, err := f.svc.RunLog(ctx, b, nil); err != nil || got.Running || got.Run != job.RunID {
		t.Errorf("ended = %+v %v", got, err)
	}
	if outcome, ended, err := f.svc.RunEnded(ctx, job.RunID); err != nil || !ended || outcome != execute.Stuck {
		t.Errorf("ended: %q %v %v", outcome, ended, err)
	}
	if _, _, err := f.svc.RunEnded(ctx, "nope"); err == nil {
		t.Error("an unknown run must fail")
	}

	f.exec(t, `ALTER TABLE cards RENAME COLUMN slot TO held`)
	if _, err := f.svc.RunLog(ctx, "", &zero); err == nil || errors.Is(err, ErrSlotFree) {
		t.Errorf("a failed slot lookup: %v", err)
	}
}

func TestRunLogByID(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 2)
	b := f.at(t, "build")
	must(t, f.svc.Start(ctx, b))
	job := f.dispatch(t, b)

	if _, err := f.svc.RunLogByID(ctx, "nope"); !errors.Is(err, ErrRunNotFound) {
		t.Errorf("unknown run: %v", err)
	}
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
	           VALUES ('gate', ?, ?, 'build', 'shape', 'gate', 1, '9999', '')`, b, projectID)
	if _, err := f.svc.RunLogByID(ctx, "gate"); !errors.Is(err, ErrNoRunLog) {
		t.Errorf("a gate run has no log: %v", err)
	}
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
	           VALUES ('gate-log', ?, ?, 'build', 'shape', 'gate', 1, '9999', '/tmp/gate.log')`, b, projectID)
	if got, err := f.svc.RunLogByID(ctx, "gate-log"); err != nil || got.Transcript != "" {
		t.Errorf("a gate run's transcript = %+v %v, want empty", got, err)
	}

	want := LogRun{Card: b, Run: job.RunID, Step: "action", Path: job.Log, Transcript: execute.TranscriptFile(job.Log),
		StartedAt: "2026-12-20T09:00:00Z", Running: true}
	if got, err := f.svc.RunLogByID(ctx, job.RunID); err != nil || got != want {
		t.Errorf("in flight = %+v %v, want %+v", got, err, want)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	want.Running = false
	want.EndedAt = "2026-12-20T09:00:00Z"
	if got, err := f.svc.RunLogByID(ctx, job.RunID); err != nil || got != want {
		t.Errorf("ended = %+v %v, want %+v", got, err, want)
	}

	f.exec(t, `ALTER TABLE runs RENAME COLUMN step TO step_gone`)
	if _, err := f.svc.RunLogByID(ctx, job.RunID); err == nil || errors.Is(err, ErrRunNotFound) {
		t.Errorf("a corrupt row: %v", err)
	}
	f.exec(t, `ALTER TABLE runs RENAME COLUMN step_gone TO step`)

	f.st.Close()
	if _, err := f.svc.RunLogByID(ctx, job.RunID); err == nil {
		t.Error("a closed store must fail")
	}
}

func TestRecordTranscript(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	b := f.at(t, "build")
	must(t, f.svc.Start(ctx, b))
	job := f.dispatch(t, b)

	if err := f.svc.RecordTranscript(ctx, job.RunID, "/tmp/rebuilt.transcript.jsonl"); err != nil {
		t.Fatalf("record: %v", err)
	}
	if got, err := f.svc.RunLogByID(ctx, job.RunID); err != nil || got.Transcript != "/tmp/rebuilt.transcript.jsonl" {
		t.Errorf("after record = %+v %v", got, err)
	}
	if err := f.svc.RecordTranscript(ctx, "nope", "/tmp/x"); !errors.Is(err, ErrRunNotFound) {
		t.Errorf("unknown run: %v", err)
	}
	f.exec(t, `ALTER TABLE runs RENAME COLUMN transcript TO transcript_gone`)
	if err := f.svc.RecordTranscript(ctx, job.RunID, "/tmp/x"); err == nil || errors.Is(err, ErrRunNotFound) {
		t.Errorf("exec error: %v", err)
	}
}
