package serverconfig

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, FileName))
	if err != nil || len(cfg.Models) != 0 {
		t.Fatalf("missing file = %+v %v", cfg, err)
	}

	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte("models:\n  strong: litellm/deepseek-v4-flash\n  cheap: litellm/deepseek-v4-flash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.ModelNames(), []string{"cheap", "strong"}) {
		t.Errorf("names = %v", cfg.ModelNames())
	}
	if m, err := cfg.Model("cheap"); err != nil || m != "litellm/deepseek-v4-flash" {
		t.Errorf("cheap = %q %v", m, err)
	}
	if m, err := cfg.Model(""); err != nil || m != "" {
		t.Errorf("default = %q %v", m, err)
	}
	if !cfg.Defines("cheap") || cfg.Defines("fast") {
		t.Error("defines")
	}
	if _, err := cfg.Model("fast"); err == nil || err.Error() != `model "fast" is not defined in server.yaml` {
		t.Errorf("unknown = %v", err)
	}

	if _, err := Load(dir); err == nil {
		t.Error("a directory is not a config")
	}
}

func TestParse(t *testing.T) {
	if cfg, err := Parse(nil); err != nil || cfg.Models == nil {
		t.Errorf("empty = %+v %v", cfg, err)
	}
	if cfg, err := Parse([]byte("{}")); err != nil || cfg.Models == nil {
		t.Errorf("no models = %+v %v", cfg, err)
	}
	for data, want := range map[string]string{
		"agents: -1\n":                 "agents must not be negative",
		"agents: x\n":                  "cannot unmarshal",
		"models: [x]\n":                "cannot unmarshal",
		"models:\n  cheap: \"\"\n":     "models: cheap needs a provider/id",
		"models:\n  \"\": litellm/x\n": "models: a model name is empty",
	} {
		if _, err := Parse([]byte(data)); err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "server.yaml: ") {
			t.Errorf("%q: %v, want %q", data, err, want)
		}
	}
}

func TestParse_SessionIdle(t *testing.T) {
	cfg, err := Parse([]byte("session_idle: 30m\n"))
	if err != nil || cfg.SessionIdleDuration() != 30*time.Minute {
		t.Errorf("session_idle = %+v (duration %v) %v", cfg, cfg.SessionIdleDuration(), err)
	}
	if cfg, err := Parse(nil); err != nil || cfg.SessionIdleDuration() != DefaultSessionIdle || DefaultSessionIdle != 15*time.Minute {
		t.Errorf("missing = %+v (duration %v) %v", cfg, cfg.SessionIdleDuration(), err)
	}
	for data, want := range map[string]string{
		"session_idle: soon\n": "session_idle: ",
		"session_idle: 0s\n":   "session_idle must be positive",
		"session_idle: -1m\n":  "session_idle must be positive",
	} {
		if _, err := Parse([]byte(data)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", data, err, want)
		}
	}
	if got := (Config{SessionIdle: "soon"}).SessionIdleDuration(); got != DefaultSessionIdle {
		t.Errorf("invalid config duration = %v", got)
	}
}

func TestParse_Agents(t *testing.T) {
	cfg, err := Parse([]byte("agents: 3\n"))
	if err != nil || cfg.Agents == nil || *cfg.Agents != 3 {
		t.Errorf("agents = %+v %v", cfg, err)
	}
	if cfg, _ := Parse(nil); cfg.Agents != nil {
		t.Error("agents are nil until saved")
	}
}

func TestSaveAgents(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	if err := SaveAgents(path, 2); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "agents: 2\n" {
		t.Errorf("new file = %q", b)
	}

	body := "# my models\nmodels:\n  cheap: litellm/auto # the cheap one\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveAgents(path, 4); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if want := body + "agents: 4\n"; string(b) != want {
		t.Errorf("appended = %q, want %q", b, want)
	}
	if err := SaveAgents(path, 1); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || *cfg.Agents != 1 || cfg.Models["cheap"] != "litellm/auto" {
		t.Errorf("reloaded = %+v %v", cfg, err)
	}
	b, _ = os.ReadFile(path)
	if !strings.Contains(string(b), "# my models") || !strings.Contains(string(b), "# the cheap one") || strings.Count(string(b), "agents:") != 1 {
		t.Errorf("replaced = %q", b)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", info.Mode())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a temp file was left: %v", entries)
	}
}

func TestSaveAgents_Errors(t *testing.T) {
	dir := t.TempDir()
	if err := SaveAgents(dir, 1); err == nil {
		t.Error("a directory is not a config")
	}
	if err := SaveAgents(filepath.Join(dir, "missing", FileName), 1); err == nil {
		t.Error("a missing directory cannot be written")
	}
	path := filepath.Join(dir, FileName)
	for body, want := range map[string]string{"models: [\n": "server.yaml: ", "- a\n": "not a mapping"} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := SaveAgents(path, 1); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", body, err)
		}
	}
	if err := os.WriteFile(path, []byte("models: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := rename
	rename = func(string, string) error { return errors.New("no rename") }
	t.Cleanup(func() { rename = old })
	if err := SaveAgents(path, 1); err == nil || err.Error() != "no rename" {
		t.Errorf("rename: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a failed rename leaves no temp file: %v", entries)
	}
}
