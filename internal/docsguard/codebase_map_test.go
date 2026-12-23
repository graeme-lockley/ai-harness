package docsguard

import (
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
