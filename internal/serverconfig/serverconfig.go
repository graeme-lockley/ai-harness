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
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// FileName is the config's name under `$SYSTEM_HOME`.
const FileName = "server.yaml"

// Config is `server.yaml`.
type Config struct {
	// Models maps a model name boards use (`cheap`, `strong`) to what Pi is run with, a
	// `provider/id` such as `litellm/deepseek-v4-flash`.
	Models map[string]string `yaml:"models"`
}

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
	if len(errs) > 0 {
		return Config{}, fmt.Errorf("%s: %s", FileName, strings.Join(errs, "; "))
	}
	return cfg, nil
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
