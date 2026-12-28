package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/session"
	"github.com/graeme-lockley/ai-harness/internal/sessionfiles"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

var errAdapterBoom = errors.New("adapter boom")

type stubProjectSource struct {
	projects []project.Project
	err      error
}

func (s stubProjectSource) List(context.Context) ([]project.Project, error) {
	return s.projects, s.err
}

type stubWSProjects struct {
	name   string
	spec   sessionws.Spec
	boards []string
	ok     bool
	err    error
}

func (p stubWSProjects) Served(_ context.Context, name string) (sessionws.Spec, bool, error) {
	if p.name != "" && name != p.name {
		return sessionws.Spec{}, false, nil
	}
	return p.spec, p.ok, p.err
}

func (p stubWSProjects) Boards(_ context.Context, name string) ([]string, bool, error) {
	if p.err != nil {
		return nil, false, p.err
	}
	if p.name != "" && name != p.name {
		return nil, false, nil
	}
	return p.boards, p.ok, nil
}

type stubWSGit struct {
	status    sessionws.Status
	statusErr error
	dirs      *[]string
}

func (g stubWSGit) Clone(context.Context, string, string) (string, error) {
	return "", errAdapterBoom
}

func (g stubWSGit) Status(_ context.Context, dir string) (sessionws.Status, error) {
	if g.dirs != nil {
		*g.dirs = append(*g.dirs, dir)
	}
	return g.status, g.statusErr
}

func (g stubWSGit) Reset(context.Context, string, string) (string, error) {
	return "", errAdapterBoom
}

func TestSessionProjectsAdapter(t *testing.T) {
	ctx := context.Background()
	reg := stubProjectSource{projects: []project.Project{
		{Name: "acme/tools", URL: "https://github.com/acme/tools", Boards: []string{"build", "ideation"}},
		{Name: "bad/url", URL: "not a repo"},
	}}

	p := newSessionProjects(reg, nil)
	spec, ok, err := p.Served(ctx, "acme/tools")
	if err != nil || !ok || spec.Name != "acme/tools" || spec.Remote != "https://github.com/acme/tools" {
		t.Fatalf("canonical = %+v, %v, %v", spec, ok, err)
	}
	if _, ok, err := p.Served(ctx, "missing/one"); err != nil || ok {
		t.Fatalf("missing = ok %v err %v", ok, err)
	}
	if _, _, err := p.Served(ctx, "bad/url"); err == nil {
		t.Fatal("expected bad URL to fail")
	}

	p = newSessionProjects(reg, func(r githubrepo.Repo) string { return "/remotes/" + r.Name() })
	spec, ok, err = p.Served(ctx, "acme/tools")
	if err != nil || !ok || spec.Remote != "/remotes/acme/tools" {
		t.Fatalf("custom remote = %+v, %v, %v", spec, ok, err)
	}

	boards, ok, err := p.Boards(ctx, "acme/tools")
	if err != nil || !ok || len(boards) != 2 || boards[0] != "build" || boards[1] != "ideation" {
		t.Fatalf("boards = %v, %v, %v", boards, ok, err)
	}
	if _, ok, err := p.Boards(ctx, "missing/one"); err != nil || ok {
		t.Fatalf("missing boards = ok %v err %v", ok, err)
	}

	p = newSessionProjects(stubProjectSource{err: errAdapterBoom}, nil)
	if _, _, err := p.Served(ctx, "acme/tools"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("list err = %v", err)
	}
	if _, _, err := p.Boards(ctx, "acme/tools"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("boards list err = %v", err)
	}
}

func TestSessionWorkspacesAdapter(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	workspacesDir := filepath.Join(base, "workspaces")
	sessionDir := filepath.Join(workspacesDir, "acme", "tools", "session")
	testgit.Write(t, filepath.Join(sessionDir, ".git", "HEAD"), "ref: refs/heads/main\n")
	testgit.Write(t, filepath.Join(sessionDir, "a.txt"), "a\n")
	testgit.Write(t, filepath.Join(sessionDir, "dir", "b.txt"), "b\n")
	outside := filepath.Join(base, "outside")
	testgit.Write(t, filepath.Join(outside, "secret.txt"), "secret\n")
	if err := os.Symlink(outside, filepath.Join(sessionDir, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(sessionDir, "inside")); err != nil {
		t.Fatal(err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(sessionDir)
	if err != nil {
		t.Fatal(err)
	}
	served := stubWSProjects{name: "acme/tools", spec: sessionws.Spec{Name: "acme/tools"}, ok: true}
	ws := newSessionWorkspaces(sessionws.New(stubWSGit{}, served, workspacesDir, nil), served)

	got, err := ws.Resolve("acme/tools", "", "a.txt")
	if err != nil || got != filepath.Join(resolvedRoot, "a.txt") {
		t.Fatalf("Resolve = %q, %v", got, err)
	}
	if _, err := ws.Resolve("acme/tools", "", "out/secret.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Resolve escape err = %v", err)
	}
	if _, err := ws.Resolve("acme/tools", "", "../x"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Resolve traversal err = %v", err)
	}

	got, err = ws.Path("acme/tools", "", "")
	if err != nil || got != resolvedRoot {
		t.Fatalf("Path root = %q, %v", got, err)
	}
	got, err = ws.Path("acme/tools", "", "inside")
	if err != nil || got != filepath.Join(resolvedRoot, "inside") {
		t.Fatalf("Path final symlink = %q, %v", got, err)
	}
	got, err = ws.Path("acme/tools", "", "dir/new.txt")
	if err != nil || got != filepath.Join(resolvedRoot, "dir", "new.txt") {
		t.Fatalf("Path new = %q, %v", got, err)
	}
	if _, err := ws.Path("acme/tools", "", "out/secret.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Path escape err = %v", err)
	}

	if _, err := ws.Resolve("missing/one", "", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Resolve unknown err = %v", err)
	}
	if _, err := ws.Path("missing/one", "", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Path unknown err = %v", err)
	}

	var legacyDirs []string
	ws = newSessionWorkspaces(sessionws.New(stubWSGit{status: sessionws.Status{Files: []sessionws.File{
		{Path: "a.txt", XY: ".M"},
		{Path: "new.txt", XY: "??"},
		{Path: "renamed.txt", XY: "R.", RenamedFrom: "old.txt"},
	}}, dirs: &legacyDirs}, served, workspacesDir, nil), served)
	st, err := ws.Status(ctx, "acme/tools", "")
	if err != nil {
		t.Fatalf("Status = %v", err)
	}
	want := []sessionfiles.StatusEntry{
		{Path: "a.txt", Codes: ".M"},
		{Path: "new.txt", Codes: "??"},
		{Path: "renamed.txt", Codes: "R.", RenamedFrom: "old.txt"},
	}
	if len(st.Entries) != len(want) {
		t.Fatalf("entries = %+v", st.Entries)
	}
	for i := range want {
		if st.Entries[i] != want[i] {
			t.Fatalf("entries[%d] = %+v, want %+v", i, st.Entries[i], want[i])
		}
	}
	if len(legacyDirs) != 1 || legacyDirs[0] != sessionDir {
		t.Fatalf("legacy status dirs = %v, want %s", legacyDirs, sessionDir)
	}

	ws = newSessionWorkspaces(sessionws.New(stubWSGit{statusErr: errAdapterBoom}, served, workspacesDir, nil), served)
	if _, err := ws.Status(ctx, "acme/tools", ""); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("Status git err = %v", err)
	}
	if _, err := ws.Status(ctx, "missing/one", ""); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Status unknown err = %v", err)
	}
	ws = newSessionWorkspaces(sessionws.New(stubWSGit{}, served, workspacesDir, nil), served)
	if _, err := ws.Resolve("missing/one", "", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Resolve unknown err = %v", err)
	}
	ws = newSessionWorkspaces(sessionws.New(stubWSGit{},
		stubWSProjects{err: errAdapterBoom}, workspacesDir, nil), served)
	if _, err := ws.Status(ctx, "acme/tools", ""); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("Status ensure err = %v", err)
	}
}

func TestSessionWorkspacesAdapterBoard(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	workspacesDir := filepath.Join(base, "workspaces")
	legacy := filepath.Join(workspacesDir, "acme", "tools", "session")
	buildDir := filepath.Join(legacy, "build")
	ideationDir := filepath.Join(legacy, "ideation")
	testgit.Write(t, filepath.Join(legacy, "sentinel.txt"), "legacy\n")
	testgit.Write(t, filepath.Join(buildDir, ".git", "HEAD"), "ref: refs/heads/main\n")
	testgit.Write(t, filepath.Join(buildDir, "a.txt"), "build\n")
	testgit.Write(t, filepath.Join(ideationDir, ".git", "HEAD"), "ref: refs/heads/main\n")
	testgit.Write(t, filepath.Join(ideationDir, "b.txt"), "idea\n")
	outside := filepath.Join(base, "outside")
	testgit.Write(t, filepath.Join(outside, "secret.txt"), "secret\n")
	if err := os.Symlink(outside, filepath.Join(buildDir, "out")); err != nil {
		t.Fatal(err)
	}
	resolvedBuild := resolvedPath(t, buildDir)
	resolvedIdeation := resolvedPath(t, ideationDir)
	served := stubWSProjects{name: "acme/tools", spec: sessionws.Spec{Name: "acme/tools"}, boards: []string{"build", "ideation", "clonefail"}, ok: true}
	var dirs []string
	gitStub := stubWSGit{status: sessionws.Status{Files: []sessionws.File{{Path: "a.txt", XY: ".M"}}}, dirs: &dirs}
	ws := newSessionWorkspaces(sessionws.New(gitStub, served, workspacesDir, nil), served)

	got, err := ws.Resolve("acme/tools", "build", "a.txt")
	if err != nil || got != filepath.Join(resolvedBuild, "a.txt") {
		t.Fatalf("Resolve build = %q, %v", got, err)
	}
	got, err = ws.Resolve("acme/tools", "ideation", "b.txt")
	if err != nil || got != filepath.Join(resolvedIdeation, "b.txt") {
		t.Fatalf("Resolve ideation = %q, %v", got, err)
	}
	if _, err := ws.Resolve("acme/tools", "build", "out/secret.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Resolve board escape err = %v", err)
	}
	got, err = ws.Path("acme/tools", "build", "")
	if err != nil || got != resolvedBuild {
		t.Fatalf("Path build root = %q, %v", got, err)
	}
	got, err = ws.Path("acme/tools", "build", "new.txt")
	if err != nil || got != filepath.Join(resolvedBuild, "new.txt") {
		t.Fatalf("Path build new = %q, %v", got, err)
	}
	if _, err := ws.Path("acme/tools", "build", "out/secret.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Path board escape err = %v", err)
	}
	st, err := ws.Status(ctx, "acme/tools", "build")
	if err != nil || len(st.Entries) != 1 || st.Entries[0].Path != "a.txt" {
		t.Fatalf("Status build = %+v, %v", st, err)
	}
	if len(dirs) != 1 || dirs[0] != buildDir {
		t.Fatalf("status dirs = %v, want %s", dirs, buildDir)
	}
	if _, err := ws.Resolve("acme/tools", "../escape", "a.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("invalid Resolve board err = %v", err)
	}
	if _, err := ws.Path("acme/tools", "a/b", "a.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("invalid Path board err = %v", err)
	}
	if _, err := ws.Status(ctx, "acme/tools", ".."); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("invalid Status board err = %v", err)
	}
	if _, err := ws.Resolve("missing/one", "build", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("unserved board project err = %v", err)
	}
	if _, err := ws.Resolve("acme/tools", "missing", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownBoard) {
		t.Fatalf("unknown board err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown board touched workspace: %v", err)
	}
	if _, err := ws.Resolve("acme/tools", "clonefail", "a.txt"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("board clone err = %v", err)
	}
	ws = newSessionWorkspaces(sessionws.New(stubWSGit{statusErr: errAdapterBoom}, served, workspacesDir, nil), served)
	if _, err := ws.Status(ctx, "acme/tools", "build"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("board status err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "sentinel.txt")); err != nil {
		t.Fatalf("board adapter touched legacy state: %v", err)
	}
	ws = newSessionWorkspaces(sessionws.New(stubWSGit{},
		stubWSProjects{err: errAdapterBoom}, workspacesDir, nil),
		stubWSProjects{err: errAdapterBoom})
	if _, err := ws.Status(ctx, "acme/tools", "build"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("board membership err = %v", err)
	}
}

func resolvedPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestSessionAgentAndFilesShareBoardClone(t *testing.T) {
	ctx := context.Background()
	bare := testgit.Bare(t, "main", testgit.HarnessFiles)
	wsDir := filepath.Join(t.TempDir(), "workspaces")
	projects := stubWSProjects{
		name:   "acme/tools",
		spec:   sessionws.Spec{Name: "acme/tools", Remote: bare},
		boards: []string{"build", "ideation"},
		ok:     true,
	}
	manager := sessionws.New(sessionws.Exec{}, projects, wsDir, nil)
	ws, err := session.ManagerWorkspaces(manager).Ensure(ctx, "acme/tools", "build")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(wsDir, "acme", "tools", "session", "build")
	if ws.Dir() != want {
		t.Fatalf("session agent dir = %q, want %q", ws.Dir(), want)
	}
	resolvedWant := resolvedPath(t, want)
	got, err := newSessionWorkspaces(manager, projects).Path("acme/tools", "build", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != resolvedWant {
		t.Errorf("Files tab path = %q, want %q", got, resolvedWant)
	}
	if _, err := os.Stat(filepath.Join(want, ".git")); err != nil {
		t.Errorf("board clone missing .git: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wsDir, "acme", "tools", "session", ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("legacy project clone was used: %v", err)
	}
}

func TestRun_SessionFilesHealsEmptyBoardDir(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "workspaces", "acme", "tools", "session", "build")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	remotes := map[string]string{
		"acme/tools": testgit.Bare(t, "main", testgit.HarnessFiles),
	}
	d, addrs := testDeps(remotes)
	r := start(t, []string{"-home", home, "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)
	resp, err := http.Get("http://" + r.addr + "/session/tree?project=acme/tools&board=build")
	if err != nil {
		t.Fatal(err)
	}
	var tree api.SessionTree
	if err := json.NewDecoder(resp.Body).Decode(&tree); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /session/tree = %d %+v", resp.StatusCode, tree)
	}
	found := false
	for _, entry := range tree.Entries {
		if entry.Name == ".ai-harness" && entry.Kind == api.SessionTreeEntryKindDir {
			found = true
		}
	}
	if !found {
		t.Fatalf("healed tree = %+v, want .ai-harness directory", tree.Entries)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Errorf("empty board dir was not re-cloned: %v", err)
	}
}

func TestRun_SessionFilesWired(t *testing.T) {
	home := t.TempDir()
	remotes := map[string]string{
		"acme/tools": testgit.Bare(t, "main", testgit.HarnessFiles),
	}
	d, addrs := testDeps(remotes)
	r := start(t, []string{"-home", home, "-repos", "https://github.com/acme/tools"}, d, addrs)
	base := "http://" + r.addr

	resp, err := http.Get(base + "/session/tree?project=acme/tools&board=build")
	if err != nil {
		t.Fatal(err)
	}
	var tree api.SessionTree
	if err := json.NewDecoder(resp.Body).Decode(&tree); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || tree.Entries == nil {
		t.Fatalf("GET /session/tree = %d %+v", resp.StatusCode, tree)
	}

	sessionDir := filepath.Join(home, "workspaces", "acme", "tools", "session", "build")
	testgit.Write(t, filepath.Join(sessionDir, "new.txt"), "new\n")
	resp, err = http.Get(base + "/session/status?project=acme/tools&board=build")
	if err != nil {
		t.Fatal(err)
	}
	var status api.SessionStatus
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(status.Entries) != 1 ||
		status.Entries[0].Path != "new.txt" || status.Entries[0].Codes != "??" {
		t.Fatalf("GET /session/status = %d %+v", resp.StatusCode, status)
	}

	resp, err = http.Get(base + "/session/status?project=acme/nope&board=build")
	if err != nil {
		t.Fatal(err)
	}
	var unknown api.Error
	if err := json.NewDecoder(resp.Body).Decode(&unknown); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || unknown.Error.Code != "unknown_project" {
		t.Fatalf("unknown project = %d %+v", resp.StatusCode, unknown)
	}

	resp, err = http.Get(base + "/session/status?project=acme/tools&board=missing")
	if err != nil {
		t.Fatal(err)
	}
	var unknownBoard api.Error
	if err := json.NewDecoder(resp.Body).Decode(&unknownBoard); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || unknownBoard.Error.Code != "unknown_board" {
		t.Fatalf("unknown board = %d %+v", resp.StatusCode, unknownBoard)
	}

	resp, err = http.Get(base + "/session/tree?project=acme/tools&board=build&path=../../escape")
	if err != nil {
		t.Fatal(err)
	}
	var forbidden api.Error
	if err := json.NewDecoder(resp.Body).Decode(&forbidden); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || forbidden.Error.Code != "forbidden_path" {
		t.Fatalf("traversal = %d %+v", resp.StatusCode, forbidden)
	}

	resp, err = http.Get(base + "/session/status?project=acme/tools")
	if err != nil {
		t.Fatal(err)
	}
	var missingBoard api.Error
	if err := json.NewDecoder(resp.Body).Decode(&missingBoard); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || missingBoard.Error.Code != "invalid_request" {
		t.Fatalf("missing board = %d %+v", resp.StatusCode, missingBoard)
	}
	r.stop(t)
}
