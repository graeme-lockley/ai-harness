// Package serverconfig reads the server's runtime config, `$SYSTEM_HOME/server.yaml`
// (Conceptual: Server config vs project config). Unknown keys are errors.
package serverconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// FileName is the config's name under `$SYSTEM_HOME`.
const FileName = "server.yaml"

// Config is `server.yaml`.
type Config struct {
	// Models maps a model name boards use (`cheap`, `strong`) to what Pi is run with, a
	// `provider/id` such as `litellm/deepseek-v4-flash`.
	Models map[string]string `yaml:"models"`
	// Agents is the agent pool size N saved by `harness agents set`; nil when never saved.
	Agents *int `yaml:"agents"`
	// SessionIdle is the live project session idle duration as a Go duration string; empty
	// means DefaultSessionIdle.
	SessionIdle string `yaml:"session_idle"`
}

// DefaultSessionIdle is how long a live project session is kept without activity when
// server.yaml does not set session_idle.
const DefaultSessionIdle = 15 * time.Minute

// Load reads the config at path. A missing file is an empty config.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{Models: map[string]string{}}, nil
	}
	if err != nil {
		return Config{}, err
	}
	return Parse(data)
}

// Parse decodes and validates a config.
func Parse(data []byte) (Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%s: %w", FileName, err)
	}
	if cfg.Models == nil {
		cfg.Models = map[string]string{}
	}
	var errs []string
	for _, name := range cfg.ModelNames() {
		if strings.TrimSpace(name) == "" {
			errs = append(errs, "models: a model name is empty")
		} else if strings.TrimSpace(cfg.Models[name]) == "" {
			errs = append(errs, fmt.Sprintf("models: %s needs a provider/id", name))
		}
	}
	if cfg.Agents != nil && *cfg.Agents < 0 {
		errs = append(errs, "agents must not be negative")
	}
	if cfg.SessionIdle != "" {
		d, err := time.ParseDuration(cfg.SessionIdle)
		if err != nil {
			errs = append(errs, fmt.Sprintf("session_idle: %v", err))
		} else if d <= 0 {
			errs = append(errs, "session_idle must be positive")
		}
	}
	if len(errs) > 0 {
		return Config{}, fmt.Errorf("%s: %s", FileName, strings.Join(errs, "; "))
	}
	return cfg, nil
}

// SessionIdleDuration returns the configured session idle duration, or DefaultSessionIdle
// when session_idle is unset.
func (c Config) SessionIdleDuration() time.Duration {
	if c.SessionIdle == "" {
		return DefaultSessionIdle
	}
	d, err := time.ParseDuration(c.SessionIdle)
	if err != nil || d <= 0 {
		return DefaultSessionIdle
	}
	return d
}

// ModelNames lists the configured model names, sorted.
func (c Config) ModelNames() []string {
	names := make([]string, 0, len(c.Models))
	for n := range c.Models {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Defines reports whether name is a model name the file defines.
func (c Config) Defines(name string) bool {
	_, ok := c.Models[name]
	return ok
}

// Model resolves a board's model name: "" is Pi's default model, and an unknown name is an
// error naming the file to add it to.
func (c Config) Model(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	m, ok := c.Models[name]
	if !ok {
		return "", fmt.Errorf("model %q is not defined in %s", name, FileName)
	}
	return m, nil
}

// Test seam — overridden in tests only.
var rename = os.Rename

// SaveAgents sets `agents: n` in the config at path, keeping its other keys and comments, and
// creating the file when it is missing. The file is replaced atomically.
func SaveAgents(path string, n int) error {
	data, err := os.ReadFile(path)
	mode := os.FileMode(0o644)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	default:
		if info, err := os.Stat(path); err == nil {
			mode = info.Mode().Perm()
		}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("%s: %w", FileName, err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: not a mapping", FileName)
	}
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(n)}
	set := false
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "agents" {
			value.HeadComment, value.LineComment = root.Content[i+1].HeadComment, root.Content[i+1].LineComment
			root.Content[i+1], set = value, true
		}
	}
	if !set {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "agents"}, value)
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	_ = enc.Encode(&doc)
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, out.Bytes(), mode); err != nil {
		return err
	}
	if err := rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
