package logging

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNew_Levels(t *testing.T) {
	for _, tc := range []struct {
		level     string
		debug     bool
		info      bool
		warn      bool
		errorSeen bool
	}{
		{"debug", true, true, true, true},
		{"info", false, true, true, true},
		{"warn", false, false, true, true},
		{"error", false, false, false, true},
	} {
		var buf bytes.Buffer
		log, err := New(&buf, tc.level, "text")
		if err != nil {
			t.Fatal(err)
		}
		log.Debug("d")
		log.Info("i")
		log.Warn("w")
		log.Error("e")
		out := buf.String()
		for msg, want := range map[string]bool{"msg=d": tc.debug, "msg=i": tc.info, "msg=w": tc.warn, "msg=e": tc.errorSeen} {
			if strings.Contains(out, msg) != want {
				t.Errorf("level %s: %s present=%v, want %v\n%s", tc.level, msg, !want, want, out)
			}
		}
	}
}

func TestNew_JSON(t *testing.T) {
	var buf bytes.Buffer
	log, err := New(&buf, "info", "json")
	if err != nil {
		t.Fatal(err)
	}
	log.Info("clone", "project", "acme/tools")
	log.Info("pull", "project", "acme/tools")
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", buf.String())
	}
	for _, l := range lines {
		var rec map[string]any
		if err := json.Unmarshal([]byte(l), &rec); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		if rec["project"] != "acme/tools" {
			t.Errorf("record %v", rec)
		}
	}
}

func TestNew_Invalid(t *testing.T) {
	if _, err := New(&bytes.Buffer{}, "loud", "text"); err == nil || !strings.Contains(err.Error(), "--log-level") {
		t.Errorf("level err = %v", err)
	}
	if _, err := New(&bytes.Buffer{}, "info", "xml"); err == nil || !strings.Contains(err.Error(), "--log-format") {
		t.Errorf("format err = %v", err)
	}
}

func TestOpenFile_Appends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	for _, s := range []string{"one\n", "two\n"} {
		f, err := OpenFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	b, _ := os.ReadFile(path)
	if string(b) != "one\ntwo\n" {
		t.Errorf("content %q", b)
	}
}

func TestOpenFile_Error(t *testing.T) {
	if _, err := OpenFile(filepath.Join(t.TempDir(), "missing", "server.log")); err == nil {
		t.Fatal("expected error")
	}
}

func TestDiscard(t *testing.T) {
	Discard().Error("dropped")
}
