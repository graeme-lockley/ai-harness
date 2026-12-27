package sessionfiles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

var errBoom = errors.New("boom")

// confinedWS is a test Workspaces over root that applies the same confinement rules the
// server adapter gets from sessionws, with a canned Status.
type confinedWS struct {
	root      string
	status    Status
	statusErr error

	resolveErr error
	pathErr    error
}

func (w *confinedWS) eval(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", ErrForbidden
	}
	clean := filepath.Clean(rel)
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if part == ".." || part == ".git" {
			return "", ErrForbidden
		}
	}
	root, err := filepath.EvalSymlinks(w.root)
	if err != nil {
		return "", err
	}
	cur := filepath.Join(root, clean)
	tail := ""
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		}
		tail = filepath.Join(filepath.Base(cur), tail)
		cur = filepath.Dir(cur)
	}
	resolved, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", ErrForbidden
	}
	full := filepath.Join(resolved, tail)
	relToRoot, err := filepath.Rel(root, full)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) || filepath.IsAbs(relToRoot) {
		return "", ErrForbidden
	}
	return full, nil
}

func (w *confinedWS) Resolve(string, string, string) (string, error) {
	panic("use resolve")
}

func (w *confinedWS) resolve(project, board, rel string) (string, error) {
	if w.resolveErr != nil {
		return "", w.resolveErr
	}
	return w.eval(rel)
}

func (w *confinedWS) Path(project, board, rel string) (string, error) {
	if w.pathErr != nil {
		return "", w.pathErr
	}
	return w.path(project, board, rel)
}

func (w *confinedWS) path(project, board, rel string) (string, error) {
	if rel == "" {
		root, err := filepath.EvalSymlinks(w.root)
		if err != nil {
			return "", err
		}
		return root, nil
	}
	if _, err := w.eval(rel); err != nil {
		return "", err
	}
	parent, err := w.eval(filepath.Dir(filepath.Clean(rel)))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(filepath.Clean(rel))), nil
}

func (w *confinedWS) Status(context.Context, string, string) (Status, error) {
	if w.statusErr != nil {
		return Status{}, w.statusErr
	}
	return w.status, nil
}

// serviceWS wraps confinedWS with the real Resolve method.
type serviceWS struct{ *confinedWS }

func (w serviceWS) Resolve(project, board, rel string) (string, error) {
	return w.resolve(project, board, rel)
}

func newWS(t *testing.T, files map[string]string) *serviceWS {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		testgit.Write(t, filepath.Join(root, name), body)
	}
	return &serviceWS{confinedWS: &confinedWS{root: root}}
}

func newClone(t *testing.T, files map[string]string) string {
	t.Helper()
	bare := testgit.Bare(t, "main", files)
	dir := filepath.Join(t.TempDir(), "session")
	testgit.Run(t, "", "clone", bare, dir)
	return dir
}

func cloneWS(t *testing.T, files map[string]string) (*Service, *confinedWS, string) {
	t.Helper()
	root := newClone(t, files)
	ws := &confinedWS{root: root}
	svc := New(serviceWS{confinedWS: ws}, slog.New(slog.DiscardHandler))
	return svc, ws, root
}

func captureLog(t *testing.T) (*slog.Logger, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	h := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(h), &buf
}

func logRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad log line %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

func recordsWithMsg(t *testing.T, buf *bytes.Buffer, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, rec := range logRecords(t, buf) {
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func exitErr(t *testing.T, code int) error {
	t.Helper()
	err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	if err == nil {
		t.Fatalf("exit %d returned nil", code)
	}
	return err
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type stubOpened struct {
	file    *os.File
	readErr error
	statErr error
}

func (f *stubOpened) Read(p []byte) (int, error) {
	if f.readErr != nil {
		return 0, f.readErr
	}
	return f.file.Read(p)
}

func (f *stubOpened) Seek(offset int64, whence int) (int64, error) {
	return f.file.Seek(offset, whence)
}

func (f *stubOpened) Close() error { return f.file.Close() }

func (f *stubOpened) Stat() (os.FileInfo, error) {
	if f.statErr != nil {
		return nil, f.statErr
	}
	return f.file.Stat()
}

type fakeTemp struct {
	f        *os.File
	writeErr error
	chmodErr error
	closeErr error
}

func (t *fakeTemp) Write(p []byte) (int, error) {
	if t.writeErr != nil {
		return 0, t.writeErr
	}
	return t.f.Write(p)
}

func (t *fakeTemp) Chmod(mode fs.FileMode) error {
	if t.chmodErr != nil {
		return t.chmodErr
	}
	return t.f.Chmod(mode)
}

func (t *fakeTemp) Close() error {
	err := t.f.Close()
	if t.closeErr != nil {
		return t.closeErr
	}
	return err
}

func (t *fakeTemp) Name() string { return t.f.Name() }

func setStat(t *testing.T, fn func(string) (os.FileInfo, error)) {
	t.Helper()
	old := statPath
	statPath = fn
	t.Cleanup(func() { statPath = old })
}

func setLstat(t *testing.T, fn func(string) (os.FileInfo, error)) {
	t.Helper()
	old := lstatPath
	lstatPath = fn
	t.Cleanup(func() { lstatPath = old })
}

func setReadDir(t *testing.T, fn func(string) ([]os.DirEntry, error)) {
	t.Helper()
	old := readDir
	readDir = fn
	t.Cleanup(func() { readDir = old })
}

func setMkdirAll(t *testing.T, fn func(string, fs.FileMode) error) {
	t.Helper()
	old := mkdirAll
	mkdirAll = fn
	t.Cleanup(func() { mkdirAll = old })
}

func setRename(t *testing.T, fn func(string, string) error) {
	t.Helper()
	old := renamePath
	renamePath = fn
	t.Cleanup(func() { renamePath = old })
}

func setOpen(t *testing.T, fn func(string) (openedFile, error)) {
	t.Helper()
	old := openFile
	openFile = fn
	t.Cleanup(func() { openFile = old })
}

func setCreateTemp(t *testing.T, fn func(string, string) (tempFile, error)) {
	t.Helper()
	old := createTemp
	createTemp = fn
	t.Cleanup(func() { createTemp = old })
}

func TestNewNilLogger(t *testing.T) {
	ws := newWS(t, nil)
	svc := New(ws, nil)
	if _, err := svc.Status(context.Background(), "p", "build"); err != nil {
		t.Fatalf("Status: %v", err)
	}
}

func TestTreeRootAndSubdir(t *testing.T) {
	svc, ws, root := cloneWS(t, map[string]string{
		"tracked.txt":      "one\n",
		"dir/inside.txt":   "inside\n",
		".gitignore":       "ignored.txt\n",
		"newdir/untracked": "u\n",
	})
	testgit.Write(t, filepath.Join(root, "ignored.txt"), "ignored\n")
	testgit.Write(t, filepath.Join(root, "untracked.txt"), "untracked\n")
	if err := os.Symlink(filepath.Join(root, "dir"), filepath.Join(root, "link-dir")); err != nil {
		t.Fatal(err)
	}
	ws.status = Status{Entries: []StatusEntry{
		{Path: "tracked.txt", Codes: " M"},
		{Path: "newdir/", Codes: "??"},
		{Path: "untracked.txt", Codes: "??"},
		{Path: "dir/inside.txt", Codes: "??"},
	}}

	got, err := svc.Tree(context.Background(), "p", "build", "")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	byName := map[string]TreeEntry{}
	for _, e := range got {
		byName[e.Name] = e
	}
	if _, ok := byName[".git"]; ok {
		t.Fatal(".git must be omitted")
	}
	if e := byName["dir"]; e.Kind != "dir" || e.Size != 0 || e.Path != "dir" || e.Git != "" {
		t.Fatalf("dir entry = %+v", e)
	}
	if e := byName["newdir"]; e.Kind != "dir" || e.Git != "??" {
		t.Fatalf("newdir entry = %+v", e)
	}
	if e := byName["tracked.txt"]; e.Kind != "file" || e.Size != 4 || e.Git != " M" || e.Ignored {
		t.Fatalf("tracked entry = %+v", e)
	}
	if e := byName["untracked.txt"]; e.Kind != "file" || e.Git != "??" || e.Ignored {
		t.Fatalf("untracked entry = %+v", e)
	}
	if e := byName["ignored.txt"]; !e.Ignored || e.Git != "" {
		t.Fatalf("ignored entry = %+v", e)
	}
	if e := byName["link-dir"]; e.Kind != "symlink" || e.Size <= 0 {
		t.Fatalf("link entry = %+v", e)
	}
	// Directories sort before files, both groups by name.
	var names []string
	for _, e := range got {
		names = append(names, e.Kind+":"+e.Name)
	}
	want := []string{
		"dir:dir", "dir:newdir",
		"file:.gitignore", "file:ignored.txt", "symlink:link-dir", "file:tracked.txt", "file:untracked.txt",
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", names, want)
	}

	sub, err := svc.Tree(context.Background(), "p", "build", "dir/")
	if err != nil {
		t.Fatalf("Tree subdir: %v", err)
	}
	if len(sub) != 1 || sub[0].Path != "dir/inside.txt" || sub[0].Git != "??" {
		t.Fatalf("subdir = %+v", sub)
	}
}

func TestTreeErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("root path error", func(t *testing.T) {
		ws := newWS(t, nil)
		ws.pathErr = ErrUnknownProject
		svc := New(ws, nil)
		if _, err := svc.Tree(ctx, "p", "build", ""); !errors.Is(err, ErrUnknownProject) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("subdir path error", func(t *testing.T) {
		ws := newWS(t, map[string]string{"dir/a": "a"})
		svc := New(serviceWS{&confinedWS{root: ws.root}}, nil)
		// Wrap Path to fail only for the subdir lookup.
		failing := &failPathWS{Workspaces: svc.ws, rel: "dir", err: ErrForbidden}
		svc.ws = failing
		if _, err := svc.Tree(ctx, "p", "build", "dir"); !errors.Is(err, ErrForbidden) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("missing", func(t *testing.T) {
		ws := newWS(t, map[string]string{"a": "a"})
		svc := New(ws, nil)
		if _, err := svc.Tree(ctx, "p", "build", "nope"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("not a directory", func(t *testing.T) {
		ws := newWS(t, map[string]string{"a": "a"})
		svc := New(ws, nil)
		if _, err := svc.Tree(ctx, "p", "build", "a"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("stat error", func(t *testing.T) {
		ws := newWS(t, nil)
		svc := New(ws, nil)
		setStat(t, func(string) (os.FileInfo, error) { return nil, errBoom })
		if _, err := svc.Tree(ctx, "p", "build", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("read dir error", func(t *testing.T) {
		ws := newWS(t, nil)
		svc := New(ws, nil)
		setReadDir(t, func(string) ([]os.DirEntry, error) { return nil, errBoom })
		if _, err := svc.Tree(ctx, "p", "build", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("status error", func(t *testing.T) {
		ws := newWS(t, map[string]string{"a": "a"})
		ws.statusErr = errBoom
		svc := New(ws, nil)
		if _, err := svc.Tree(ctx, "p", "build", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("entry info error", func(t *testing.T) {
		ws := newWS(t, nil)
		svc := New(ws, nil)
		setReadDir(t, func(string) ([]os.DirEntry, error) {
			return []os.DirEntry{badEntry{}}, nil
		})
		if _, err := svc.Tree(ctx, "p", "build", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("check-ignore exit 2", func(t *testing.T) {
		ws := newWS(t, map[string]string{"a": "a"})
		svc := New(ws, nil)
		svc.git = func(context.Context, *slog.Logger, string, ...string) (string, error) {
			return "", exitErr(t, 2)
		}
		if _, err := svc.Tree(ctx, "p", "build", ""); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("check-ignore other error", func(t *testing.T) {
		ws := newWS(t, map[string]string{"a": "a"})
		svc := New(ws, nil)
		svc.git = func(context.Context, *slog.Logger, string, ...string) (string, error) {
			return "", errBoom
		}
		if _, err := svc.Tree(ctx, "p", "build", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("check-ignore exit 0 without path", func(t *testing.T) {
		ws := newWS(t, map[string]string{"a": "a"})
		svc := New(ws, nil)
		svc.git = func(context.Context, *slog.Logger, string, ...string) (string, error) {
			return "other", nil
		}
		got, err := svc.Tree(ctx, "p", "build", "")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Ignored {
			t.Fatalf("got = %+v", got)
		}
	})
}

type failPathWS struct {
	Workspaces
	rel string
	err error
}

func (w *failPathWS) Path(project, board, rel string) (string, error) {
	if rel == w.rel {
		return "", w.err
	}
	return w.Workspaces.Path(project, board, rel)
}

type badEntry struct{}

func (badEntry) Name() string               { return "bad" }
func (badEntry) IsDir() bool                { return false }
func (badEntry) Type() fs.FileMode          { return 0 }
func (badEntry) Info() (os.FileInfo, error) { return nil, errBoom }

func TestReadSinkCrossesLimits(t *testing.T) {
	sink := &readSink{h: sha256.New()}
	big := []byte(strings.Repeat("a", MaxContent+1))
	if n, err := sink.Write(big); err != nil || n != len(big) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if sink.head.Len() != headProbe || sink.content.Len() != MaxContent {
		t.Fatalf("head=%d content=%d", sink.head.Len(), sink.content.Len())
	}
	if n, err := sink.Write([]byte("tail")); err != nil || n != 4 {
		t.Fatalf("Write tail = %d, %v", n, err)
	}
	if sink.head.Len() != headProbe || sink.content.Len() != MaxContent {
		t.Fatalf("after tail head=%d content=%d", sink.head.Len(), sink.content.Len())
	}
}

func TestRead(t *testing.T) {
	ctx := context.Background()
	big := strings.Repeat("a", MaxContent+10)
	ws := newWS(t, map[string]string{
		"text.txt":   "hello",
		"binary.bin": "ab\x00cd",
		"big.txt":    big,
		"exact.txt":  strings.Repeat("b", MaxContent),
		"late-nul":   strings.Repeat("a", headProbe) + "\x00",
		"early-nul":  strings.Repeat("a", headProbe-1) + "\x00",
	})
	svc := New(ws, nil)

	got, err := svc.Read(ctx, "p", "build", "text.txt")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.Path != "text.txt" || got.Content != "hello" || got.Size != 5 ||
		got.Version != sha("hello") || got.Binary || got.Truncated {
		t.Fatalf("got = %+v", got)
	}

	got, err = svc.Read(ctx, "p", "build", "binary.bin")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Binary || got.Content != "" || got.Version != sha("ab\x00cd") {
		t.Fatalf("binary got = %+v", got)
	}

	got, err = svc.Read(ctx, "p", "build", "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || len(got.Content) != MaxContent || got.Size != int64(len(big)) ||
		got.Version != sha(big) || got.Binary {
		t.Fatalf("big got truncated=%v len=%d size=%d", got.Truncated, len(got.Content), got.Size)
	}
	if got.Content[:1] != "a" {
		t.Fatal("unexpected prefix")
	}

	got, err = svc.Read(ctx, "p", "build", "exact.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got.Truncated || len(got.Content) != MaxContent {
		t.Fatalf("exact got truncated=%v len=%d", got.Truncated, len(got.Content))
	}

	got, err = svc.Read(ctx, "p", "build", "late-nul")
	if err != nil {
		t.Fatal(err)
	}
	if got.Binary {
		t.Fatal("NUL past the probe must not count as binary")
	}

	got, err = svc.Read(ctx, "p", "build", "early-nul")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Binary || got.Content != "" {
		t.Fatalf("early nul got = %+v", got)
	}

	if _, err := svc.Read(ctx, "p", "build", "missing.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if err := os.Mkdir(filepath.Join(ws.root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Read(ctx, "p", "build", "dir"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dir err = %v", err)
	}
	if _, err := svc.Read(ctx, "p", "build", "../escape"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("escape err = %v", err)
	}

	t.Run("open error", func(t *testing.T) {
		setOpen(t, func(string) (openedFile, error) { return nil, errBoom })
		if _, err := svc.Read(ctx, "p", "build", "text.txt"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("stat error", func(t *testing.T) {
		setOpen(t, func(name string) (openedFile, error) {
			f, err := os.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			return &stubOpened{file: f, statErr: errBoom}, nil
		})
		if _, err := svc.Read(ctx, "p", "build", "text.txt"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("read error", func(t *testing.T) {
		setOpen(t, func(name string) (openedFile, error) {
			f, err := os.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			return &stubOpened{file: f, readErr: errBoom}, nil
		})
		if _, err := svc.Read(ctx, "p", "build", "text.txt"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestOpen(t *testing.T) {
	ctx := context.Background()
	ws := newWS(t, map[string]string{"text.txt": "hello"})
	if err := os.Mkdir(filepath.Join(ws.root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc := New(ws, nil)

	opened, err := svc.Open(ctx, "p", "build", "text.txt")
	if err != nil {
		t.Fatal(err)
	}
	if opened.Size != 5 {
		t.Fatalf("size = %d", opened.Size)
	}
	b, err := io.ReadAll(opened.File)
	if err != nil || string(b) != "hello" {
		t.Fatalf("read = %q, %v", b, err)
	}
	if err := opened.File.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Open(ctx, "p", "build", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if _, err := svc.Open(ctx, "p", "build", "dir"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dir err = %v", err)
	}
	if _, err := svc.Open(ctx, "p", "build", "../escape"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("escape err = %v", err)
	}
	t.Run("open error", func(t *testing.T) {
		setOpen(t, func(string) (openedFile, error) { return nil, errBoom })
		if _, err := svc.Open(ctx, "p", "build", "text.txt"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("stat error", func(t *testing.T) {
		setOpen(t, func(name string) (openedFile, error) {
			f, err := os.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			return &stubOpened{file: f, statErr: errBoom}, nil
		})
		if _, err := svc.Open(ctx, "p", "build", "text.txt"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestWriteCreateReplaceAndRefusals(t *testing.T) {
	ctx := context.Background()
	ws := newWS(t, map[string]string{
		"existing.txt": "old",
		"sub/dir.txt":  "keep",
	})
	log, buf := captureLog(t)
	svc := New(ws, log)

	// Create with missing parent directories.
	version, err := svc.Write(ctx, "proj", "build", "deep/new.txt", "hello", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if version != sha("hello") {
		t.Fatalf("version = %s", version)
	}
	b, err := os.ReadFile(filepath.Join(ws.root, "deep/new.txt"))
	if err != nil || string(b) != "hello" {
		t.Fatalf("file = %q, %v", b, err)
	}
	info, err := os.Stat(filepath.Join(ws.root, "deep/new.txt"))
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
	writes := recordsWithMsg(t, buf, "session file written")
	if len(writes) != 1 {
		t.Fatalf("writes = %+v", writes)
	}
	if writes[0]["project"] != "proj" || writes[0]["board"] != "build" || writes[0]["path"] != "deep/new.txt" || writes[0]["bytes"] != float64(5) {
		t.Fatalf("write record = %+v", writes[0])
	}
	if strings.Contains(buf.String(), "hello") {
		t.Fatalf("log leaked content: %s", buf.String())
	}

	// Replace with matching base version, preserving mode.
	if err := os.Chmod(filepath.Join(ws.root, "existing.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	version, err = svc.Write(ctx, "proj", "build", "existing.txt", "new", sha("old"))
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if version != sha("new") {
		t.Fatalf("version = %s", version)
	}
	b, _ = os.ReadFile(filepath.Join(ws.root, "existing.txt"))
	if string(b) != "new" {
		t.Fatalf("file = %q", b)
	}
	info, _ = os.Stat(filepath.Join(ws.root, "existing.txt"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}

	// Existing file with empty base version.
	buf.Reset()
	if _, err := svc.Write(ctx, "proj", "build", "existing.txt", "nope", ""); !errors.Is(err, ErrExists) {
		t.Fatalf("exists err = %v", err)
	}
	refused := recordsWithMsg(t, buf, "session file refused")
	if len(refused) != 1 || refused[0]["reason"] != "exists" || refused[0]["project"] != "proj" ||
		refused[0]["board"] != "build" || refused[0]["path"] != "existing.txt" {
		t.Fatalf("refused = %+v", refused)
	}

	// Stale base version.
	buf.Reset()
	_, err = svc.Write(ctx, "proj", "build", "existing.txt", "nope", sha("old"))
	var stale *StaleError
	if !errors.As(err, &stale) || stale.Version != sha("new") {
		t.Fatalf("stale err = %v", err)
	}
	if stale.Error() == "" {
		t.Fatal("stale message empty")
	}
	refused = recordsWithMsg(t, buf, "session file refused")
	if len(refused) != 1 || refused[0]["reason"] != "stale" || refused[0]["board"] != "build" {
		t.Fatalf("refused = %+v", refused)
	}
	b, _ = os.ReadFile(filepath.Join(ws.root, "existing.txt"))
	if string(b) != "new" {
		t.Fatalf("stale write changed file: %q", b)
	}

	// Missing file with a non-empty base version is stale with an empty version.
	buf.Reset()
	_, err = svc.Write(ctx, "proj", "build", "gone.txt", "x", sha("old"))
	stale = nil
	if !errors.As(err, &stale) || stale.Version != "" {
		t.Fatalf("missing stale err = %v", err)
	}

	// Directory target.
	if err := os.Mkdir(filepath.Join(ws.root, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Write(ctx, "proj", "build", "adir", "x", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dir err = %v", err)
	}

	// Final symlink, and a file swapped for a symlink between read and write.
	target := filepath.Join(ws.root, "target.txt")
	testgit.Write(t, target, "target")
	if err := os.Symlink(target, filepath.Join(ws.root, "link")); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if _, err := svc.Write(ctx, "proj", "build", "link", "x", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("symlink err = %v", err)
	}
	refused = recordsWithMsg(t, buf, "session file refused")
	if len(refused) != 1 || refused[0]["reason"] != "forbidden" || refused[0]["board"] != "build" {
		t.Fatalf("refused = %+v", refused)
	}

	testgit.Write(t, filepath.Join(ws.root, "swap.txt"), "before")
	before, err := svc.Read(ctx, "proj", "build", "swap.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(ws.root, "swap.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(ws.root, "swap.txt")); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if _, err := svc.Write(ctx, "proj", "build", "swap.txt", "after", before.Version); !errors.Is(err, ErrForbidden) {
		t.Fatalf("swap err = %v", err)
	}
	refused = recordsWithMsg(t, buf, "session file refused")
	if len(refused) != 1 || refused[0]["reason"] != "forbidden" || refused[0]["board"] != "build" {
		t.Fatalf("swap refused = %+v", refused)
	}
	if b, _ := os.ReadFile(target); string(b) != "target" {
		t.Fatalf("symlink target changed: %q", b)
	}

	// Paths the workspace refuses.
	for _, rel := range []string{".git/config", "../outside", "/abs"} {
		buf.Reset()
		if _, err := svc.Write(ctx, "proj", "build", rel, "x", ""); !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s err = %v", rel, err)
		}
		refused = recordsWithMsg(t, buf, "session file refused")
		if len(refused) != 1 || refused[0]["reason"] != "forbidden" || refused[0]["board"] != "build" {
			t.Fatalf("%s refused = %+v", rel, refused)
		}
	}

	// A non-forbidden workspace error is returned without a refusal record.
	wsErr := &confinedWS{root: ws.root, pathErr: ErrUnknownProject}
	log2, buf2 := captureLog(t)
	svc2 := New(serviceWS{wsErr}, log2)
	if _, err := svc2.Write(ctx, "proj", "build", "x.txt", "x", ""); !errors.Is(err, ErrUnknownProject) {
		t.Fatalf("path err = %v", err)
	}
	if len(recordsWithMsg(t, buf2, "session file refused")) != 0 {
		t.Fatalf("unexpected refusal: %s", buf2.String())
	}
}

func TestWriteErrorPaths(t *testing.T) {
	ctx := context.Background()

	newSvc := func(t *testing.T, files map[string]string) (*Service, *confinedWS, *bytes.Buffer) {
		t.Helper()
		ws := newWS(t, files)
		log, buf := captureLog(t)
		return New(ws, log), ws.confinedWS, buf
	}

	t.Run("lstat error", func(t *testing.T) {
		svc, _, _ := newSvc(t, nil)
		setLstat(t, func(string) (os.FileInfo, error) { return nil, errBoom })
		if _, err := svc.Write(ctx, "p", "build", "x", "", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("hash open error", func(t *testing.T) {
		svc, _, _ := newSvc(t, map[string]string{"a": "a"})
		setOpen(t, func(string) (openedFile, error) { return nil, errBoom })
		if _, err := svc.Write(ctx, "p", "build", "a", "b", sha("a")); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("hash read error", func(t *testing.T) {
		svc, _, _ := newSvc(t, map[string]string{"a": "a"})
		setOpen(t, func(name string) (openedFile, error) {
			f, err := os.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			return &stubOpened{file: f, readErr: errBoom}, nil
		})
		if _, err := svc.Write(ctx, "p", "build", "a", "b", sha("a")); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("mkdir error", func(t *testing.T) {
		svc, _, _ := newSvc(t, nil)
		setMkdirAll(t, func(string, fs.FileMode) error { return errBoom })
		if _, err := svc.Write(ctx, "p", "build", "x", "hi", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("create temp error", func(t *testing.T) {
		svc, _, _ := newSvc(t, nil)
		setCreateTemp(t, func(string, string) (tempFile, error) { return nil, errBoom })
		if _, err := svc.Write(ctx, "p", "build", "x", "hi", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	tempFailure := func(t *testing.T, errField string) error {
		t.Helper()
		svc, ws, _ := newSvc(t, nil)
		setCreateTemp(t, func(dir, _ string) (tempFile, error) {
			f, err := os.CreateTemp(dir, ".session-*")
			if err != nil {
				t.Fatal(err)
			}
			ft := &fakeTemp{f: f}
			switch errField {
			case "write":
				ft.writeErr = errBoom
			case "chmod":
				ft.chmodErr = errBoom
			case "close":
				ft.closeErr = errBoom
			}
			return ft, nil
		})
		_, err := svc.Write(ctx, "p", "build", "x", "hi", "")
		entries, _ := os.ReadDir(ws.root)
		if len(entries) != 0 {
			t.Fatalf("temp left behind: %v", entries)
		}
		return err
	}
	t.Run("write error", func(t *testing.T) {
		if err := tempFailure(t, "write"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("chmod error", func(t *testing.T) {
		if err := tempFailure(t, "chmod"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("close error", func(t *testing.T) {
		if err := tempFailure(t, "close"); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("rename error", func(t *testing.T) {
		svc, ws, _ := newSvc(t, nil)
		setRename(t, func(string, string) error { return errBoom })
		if _, err := svc.Write(ctx, "p", "build", "x", "hi", ""); !errors.Is(err, errBoom) {
			t.Fatalf("err = %v", err)
		}
		entries, _ := os.ReadDir(ws.root)
		if len(entries) != 0 {
			t.Fatalf("temp left behind: %v", entries)
		}
	})
}

func TestStatus(t *testing.T) {
	ctx := context.Background()
	ws := newWS(t, nil)
	svc := New(ws, nil)
	ws.status = Status{Entries: []StatusEntry{{Path: "a", Codes: "??"}}}
	got, err := svc.Status(ctx, "p", "build")
	if err != nil || len(got.Entries) != 1 {
		t.Fatalf("got = %+v, %v", got, err)
	}
	ws.status = Status{}
	got, err = svc.Status(ctx, "p", "build")
	if err != nil || got.Entries == nil || len(got.Entries) != 0 {
		t.Fatalf("empty got = %+v, %v", got, err)
	}
	ws.statusErr = errBoom
	if _, err := svc.Status(ctx, "p", "build"); !errors.Is(err, errBoom) {
		t.Fatalf("err = %v", err)
	}
}

func TestDiffRealGit(t *testing.T) {
	ctx := context.Background()
	svc, _, root := cloneWS(t, map[string]string{
		"tracked.txt": "one\n",
		"dir/a.txt":   "a\n",
	})
	testgit.Write(t, filepath.Join(root, "tracked.txt"), "one\nchanged\n")
	testgit.Write(t, filepath.Join(root, "untracked.txt"), "new\n")
	testgit.Write(t, filepath.Join(root, "empty.txt"), "")

	got, err := svc.Diff(ctx, "p", "build", "")
	if err != nil {
		t.Fatalf("Diff whole: %v", err)
	}
	if !strings.Contains(got.Content, "diff --git a/tracked.txt b/tracked.txt") ||
		!strings.Contains(got.Content, "+changed") || got.Truncated {
		t.Fatalf("whole diff = %q", got.Content)
	}
	if strings.Contains(got.Content, "untracked.txt") {
		t.Fatalf("whole diff included untracked: %q", got.Content)
	}

	got, err = svc.Diff(ctx, "p", "build", "tracked.txt")
	if err != nil {
		t.Fatalf("Diff tracked: %v", err)
	}
	if !strings.Contains(got.Content, "+changed") || strings.Contains(got.Content, "a.txt") {
		t.Fatalf("tracked diff = %q", got.Content)
	}

	got, err = svc.Diff(ctx, "p", "build", "untracked.txt")
	if err != nil {
		t.Fatalf("Diff untracked: %v", err)
	}
	if !strings.Contains(got.Content, "+new") || !strings.Contains(got.Content, "untracked.txt") {
		t.Fatalf("untracked diff = %q", got.Content)
	}

	got, err = svc.Diff(ctx, "p", "build", "./untracked.txt")
	if err != nil {
		t.Fatalf("Diff normalized: %v", err)
	}
	if !strings.Contains(got.Content, "+new") {
		t.Fatalf("normalized diff = %q", got.Content)
	}

	// An untracked empty file still diffs as a new file against /dev/null.
	got, err = svc.Diff(ctx, "p", "build", "empty.txt")
	if err != nil {
		t.Fatalf("Diff empty: %v", err)
	}
	if !strings.Contains(got.Content, "new file mode") || got.Truncated {
		t.Fatalf("empty diff = %+v", got)
	}
}

func TestDiffNoIndexExitZero(t *testing.T) {
	ctx := context.Background()
	ws := newWS(t, map[string]string{"a": "a"})
	svc := New(ws, nil)
	svc.git = func(_ context.Context, _ *slog.Logger, _ string, args ...string) (string, error) {
		if args[0] == "ls-files" {
			return "a", nil
		}
		return "", nil
	}
	got, err := svc.Diff(ctx, "p", "build", "a")
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if got.Content != "" || got.Truncated {
		t.Fatalf("got = %+v", got)
	}
}

func TestDiffErrorsAndCap(t *testing.T) {
	ctx := context.Background()
	ws := newWS(t, map[string]string{"a": "a"})
	svc := New(ws, nil)

	if _, err := svc.Diff(ctx, "p", "build", "../escape"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("resolve err = %v", err)
	}

	ws.pathErr = ErrUnknownProject
	if _, err := svc.Diff(ctx, "p", "build", ""); !errors.Is(err, ErrUnknownProject) {
		t.Fatalf("root path err = %v", err)
	}
	ws.pathErr = nil

	// Whole-tree git failure.
	svc.git = func(context.Context, *slog.Logger, string, ...string) (string, error) {
		return "", errBoom
	}
	if _, err := svc.Diff(ctx, "p", "build", ""); !errors.Is(err, errBoom) {
		t.Fatalf("whole err = %v", err)
	}

	// ls-files failure.
	svc.git = func(_ context.Context, _ *slog.Logger, _ string, args ...string) (string, error) {
		if args[0] == "ls-files" {
			return "", errBoom
		}
		return "", nil
	}
	if _, err := svc.Diff(ctx, "p", "build", "a"); !errors.Is(err, errBoom) {
		t.Fatalf("ls-files err = %v", err)
	}

	// --no-index exit 2 is an error.
	svc.git = func(_ context.Context, _ *slog.Logger, _ string, args ...string) (string, error) {
		if args[0] == "ls-files" {
			return "a", nil
		}
		return "partial", exitErr(t, 2)
	}
	if _, err := svc.Diff(ctx, "p", "build", "a"); err == nil {
		t.Fatal("expected no-index error")
	}

	// --no-index non-exit error.
	svc.git = func(_ context.Context, _ *slog.Logger, _ string, args ...string) (string, error) {
		if args[0] == "ls-files" {
			return "a", nil
		}
		return "", errBoom
	}
	if _, err := svc.Diff(ctx, "p", "build", "a"); !errors.Is(err, errBoom) {
		t.Fatalf("no-index err = %v", err)
	}

	// Tracked path diff failure.
	svc.git = func(_ context.Context, _ *slog.Logger, _ string, args ...string) (string, error) {
		if args[0] == "ls-files" {
			return "", nil
		}
		return "", errBoom
	}
	if _, err := svc.Diff(ctx, "p", "build", "a"); !errors.Is(err, errBoom) {
		t.Fatalf("tracked err = %v", err)
	}

	// Cap at MaxContent.
	big := strings.Repeat("d", MaxContent+1)
	svc.git = func(context.Context, *slog.Logger, string, ...string) (string, error) {
		return big, nil
	}
	got, err := svc.Diff(ctx, "p", "build", "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || len(got.Content) != MaxContent {
		t.Fatalf("truncated=%v len=%d", got.Truncated, len(got.Content))
	}
	if d := capDiff(strings.Repeat("d", MaxContent)); d.Truncated || len(d.Content) != MaxContent {
		t.Fatalf("exact cap = %+v", d.Truncated)
	}
}

// boardWS routes each (project, board) pair to its own confined root and records every call.
type boardWS struct {
	roots   map[string]*confinedWS
	calls   []string
	status  Status
	statusE error
}

func (w *boardWS) root(project, board string) (*confinedWS, error) {
	w.calls = append(w.calls, "workspace:"+project+"/"+board)
	if ws, ok := w.roots[project+"/"+board]; ok {
		return ws, nil
	}
	return nil, ErrUnknownProject
}

func (w *boardWS) Resolve(project, board, rel string) (string, error) {
	w.calls = append(w.calls, "Resolve:"+project+"/"+board+":"+rel)
	ws, err := w.root(project, board)
	if err != nil {
		return "", err
	}
	return ws.resolve(project, board, rel)
}

func (w *boardWS) Path(project, board, rel string) (string, error) {
	w.calls = append(w.calls, "Path:"+project+"/"+board+":"+rel)
	ws, err := w.root(project, board)
	if err != nil {
		return "", err
	}
	return ws.path(project, board, rel)
}

func (w *boardWS) Status(_ context.Context, project, board string) (Status, error) {
	w.calls = append(w.calls, "Status:"+project+"/"+board)
	if _, err := w.root(project, board); err != nil {
		return Status{}, err
	}
	if w.statusE != nil {
		return Status{}, w.statusE
	}
	return w.status, nil
}

func TestBoardScopedFileOperationsUseMatchingWorkspace(t *testing.T) {
	ctx := context.Background()
	alpha := newClone(t, map[string]string{"same.txt": "alpha\n", "only-alpha.txt": "a\n"})
	beta := newClone(t, map[string]string{"same.txt": "beta\n", "only-beta.txt": "b\n"})
	log, buf := captureLog(t)
	ws := &boardWS{
		roots: map[string]*confinedWS{
			"acme/tools/alpha": {root: alpha},
			"acme/tools/beta":  {root: beta},
		},
		status: Status{Entries: []StatusEntry{{Path: "same.txt", Codes: ".M"}}},
	}
	svc := New(ws, log)

	if body, err := svc.Read(ctx, "acme/tools", "alpha", "same.txt"); err != nil || body.Content != "alpha\n" {
		t.Fatalf("Read alpha = %+v, %v", body, err)
	}
	if body, err := svc.Read(ctx, "acme/tools", "beta", "same.txt"); err != nil || body.Content != "beta\n" {
		t.Fatalf("Read beta = %+v, %v", body, err)
	}
	if _, err := svc.Read(ctx, "acme/tools", "alpha", "only-beta.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("alpha crossed into beta: %v", err)
	}
	opened, err := svc.Open(ctx, "acme/tools", "beta", "only-beta.txt")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(opened.File); err != nil || string(b) != "b\n" {
		t.Fatalf("Open beta = %q, %v", b, err)
	}
	if err := opened.File.Close(); err != nil {
		t.Fatal(err)
	}
	tree, err := svc.Tree(ctx, "acme/tools", "alpha", "")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, e := range tree {
		names[e.Name] = true
	}
	if !names["only-alpha.txt"] || names["only-beta.txt"] {
		t.Fatalf("Tree alpha = %+v", tree)
	}
	st, err := svc.Status(ctx, "acme/tools", "beta")
	if err != nil || len(st.Entries) != 1 {
		t.Fatalf("Status beta = %+v, %v", st, err)
	}
	testgit.Write(t, filepath.Join(alpha, "same.txt"), "alpha changed\n")
	diffA, err := svc.Diff(ctx, "acme/tools", "alpha", "same.txt")
	if err != nil || !strings.Contains(diffA.Content, "alpha changed") {
		t.Fatalf("Diff alpha = %+v, %v", diffA, err)
	}
	diffB, err := svc.Diff(ctx, "acme/tools", "beta", "same.txt")
	if err != nil || diffB.Content != "" {
		t.Fatalf("Diff beta = %+v, %v", diffB, err)
	}
	buf.Reset()
	if _, err := svc.Write(ctx, "acme/tools", "alpha", "beta-write.txt", "written", ""); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(alpha, "beta-write.txt")); err != nil || string(body) != "written" {
		t.Fatalf("Write alpha = %q, %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(beta, "beta-write.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Write alpha crossed into beta: %v", err)
	}
	writes := recordsWithMsg(t, buf, "session file written")
	if len(writes) != 1 || writes[0]["project"] != "acme/tools" || writes[0]["board"] != "alpha" ||
		writes[0]["path"] != "beta-write.txt" {
		t.Fatalf("write log = %+v", writes)
	}
	buf.Reset()
	if _, err := svc.Write(ctx, "acme/tools", "beta", "same.txt", "nope", ""); !errors.Is(err, ErrExists) {
		t.Fatalf("refusal = %v", err)
	}
	refused := recordsWithMsg(t, buf, "session file refused")
	if len(refused) != 1 || refused[0]["project"] != "acme/tools" || refused[0]["board"] != "beta" ||
		refused[0]["path"] != "same.txt" {
		t.Fatalf("refusal log = %+v", refused)
	}
	seenAlpha, seenBeta := false, false
	for _, call := range ws.calls {
		if strings.Contains(call, "acme/tools/alpha") {
			seenAlpha = true
		}
		if strings.Contains(call, "acme/tools/beta") {
			seenBeta = true
		}
	}
	if !seenAlpha || !seenBeta {
		t.Fatalf("workspace calls = %v", ws.calls)
	}
	if _, err := svc.Status(ctx, "acme/tools", "missing"); !errors.Is(err, ErrUnknownProject) {
		t.Fatalf("unknown board status = %v", err)
	}
}

func TestTraversalAndSymlinkConfinement(t *testing.T) {
	ctx := context.Background()
	ws := newWS(t, map[string]string{"dir/file.txt": "ok"})
	outside := t.TempDir()
	testgit.Write(t, filepath.Join(outside, "secret.txt"), "secret")
	if err := os.Symlink(outside, filepath.Join(ws.root, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop", filepath.Join(ws.root, "loop")); err != nil {
		t.Fatal(err)
	}
	svc := New(ws, nil)

	for _, rel := range []string{"../secret.txt", "/etc/passwd", ".git/config", "dir/.git/config", "out/secret.txt", "loop", "loop/file"} {
		if _, err := svc.Read(ctx, "p", "build", rel); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Read(%q) err = %v", rel, err)
		}
		if _, err := svc.Open(ctx, "p", "build", rel); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Open(%q) err = %v", rel, err)
		}
		if _, err := svc.Diff(ctx, "p", "build", rel); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Diff(%q) err = %v", rel, err)
		}
		if _, err := svc.Write(ctx, "p", "build", rel, "x", ""); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Write(%q) err = %v", rel, err)
		}
		if _, err := svc.Tree(ctx, "p", "build", rel); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Tree(%q) err = %v", rel, err)
		}
	}
	// A symlinked directory inside the clone is still allowed.
	if err := os.Symlink(filepath.Join(ws.root, "dir"), filepath.Join(ws.root, "in")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Read(ctx, "p", "build", "in/file.txt"); err != nil {
		t.Fatalf("inside symlink: %v", err)
	}
}

func TestRunGitError(t *testing.T) {
	out, err := runGit(context.Background(), slog.New(slog.DiscardHandler), t.TempDir(), "not-a-real-subcommand")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "git not-a-real-subcommand") {
		t.Fatalf("err = %v", err)
	}
	_ = out
}
