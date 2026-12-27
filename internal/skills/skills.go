// Package skills embeds the harness-generic skills and reconciles them into $SYSTEM_HOME/skills.
package skills

import (
	"embed"
	"io/fs"
	"sort"
	"strings"
)

//go:embed skills/*/SKILL.md
var embedded embed.FS

// Test seams — overridden in tests only.
var (
	skillFS = fs.FS(embedded)
	globFS  = fs.Glob
)

type skillFile struct {
	Name string
	Path string // manifest-relative: <name>/SKILL.md
	Data []byte
}

func loadFiles(fsys fs.FS) ([]skillFile, error) {
	matches, err := globFS(fsys, "skills/*/SKILL.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	files := make([]skillFile, 0, len(matches))
	for _, match := range matches {
		data, err := fs.ReadFile(fsys, match)
		if err != nil {
			return nil, err
		}
		rel := strings.TrimPrefix(match, "skills/")
		files = append(files, skillFile{
			Name: strings.TrimSuffix(rel, "/SKILL.md"),
			Path: rel,
			Data: data,
		})
	}
	return files, nil
}

// Names returns the sorted names of the embedded harness-generic skills.
func Names() []string {
	files, err := loadFiles(skillFS)
	if err != nil {
		return nil
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	return names
}
