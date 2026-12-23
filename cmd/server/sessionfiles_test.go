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
	name string
	spec sessionws.Spec
	ok   bool
	err  error
}

func (p stubWSProjects) Served(_ context.Context, name string) (sessionws.Spec, bool, error) {
	if p.name != "" && name != p.name {
		return sessionws.Spec{}, false, nil
	}
	return p.spec, p.ok, p.err
}

type stubWSGit struct {
	status    sessionws.Status
	statusErr error
}

func (g stubWSGit) Clone(context.Context, string, string) (string, error) {
	return "", errAdapterBoom
}

func (g stubWSGit) Status(context.Context, string) (sessionws.Status, error) {
	return g.status, g.statusErr
}

func (g stubWSGit) Reset(context.Context, string, string) (string, error) {
	return "", errAdapterBoom
}

func TestSessionProjectsAdapter(t *testing.T) {
	ctx := context.Background()
	reg := stubProjectSource{projects: []project.Project{
		{Name: "acme/tools", URL: "https://github.com/acme/tools"},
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

	p = newSessionProjects(stubProjectSource{err: errAdapterBoom}, nil)
	if _, _, err := p.Served(ctx, "acme/tools"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("list err = %v", err)
	}
}

func TestSessionWorkspacesAdapter(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	workspacesDir := filepath.Join(base, "workspaces")
	sessionDir := filepath.Join(workspacesDir, "acme", "tools", "session")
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
	ws := newSessionWorkspaces(sessionws.New(stubWSGit{}, served, workspacesDir, nil))

	got, err := ws.Resolve("acme/tools", "a.txt")
	if err != nil || got != filepath.Join(resolvedRoot, "a.txt") {
		t.Fatalf("Resolve = %q, %v", got, err)
	}
	if _, err := ws.Resolve("acme/tools", "out/secret.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Resolve escape err = %v", err)
	}
	if _, err := ws.Resolve("acme/tools", "../x"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Resolve traversal err = %v", err)
	}

	got, err = ws.Path("acme/tools", "")
	if err != nil || got != resolvedRoot {
		t.Fatalf("Path root = %q, %v", got, err)
	}
	got, err = ws.Path("acme/tools", "inside")
	if err != nil || got != filepath.Join(resolvedRoot, "inside") {
		t.Fatalf("Path final symlink = %q, %v", got, err)
	}
	got, err = ws.Path("acme/tools", "dir/new.txt")
	if err != nil || got != filepath.Join(resolvedRoot, "dir", "new.txt") {
		t.Fatalf("Path new = %q, %v", got, err)
	}
	if _, err := ws.Path("acme/tools", "out/secret.txt"); !errors.Is(err, sessionfiles.ErrForbidden) {
		t.Fatalf("Path escape err = %v", err)
	}

	if _, err := ws.Resolve("missing/one", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Resolve unknown err = %v", err)
	}
	if _, err := ws.Path("missing/one", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Path unknown err = %v", err)
	}

	ws = newSessionWorkspaces(sessionws.New(stubWSGit{status: sessionws.Status{Files: []sessionws.File{
		{Path: "a.txt", XY: ".M"},
		{Path: "new.txt", XY: "??"},
		{Path: "renamed.txt", XY: "R.", RenamedFrom: "old.txt"},
	}}}, served, workspacesDir, nil))
	st, err := ws.Status(ctx, "acme/tools")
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

	ws = newSessionWorkspaces(sessionws.New(stubWSGit{statusErr: errAdapterBoom}, served, workspacesDir, nil))
	if _, err := ws.Status(ctx, "acme/tools"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("Status git err = %v", err)
	}
	if _, err := ws.Status(ctx, "missing/one"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Status unknown err = %v", err)
	}
	ws = newSessionWorkspaces(sessionws.New(stubWSGit{}, served, workspacesDir, nil))
	if _, err := ws.Resolve("missing/one", "a.txt"); !errors.Is(err, sessionfiles.ErrUnknownProject) {
		t.Fatalf("Resolve unknown err = %v", err)
	}
	ws = newSessionWorkspaces(sessionws.New(stubWSGit{},
		stubWSProjects{err: errAdapterBoom}, workspacesDir, nil))
	if _, err := ws.Status(ctx, "acme/tools"); !errors.Is(err, errAdapterBoom) {
		t.Fatalf("Status ensure err = %v", err)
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

	resp, err := http.Get(base + "/session/tree?project=acme/tools")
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

	sessionDir := filepath.Join(home, "workspaces", "acme", "tools", "session")
	testgit.Write(t, filepath.Join(sessionDir, "new.txt"), "new\n")
	resp, err = http.Get(base + "/session/status?project=acme/tools")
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

	resp, err = http.Get(base + "/session/status?project=acme/nope")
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

	resp, err = http.Get(base + "/session/tree?project=acme/tools&path=../../escape")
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
	r.stop(t)
}
