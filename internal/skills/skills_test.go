package skills

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNames(t *testing.T) {
	want := []string{
		"conventional-commits",
		"deep-modules",
		"go-coverage",
		"harness",
		"incremental-commits",
		"spec-spine",
	}
	if got := Names(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Names() = %v, want %v", got, want)
	}
	files, err := loadFiles(skillFS)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		text := string(f.Data)
		if !strings.HasPrefix(text, "---\n") {
			t.Errorf("%s: missing frontmatter", f.Path)
			continue
		}
		head, _, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
		if !ok {
			t.Errorf("%s: unterminated frontmatter", f.Path)
			continue
		}
		var name, description string
		inDescription := false
		for _, line := range strings.Split(head, "\n") {
			switch {
			case strings.HasPrefix(line, "name:"):
				name = strings.TrimSpace(strings.TrimPrefix(line, "name:"))
				inDescription = false
			case strings.HasPrefix(line, "description:"):
				description = strings.TrimSpace(strings.TrimPrefix(line, "description:"))
				inDescription = true
			case inDescription && strings.HasPrefix(line, " "):
				description += " " + strings.TrimSpace(line)
			default:
				inDescription = false
			}
		}
		if name != f.Name {
			t.Errorf("%s: frontmatter name = %q, want %q", f.Path, name, f.Name)
		}
		if strings.TrimSpace(description) == "" || description == ">-" {
			t.Errorf("%s: frontmatter description is empty", f.Path)
		}
	}
	// A broken embedded tree has no names rather than panicking.
	origGlob := globFS
	t.Cleanup(func() { globFS = origGlob })
	globFS = func(fs.FS, string) ([]string, error) { return nil, errors.New("broken") }
	if got := Names(); got != nil {
		t.Errorf("Names() with broken fs = %v, want nil", got)
	}
}

func TestLoadFiles(t *testing.T) {
	files, err := loadFiles(skillFS)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 6 {
		t.Fatalf("loadFiles() returned %d files, want 6", len(files))
	}
	for i := 1; i < len(files); i++ {
		if files[i-1].Path >= files[i].Path {
			t.Errorf("paths not sorted: %q then %q", files[i-1].Path, files[i].Path)
		}
	}
	if files[0].Path != "conventional-commits/SKILL.md" || len(files[0].Data) == 0 {
		t.Errorf("first file = %+v", files[0])
	}

	origGlob := globFS
	t.Cleanup(func() { globFS = origGlob })
	globFS = func(fs.FS, string) ([]string, error) { return nil, errors.New("glob failed") }
	if _, err := loadFiles(skillFS); err == nil {
		t.Error("expected glob error")
	}
	globFS = origGlob

	base := fstest.MapFS{"skills/x/SKILL.md": &fstest.MapFile{Data: []byte("x")}}
	if _, err := loadFiles(openErrorFS{FS: base, fail: "skills/x/SKILL.md"}); err == nil {
		t.Error("expected read error")
	}
}

type openErrorFS struct {
	fs.FS
	fail string
}

func (f openErrorFS) Open(name string) (fs.File, error) {
	if name == f.fail {
		return nil, errors.New("read failed")
	}
	return f.FS.Open(name)
}
