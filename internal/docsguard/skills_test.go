package docsguard

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/skills"
)

func TestShippedAndRepoOnlySkillNames(t *testing.T) {
	wantShipped := []string{
		"conventional-commits",
		"deep-modules",
		"go-coverage",
		"harness",
		"incremental-commits",
		"spec-spine",
	}
	if got := skills.Names(); !reflect.DeepEqual(got, wantShipped) {
		t.Errorf("skills.Names() = %v, want %v", got, wantShipped)
	}
	for _, name := range wantShipped {
		rel := filepath.Join("internal", "skills", "skills", name, "SKILL.md")
		if _, err := os.Stat(filepath.Join("..", "..", rel)); err != nil {
			t.Errorf("%s missing: %v", rel, err)
		}
	}

	entries, err := os.ReadDir(filepath.Join("..", "..", ".pi", "skills"))
	if err != nil {
		t.Fatal(err)
	}
	var repoOnly []string
	for _, entry := range entries {
		if entry.IsDir() {
			repoOnly = append(repoOnly, entry.Name())
		}
	}
	sort.Strings(repoOnly)
	wantRepoOnly := []string{"harness-gates", "harness-planning", "harness-session", "ideation"}
	if !reflect.DeepEqual(repoOnly, wantRepoOnly) {
		t.Errorf(".pi/skills = %v, want %v", repoOnly, wantRepoOnly)
	}
}
