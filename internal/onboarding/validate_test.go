package onboarding

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
)

func validateManagerWithCheck(git Git, check func(string) error) *Manager {
	return New(Config{
		Git:         git,
		CheckScript: check,
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func freshValidRepo(t *testing.T, manifestJSON string) string {
	t.Helper()
	repo := t.TempDir()
	writeBaseRepo(t, repo)
	writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"), manifestJSON)
	return repo
}

func TestCheckSafeRel(t *testing.T) {
	for _, good := range []string{".ai-harness/a", ".harness/setup-proposal.json", "a/b"} {
		if err := checkSafeRel(good); err != nil {
			t.Errorf("checkSafeRel(%q) = %v", good, err)
		}
	}
	for _, bad := range []string{"", "/abs", "a/../b", "./a", ".", "..", "../x", string([]byte{0xff})} {
		if err := checkSafeRel(bad); err == nil {
			t.Errorf("checkSafeRel(%q) accepted", bad)
		}
	}
}

func TestValidate_ManifestContract(t *testing.T) {
	validManifest := manifestFor("build", "branch", nil, nil)
	cases := []struct {
		name     string
		manifest string
		want     string
	}{
		{"valid", validManifest, ""},
		{"valid missing optional arrays", `{"board":"build","integration":"branch"}`, ""},
		{"unknown field", `{"board":"build","integration":"branch","extra":true}`, ReasonManifestInvalid},
		{"trailing value", validManifest + `{}`, ReasonManifestInvalid},
		{"empty board", manifestFor("", "branch", nil, nil), ReasonManifestInvalid},
		{"empty integration", manifestFor("build", "", nil, nil), ReasonManifestInvalid},
		{"not json", "not-json", ReasonManifestInvalid},
		{"notes wrong type", `{"board":"build","integration":"branch","notes":"x"}`, ReasonManifestInvalid},
		{"command not allowed", manifestFor("build", "branch", []SetupCommand{{Name: "deploy", Command: "x", Evidence: "a"}}, nil), ReasonManifestInvalid},
		{"duplicate command", manifestFor("build", "branch", []SetupCommand{
			{Name: "test", Command: "go test", Evidence: "go.mod"},
			{Name: "test", Command: "go test", Evidence: "go.mod"},
		}, nil), ReasonManifestInvalid},
		{"empty command", manifestFor("build", "branch", []SetupCommand{{Name: "test", Command: "", Evidence: "go.mod"}}, nil), ReasonManifestInvalid},
		{"untrimmed command", manifestFor("build", "branch", []SetupCommand{{Name: "test", Command: " go test", Evidence: "go.mod"}}, nil), ReasonManifestInvalid},
		{"empty evidence", manifestFor("build", "branch", []SetupCommand{{Name: "test", Command: "go test", Evidence: ""}}, nil), ReasonManifestInvalid},
		{"untrimmed evidence", manifestFor("build", "branch", []SetupCommand{{Name: "test", Command: "go test", Evidence: "go.mod "}}, nil), ReasonManifestInvalid},
		{"all allowed commands", manifestFor("build", "branch", []SetupCommand{
			{Name: "test", Command: "t", Evidence: "e"},
			{Name: "build", Command: "b", Evidence: "e"},
			{Name: "lint", Command: "l", Evidence: "e"},
			{Name: "format", Command: "f", Evidence: "e"},
		}, []string{"note"}), ""},
		{"oversize", `{"board":"build","integration":"branch","notes":["` + strings.Repeat("x", maxManifestBytes) + `"]}`, ReasonManifestInvalid},
		{"invalid utf8", string([]byte{0xff, '{', '}'}), ReasonManifestInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := freshValidRepo(t, "")
			if tc.name == "not json" || tc.name == "invalid utf8" || tc.name == "oversize" {
				writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"), tc.manifest)
			} else {
				writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"), tc.manifest)
			}
			m := validateManager(&fakeGit{})
			_, reason := m.validate(context.Background(), repo, Preferences{}, nil)
			if reason != tc.want {
				t.Fatalf("reason = %q, want %q", reason, tc.want)
			}
		})
	}

	t.Run("missing manifest", func(t *testing.T) {
		repo := freshValidRepo(t, validManifest)
		if err := os.RemoveAll(filepath.Join(repo, ".harness")); err != nil {
			t.Fatal(err)
		}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonManifestInvalid {
			t.Fatalf("reason = %q", reason)
		}
	})

	t.Run("manifest read error", func(t *testing.T) {
		repo := freshValidRepo(t, validManifest)
		orig := readFileFS
		withSeam(t, &readFileFS, func(path string) ([]byte, error) {
			if strings.HasSuffix(filepath.ToSlash(path), "/setup-proposal.json") {
				return nil, errors.New("read failed")
			}
			return orig(path)
		})
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonManifestInvalid {
			t.Fatalf("reason = %q", reason)
		}
	})
}

func TestValidate_CommandOverridesAndEvidence(t *testing.T) {
	cases := []struct {
		name     string
		commands []SetupCommand
		prefs    Preferences
		want     string
	}{
		{"missing override", nil, Preferences{Commands: Commands{Test: "go test"}}, ReasonManifestInvalid},
		{"wrong command", []SetupCommand{{Name: "test", Command: "go test ./...", Evidence: "go.mod"}}, Preferences{Commands: Commands{Test: "go test"}}, ReasonManifestInvalid},
		{"matching", []SetupCommand{{Name: "test", Command: "go test", Evidence: "go.mod"}}, Preferences{Commands: Commands{Test: "go test"}}, ""},
		{"all matching", []SetupCommand{
			{Name: "test", Command: "test", Evidence: "e"},
			{Name: "build", Command: "build", Evidence: "e"},
			{Name: "lint", Command: "lint", Evidence: "e"},
			{Name: "format", Command: "format", Evidence: "e"},
		}, Preferences{Commands: Commands{Test: "test", Build: "build", Lint: "lint", Format: "format"}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := freshValidRepo(t, manifestFor("build", "branch", tc.commands, nil))
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, tc.prefs, nil); reason != tc.want {
				t.Fatalf("reason = %q, want %q", reason, tc.want)
			}
		})
	}
}

func TestValidate_AllowlistRejectsOutsideWritesAndDeletions(t *testing.T) {
	cases := []struct {
		name   string
		status gitclient.Status
		want   string
	}{
		{"outside", gitclient.Status{Files: []gitclient.StatusFile{{Path: "README.md", XY: " M"}}}, ReasonOutsideAllowlist},
		{"harness extra", gitclient.Status{Files: []gitclient.StatusFile{{Path: ".harness/extra", XY: "??"}}}, ReasonOutsideAllowlist},
		{"deleted tracked", gitclient.Status{Files: []gitclient.StatusFile{{Path: ".ai-harness/harness.yaml", XY: " D"}}}, ReasonOutsideAllowlist},
		{"renamed", gitclient.Status{Files: []gitclient.StatusFile{{Path: ".ai-harness/harness.yaml", XY: " R", RenamedFrom: ".ai-harness/old.yaml"}}}, ReasonOutsideAllowlist},
		{"allowed", gitclient.Status{Files: []gitclient.StatusFile{
			{Path: ".ai-harness/harness.yaml", XY: " M"},
			{Path: ".harness/setup-proposal.json", XY: "??"},
		}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := freshValidRepo(t, manifestFor("build", "branch", nil, nil))
			m := validateManager(&fakeGit{status: tc.status})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != tc.want {
				t.Fatalf("reason = %q, want %q", reason, tc.want)
			}
		})
	}

	t.Run("status error", func(t *testing.T) {
		repo := freshValidRepo(t, manifestFor("build", "branch", nil, nil))
		m := validateManager(&fakeGit{statusErr: errors.New("git status failed")})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInternal {
			t.Fatalf("reason = %q", reason)
		}
	})
}

func TestValidate_RejectsSymlinkTraversalDuplicateOversizeAndNonUTF8(t *testing.T) {
	manifestJSON := manifestFor("build", "branch", nil, nil)

	t.Run("status path safety", func(t *testing.T) {
		for _, p := range []string{"", "/abs", "../x", "a/../b", "./.ai-harness/x", string([]byte{0xff})} {
			repo := freshValidRepo(t, manifestJSON)
			m := validateManager(&fakeGit{status: gitclient.Status{Files: []gitclient.StatusFile{{Path: p, XY: "??"}}}})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Errorf("path %q reason = %q", p, reason)
			}
		}
	})
	t.Run("duplicate status path", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		m := validateManager(&fakeGit{status: gitclient.Status{Files: []gitclient.StatusFile{
			{Path: ".ai-harness/harness.yaml", XY: " M"},
			{Path: ".ai-harness/harness.yaml", XY: " M"},
		}}})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})

	t.Run("ai-harness root symlink and regular file", func(t *testing.T) {
		for _, kind := range []string{"symlink", "file"} {
			base := t.TempDir()
			repo := filepath.Join(base, "repo")
			if err := os.MkdirAll(repo, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"), manifestJSON)
			if kind == "symlink" {
				if err := os.Symlink(base, filepath.Join(repo, ".ai-harness")); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFileAt(t, filepath.Join(repo, ".ai-harness"), "file")
			}
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("%s reason = %q", kind, reason)
			}
		}
	})
	t.Run("ai-harness lstat error", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		root := filepath.Join(repo, ".ai-harness")
		orig := lstatFS
		withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
			if path == root {
				return nil, errors.New("lstat failed")
			}
			return orig(path)
		})
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("ai-harness symlink inside", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		if err := os.Symlink("/etc/hosts", filepath.Join(repo, ".ai-harness", "link")); err != nil {
			t.Fatal(err)
		}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk readdir error", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		root := filepath.Join(repo, ".ai-harness")
		orig := readDirFS
		withSeam(t, &readDirFS, func(dir string) ([]os.DirEntry, error) {
			if dir == root {
				return nil, errors.New("readdir failed")
			}
			return orig(dir)
		})
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk nested readdir error", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		sub := filepath.Join(repo, ".ai-harness", "prompts")
		orig := readDirFS
		withSeam(t, &readDirFS, func(dir string) ([]os.DirEntry, error) {
			if dir == sub {
				return nil, errors.New("nested readdir failed")
			}
			return orig(dir)
		})
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk traversal entry name", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		root := filepath.Join(repo, ".ai-harness")
		orig := readDirFS
		withSeam(t, &readDirFS, func(dir string) ([]os.DirEntry, error) {
			if dir == root {
				return []os.DirEntry{fakeDirEntry{name: "../evil"}}, nil
			}
			return orig(dir)
		})
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk child lstat error", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		child := filepath.Join(repo, ".ai-harness", "README.md")
		orig := lstatFS
		withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
			if path == child {
				return nil, errors.New("lstat child failed")
			}
			return orig(path)
		})
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk oversized file", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "big.txt"), strings.Repeat("x", maxFileBytes+1))
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk non-regular file", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		fifo := filepath.Join(repo, ".ai-harness", "pipe")
		if err := syscall.Mkfifo(fifo, 0o644); err != nil {
			t.Skipf("mkfifo unavailable: %v", err)
		}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk invalid utf8", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "bad.txt"), string([]byte{0xff}))
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk read error", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		child := filepath.Join(repo, ".ai-harness", "README.md")
		orig := readFileFS
		withSeam(t, &readFileFS, func(path string) ([]byte, error) {
			if path == child {
				return nil, errors.New("read failed")
			}
			return orig(path)
		})
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("walk total size", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		chunk := strings.Repeat("a", 220*1024)
		for i := 0; i < 5; i++ {
			writeFileAt(t, filepath.Join(repo, ".ai-harness", "chunk"+string(rune('a'+i))+".txt"), chunk)
		}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
			t.Fatalf("reason = %q", reason)
		}
	})

	t.Run("harness root errors and symlinks", func(t *testing.T) {
		t.Run("lstat error", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			harness := filepath.Join(repo, ".harness")
			orig := lstatFS
			withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
				if path == harness {
					return nil, errors.New("lstat failed")
				}
				return orig(path)
			})
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("symlink", func(t *testing.T) {
			repo := t.TempDir()
			writeBaseRepo(t, repo)
			target := t.TempDir()
			writeFileAt(t, filepath.Join(target, "setup-proposal.json"), manifestJSON)
			if err := os.Symlink(target, filepath.Join(repo, ".harness")); err != nil {
				t.Fatal(err)
			}
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("regular file", func(t *testing.T) {
			repo := t.TempDir()
			writeBaseRepo(t, repo)
			writeFileAt(t, filepath.Join(repo, ".harness"), "file")
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("readdir error", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			harness := filepath.Join(repo, ".harness")
			orig := readDirFS
			withSeam(t, &readDirFS, func(dir string) ([]os.DirEntry, error) {
				if dir == harness {
					return nil, errors.New("readdir failed")
				}
				return orig(dir)
			})
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("entry traversal", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			harness := filepath.Join(repo, ".harness")
			orig := readDirFS
			withSeam(t, &readDirFS, func(dir string) ([]os.DirEntry, error) {
				if dir == harness {
					return []os.DirEntry{fakeDirEntry{name: "../evil"}}, nil
				}
				return orig(dir)
			})
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("entry lstat error", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			manifestPath := filepath.Join(repo, ".harness", "setup-proposal.json")
			orig := lstatFS
			withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
				if path == manifestPath {
					return nil, errors.New("lstat child failed")
				}
				return orig(path)
			})
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("entry symlink", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			extra := filepath.Join(repo, ".harness", "extra")
			if err := os.Symlink("/etc/hosts", extra); err != nil {
				t.Fatal(err)
			}
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("extra child", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			writeFileAt(t, filepath.Join(repo, ".harness", "extra"), "x")
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonOutsideAllowlist {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("manifest directory", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			manifestPath := filepath.Join(repo, ".harness", "setup-proposal.json")
			if err := os.Remove(manifestPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(manifestPath, 0o755); err != nil {
				t.Fatal(err)
			}
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("manifest lstat error", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			manifestPath := filepath.Join(repo, ".harness", "setup-proposal.json")
			orig := lstatFS
			calls := 0
			withSeam(t, &lstatFS, func(path string) (os.FileInfo, error) {
				if path == manifestPath {
					calls++
					if calls > 1 {
						return nil, errors.New("lstat failed")
					}
				}
				return orig(path)
			})
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonManifestInvalid {
				t.Fatalf("reason = %q", reason)
			}
		})
		t.Run("manifest symlink", func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			manifestPath := filepath.Join(repo, ".harness", "setup-proposal.json")
			if err := os.Remove(manifestPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/etc/hosts", manifestPath); err != nil {
				t.Fatal(err)
			}
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonInvalidFile {
				t.Fatalf("reason = %q", reason)
			}
		})
	})
}

func TestValidate_ReportsExistingFileConflicts(t *testing.T) {
	newRepo := func() (string, map[string]string) {
		repo := freshValidRepo(t, manifestFor("build", "branch", nil, nil))
		files := baseFiles()
		return repo, files
	}

	t.Run("changed without note", func(t *testing.T) {
		repo, _ := newRepo()
		existing := map[string]string{".ai-harness/harness.yaml": "old content"}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, existing); reason != ReasonConflictUndeclared {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("changed declared in note", func(t *testing.T) {
		repo, files := newRepo()
		writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"),
			manifestFor("build", "branch", nil, []string{"updated .ai-harness/harness.yaml: " + files[".ai-harness/harness.yaml"]}))
		existing := map[string]string{".ai-harness/harness.yaml": "old content"}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, existing); reason != "" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("shared prefix does not declare conflict", func(t *testing.T) {
		repo, _ := newRepo()
		writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"),
			manifestFor("build", "branch", nil, []string{"changed .ai-harness/harness.yaml.bak"}))
		existing := map[string]string{".ai-harness/harness.yaml": "old content"}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, existing); reason != ReasonConflictUndeclared {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("unchanged", func(t *testing.T) {
		repo, files := newRepo()
		existing := map[string]string{".ai-harness/harness.yaml": files[".ai-harness/harness.yaml"]}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, existing); reason != "" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("deleted undeclared and declared", func(t *testing.T) {
		repo, _ := newRepo()
		existing := map[string]string{".ai-harness/removed.md": "gone"}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, existing); reason != ReasonConflictUndeclared {
			t.Fatalf("reason = %q", reason)
		}
		writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"),
			manifestFor("build", "branch", nil, []string{".ai-harness/removed.md"}))
		if _, reason := m.validate(context.Background(), repo, Preferences{}, existing); reason != "" {
			t.Fatalf("declared reason = %q", reason)
		}
	})
}

func TestValidate_ConfigBoardAndTemplateMismatch(t *testing.T) {
	manifestJSON := manifestFor("build", "branch", nil, nil)
	cases := []struct {
		name   string
		mutate func(t *testing.T, repo string)
		want   string
	}{
		{"missing harness", func(t *testing.T, repo string) {
			if err := os.Remove(filepath.Join(repo, ".ai-harness", "harness.yaml")); err != nil {
				t.Fatal(err)
			}
		}, ReasonInvalidConfig},
		{"invalid harness", func(t *testing.T, repo string) {
			writeFileAt(t, filepath.Join(repo, ".ai-harness", "harness.yaml"), "integration: nope\nboards: []\n")
		}, ReasonInvalidConfig},
		{"invalid board", func(t *testing.T, repo string) {
			writeFileAt(t, filepath.Join(repo, ".ai-harness", "boards", "build.board.yaml"), "id: other\nversion: 2\n")
		}, ReasonInvalidConfig},
		{"manifest board mismatch", func(t *testing.T, repo string) {
			writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"), manifestFor("other", "branch", nil, nil))
		}, ReasonInvalidConfig},
		{"manifest integration mismatch", func(t *testing.T, repo string) {
			writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"), manifestFor("build", "main", nil, nil))
		}, ReasonInvalidConfig},
		{"missing templates", func(t *testing.T, repo string) {
			if err := os.RemoveAll(filepath.Join(repo, ".ai-harness", "templates")); err != nil {
				t.Fatal(err)
			}
		}, ReasonInvalidConfig},
		{"invalid template", func(t *testing.T, repo string) {
			writeFileAt(t, filepath.Join(repo, ".ai-harness", "templates", "story.md"),
				"---\nid: wrong\nversion: 2\nfields: []\nsections: []\n---\nBody\n")
		}, ReasonInvalidConfig},
		{"integration main valid", func(t *testing.T, repo string) {
			writeFileAt(t, filepath.Join(repo, ".ai-harness", "harness.yaml"), "integration: main\nboards:\n  - { id: build, priority: 1 }\n")
			writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"), manifestFor("build", "main", nil, nil))
		}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := freshValidRepo(t, manifestJSON)
			tc.mutate(t, repo)
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != tc.want {
				t.Fatalf("reason = %q, want %q", reason, tc.want)
			}
		})
	}
}

func TestValidate_BashSyntaxWithoutExecution(t *testing.T) {
	manifestJSON := manifestFor("build", "branch", nil, nil)
	repo := freshValidRepo(t, manifestJSON)
	marker := filepath.Join(t.TempDir(), "executed")
	writeFileAt(t, filepath.Join(repo, ".ai-harness", "gates", "check.sh"),
		"#!/bin/sh\ntouch '"+marker+"'\n")
	m := validateManager(&fakeGit{})
	if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
		t.Fatalf("reason = %q", reason)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("gate script was executed: %v", err)
	}

	writeFileAt(t, filepath.Join(repo, ".ai-harness", "gates", "check.sh"), "if then fi\n")
	if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonBashSyntax {
		t.Fatalf("invalid syntax reason = %q", reason)
	}

	repo2 := freshValidRepo(t, manifestJSON)
	var checked []string
	m2 := validateManagerWithCheck(&fakeGit{}, func(path string) error {
		checked = append(checked, path)
		return nil
	})
	if _, reason := m2.validate(context.Background(), repo2, Preferences{}, nil); reason != "" {
		t.Fatalf("reason = %q", reason)
	}
	wantPath := filepath.Join(repo2, ".ai-harness", "gates", "check.sh")
	if len(checked) != 1 || checked[0] != wantPath {
		t.Fatalf("checked = %v, want [%s]", checked, wantPath)
	}
}

func TestValidate_RejectsCopiedWorkflowSecretsWithoutLogging(t *testing.T) {
	manifestJSON := manifestFor("build", "branch", nil, nil)
	newRepoWithWorkflow := func(t *testing.T, workflowName, content string) string {
		t.Helper()
		repo := freshValidRepo(t, manifestJSON)
		writeFileAt(t, filepath.Join(repo, ".github", "workflows", workflowName), content)
		return repo
	}

	t.Run("secret key candidate hit", func(t *testing.T) {
		secret := "supersecret12345"
		repo := newRepoWithWorkflow(t, "ci.yml", "env:\n  API_TOKEN: "+secret+"\n  SHORT: short\n  EXPR: ${{ secrets.T }}\ntokens:\n  - short\n  - ghp_1234567890abcdef\n")
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "leak.txt"), "token="+secret)
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonSecretDetected {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("token literal kinds", func(t *testing.T) {
		literals := []string{
			"ghp_1234567890abcdef",
			"github_pat_1234567890abcdef",
			"AKIA1234567890ABCDEF",
			"-----BEGIN RSA PRIVATE KEY-----",
		}
		for _, lit := range literals {
			repo := newRepoWithWorkflow(t, "ci.yml", "name: ci\nrun: echo "+lit+"\n")
			writeFileAt(t, filepath.Join(repo, ".ai-harness", "leak.txt"), lit)
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonSecretDetected {
				t.Errorf("literal %q reason = %q", lit, reason)
			}
		}
	})
	t.Run("candidate in manifest", func(t *testing.T) {
		repo := newRepoWithWorkflow(t, "ci.yml", "password: supersecret12345\n")
		writeFileAt(t, filepath.Join(repo, ".harness", "setup-proposal.json"),
			manifestFor("build", "branch", nil, []string{"contains supersecret12345"}))
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonSecretDetected {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("expressions and short values are not candidates", func(t *testing.T) {
		repo := newRepoWithWorkflow(t, "ci.yml", "secret: ${{ secrets.T }}\npassword: short\n")
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "notes.txt"), "${{ secrets.T }} short")
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("not copied is allowed", func(t *testing.T) {
		repo := newRepoWithWorkflow(t, "ci.yml", "token: ghp_1234567890abcdef\n")
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("symlink workflow skipped", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		outside := filepath.Join(t.TempDir(), "secret.yml")
		writeFileAt(t, outside, "token: ghp_1234567890abcdef\n")
		if err := os.MkdirAll(filepath.Join(repo, ".github", "workflows"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(repo, ".github", "workflows", "link.yml")); err != nil {
			t.Fatal(err)
		}
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "notes.txt"), "ghp_1234567890abcdef")
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("non yaml ignored", func(t *testing.T) {
		repo := newRepoWithWorkflow(t, "notes.txt", "token: ghp_1234567890abcdef\n")
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "notes.txt"), "ghp_1234567890abcdef")
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("malformed yaml still scans literals", func(t *testing.T) {
		repo := newRepoWithWorkflow(t, "ci.yml", "bad: [\nghp_1234567890abcdef\n")
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "notes.txt"), "ghp_1234567890abcdef")
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != ReasonSecretDetected {
			t.Fatalf("reason = %q", reason)
		}
	})
	t.Run("workflows root symlink and regular file", func(t *testing.T) {
		for _, kind := range []string{"symlink", "file"} {
			repo := freshValidRepo(t, manifestJSON)
			writeFileAt(t, filepath.Join(repo, ".ai-harness", "notes.txt"), "ghp_1234567890abcdef")
			if err := os.MkdirAll(filepath.Join(repo, ".github"), 0o755); err != nil {
				t.Fatal(err)
			}
			wf := filepath.Join(repo, ".github", "workflows")
			if kind == "symlink" {
				target := t.TempDir()
				writeFileAt(t, filepath.Join(target, "ci.yml"), "token: ghp_1234567890abcdef\n")
				if err := os.Symlink(target, wf); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFileAt(t, wf, "token: ghp_1234567890abcdef\n")
			}
			m := validateManager(&fakeGit{})
			if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
				t.Fatalf("%s reason = %q", kind, reason)
			}
		}
	})
	t.Run("workflow scan errors skip safely", func(t *testing.T) {
		repo := newRepoWithWorkflow(t, "ci.yml", "token: ghp_1234567890abcdef\n")
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "notes.txt"), "ghp_1234567890abcdef")
		wfDir := filepath.Join(repo, ".github", "workflows")
		wfFile := filepath.Join(wfDir, "ci.yml")

		origLstat := lstatFS
		origReadDir := readDirFS
		origReadFile := readFileFS
		t.Cleanup(func() {
			lstatFS = origLstat
			readDirFS = origReadDir
			readFileFS = origReadFile
		})

		lstatFS = func(path string) (os.FileInfo, error) {
			if path == wfDir {
				return nil, errors.New("lstat failed")
			}
			return origLstat(path)
		}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("lstat error reason = %q", reason)
		}

		lstatFS = origLstat
		readDirFS = func(dir string) ([]os.DirEntry, error) {
			if dir == wfDir {
				return nil, errors.New("readdir failed")
			}
			return origReadDir(dir)
		}
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("readdir error reason = %q", reason)
		}
		readDirFS = origReadDir

		lstatFS = func(path string) (os.FileInfo, error) {
			if path == wfFile {
				return nil, errors.New("entry lstat failed")
			}
			return origLstat(path)
		}
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("entry lstat error reason = %q", reason)
		}
		lstatFS = origLstat

		readFileFS = func(path string) ([]byte, error) {
			if path == wfFile {
				return nil, errors.New("read failed")
			}
			return origReadFile(path)
		}
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("read error reason = %q", reason)
		}
		readFileFS = origReadFile
	})
	t.Run("directory named yml is skipped", func(t *testing.T) {
		repo := freshValidRepo(t, manifestJSON)
		writeFileAt(t, filepath.Join(repo, ".ai-harness", "notes.txt"), "ghp_1234567890abcdef")
		if err := os.MkdirAll(filepath.Join(repo, ".github", "workflows", "dir.yml"), 0o755); err != nil {
			t.Fatal(err)
		}
		m := validateManager(&fakeGit{})
		if _, reason := m.validate(context.Background(), repo, Preferences{}, nil); reason != "" {
			t.Fatalf("reason = %q", reason)
		}
	})
}

func TestWalkYAML_Nil(t *testing.T) {
	called := false
	walkYAML(nil, "", func(string, string) { called = true })
	if called {
		t.Fatal("visitor called for nil node")
	}
}
