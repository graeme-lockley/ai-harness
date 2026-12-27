package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func patchSeams(t *testing.T) {
	t.Helper()
	origGlob := globFS
	origRead := readFile
	origLstat := lstat
	origWalk := walkDir
	origMkdir := mkdirAll
	origRemove := remove
	origRename := rename
	origTemp := createTemp
	origMarshal := marshalManifest
	t.Cleanup(func() {
		globFS = origGlob
		readFile = origRead
		lstat = origLstat
		walkDir = origWalk
		mkdirAll = origMkdir
		remove = origRemove
		rename = origRename
		createTemp = origTemp
		marshalManifest = origMarshal
	})
}

func testLog(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func records(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

func byMsg(recs []map[string]any, msg string) []map[string]any {
	var out []map[string]any
	for _, rec := range recs {
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func expectedManifest(t *testing.T) []byte {
	t.Helper()
	files, err := loadFiles(skillFS)
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	data, err := json.MarshalIndent(manifest{Version: 1, Files: paths}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}

func writeManifestFile(t *testing.T, dir string, files []string) {
	t.Helper()
	data, err := json.MarshalIndent(manifest{Version: 1, Files: files}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, manifestName), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileInstallsUpdatesAndRemoves(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	var buf bytes.Buffer
	log := testLog(&buf)

	if err := Reconcile(ctx, dir, log); err != nil {
		t.Fatal(err)
	}
	expected := expectedManifest(t)
	got, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, expected) {
		t.Errorf("manifest = %q, want %q", got, expected)
	}
	embedded, err := loadFiles(skillFS)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range embedded {
		path := filepath.Join(dir, f.Name, "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if !bytes.Equal(data, f.Data) {
			t.Errorf("%s differs from embedded bytes", path)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Errorf("%s mode = %o, want 644", path, info.Mode().Perm())
		}
	}
	synced := byMsg(records(t, &buf), "skills synced")
	if len(synced) != 1 || synced[0]["level"] != "INFO" || synced[0]["dir"] != dir ||
		synced[0]["installed"] != float64(6) || synced[0]["updated"] != float64(0) ||
		synced[0]["unchanged"] != float64(0) || synced[0]["removed"] != float64(0) ||
		synced[0]["unmanaged"] != float64(0) {
		t.Errorf("synced = %v", synced)
	}

	// Changed file is updated; unchanged files are left alone.
	target := filepath.Join(dir, "conventional-commits", "SKILL.md")
	if err := os.WriteFile(target, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := Reconcile(ctx, dir, log); err != nil {
		t.Fatal(err)
	}
	synced = byMsg(records(t, &buf), "skills synced")
	if len(synced) != 1 || synced[0]["updated"] != float64(1) || synced[0]["unchanged"] != float64(5) ||
		synced[0]["installed"] != float64(0) {
		t.Errorf("after update synced = %v", synced)
	}
	if data, _ := os.ReadFile(target); string(data) != string(embedded[0].Data) {
		t.Error("changed skill was not restored")
	}

	// A symlink at the target is replaced instead of writing through it.
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	target = filepath.Join(dir, "deep-modules", "SKILL.md")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, target); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := Reconcile(ctx, dir, log); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(target); err != nil || !info.Mode().IsRegular() {
		t.Errorf("target after symlink replace = %v, %v", info, err)
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Errorf("victim changed to %q", data)
	}
	synced = byMsg(records(t, &buf), "skills synced")
	if len(synced) != 1 || synced[0]["updated"] != float64(1) || synced[0]["unchanged"] != float64(5) {
		t.Errorf("after symlink synced = %v", synced)
	}

	// Stale managed files are removed, empty stale directories go away, missing stale
	// entries are ignored and an unmanaged sibling keeps its directory.
	stale := filepath.Join(dir, "stale-skill")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "SKILL.md"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dir, "keep-skill")
	if err := os.MkdirAll(keep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keep, "SKILL.md"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keep, "keep.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []string{
		"conventional-commits/SKILL.md",
		"deep-modules/SKILL.md",
		"go-coverage/SKILL.md",
		"harness/SKILL.md",
		"incremental-commits/SKILL.md",
		"keep-skill/SKILL.md",
		"spec-spine/SKILL.md",
		"stale-skill/SKILL.md",
		"zz-ghost/SKILL.md",
	}
	sort.Strings(files)
	writeManifestFile(t, dir, files)
	buf.Reset()
	if err := Reconcile(ctx, dir, log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("empty stale skill directory still exists: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(keep, "keep.txt")); err != nil || string(data) != "mine" {
		t.Errorf("unmanaged sibling = %q, %v", data, err)
	}
	synced = byMsg(records(t, &buf), "skills synced")
	if len(synced) != 1 || synced[0]["removed"] != float64(2) || synced[0]["unchanged"] != float64(6) ||
		synced[0]["unmanaged"] != float64(1) {
		t.Errorf("after stale synced = %v", synced)
	}
	got, err = os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, expected) {
		t.Errorf("manifest after stale = %q, want %q", got, expected)
	}
}

func TestReconcileWarnsUnmanagedAndKeepsIt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	custom := filepath.Join(dir, "custom", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(custom), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(custom, []byte("custom"), 0o644); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(dir, "extra.txt")
	if err := os.WriteFile(extra, []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("extra.txt", link); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Reconcile(ctx, dir, testLog(&buf)); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{custom: "custom", extra: "extra"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v, want %q", path, data, err, want)
		}
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("symlink changed: %v, %v", info, err)
	}
	recs := records(t, &buf)
	warns := byMsg(recs, "skills unmanaged file")
	if len(warns) != 3 {
		t.Fatalf("unmanaged warnings = %v, want 3", warns)
	}
	seen := map[string]bool{}
	for _, rec := range warns {
		if rec["level"] != "WARN" {
			t.Errorf("warning level = %v", rec["level"])
		}
		path, _ := rec["path"].(string)
		seen[path] = true
	}
	for _, path := range []string{custom, extra, link} {
		if !seen[path] {
			t.Errorf("missing unmanaged warning for %s", path)
		}
	}
	synced := byMsg(recs, "skills synced")
	if len(synced) != 1 || synced[0]["unmanaged"] != float64(3) || synced[0]["installed"] != float64(6) {
		t.Errorf("synced = %v", synced)
	}
}

func TestReconcileInvalidManifest(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{"syntax", "{"},
		{"trailing value", `{"version":1,"files":[]} {"version":1,"files":[]}`},
		{"trailing garbage", `{"version":1,"files":[]} x`},
		{"unknown field", `{"version":1,"files":[],"extra":true}`},
		{"wrong version", `{"version":2,"files":[]}`},
		{"missing version", `{"files":[]}`},
		{"absolute path", `{"version":1,"files":["/SKILL.md"]}`},
		{"traversal", `{"version":1,"files":["../SKILL.md"]}`},
		{"backslash", `{"version":1,"files":["foo\\SKILL.md"]}`},
		{"wrong segment count", `{"version":1,"files":["foo/bar/SKILL.md"]}`},
		{"wrong filename", `{"version":1,"files":["foo/OTHER.md"]}`},
		{"dot name", `{"version":1,"files":["./SKILL.md"]}`},
		{"unsorted", `{"version":1,"files":["zz/SKILL.md","ghost/SKILL.md"]}`},
		{"duplicate", `{"version":1,"files":["ghost/SKILL.md","ghost/SKILL.md"]}`},
	}
	expected := expectedManifest(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			ghost := filepath.Join(dir, "ghost", "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(ghost), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(ghost, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(dir, manifestName)
			if err := os.WriteFile(manifestPath, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err := Reconcile(ctx, dir, testLog(&buf)); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(ghost); err != nil || string(data) != "mine" {
				t.Errorf("ghost = %q, %v, want preserved", data, err)
			}
			recs := records(t, &buf)
			invalid := byMsg(recs, "skills manifest invalid")
			if len(invalid) != 1 || invalid[0]["level"] != "WARN" || invalid[0]["path"] != manifestPath {
				t.Errorf("invalid manifest log = %v", invalid)
			}
			if invalid[0]["err"] == "" {
				t.Errorf("invalid manifest err empty: %v", invalid[0])
			}
			if got := byMsg(recs, "skills unmanaged file"); len(got) != 1 || got[0]["path"] != ghost {
				t.Errorf("unmanaged log = %v", got)
			}
			got, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, expected) {
				t.Errorf("manifest = %q, want %q", got, expected)
			}
		})
	}
}

func TestReconcileManifestUnchanged(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	patchSeams(t)
	origRename := rename
	renames := 0
	rename = func(old, new string) error {
		renames++
		return origRename(old, new)
	}
	var buf bytes.Buffer
	if err := Reconcile(ctx, dir, testLog(&buf)); err != nil {
		t.Fatal(err)
	}
	if renames != 0 {
		t.Errorf("renames = %d, want 0 when files and manifest are unchanged", renames)
	}
	after, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("manifest changed: %q -> %q", before, after)
	}
	synced := byMsg(records(t, &buf), "skills synced")
	if len(synced) != 1 || synced[0]["installed"] != float64(0) || synced[0]["updated"] != float64(0) ||
		synced[0]["unchanged"] != float64(6) {
		t.Errorf("synced = %v", synced)
	}
	// A nil logger is safe.
	if err := Reconcile(ctx, t.TempDir(), nil); err != nil {
		t.Errorf("nil logger: %v", err)
	}
}

func TestAtomicWriteReplacesAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	victimDir := t.TempDir()
	victim := filepath.Join(victimDir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, target); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(target, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 {
		t.Errorf("target after write = %v, %v", info, err)
	}
	if data, _ := os.ReadFile(target); string(data) != "new" {
		t.Errorf("target = %q, want new", data)
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Errorf("victim = %q, want keep", data)
	}
	if tmp, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(tmp) != 0 {
		t.Errorf("temp files left behind: %v", tmp)
	}
	if err := atomicWrite(target, []byte("again"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "again" {
		t.Errorf("target = %q, want again", data)
	}
}

type fakeTemp struct {
	name     string
	writeErr error
	chmodErr error
	closeErr error
	closed   int
	wrote    []byte
}

func (f *fakeTemp) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	f.wrote = append(f.wrote, p...)
	return len(p), nil
}

func (f *fakeTemp) Chmod(fs.FileMode) error { return f.chmodErr }
func (f *fakeTemp) Close() error            { f.closed++; return f.closeErr }
func (f *fakeTemp) Name() string            { return f.name }

func TestAtomicWriteErrorPaths(t *testing.T) {
	cases := []struct {
		name      string
		createErr error
		writeErr  error
		chmodErr  error
		closeErr  error
		renameErr error
	}{
		{"create temp", errors.New("create denied"), nil, nil, nil, nil},
		{"write", nil, errors.New("write denied"), nil, nil, nil},
		{"chmod", nil, nil, errors.New("chmod denied"), nil, nil},
		{"close", nil, nil, nil, errors.New("close denied"), nil},
		{"rename", nil, nil, nil, nil, errors.New("rename denied")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			patchSeams(t)
			dir := t.TempDir()
			target := filepath.Join(dir, "SKILL.md")
			tmpName := filepath.Join(dir, ".tmp-test")
			var removed []string
			origRemove := remove
			remove = func(path string) error {
				removed = append(removed, path)
				return origRemove(path)
			}
			ft := &fakeTemp{name: tmpName, writeErr: tc.writeErr, chmodErr: tc.chmodErr, closeErr: tc.closeErr}
			createTemp = func(string, string) (tempFile, error) {
				if tc.createErr != nil {
					return nil, tc.createErr
				}
				return ft, nil
			}
			if tc.renameErr != nil {
				rename = func(string, string) error { return tc.renameErr }
			}
			err := atomicWrite(target, []byte("data"), 0o644)
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.createErr != nil {
				if len(removed) != 0 {
					t.Errorf("create failure removed %v", removed)
				}
				return
			}
			if len(removed) != 1 || removed[0] != tmpName {
				t.Errorf("removed = %v, want [%s]", removed, tmpName)
			}
			if ft.closed != 1 {
				t.Errorf("closed = %d, want 1", ft.closed)
			}
		})
	}
}

func TestReconcileErrorPaths(t *testing.T) {
	ctx := context.Background()
	manifestPath := func(dir string) string { return filepath.Join(dir, manifestName) }

	t.Run("load fails", func(t *testing.T) {
		patchSeams(t)
		globFS = func(fs.FS, string) ([]string, error) { return nil, errors.New("glob denied") }
		if err := Reconcile(ctx, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "load skills") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("mkdir root fails", func(t *testing.T) {
		patchSeams(t)
		mkdirAll = func(string, os.FileMode) error { return errors.New("denied") }
		if err := Reconcile(ctx, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "create skills dir") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("manifest read fails", func(t *testing.T) {
		patchSeams(t)
		origRead := readFile
		readFile = func(path string) ([]byte, error) {
			if filepath.Base(path) == manifestName {
				return nil, errors.New("denied")
			}
			return origRead(path)
		}
		if err := Reconcile(ctx, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "read manifest") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("skill dir lstat fails", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		origLstat := lstat
		lstat = func(path string) (os.FileInfo, error) {
			if path == filepath.Join(dir, "conventional-commits") {
				return nil, errors.New("denied")
			}
			return origLstat(path)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "stat skill dir") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("skill dir is a file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "conventional-commits"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "not a real directory") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("skill dir is a symlink", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dir, "conventional-commits")); err != nil {
			t.Fatal(err)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "not a real directory") {
			t.Errorf("err = %v", err)
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 0 {
			t.Errorf("wrote through symlinked skill dir: %v", entries)
		}
	})
	t.Run("skill dir create fails", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		origMkdir := mkdirAll
		mkdirAll = func(path string, mode os.FileMode) error {
			if path == dir {
				return origMkdir(path, mode)
			}
			return errors.New("denied")
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "create skill dir") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("target lstat fails", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		target := filepath.Join(dir, "conventional-commits", "SKILL.md")
		origLstat := lstat
		lstat = func(path string) (os.FileInfo, error) {
			if path == target {
				return nil, errors.New("denied")
			}
			return origLstat(path)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "stat "+target) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("target unreadable", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		target := filepath.Join(dir, "conventional-commits", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		origRead := readFile
		readFile = func(path string) ([]byte, error) {
			if path == target {
				return nil, errors.New("unreadable")
			}
			return origRead(path)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "read "+target) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("skill write fails", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		target := filepath.Join(dir, "conventional-commits", "SKILL.md")
		origRename := rename
		rename = func(old, new string) error {
			if new == target {
				return errors.New("rename denied")
			}
			return origRename(old, new)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "write "+target) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("skill update write fails", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		target := filepath.Join(dir, "conventional-commits", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		origRename := rename
		rename = func(old, new string) error {
			if new == target {
				return errors.New("rename denied")
			}
			return origRename(old, new)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "write "+target) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("stale remove fails", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		stale := filepath.Join(dir, "zz", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		files := []string{
			"conventional-commits/SKILL.md",
			"deep-modules/SKILL.md",
			"go-coverage/SKILL.md",
			"harness/SKILL.md",
			"incremental-commits/SKILL.md",
			"spec-spine/SKILL.md",
			"zz/SKILL.md",
		}
		writeManifestFile(t, dir, files)
		origRemove := remove
		remove = func(path string) error {
			if path == stale {
				return errors.New("remove denied")
			}
			return origRemove(path)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "remove stale") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("walk fails", func(t *testing.T) {
		patchSeams(t)
		walkDir = func(string, fs.WalkDirFunc) error { return errors.New("walk denied") }
		if err := Reconcile(ctx, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "walk skills dir") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("walk callback fails", func(t *testing.T) {
		patchSeams(t)
		walkDir = func(root string, fn fs.WalkDirFunc) error {
			return fn(root, nil, errors.New("callback denied"))
		}
		if err := Reconcile(ctx, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "callback denied") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("encode fails", func(t *testing.T) {
		patchSeams(t)
		marshalManifest = func(any, string, string) ([]byte, error) { return nil, errors.New("encode denied") }
		if err := Reconcile(ctx, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "encode manifest") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("manifest write fails", func(t *testing.T) {
		patchSeams(t)
		dir := t.TempDir()
		mPath := manifestPath(dir)
		origRename := rename
		rename = func(old, new string) error {
			if new == mPath {
				return errors.New("manifest rename denied")
			}
			return origRename(old, new)
		}
		if err := Reconcile(ctx, dir, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "write manifest") {
			t.Errorf("err = %v", err)
		}
	})
}
