package onboarding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

type manifest struct {
	Board       string         `json:"board"`
	Integration string         `json:"integration"`
	Commands    []SetupCommand `json:"commands"`
	Notes       []string       `json:"notes"`
}

var errBadPath = errors.New("bad path")

func checkSafeRel(raw string) error {
	if raw == "" || !utf8.ValidString(raw) {
		return errBadPath
	}
	if strings.HasPrefix(raw, "/") {
		return errBadPath
	}
	clean := path.Clean(raw)
	if clean != raw || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return errBadPath
	}
	return nil
}

func noteMentionsPath(note, p string) bool {
	for offset := 0; ; {
		i := strings.Index(note[offset:], p)
		if i < 0 {
			return false
		}
		start := offset + i
		end := start + len(p)
		beforeOK := start == 0 || !pathWordByte(note[start-1])
		afterOK := end == len(note) || !pathWordByte(note[end])
		if beforeOK && afterOK {
			return true
		}
		offset = start + 1
	}
}

func pathWordByte(b byte) bool {
	return b == '/' || b == '.' || b == '-' || b == '_' ||
		(b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func (m *Manager) validate(ctx context.Context, repoDir string, prefs Preferences, existing map[string]string) (*Proposal, string) {
	status, err := m.cfg.Git.Status(ctx, repoDir)
	if err != nil {
		return nil, ReasonInternal
	}
	seenStatus := map[string]bool{}
	for _, f := range status.Files {
		if err := checkSafeRel(f.Path); err != nil {
			return nil, ReasonInvalidFile
		}
		if seenStatus[f.Path] {
			return nil, ReasonInvalidFile
		}
		seenStatus[f.Path] = true
		if strings.Contains(f.XY, "D") || f.RenamedFrom != "" {
			return nil, ReasonOutsideAllowlist
		}
		if f.Path != manifestRel && !strings.HasPrefix(f.Path, ".ai-harness/") {
			return nil, ReasonOutsideAllowlist
		}
	}

	proposed := map[string]string{}
	total := 0
	aiRoot := filepath.Join(repoDir, ".ai-harness")
	info, err := lstatFS(aiRoot)
	if err != nil && !os.IsNotExist(err) {
		return nil, ReasonInvalidFile
	}
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, ReasonInvalidFile
		}
		if reason := walkProposed(aiRoot, ".ai-harness", proposed, &total); reason != "" {
			return nil, reason
		}
	}

	harnessDir := filepath.Join(repoDir, ".harness")
	hinfo, herr := lstatFS(harnessDir)
	if herr != nil {
		if !os.IsNotExist(herr) {
			return nil, ReasonInvalidFile
		}
	} else {
		if hinfo.Mode()&os.ModeSymlink != 0 || !hinfo.IsDir() {
			return nil, ReasonInvalidFile
		}
		entries, rerr := readDirFS(harnessDir)
		if rerr != nil {
			return nil, ReasonInvalidFile
		}
		for _, entry := range entries {
			rel := ".harness/" + entry.Name()
			if err := checkSafeRel(rel); err != nil {
				return nil, ReasonInvalidFile
			}
			full := filepath.Join(harnessDir, entry.Name())
			fi, lerr := lstatFS(full)
			if lerr != nil {
				return nil, ReasonInvalidFile
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return nil, ReasonInvalidFile
			}
			if entry.Name() != "setup-proposal.json" {
				return nil, ReasonOutsideAllowlist
			}
			if !fi.Mode().IsRegular() {
				return nil, ReasonInvalidFile
			}
		}
	}

	manifestPath := filepath.Join(repoDir, filepath.FromSlash(manifestRel))
	minfo, merr := lstatFS(manifestPath)
	if merr != nil || minfo.Mode()&os.ModeSymlink != 0 || !minfo.Mode().IsRegular() || minfo.Size() > maxManifestBytes {
		return nil, ReasonManifestInvalid
	}
	mdata, rerr := readFileFS(manifestPath)
	if rerr != nil || len(mdata) > maxManifestBytes || !utf8.Valid(mdata) {
		return nil, ReasonManifestInvalid
	}
	var man manifest
	dec := json.NewDecoder(bytes.NewReader(mdata))
	dec.DisallowUnknownFields()
	if derr := dec.Decode(&man); derr != nil {
		return nil, ReasonManifestInvalid
	}
	var extra any
	if derr := dec.Decode(&extra); derr != io.EOF {
		return nil, ReasonManifestInvalid
	}
	if strings.TrimSpace(man.Board) == "" || strings.TrimSpace(man.Integration) == "" {
		return nil, ReasonManifestInvalid
	}
	allowedCommands := map[string]bool{"test": true, "build": true, "lint": true, "format": true}
	seenCommands := map[string]bool{}
	for _, c := range man.Commands {
		if !allowedCommands[c.Name] || seenCommands[c.Name] {
			return nil, ReasonManifestInvalid
		}
		seenCommands[c.Name] = true
		if c.Command == "" || c.Command != strings.TrimSpace(c.Command) || c.Evidence == "" || c.Evidence != strings.TrimSpace(c.Evidence) {
			return nil, ReasonManifestInvalid
		}
	}
	for _, override := range []struct{ name, value string }{
		{"test", prefs.Commands.Test}, {"build", prefs.Commands.Build}, {"lint", prefs.Commands.Lint}, {"format", prefs.Commands.Format},
	} {
		if override.value == "" {
			continue
		}
		found := false
		for _, c := range man.Commands {
			if c.Name == override.name && c.Command == override.value && strings.TrimSpace(c.Evidence) != "" {
				found = true
				break
			}
		}
		if !found {
			return nil, ReasonManifestInvalid
		}
	}

	for p, oldContent := range existing {
		newContent, present := proposed[p]
		if present && newContent == oldContent {
			continue
		}
		declared := false
		for _, note := range man.Notes {
			if noteMentionsPath(note, p) {
				declared = true
				break
			}
		}
		if !declared {
			return nil, ReasonConflictUndeclared
		}
	}

	cfg, loaded, lerr := board.LoadProject(repoDir)
	if lerr != nil || len(loaded) == 0 {
		return nil, ReasonInvalidConfig
	}
	boardFound := false
	for _, lb := range loaded {
		if !lb.Valid() {
			return nil, ReasonInvalidConfig
		}
		if lb.Ref.ID == man.Board {
			boardFound = true
		}
	}
	if !boardFound || man.Integration != cfg.Integration {
		return nil, ReasonInvalidConfig
	}
	templates := template.LoadDir(repoDir)
	if len(templates) == 0 {
		return nil, ReasonInvalidConfig
	}
	for _, lt := range templates {
		if !lt.Valid() {
			return nil, ReasonInvalidConfig
		}
	}

	paths := make([]string, 0, len(proposed))
	for p := range proposed {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if !strings.HasSuffix(p, ".sh") {
			continue
		}
		if cerr := m.cfg.CheckScript(filepath.Join(repoDir, filepath.FromSlash(p))); cerr != nil {
			return nil, ReasonBashSyntax
		}
	}

	candidates := workflowSecretCandidates(repoDir)
	if len(candidates) > 0 {
		manifestText := string(mdata)
		for _, candidate := range candidates {
			if strings.Contains(manifestText, candidate) {
				return nil, ReasonSecretDetected
			}
			for _, p := range paths {
				if strings.Contains(proposed[p], candidate) {
					return nil, ReasonSecretDetected
				}
			}
		}
	}

	files := make([]SetupFile, 0, len(paths))
	for _, p := range paths {
		files = append(files, SetupFile{Path: p, Content: proposed[p]})
	}
	commands := append([]SetupCommand{}, man.Commands...)
	notes := append([]string{}, man.Notes...)
	return &Proposal{
		Board:       man.Board,
		Integration: man.Integration,
		Commands:    commands,
		Files:       files,
		Notes:       notes,
	}, ""
}

func walkProposed(dir, relPrefix string, out map[string]string, total *int) string {
	entries, err := readDirFS(dir)
	if err != nil {
		return ReasonInvalidFile
	}
	for _, entry := range entries {
		rel := relPrefix + "/" + entry.Name()
		if err := checkSafeRel(rel); err != nil {
			return ReasonInvalidFile
		}
		full := filepath.Join(dir, entry.Name())
		fi, err := lstatFS(full)
		if err != nil {
			return ReasonInvalidFile
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return ReasonInvalidFile
		}
		if fi.IsDir() {
			if reason := walkProposed(full, rel, out, total); reason != "" {
				return reason
			}
			continue
		}
		if !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
			return ReasonInvalidFile
		}
		data, err := readFileFS(full)
		if err != nil {
			return ReasonInvalidFile
		}
		if !utf8.Valid(data) || *total+len(data) > maxTotalBytes {
			return ReasonInvalidFile
		}
		*total += len(data)
		out[rel] = string(data)
	}
	return ""
}

var (
	secretKeyRe  = regexp.MustCompile(`(?i)(secret|token|password|passwd|api[-_]?key)`)
	ghpRe        = regexp.MustCompile(`ghp_[A-Za-z0-9]+`)
	githubPatRe  = regexp.MustCompile(`github_pat_[A-Za-z0-9_]+`)
	akiaRe       = regexp.MustCompile(`AKIA[0-9A-Z]{16}`)
	privateKeyRe = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
)

func workflowSecretCandidates(repoDir string) []string {
	workflows := filepath.Join(repoDir, ".github", "workflows")
	info, err := lstatFS(workflows)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil
	}
	entries, err := readDirFS(workflows)
	if err != nil {
		return nil
	}
	var candidates []string
	add := func(s string) {
		if len(s) >= 8 && !strings.Contains(s, "${{") {
			candidates = append(candidates, s)
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
			continue
		}
		full := filepath.Join(workflows, name)
		fi, lerr := lstatFS(full)
		if lerr != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			continue
		}
		data, rerr := readFileFS(full)
		if rerr != nil {
			continue
		}
		var root yaml.Node
		if yerr := yaml.Unmarshal(data, &root); yerr == nil {
			walkYAML(&root, "", func(key, value string) {
				if key != "" && secretKeyRe.MatchString(key) {
					add(value)
				}
			})
		}
		text := string(data)
		for _, re := range []*regexp.Regexp{ghpRe, githubPatRe, akiaRe, privateKeyRe} {
			for _, match := range re.FindAllString(text, -1) {
				add(match)
			}
		}
	}
	return candidates
}

func walkYAML(n *yaml.Node, key string, visit func(key, value string)) {
	if n == nil {
		return
	}
	switch n.Kind {
	case yaml.DocumentNode:
		for _, child := range n.Content {
			walkYAML(child, "", visit)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			v := n.Content[i+1]
			if v.Kind == yaml.ScalarNode {
				visit(k, v.Value)
			} else {
				walkYAML(v, k, visit)
			}
		}
	case yaml.SequenceNode:
		for _, child := range n.Content {
			walkYAML(child, key, visit)
		}
	case yaml.ScalarNode:
		visit(key, n.Value)
	}
}
