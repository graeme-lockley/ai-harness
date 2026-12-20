package serverconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
		"agents: 2\n":                  "field agents not found",
		"models: [x]\n":                "cannot unmarshal",
		"models:\n  cheap: \"\"\n":     "models: cheap needs a provider/id",
		"models:\n  \"\": litellm/x\n": "models: a model name is empty",
	} {
		if _, err := Parse([]byte(data)); err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "server.yaml: ") {
			t.Errorf("%q: %v, want %q", data, err, want)
		}
	}
}
