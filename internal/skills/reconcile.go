package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const manifestName = "manifest.json"

type manifest struct {
	Version int      `json:"version"`
	Files   []string `json:"files"`
}

// Test seams — overridden in tests only.
var (
	readFile        = os.ReadFile
	lstat           = os.Lstat
	walkDir         = filepath.WalkDir
	mkdirAll        = os.MkdirAll
	remove          = os.Remove
	rename          = os.Rename
	marshalManifest = json.MarshalIndent
)

type tempFile interface {
	io.WriteCloser
	Chmod(mode fs.FileMode) error
	Name() string
}

var createTemp = func(dir, pattern string) (tempFile, error) {
	return os.CreateTemp(dir, pattern)
}

// Reconcile installs the embedded skills into dir, updating changed files, removing stale
// manifest-listed files and preserving unmanaged files with a warning.
func Reconcile(ctx context.Context, dir string, log *slog.Logger) error {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	files, err := loadFiles(skillFS)
	if err != nil {
		return fmt.Errorf("load skills: %w", err)
	}
	if err := mkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create skills dir: %w", err)
	}

	manifestPath := filepath.Join(dir, manifestName)
	var previous []string
	manifestValid := false
	manifestData, err := readFile(manifestPath)
	switch {
	case err == nil:
		prev, parseErr := parseManifest(manifestData)
		if parseErr != nil {
			log.WarnContext(ctx, "skills manifest invalid", "path", manifestPath, "err", parseErr)
		} else {
			previous = prev
			manifestValid = true
		}
	case os.IsNotExist(err):
	default:
		return fmt.Errorf("read manifest: %w", err)
	}

	desired := make(map[string]bool, len(files))
	desiredPaths := make([]string, 0, len(files))
	var installed, updated, unchanged int
	for _, f := range files {
		desired[f.Path] = true
		desiredPaths = append(desiredPaths, f.Path)
		skillDir := filepath.Join(dir, f.Name)
		if err := ensureSkillDir(skillDir); err != nil {
			return err
		}
		target := filepath.Join(skillDir, "SKILL.md")
		info, err := lstat(target)
		switch {
		case err == nil:
			if info.Mode().IsRegular() {
				existing, readErr := readFile(target)
				if readErr != nil {
					return fmt.Errorf("read %s: %w", target, readErr)
				}
				if bytes.Equal(existing, f.Data) {
					unchanged++
					continue
				}
			}
			if err := atomicWrite(target, f.Data, 0o644); err != nil {
				return fmt.Errorf("write %s: %w", target, err)
			}
			updated++
		case os.IsNotExist(err):
			if err := atomicWrite(target, f.Data, 0o644); err != nil {
				return fmt.Errorf("write %s: %w", target, err)
			}
			installed++
		default:
			return fmt.Errorf("stat %s: %w", target, err)
		}
	}

	var removed int
	for _, rel := range previous {
		if desired[rel] {
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if err := remove(target); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("remove stale %s: %w", target, err)
		}
		removed++
		_ = remove(filepath.Dir(target))
	}

	var unmanaged int
	err = walkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || (!d.Type().IsRegular() && d.Type()&fs.ModeSymlink == 0) {
			return nil
		}
		rel := strings.TrimPrefix(filepath.ToSlash(path), filepath.ToSlash(dir)+"/")
		if rel == manifestName || desired[rel] {
			return nil
		}
		unmanaged++
		log.WarnContext(ctx, "skills unmanaged file", "path", path)
		return nil
	})
	if err != nil {
		return fmt.Errorf("walk skills dir: %w", err)
	}

	encoded, err := encodeManifest(desiredPaths)
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	if !manifestValid || !bytes.Equal(manifestData, encoded) {
		if err := atomicWrite(manifestPath, encoded, 0o644); err != nil {
			return fmt.Errorf("write manifest: %w", err)
		}
	}

	log.InfoContext(ctx, "skills synced",
		"dir", dir,
		"installed", installed,
		"updated", updated,
		"unchanged", unchanged,
		"removed", removed,
		"unmanaged", unmanaged,
	)
	return nil
}

func ensureSkillDir(path string) error {
	info, err := lstat(path)
	switch {
	case err == nil:
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("skill directory %s is not a real directory", path)
		}
		return nil
	case os.IsNotExist(err):
		if err := mkdirAll(path, 0o755); err != nil {
			return fmt.Errorf("create skill dir %s: %w", path, err)
		}
		return nil
	default:
		return fmt.Errorf("stat skill dir %s: %w", path, err)
	}
}

func parseManifest(data []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m manifest
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("manifest has trailing JSON")
	}
	if m.Version != 1 {
		return nil, fmt.Errorf("unsupported manifest version %d", m.Version)
	}
	for i, p := range m.Files {
		if !validManifestPath(p) {
			return nil, fmt.Errorf("invalid manifest path %q", p)
		}
		if i > 0 && p <= m.Files[i-1] {
			return nil, fmt.Errorf("manifest files are not sorted and unique at %q", p)
		}
	}
	return m.Files, nil
}

func validManifestPath(p string) bool {
	if strings.Contains(p, `\`) {
		return false
	}
	parts := strings.Split(p, "/")
	if len(parts) != 2 || parts[1] != "SKILL.md" {
		return false
	}
	name := parts[0]
	return name != "" && name != "." && name != ".."
}

func encodeManifest(paths []string) ([]byte, error) {
	data, err := marshalManifest(manifest{Version: 1, Files: paths}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func atomicWrite(path string, data []byte, mode fs.FileMode) error {
	f, err := createTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
