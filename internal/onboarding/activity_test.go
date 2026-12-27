package onboarding

import (
	"strings"
	"sync"
	"testing"
	"time"
)

type seamClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *seamClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *seamClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestActivityWriter_SplitsClipsAndBoundsLines(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	withSeam(t, &activityNow, func() time.Time { return fixed })
	var c activityCollector
	c.start()

	if _, err := c.Write([]byte("  first ")); err != nil {
		t.Fatal(err)
	}
	if len(c.entries) != 1 || len(c.line) != len([]rune("  first ")) {
		t.Fatalf("partial chunk was not withheld: entries=%v line=%q", c.entries, string(c.line))
	}
	if _, err := c.Write([]byte(" line  \n\n  \nsecond")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte(" part\none\ntw")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("o\n")); err != nil {
		t.Fatal(err)
	}
	wantTexts := []string{"Starting setup", "first line", "second part", "one", "two"}
	if got := entryTexts(c.entries); strings.Join(got, "|") != strings.Join(wantTexts, "|") {
		t.Fatalf("texts = %v, want %v", got, wantTexts)
	}
	for _, e := range c.entries {
		if !e.At.Equal(fixed) || e.At.Location() != time.UTC {
			t.Fatalf("entry timestamp = %v, want %v UTC", e.At, fixed)
		}
	}

	exact := strings.Repeat("a", maxSetupActivityRunes+1)
	if _, err := c.Write([]byte(exact)); err != nil {
		t.Fatal(err)
	}
	if len(c.line) != maxSetupActivityRunes+1 || c.dropped {
		t.Fatalf("161-rune line buffer len=%d dropped=%v", len(c.line), c.dropped)
	}
	if _, err := c.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	got := c.entries[len(c.entries)-1].Text
	if len([]rune(got)) != maxSetupActivityRunes || !strings.HasSuffix(got, "…") {
		t.Fatalf("161-rune clipped text = %q (%d runes)", got, len([]rune(got)))
	}

	huge := strings.Repeat("b", 200)
	if _, err := c.Write([]byte(huge)); err != nil {
		t.Fatal(err)
	}
	if len(c.line) != maxSetupActivityBuffer || !c.dropped {
		t.Fatalf("huge line buffered %d runes, dropped=%v; want %d and true", len(c.line), c.dropped, maxSetupActivityBuffer)
	}
	if _, err := c.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	got = c.entries[len(c.entries)-1].Text
	if len([]rune(got)) != maxSetupActivityRunes || !strings.HasSuffix(got, "…") {
		t.Fatalf("huge clipped text = %q (%d runes)", got, len([]rune(got)))
	}

	// Overflow can happen after whitespace that collapses to a short line.
	if _, err := c.Write([]byte("x" + strings.Repeat(" ", maxSetupActivityRunes) + "y\n")); err != nil {
		t.Fatal(err)
	}
	if got := c.entries[len(c.entries)-1].Text; got != "x…" {
		t.Fatalf("short overflow text = %q, want x…", got)
	}

	var bounded activityCollector
	bounded.start()
	for i := 0; i < 25; i++ {
		tag := "line-" + twoDigits(i) + "\n"
		if _, err := bounded.Write([]byte(tag)); err != nil {
			t.Fatal(err)
		}
	}
	if len(bounded.entries) != maxSetupActivityEntries {
		t.Fatalf("retained %d entries, want %d", len(bounded.entries), maxSetupActivityEntries)
	}
	for i, e := range bounded.entries {
		want := "line-" + twoDigits(i+5)
		if e.Text != want {
			t.Fatalf("entry %d = %q, want %q", i, e.Text, want)
		}
	}
	_, _, snap := bounded.snapshot()
	if len(snap) != maxSetupActivityEntries || snap[0].Text != "line-05" {
		t.Fatalf("snapshot = %v", snap)
	}
	snap[0].Text = "mutated"
	_, _, again := bounded.snapshot()
	if again[0].Text != "line-05" {
		t.Fatalf("snapshot shared entries: %v", again)
	}
}

func twoDigits(n int) string {
	return string([]rune{'0' + rune(n/10), '0' + rune(n%10)})
}

func entryTexts(entries []ActivityEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Text
	}
	return out
}
