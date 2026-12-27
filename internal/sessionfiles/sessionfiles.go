// Package sessionfiles owns the file-shaped operations on a project's session workspace:
// listing a directory, reading and atomically writing files, forwarding git status and
// producing a unified diff. It declares the narrow slice of the session workspace it needs,
// so it never imports the concrete session workspace types and never shells out from a
// handler or the CLI.
package sessionfiles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
)

// MaxContent is the most file content or diff bytes served in a JSON response.
const MaxContent = 1 << 20

// headProbe is how many leading bytes are inspected for a NUL to classify a file as binary.
const headProbe = 8 << 10

// Sentinel errors the handler and CLI map to wire errors.
var (
	ErrUnknownProject = errors.New("project is not served")
	ErrUnknownBoard   = errors.New("board is not served")
	ErrForbidden      = errors.New("path is not allowed")
	ErrNotFound       = errors.New("path not found")
	ErrExists         = errors.New("file exists")
)

// StaleError reports that a write's base version does not match the file's current version.
// Version is the current lowercase hex SHA-256 (empty when the file does not exist).
type StaleError struct {
	Version string
}

func (e *StaleError) Error() string { return "file has changed since it was read" }

// StatusEntry is one dirty path of the session clone.
type StatusEntry struct {
	Path        string
	Codes       string // `??` untracked, else `<index><worktree>`
	RenamedFrom string
}

// Status is the dirty set the workspace reports.
type Status struct {
	Entries []StatusEntry
}

// TreeEntry is one directory entry of the session workspace.
type TreeEntry struct {
	Name    string
	Path    string
	Kind    string // `file`, `dir` or `symlink`
	Size    int64
	Git     string
	Ignored bool
}

// File is a text read of one file of the session workspace.
type File struct {
	Path      string
	Size      int64
	Version   string
	Binary    bool
	Truncated bool
	Content   string
}

// Diff is a capped unified diff of the working tree against HEAD.
type Diff struct {
	Content   string
	Truncated bool
}

// Opened is an open file the raw handler streams. The caller closes File.
type Opened struct {
	File io.ReadSeekCloser
	Size int64
}

// Workspaces is the part of the session workspace sessionfiles needs. A thin adapter in
// cmd/server maps the landed sessionws onto it.
type Workspaces interface {
	// Resolve returns the confined path of rel in the (project, board) workspace with symlinks
	// evaluated; escapes are ErrForbidden and dangling or looping symlinks are refused.
	Resolve(project, board, rel string) (string, error)
	// Path returns the confined path where a write to rel would land in the (project, board)
	// workspace, without evaluating the final component so a symlink there stays visible to
	// Lstat.
	Path(project, board, rel string) (string, error)
	// Status reports the (project, board) workspace's dirty set.
	Status(ctx context.Context, project, board string) (Status, error)
}

// Test seams — overridden in tests only.
var (
	statPath   = os.Stat
	lstatPath  = os.Lstat
	readDir    = os.ReadDir
	mkdirAll   = os.MkdirAll
	renamePath = os.Rename
)

type tempFile interface {
	io.WriteCloser
	Chmod(mode fs.FileMode) error
	Name() string
}

type openedFile interface {
	io.ReadSeekCloser
	Stat() (os.FileInfo, error)
}

var (
	openFile   = func(name string) (openedFile, error) { return os.Open(name) }
	createTemp = func(dir, pattern string) (tempFile, error) { return os.CreateTemp(dir, pattern) }
)

// gitRunner runs one read-only git command in root. Errors wrap the underlying
// *exec.ExitError with %w so the caller can inspect its exit code.
type gitRunner func(ctx context.Context, log *slog.Logger, root string, args ...string) (string, error)

var runGit gitRunner = execGit

func execGit(ctx context.Context, log *slog.Logger, root string, args ...string) (string, error) {
	log.DebugContext(ctx, "git", "dir", root, "args", strings.Join(args, " "))
	full := append([]string{"-C", root}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return strings.TrimRight(string(out), "\r\n"),
			fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// Service is the deep module behind the session file API and CLI.
type Service struct {
	ws  Workspaces
	log *slog.Logger
	git gitRunner
}

// New builds a Service over ws. A nil log discards records.
func New(ws Workspaces, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{ws: ws, log: log, git: runGit}
}

// Tree lists one directory level of the board's session workspace. The empty path is the
// clone root. `.git` is never listed; directories sort before everything else, then by name.
func (s *Service) Tree(ctx context.Context, project, board, path string) ([]TreeEntry, error) {
	root, err := s.ws.Path(project, board, "")
	if err != nil {
		return nil, err
	}
	dir := root
	if path != "" {
		dir, err = s.ws.Path(project, board, path)
		if err != nil {
			return nil, err
		}
	}
	info, err := statPath(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrNotFound
	}
	entries, err := readDir(dir)
	if err != nil {
		return nil, err
	}
	status, err := s.Status(ctx, project, board)
	if err != nil {
		return nil, err
	}
	codes := map[string]string{}
	for _, e := range status.Entries {
		codes[e.Path] = e.Codes
		if trimmed := strings.TrimSuffix(e.Path, "/"); trimmed != e.Path {
			codes[trimmed] = e.Codes
		}
	}
	out := make([]TreeEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" {
			continue
		}
		entryInfo, err := entry.Info()
		if err != nil {
			return nil, err
		}
		kind := "file"
		switch {
		case entryInfo.Mode()&os.ModeSymlink != 0:
			kind = "symlink"
		case entryInfo.IsDir():
			kind = "dir"
		}
		size := entryInfo.Size()
		if entryInfo.IsDir() {
			size = 0
		}
		rel := pathpkg.Join(path, name)
		ignored, err := s.ignored(ctx, root, rel)
		if err != nil {
			return nil, err
		}
		out = append(out, TreeEntry{
			Name: name, Path: rel, Kind: kind, Size: size,
			Git: codes[rel], Ignored: ignored,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		di, dj := out[i].Kind == "dir", out[j].Kind == "dir"
		if di != dj {
			return di
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// ignored reports whether git ignores rel (the clone-relative path). Exit 0 means ignored
// only when git printed the path; exit 1 means not ignored; anything else is an error.
func (s *Service) ignored(ctx context.Context, root, rel string) (bool, error) {
	out, err := s.git(ctx, s.log, root, "check-ignore", "--", rel)
	if err == nil {
		return out == rel, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// Read streams one file once: hashing every byte for Version, keeping the first 8 KiB to
// detect a NUL (Binary) and at most MaxContent bytes of text. A directory or missing file is
// ErrNotFound.
func (s *Service) Read(ctx context.Context, project, board, path string) (File, error) {
	abs, err := s.ws.Resolve(project, board, path)
	if err != nil {
		return File{}, err
	}
	f, err := openFile(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return File{}, ErrNotFound
		}
		return File{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return File{}, err
	}
	if info.IsDir() {
		return File{}, ErrNotFound
	}
	sink := &readSink{h: sha256.New()}
	if _, err := io.Copy(sink, f); err != nil {
		return File{}, err
	}
	binary := bytes.IndexByte(sink.head.Bytes(), 0) >= 0
	content := sink.content.String()
	if binary {
		content = ""
	}
	return File{
		Path:      path,
		Size:      info.Size(),
		Version:   hex.EncodeToString(sink.h.Sum(nil)),
		Binary:    binary,
		Truncated: info.Size() > MaxContent,
		Content:   content,
	}, nil
}

// readSink hashes every byte written and keeps the bounded probe and content prefixes.
type readSink struct {
	h       hash.Hash
	head    bytes.Buffer
	content bytes.Buffer
}

func (w *readSink) Write(p []byte) (int, error) {
	_, _ = w.h.Write(p)
	if n := headProbe - w.head.Len(); n > 0 {
		b := p
		if len(b) > n {
			b = b[:n]
		}
		w.head.Write(b)
	}
	if n := MaxContent - w.content.Len(); n > 0 {
		b := p
		if len(b) > n {
			b = b[:n]
		}
		w.content.Write(b)
	}
	return len(p), nil
}

// Open opens one file for raw streaming. A directory or missing file is ErrNotFound.
func (s *Service) Open(ctx context.Context, project, board, path string) (Opened, error) {
	abs, err := s.ws.Resolve(project, board, path)
	if err != nil {
		return Opened{}, err
	}
	f, err := openFile(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Opened{}, ErrNotFound
		}
		return Opened{}, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return Opened{}, err
	}
	if info.IsDir() {
		_ = f.Close()
		return Opened{}, ErrNotFound
	}
	return Opened{File: f, Size: info.Size()}, nil
}

// Write writes content to path atomically (a temp file in the same directory renamed into
// place, keeping the existing mode) and returns the new SHA-256 version. It never evaluates
// the final path component, so writing through a symlink is refused.
func (s *Service) Write(ctx context.Context, project, board, path, content, baseVersion string) (string, error) {
	abs, err := s.ws.Path(project, board, path)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			s.refuse(ctx, project, board, path, "forbidden")
		}
		return "", err
	}
	info, err := lstatPath(abs)
	exists := err == nil
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
	default:
		return "", err
	}
	mode := fs.FileMode(0o644)
	current := ""
	if exists {
		if info.Mode()&os.ModeSymlink != 0 {
			s.refuse(ctx, project, board, path, "forbidden")
			return "", ErrForbidden
		}
		if info.IsDir() {
			return "", ErrNotFound
		}
		mode = info.Mode().Perm()
		current, err = hashFile(abs)
		if err != nil {
			return "", err
		}
	}
	if baseVersion == "" && exists {
		s.refuse(ctx, project, board, path, "exists")
		return "", ErrExists
	}
	if baseVersion != "" && baseVersion != current {
		s.refuse(ctx, project, board, path, "stale")
		return "", &StaleError{Version: current}
	}
	dir := filepath.Dir(abs)
	if err := mkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := createTemp(dir, ".session-*")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	if _, err := tmp.Write([]byte(content)); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	if err := renamePath(name, abs); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	version := sha256Hex([]byte(content))
	s.log.InfoContext(ctx, "session file written", "project", project, "board", board, "path", path, "bytes", len(content))
	return version, nil
}

// hashFile returns the lowercase hex SHA-256 of the file at abs.
func hashFile(abs string) (string, error) {
	f, err := openFile(abs)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *Service) refuse(ctx context.Context, project, board, path, reason string) {
	s.log.WarnContext(ctx, "session file refused", "project", project, "board", board, "path", path, "reason", reason)
}

// Status forwards the workspace's dirty set, always with a non-nil entries slice.
func (s *Service) Status(ctx context.Context, project, board string) (Status, error) {
	st, err := s.ws.Status(ctx, project, board)
	if err != nil {
		return Status{}, err
	}
	if st.Entries == nil {
		st.Entries = []StatusEntry{}
	}
	return st, nil
}

// Diff returns a unified diff of the working tree against HEAD: the whole tree when path is
// empty, else one path. An untracked file diffs against empty. Output is capped at MaxContent.
func (s *Service) Diff(ctx context.Context, project, board, path string) (Diff, error) {
	root, err := s.ws.Path(project, board, "")
	if err != nil {
		return Diff{}, err
	}
	if path == "" {
		out, err := s.git(ctx, s.log, root, "diff", "HEAD")
		if err != nil {
			return Diff{}, err
		}
		return capDiff(out), nil
	}
	abs, err := s.ws.Resolve(project, board, path)
	if err != nil {
		return Diff{}, err
	}
	rel := filepath.ToSlash(filepath.Clean(path))
	others, err := s.git(ctx, s.log, root, "ls-files", "--others", "--exclude-standard", "--", rel)
	if err != nil {
		return Diff{}, err
	}
	if others == rel {
		out, err := s.git(ctx, s.log, root, "diff", "--no-index", "--", os.DevNull, abs)
		if err == nil {
			return Diff{Content: "", Truncated: false}, nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return capDiff(out), nil
		}
		return Diff{}, err
	}
	out, err := s.git(ctx, s.log, root, "diff", "HEAD", "--", rel)
	if err != nil {
		return Diff{}, err
	}
	return capDiff(out), nil
}

func capDiff(out string) Diff {
	if len(out) > MaxContent {
		return Diff{Content: out[:MaxContent], Truncated: true}
	}
	return Diff{Content: out, Truncated: false}
}
