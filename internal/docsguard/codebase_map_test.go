package docsguard

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const codebaseMapRel = "docs/codebase-map.md"

// mapOwners enumerates every package and module the codebase map must name, as
// repo-root-relative paths with no leading "./": api, cmd/*, every immediate child
// directory of internal/, runner/src/*.ts, ui/src/*.js and ui/*.ts.
func mapOwners() []string {
	owners := []string{"api"}
	for _, pattern := range []string{"../../cmd/*", "../../internal/*"} {
		dirs, _ := filepath.Glob(pattern)
		for _, dir := range dirs {
			if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
				owners = append(owners, relToRepo(dir))
			}
		}
	}
	for _, pattern := range []string{"../../runner/src/*.ts", "../../ui/src/*.js", "../../ui/*.ts"} {
		files, _ := filepath.Glob(pattern)
		for _, file := range files {
			owners = append(owners, relToRepo(file))
		}
	}
	sort.Strings(owners)
	return owners
}

// relToRepo turns a path relative to the package directory into a repo-root-relative
// slash path.
func relToRepo(path string) string {
	return filepath.ToSlash(strings.TrimPrefix(filepath.Clean(path), "../../"))
}

// mapPathRoots are the repo-root prefixes whose backticked tokens the map treats as
// paths that must exist.
var mapPathRoots = []string{
	"api/", "cmd/", "internal/", "runner/", "ui/", "docs/", ".ai-harness/", ".pi/", "scripts/",
}

// mapBacktickPaths returns every backticked token in text that starts with a repo-root
// prefix and contains a slash.
func mapBacktickPaths(text string) []string {
	parts := strings.Split(text, "`")
	var paths []string
	for i := 1; i < len(parts); i += 2 {
		tok := parts[i]
		if !strings.Contains(tok, "/") {
			continue
		}
		for _, root := range mapPathRoots {
			if strings.HasPrefix(tok, root) {
				paths = append(paths, tok)
				break
			}
		}
	}
	return paths
}

// codebaseMapProblems reports the union of owners missing a backticked row in the map
// text and backticked paths in the map text that do not exist on disk.
func codebaseMapProblems(text string) []string {
	var problems []string
	for _, owner := range mapOwners() {
		if !strings.Contains(text, "`"+owner+"`") {
			problems = append(problems, "codebase map is missing a row for "+owner)
		}
	}
	for _, p := range mapBacktickPaths(text) {
		if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(p))); err != nil {
			problems = append(problems, "codebase map names a path that does not exist: "+p)
		}
	}
	return problems
}

// codebaseMapIndexProblems checks the Contents index and the three owner cluster
// headings, without asserting row contents, so rows stay owned by mapOwners().
func codebaseMapIndexProblems(text string) []string {
	var problems []string
	lines := strings.Split(text, "\n")
	hasLine := func(want string) bool {
		for _, line := range lines {
			if line == want {
				return true
			}
		}
		return false
	}
	contentsAt, ownersGoAt := -1, -1
	for i, line := range lines {
		if line == "## Contents" && contentsAt == -1 {
			contentsAt = i
		}
		if line == "## Owners — Go" && ownersGoAt == -1 {
			ownersGoAt = i
		}
	}
	var contents string
	if contentsAt == -1 {
		problems = append(problems, "codebase map is missing a ## Contents heading")
	} else {
		end := len(lines)
		for i := contentsAt + 1; i < len(lines); i++ {
			if strings.HasPrefix(lines[i], "## ") {
				end = i
				break
			}
		}
		contents = strings.Join(lines[contentsAt+1:end], "\n")
		if ownersGoAt != -1 && contentsAt > ownersGoAt {
			problems = append(problems, "codebase map Contents must appear before ## Owners — Go")
		}
	}
	for _, heading := range []string{"## Owners — Go", "## Owners — runner", "## Owners — UI"} {
		if !hasLine(heading) {
			problems = append(problems, "codebase map is missing heading "+heading)
		}
	}
	if contentsAt != -1 {
		for _, name := range []string{"Owners — Go", "Owners — runner", "Owners — UI", "Recipes", "Traps", "Links"} {
			if !strings.Contains(contents, name) {
				problems = append(problems, "codebase map Contents is missing "+name)
			}
		}
	}
	return problems
}

// codebaseMapDuplicateProblems reports any owner whose row prefix does not occur
// exactly once, so a second copy of the owners table cannot drift.
func codebaseMapDuplicateProblems(text string) []string {
	var problems []string
	lines := strings.Split(text, "\n")
	for _, owner := range mapOwners() {
		prefix := "| `" + owner + "` |"
		count := 0
		for _, line := range lines {
			if strings.HasPrefix(line, prefix) {
				count++
			}
		}
		if count != 1 {
			problems = append(problems, fmt.Sprintf("codebase map has %d rows for %s, want 1", count, owner))
		}
	}
	return problems
}

// TestCodebaseMapCoversTheTree fails when a package or module has no row in the map, or
// when the map names a path that is no longer in the tree.
func TestCodebaseMapCoversTheTree(t *testing.T) {
	problems := codebaseMapProblems(read(t, codebaseMapRel))
	for _, p := range problems {
		t.Error(p)
	}
}

// TestCodebaseMapReportsDrift proves the guard fails in both directions: a map missing a
// row names the missing owner, and a map naming a stale path names that path.
func TestCodebaseMapReportsDrift(t *testing.T) {
	const synthetic = "| `api` | what it owns |\n| `internal/nonexistent` | stale |\n"
	joined := strings.Join(codebaseMapProblems(synthetic), "\n")
	for _, want := range []string{
		"codebase map is missing a row for internal/execute",
		"codebase map names a path that does not exist: internal/nonexistent",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("drift report missing %q:\n%s", want, joined)
		}
	}
}

// TestCodebaseMapHasContentsIndex pins the real map's Contents index, cluster
// headings and single copy of every owner row.
func TestCodebaseMapHasContentsIndex(t *testing.T) {
	text := read(t, codebaseMapRel)
	for _, p := range append(codebaseMapIndexProblems(text), codebaseMapDuplicateProblems(text)...) {
		t.Error(p)
	}
}

// TestCodebaseMapIndexReportsDrift proves the index guard reports a missing Contents,
// each missing cluster heading, and a Contents body missing a section name.
func TestCodebaseMapIndexReportsDrift(t *testing.T) {
	const synthetic = "## Owners\n\n| `api` | what it owns |\n"
	joined := strings.Join(codebaseMapIndexProblems(synthetic), "\n")
	for _, want := range []string{
		"codebase map is missing a ## Contents heading",
		"codebase map is missing heading ## Owners — Go",
		"codebase map is missing heading ## Owners — runner",
		"codebase map is missing heading ## Owners — UI",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("index report missing %q:\n%s", want, joined)
		}
	}
	const noTraps = "## Contents\n\n- **Owners — Go**\n- **Owners — runner**\n- **Owners — UI**\n- **Recipes**\n- **Links**\n\n## Owners — Go\n## Owners — runner\n## Owners — UI\n"
	joined = strings.Join(codebaseMapIndexProblems(noTraps), "\n")
	if !strings.Contains(joined, "Traps") {
		t.Errorf("index report missing Traps: %s", joined)
	}
	const afterGo = "## Owners — Go\n\n## Contents\n\n- **Owners — Go**\n- **Owners — runner**\n- **Owners — UI**\n- **Recipes**\n- **Traps**\n- **Links**\n\n## Owners — runner\n## Owners — UI\n"
	joined = strings.Join(codebaseMapIndexProblems(afterGo), "\n")
	if !strings.Contains(joined, "codebase map Contents must appear before ## Owners — Go") {
		t.Errorf("index report missing ordering problem: %s", joined)
	}
}

// TestCodebaseMapDuplicateProblemsReportsDrift proves the duplicate guard reports both
// a repeated owner row and an owner row that is missing entirely.
func TestCodebaseMapDuplicateProblemsReportsDrift(t *testing.T) {
	const synthetic = "| `api` | first |\n| `api` | second |\n"
	joined := strings.Join(codebaseMapDuplicateProblems(synthetic), "\n")
	for _, want := range []string{
		"codebase map has 2 rows for api, want 1",
		"codebase map has 0 rows for internal/execute, want 1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("duplicate report missing %q:\n%s", want, joined)
		}
	}
}
