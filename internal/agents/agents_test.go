package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
)

type stubSlots struct {
	held []cards.HeldSlot
	err  error
}

func (s stubSlots) Slots(context.Context) ([]cards.HeldSlot, error) { return s.held, s.err }

func newPool(t *testing.T, fromFlag bool) (*Pool, *bytes.Buffer, string) {
	t.Helper()
	logs := &bytes.Buffer{}
	path := filepath.Join(t.TempDir(), "server.yaml")
	return New(2, path, fromFlag, slog.New(slog.NewJSONHandler(logs, nil))), logs, path
}

func TestAgents(t *testing.T) {
	p, _, _ := newPool(t, false)
	if a, err := p.Agents(context.Background()); err != nil || a.Slots != 2 || a.Held != 0 || a.Running == nil || len(a.Running) != 0 {
		t.Errorf("without slots = %+v %v", a, err)
	}
	status := map[string]string{"c0": "running", "c1": "stopped"}
	p.SetSlots(stubSlots{held: []cards.HeldSlot{
		{Slot: 0, Card: "c0", Project: "acme/tools", Running: true, Log: "/runs/c0/r1.log"},
		{Slot: 1, Card: "c1", Project: "acme/tools", Running: false, Log: "/runs/c1/r2.log"},
		{Slot: 2, Card: "c2", Project: "acme/web", Running: true},
	}}, func(card string) string { return status[card] })
	a, err := p.Agents(context.Background())
	want := []api.HealthAgentRun{
		{Slot: 0, CardId: "c0", Project: "acme/tools", PiStatus: "running", LogUrl: "/runs/c0/r1.log"},
		{Slot: 1, CardId: "c1", Project: "acme/tools", PiStatus: Idle, LogUrl: "/runs/c1/r2.log"},
		{Slot: 2, CardId: "c2", Project: "acme/web", PiStatus: Idle},
	}
	if err != nil || a.Held != 3 || a.Slots != 2 || !reflect.DeepEqual(a.Running, want) {
		t.Errorf("agents = %+v %v", a, err)
	}
	p.SetSlots(stubSlots{err: errors.New("locked")}, nil)
	if _, err := p.Agents(context.Background()); err == nil || err.Error() != "locked" {
		t.Errorf("slots failing = %v", err)
	}
}

func TestSet(t *testing.T) {
	ctx := context.Background()
	p, logs, path := newPool(t, false)
	var applied []int
	woken, changed := 0, 0
	p.SetHooks(func(n int) { applied = append(applied, n) }, func() { woken++ }, func() { changed++ })
	p.SetSlots(stubSlots{held: []cards.HeldSlot{{Slot: 0, Card: "c0", Project: "acme/tools"}}}, func(string) string { return "" })

	got, err := p.Set(ctx, 5)
	if err != nil || got.Previous != 2 || got.Note != "" || got.Agents.Slots != 5 || got.Agents.Held != 1 || p.N() != 5 {
		t.Fatalf("set = %+v %v", got, err)
	}
	if !reflect.DeepEqual(applied, []int{5}) || woken != 1 || changed != 1 {
		t.Errorf("hooks: applied %v woken %d changed %d", applied, woken, changed)
	}
	if b, _ := os.ReadFile(path); string(b) != "agents: 5\n" {
		t.Errorf("saved = %q", b)
	}
	var rec map[string]any
	if err := json.Unmarshal(logs.Bytes(), &rec); err != nil || rec["msg"] != "agents set" || rec["level"] != "INFO" ||
		rec["from"] != float64(2) || rec["to"] != float64(5) || rec["held"] != float64(1) || rec["path"] != path {
		t.Errorf("record = %v %v", rec, err)
	}

	if _, err := p.Set(ctx, -1); !errors.Is(err, ErrInvalid) || p.N() != 5 {
		t.Errorf("negative = %v", err)
	}

	p.SetSlots(stubSlots{err: errors.New("locked")}, nil)
	if _, err := p.Set(ctx, 1); err == nil || err.Error() != "locked" || p.N() != 1 {
		t.Errorf("a slot read failure after the resize = %v, n %d", err, p.N())
	}
}

func TestSet_FlagNote(t *testing.T) {
	p, _, _ := newPool(t, true)
	// No hooks are set: a resize still saves and applies to the pool.
	if got, err := p.Set(context.Background(), 0); err != nil || got.Note != FlagNote || got.Agents.Slots != 0 {
		t.Errorf("set = %+v %v", got, err)
	}
}

func TestSet_SaveFails(t *testing.T) {
	p, logs, _ := newPool(t, false)
	old := saveAgents
	saveAgents = func(string, int) error { return errors.New("read-only") }
	t.Cleanup(func() { saveAgents = old })
	applied := false
	p.SetHooks(func(int) { applied = true }, func() {}, func() {})
	_, err := p.Set(context.Background(), 4)
	if !errors.Is(err, ErrConfigWrite) || !strings.Contains(err.Error(), "read-only") || p.N() != 2 || applied || logs.Len() != 0 {
		t.Errorf("failed save = %v, n %d applied %v", err, p.N(), applied)
	}
}
