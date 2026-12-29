package depends

import (
	"testing"
)

func TestResolve_ClosedAndOpen(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Title: "Closed one", Column: "closed"},
		{ID: "bbbb2222", Title: "Open one", Column: "review", SubColumn: "doing"},
		{ID: "cccc3333", Column: "deps", DependsOn: []string{"aaaa", "bbbb"}},
		{ID: "dddd4444", Column: "deps", DependsOn: []string{"cccc3333"}},
	}
	states := Resolve(all)

	st := states["cccc3333"]
	if len(st.Links) != 2 {
		t.Fatalf("links = %d, want 2", len(st.Links))
	}
	if !st.Links[0].Closed || st.Links[0].ID != "aaaa1111" || st.Links[0].Ref != "aaaa" || st.Links[0].Title != "Closed one" {
		t.Errorf("link 0 = %+v", st.Links[0])
	}
	if st.Links[1].Closed || st.Links[1].ID != "bbbb2222" || st.Links[1].Sub != "doing" {
		t.Errorf("link 1 = %+v", st.Links[1])
	}
	if len(st.WaitingOn) != 1 || st.WaitingOn[0] != "bbbb2222" {
		t.Errorf("waiting = %v, want [bbbb2222]", st.WaitingOn)
	}
	if st.Reason != "waiting on bbbb2222" {
		t.Errorf("reason = %q", st.Reason)
	}

	// A card whose only dependency is closed does not wait.
	if got, ok := states["aaaa1111"]; !ok || got.Reason != "" || len(got.WaitingOn) != 0 || len(got.Links) != 0 {
		t.Errorf("closed card state = %+v, ok=%v", got, ok)
	}
	if got := states["dddd4444"]; len(got.WaitingOn) != 1 || got.WaitingOn[0] != "cccc3333" {
		t.Errorf("dependent waiting = %v", got.WaitingOn)
	}
}

func TestResolve_PrefixUnknown(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "closed"},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"zzzz", ""}},
	}
	st := Resolve(all)["bbbb2222"]
	if len(st.WaitingOn) != 2 || st.WaitingOn[0] != "zzzz" || st.WaitingOn[1] != "" {
		t.Errorf("waiting = %v", st.WaitingOn)
	}
	want := `unknown dependency "zzzz"; unknown dependency ""`
	if st.Reason != want {
		t.Errorf("reason = %q, want %q", st.Reason, want)
	}
	if st.Links[0].ID != "" || st.Links[0].Closed {
		t.Errorf("unresolved link = %+v", st.Links[0])
	}
}

func TestResolve_PrefixAmbiguous(t *testing.T) {
	all := []Card{
		{ID: "aa111111", Column: "closed"},
		{ID: "aa222222", Column: "closed"},
		{ID: "bbbb3333", Column: "deps", DependsOn: []string{"aa"}},
	}
	st := Resolve(all)["bbbb3333"]
	if len(st.WaitingOn) != 1 || st.WaitingOn[0] != "aa" {
		t.Errorf("waiting = %v", st.WaitingOn)
	}
	want := `ambiguous dependency "aa"`
	if st.Reason != want {
		t.Errorf("reason = %q, want %q", st.Reason, want)
	}
	if len(st.Links) != 1 || st.Links[0].Ref != "aa" || st.Links[0].ID != "" {
		t.Errorf("links = %+v", st.Links)
	}
}

func TestResolve_FailedDependencyStillWaits(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "build", Failed: true},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"aaaa"}},
	}
	st := Resolve(all)["bbbb2222"]
	if len(st.WaitingOn) != 1 || st.WaitingOn[0] != "aaaa1111" {
		t.Errorf("waiting = %v", st.WaitingOn)
	}
	if st.Links[0].Closed {
		t.Error("failed dependency marked closed")
	}
	if !st.Links[0].Failed {
		t.Error("link did not record the failed dependency")
	}
	if st.Reason != "failed dependency aaaa1111" {
		t.Errorf("reason = %q, want %q", st.Reason, "failed dependency aaaa1111")
	}
}

func TestResolve_FailedDependencyReason(t *testing.T) {
	// A lone failed dependency names itself and no healthy wait.
	all := []Card{
		{ID: "aaaa1111", Column: "build", Failed: true},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"aaaa"}},
	}
	if got := Resolve(all)["bbbb2222"].Reason; got != "failed dependency aaaa1111" {
		t.Errorf("failed-only reason = %q", got)
	}

	// Healthy, failed and cyclic dependencies combine without losing any.
	all = []Card{
		{ID: "aaaa1111", Column: "deps", DependsOn: []string{"bbbb2222"}},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"aaaa1111"}},
		{ID: "cccc3333", Column: "closed"},
		{ID: "dddd4444", Column: "build", Failed: true},
		{ID: "eeee5555", Column: "build", Failed: true},
		{ID: "ffff6666", Column: "deps", DependsOn: []string{"cccc", "dddd", "aaaa", "eeee"}},
	}
	st := Resolve(all)["ffff6666"]
	if len(st.WaitingOn) != 3 || st.WaitingOn[0] != "dddd4444" || st.WaitingOn[1] != "aaaa1111" || st.WaitingOn[2] != "eeee5555" {
		t.Errorf("waiting = %v", st.WaitingOn)
	}
	want := "failed dependency dddd4444; failed dependency eeee5555; waiting on aaaa1111"
	if st.Reason != want {
		t.Errorf("mixed reason = %q, want %q", st.Reason, want)
	}

	// A problem phrase suppresses the healthy wait part but keeps failed dependencies.
	all = []Card{
		{ID: "aaaa1111", Column: "build", Failed: true},
		{ID: "bbbb2222", Column: "deps"},
		{ID: "cccc3333", Column: "deps", DependsOn: []string{"aaaa", "bbbb", "zzzz"}},
	}
	st = Resolve(all)["cccc3333"]
	want = `unknown dependency "zzzz"; failed dependency aaaa1111`
	if st.Reason != want {
		t.Errorf("problem+failed reason = %q, want %q", st.Reason, want)
	}
}

func TestResolve_StrandedDependencyStillWaits(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "stranded"},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"aaaa"}},
	}
	st := Resolve(all)["bbbb2222"]
	if len(st.WaitingOn) != 1 || st.WaitingOn[0] != "aaaa1111" {
		t.Errorf("waiting = %v", st.WaitingOn)
	}
	if st.Links[0].Closed {
		t.Error("stranded dependency marked closed")
	}
}

func TestResolve_Cycle(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "deps", DependsOn: []string{"bbbb2222", "zzzz"}},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"aaaa1111"}},
		{ID: "cccc3333", Column: "deps", DependsOn: []string{"aaaa1111"}},
	}
	states := Resolve(all)

	a := states["aaaa1111"]
	if a.Reason != `dependency cycle: aaaa1111 → bbbb2222 → aaaa1111; unknown dependency "zzzz"` {
		t.Errorf("a reason = %q", a.Reason)
	}
	b := states["bbbb2222"]
	if b.Reason != "dependency cycle: bbbb2222 → aaaa1111 → bbbb2222; waiting on aaaa1111" {
		t.Errorf("b reason = %q", b.Reason)
	}
	// c leads into the cycle but is not on it.
	c := states["cccc3333"]
	if c.Reason != "waiting on aaaa1111" {
		t.Errorf("c reason = %q", c.Reason)
	}
}

func TestResolve_SelfCycle(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "deps", DependsOn: []string{"aaaa1111"}},
	}
	st := Resolve(all)["aaaa1111"]
	want := "dependency cycle: aaaa1111 → aaaa1111; waiting on aaaa1111"
	if st.Reason != want {
		t.Errorf("reason = %q, want %q", st.Reason, want)
	}
	if len(st.WaitingOn) != 1 || st.WaitingOn[0] != "aaaa1111" {
		t.Errorf("waiting = %v", st.WaitingOn)
	}
}

func TestResolve_NoDependsOnIsNotWaiting(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "deps"},
		{ID: "bbbb2222", Column: "closed", DependsOn: nil},
	}
	states := Resolve(all)
	for _, id := range []string{"aaaa1111", "bbbb2222"} {
		st := states[id]
		if st.Reason != "" || len(st.WaitingOn) != 0 || len(st.Links) != 0 {
			t.Errorf("%s state = %+v, want zero", id, st)
		}
	}
}

func TestDeclared_IgnoresNonList(t *testing.T) {
	if got := Declared(map[string]any{"depends_on": "afca"}); got != nil {
		t.Errorf("string value = %v, want nil", got)
	}
	if got := Declared(map[string]any{}); got != nil {
		t.Errorf("absent = %v, want nil", got)
	}
	got := Declared(map[string]any{"depends_on": []any{"afca27dd", 42, "7a5bb174"}})
	if len(got) != 3 || got[0] != "afca27dd" || got[1] != "42" || got[2] != "7a5bb174" {
		t.Errorf("declared = %v, want [afca27dd 42 7a5bb174]", got)
	}
	got = Declared(map[string]any{"depends_on": []any{1.83604e+07, true, nil}})
	if len(got) != 3 || got[0] != "1.83604e+07" || got[1] != "true" || got[2] != "<nil>" {
		t.Errorf("stored non-text = %v", got)
	}
}

func TestBlocks(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "deps", DependsOn: []string{"cccc3333", "cccc3333", "nope"}},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"cccc3333"}},
		{ID: "cccc3333", Column: "closed"},
		{ID: "dddd4444", Column: "deps"},
	}
	states := Resolve(all)
	blocks := Blocks(states)
	got := blocks["cccc3333"]
	if len(got) != 2 || got[0] != "aaaa1111" || got[1] != "bbbb2222" {
		t.Errorf("blocks[cccc3333] = %v", got)
	}
	if _, ok := blocks["dddd4444"]; ok {
		t.Errorf("blocks[dddd4444] should be absent")
	}
	// Unresolved links have no block target.
	if _, ok := blocks["nope"]; ok {
		t.Errorf("blocks[nope] should be absent")
	}
}

func TestResolve_CycleWithClosedLinkStillReportsCycle(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "deps", DependsOn: []string{"bbbb2222"}},
		{ID: "bbbb2222", Column: "closed", DependsOn: []string{"aaaa1111"}},
	}
	states := Resolve(all)
	if got := states["aaaa1111"].Reason; got != "dependency cycle: aaaa1111 → bbbb2222 → aaaa1111" {
		t.Errorf("a reason = %q", got)
	}
}

func TestUnresolved_OK(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "closed"},
		{ID: "bbbb2222", Column: "plan", SubColumn: "doing"},
	}
	if got := Unresolved(all, "cccc3333", []string{"aaaa", "bbbb2222"}); len(got) != 0 {
		t.Errorf("unresolved = %v, want none", got)
	}
}

func TestUnresolved_Unknown(t *testing.T) {
	all := []Card{{ID: "aaaa1111", Column: "closed"}}
	got := Unresolved(all, "cccc3333", []string{"zzzz"})
	if len(got) != 1 || got[0] != `unknown dependency "zzzz"` {
		t.Errorf("unresolved = %v", got)
	}
}

func TestUnresolved_Ambiguous(t *testing.T) {
	all := []Card{
		{ID: "aa111111", Column: "closed"},
		{ID: "aa222222", Column: "closed"},
	}
	got := Unresolved(all, "cccc3333", []string{"aa"})
	if len(got) != 1 || got[0] != `ambiguous dependency "aa"` {
		t.Errorf("unresolved = %v", got)
	}
}

func TestUnresolved_Self(t *testing.T) {
	all := []Card{{ID: "2d8e06e3", Column: "plan"}}
	got := Unresolved(all, "2d8e06e3", []string{"2d8e"})
	if len(got) != 1 || got[0] != `dependency "2d8e" is the card itself` {
		t.Errorf("unresolved = %v", got)
	}
}

func TestUnresolved_EmptyRef(t *testing.T) {
	all := []Card{{ID: "aaaa1111", Column: "closed"}}
	got := Unresolved(all, "cccc3333", []string{""})
	if len(got) != 1 || got[0] != `unknown dependency ""` {
		t.Errorf("unresolved = %v", got)
	}
}

func TestListRefs_MissingAndWrongType(t *testing.T) {
	if got := ListRefs(map[string]any{}, "depends_on"); got != nil {
		t.Errorf("missing = %v, want nil", got)
	}
	if got := ListRefs(map[string]any{"depends_on": "afca"}, "depends_on"); got != nil {
		t.Errorf("string value = %v, want nil", got)
	}
	if got := ListRefs(map[string]any{"depends_on": []any{"afca", 42}}, "depends_on"); len(got) != 2 || got[0] != "afca" || got[1] != "42" {
		t.Errorf("mixed list = %v, want [afca 42]", got)
	}
}

func TestResolve_NonTextDependencyIsUnknown(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "closed"},
		{ID: "bbbb2222", Column: "deps", DependsOn: Declared(map[string]any{"depends_on": []any{1.83604e+07, true, nil}})},
	}
	st := Resolve(all)["bbbb2222"]
	if len(st.Links) != 3 || len(st.WaitingOn) != 3 {
		t.Fatalf("links = %d, waiting = %v", len(st.Links), st.WaitingOn)
	}
	if st.Links[0].Ref != "1.83604e+07" || st.Links[1].Ref != "true" || st.Links[2].Ref != "<nil>" {
		t.Errorf("links = %+v", st.Links)
	}
	want := `unknown dependency "1.83604e+07"; unknown dependency "true"; unknown dependency "<nil>"`
	if st.Reason != want {
		t.Errorf("reason = %q, want %q", st.Reason, want)
	}
	for _, w := range []string{"1.83604e+07", "true", "<nil>"} {
		if !contains(st.WaitingOn, w) {
			t.Errorf("waiting = %v, want %q", st.WaitingOn, w)
		}
	}
}

func TestCycle_Direct(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "deps", DependsOn: []string{"bbbb2222"}},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"aaaa1111"}},
	}
	for _, self := range []string{"aaaa1111", "bbbb2222"} {
		if got := Cycle(all, self); got == "" {
			t.Fatalf("cycle from %s = %q, want non-empty", self, got)
		}
	}
	if got := Cycle(all, "aaaa1111"); got != "aaaa1111 → bbbb2222 → aaaa1111" {
		t.Errorf("cycle = %q", got)
	}
	if got := Cycle(all, "bbbb2222"); got != "bbbb2222 → aaaa1111 → bbbb2222" {
		t.Errorf("cycle = %q", got)
	}
}

func TestCycle_Reachable(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Column: "deps", DependsOn: []string{"bbbb2222"}},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"aaaa1111"}},
		{ID: "cccc3333", Column: "deps", DependsOn: []string{"aaaa1111"}},
	}
	if got := Cycle(all, "cccc3333"); got != "aaaa1111 → bbbb2222 → aaaa1111" {
		t.Errorf("reachable cycle = %q, want aaaa1111 → bbbb2222 → aaaa1111", got)
	}
}

func TestCycle_AcyclicSkipsUnresolvedAndSelf(t *testing.T) {
	all := []Card{
		// Diamond acyclic graph plus unknown, ambiguous and self links.
		{ID: "dddd4444", Column: "deps", DependsOn: []string{"bbbb2222", "cccc3333", "zzzz", "aa", "dddd4444"}},
		{ID: "bbbb2222", Column: "deps", DependsOn: []string{"eeee5555"}},
		{ID: "cccc3333", Column: "deps", DependsOn: []string{"eeee5555"}},
		{ID: "eeee5555", Column: "closed"},
		{ID: "aa111111", Column: "closed"},
		{ID: "aa222222", Column: "closed"},
		// A direct self-link is not a cycle here; Unresolved reports it.
		{ID: "ffff6666", Column: "deps", DependsOn: []string{"ffff6666"}},
	}
	for _, self := range []string{"dddd4444", "ffff6666", "eeee5555"} {
		if got := Cycle(all, self); got != "" {
			t.Errorf("cycle from %s = %q, want empty", self, got)
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestResolveRefs(t *testing.T) {
	all := []Card{
		{ID: "aaaa1111", Title: "Closed one", Column: "closed"},
		{ID: "bbbb2222", Title: "Open one", Column: "review", SubColumn: "doing"},
		{ID: "aa111111", Title: "Ambiguous A", Column: "build"},
		{ID: "aa222222", Title: "Ambiguous B", Column: "build"},
		{ID: "cccc3333", Title: "Self", Column: "plan", SubColumn: "ready"},
	}
	links, problems := ResolveRefs(all, "cccc3333", []string{"bbbb2222", "bbbb", "aaaa", "aa", "zzzz", "cccc", "bbbb2222"})
	if len(problems) != 3 {
		t.Fatalf("problems = %v, want unknown, ambiguous and self", problems)
	}
	wantOrdered := []string{
		`ambiguous dependency "aa"`,
		`unknown dependency "zzzz"`,
		`dependency "cccc" is the card itself`,
	}
	if len(problems) != len(wantOrdered) {
		t.Fatalf("problems = %v", problems)
	}
	for i := range wantOrdered {
		if problems[i] != wantOrdered[i] {
			t.Errorf("problem %d = %q, want %q", i, problems[i], wantOrdered[i])
		}
	}
	if len(links) != 7 {
		t.Fatalf("links = %d, want 7", len(links))
	}
	if links[0].Ref != "bbbb2222" || links[0].ID != "bbbb2222" || links[0].Title != "Open one" ||
		links[0].Column != "review" || links[0].Sub != "doing" || links[0].Closed {
		t.Errorf("exact link = %+v", links[0])
	}
	if links[1].Ref != "bbbb" || links[1].ID != "bbbb2222" {
		t.Errorf("prefix link = %+v", links[1])
	}
	if links[2].ID != "aaaa1111" || !links[2].Closed {
		t.Errorf("closed link = %+v", links[2])
	}
	if links[3].ID != "" || links[3].Ref != "aa" {
		t.Errorf("ambiguous link = %+v", links[3])
	}
	if links[4].ID != "" || links[4].Ref != "zzzz" {
		t.Errorf("unknown link = %+v", links[4])
	}
	if links[5].ID != "cccc3333" || links[5].Ref != "cccc" {
		t.Errorf("self link = %+v", links[5])
	}
	if links[6].Ref != "bbbb2222" || links[6].ID != "bbbb2222" {
		t.Errorf("duplicate link = %+v", links[6])
	}
	empty, none := ResolveRefs(all, "cccc3333", nil)
	if len(empty) != 0 || len(none) != 0 {
		t.Errorf("nil refs = %v %v", empty, none)
	}
}
