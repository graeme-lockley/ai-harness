package docsguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func toolsSection(t *testing.T, rel, doc, name string) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	start := -1
	for i, line := range lines {
		if line == "## "+name {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("%s: missing ## %s section", rel, name)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

func toolsTable(t *testing.T, name, section, header string) [][]string {
	t.Helper()
	lines := strings.Split(section, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == header {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("%s: missing table header %q", name, header)
	}
	if start+1 >= len(lines) || !toolsSeparatorLine(lines[start+1]) {
		t.Fatalf("%s: table header %q is not followed by a separator row", name, header)
	}
	var rows [][]string
	for i := start + 2; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "|") {
			break
		}
		rows = append(rows, toolsTableCells(line))
	}
	if len(rows) == 0 {
		t.Fatalf("%s: table %q has no rows", name, header)
	}
	return rows
}

func toolsTableCells(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' && i+1 < len(line) && line[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if line[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(line[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

func toolsSeparatorLine(line string) bool {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") {
		return false
	}
	cells := toolsTableCells(line)
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		if cell == "" || strings.Trim(cell, "-: ") != "" {
			return false
		}
	}
	return true
}

func toolsBacktickSpans(t *testing.T, name, text string) []string {
	t.Helper()
	parts := strings.Split(text, "`")
	if len(parts)%2 == 0 {
		t.Fatalf("%s: unbalanced backticks in %q", name, text)
	}
	var spans []string
	for i := 1; i < len(parts); i += 2 {
		spans = append(spans, parts[i])
	}
	return spans
}

func toolsSingleBacktick(t *testing.T, name, cell string) string {
	t.Helper()
	spans := toolsBacktickSpans(t, name, cell)
	if len(spans) != 1 || strings.TrimSpace(cell) != "`"+spans[0]+"`" {
		t.Fatalf("%s: cell %q must be exactly one backticked token", name, cell)
	}
	return strings.TrimSpace(spans[0])
}

func toolsFlagsCell(t *testing.T, name, cell string) []string {
	t.Helper()
	if cell == "—" {
		return nil
	}
	spans := toolsBacktickSpans(t, name, cell)
	if len(spans) == 0 {
		t.Fatalf("%s: flags cell %q must be — or backticked flags", name, cell)
	}
	parts := strings.Split(cell, "`")
	var outside strings.Builder
	for i := 0; i < len(parts); i += 2 {
		outside.WriteString(parts[i])
	}
	if strings.Trim(strings.TrimSpace(outside.String()), ", ") != "" {
		t.Errorf("%s: flags cell %q has text outside backticks", name, cell)
	}
	var flags []string
	for _, span := range spans {
		tok := strings.TrimSpace(span)
		if len(strings.Fields(tok)) != 1 || !strings.HasPrefix(tok, "-") {
			t.Errorf("%s: flags cell %q has non-flag token %q", name, cell, tok)
			continue
		}
		flags = append(flags, tok)
	}
	return flags
}

func toolsFlagShapedTokens(t *testing.T, name, section string) []string {
	t.Helper()
	var flags []string
	for _, span := range toolsBacktickSpans(t, name, section) {
		for _, field := range strings.Fields(span) {
			field = strings.Trim(field, "(),.;:")
			if strings.HasPrefix(field, "-") {
				flags = append(flags, field)
			}
		}
	}
	return flags
}

func toolsCollapsed(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func toolsStringLit(t *testing.T, expr ast.Expr) string {
	t.Helper()
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		t.Fatalf("expected string literal, got %T", expr)
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		t.Fatalf("unquote %s: %v", lit.Value, err)
	}
	return s
}

func harnessSurfaceSource(t *testing.T) (map[string]string, map[string]map[string]bool) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/harness/main.go", read(t, "cmd/harness/main.go"), 0)
	if err != nil {
		t.Fatalf("parse cmd/harness/main.go: %v", err)
	}
	usage := map[string]string{}
	flags := map[string]map[string]bool{}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, ident := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				switch ident.Name {
				case "commandUsage":
					lit, ok := vs.Values[i].(*ast.CompositeLit)
					if !ok {
						t.Fatal("commandUsage is not a composite literal")
					}
					for _, elt := range lit.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							t.Fatal("commandUsage entry is not key: value")
						}
						usage[toolsStringLit(t, kv.Key)] = toolsStringLit(t, kv.Value)
					}
				case "commandFlags":
					lit, ok := vs.Values[i].(*ast.CompositeLit)
					if !ok {
						t.Fatal("commandFlags is not a composite literal")
					}
					for _, elt := range lit.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							t.Fatal("commandFlags entry is not key: value")
						}
						key := toolsStringLit(t, kv.Key)
						inner, ok := kv.Value.(*ast.CompositeLit)
						if !ok {
							t.Fatalf("commandFlags[%s] is not a composite literal", key)
						}
						set := map[string]bool{}
						for _, fe := range inner.Elts {
							fkv, ok := fe.(*ast.KeyValueExpr)
							if !ok {
								t.Fatalf("commandFlags[%s] entry is not key: value", key)
							}
							fname := toolsStringLit(t, fkv.Key)
							id, ok := fkv.Value.(*ast.Ident)
							if !ok || (id.Name != "true" && id.Name != "false") {
								t.Fatalf("commandFlags[%s][%s] is not a bool literal", key, fname)
							}
							set[fname] = id.Name == "true"
						}
						flags[key] = set
					}
				}
			}
		}
	}
	if len(usage) == 0 || len(flags) == 0 {
		t.Fatalf("parsed empty harness surface: %d commands, %d flag sets", len(usage), len(flags))
	}
	return usage, flags
}

func harnessFormsFromUsage(t *testing.T, usage map[string]string) []string {
	t.Helper()
	forms := map[string]bool{}
	for base, text := range usage {
		sawLine := false
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimPrefix(strings.TrimSpace(line), "Usage: ")
			if !strings.HasPrefix(trimmed, "harness ") {
				continue
			}
			sawLine = true
			fields := strings.Fields(strings.TrimPrefix(trimmed, "harness "))
			if len(fields) == 0 || fields[0] != base {
				t.Errorf("commandUsage[%q] line names %v, want command %q", base, fields, base)
				continue
			}
			var subs []string
			for _, field := range fields[1:] {
				if strings.HasPrefix(field, "-") || strings.HasPrefix(field, "[") || strings.HasPrefix(field, "<") {
					break
				}
				for _, alt := range strings.Split(field, "|") {
					alt = strings.Trim(alt, "[]()")
					if alt != "" {
						subs = append(subs, alt)
					}
				}
			}
			if len(subs) == 0 {
				forms[base] = true
				continue
			}
			for _, sub := range subs {
				forms[base+" "+sub] = true
			}
		}
		if !sawLine {
			t.Errorf("commandUsage[%q] has no harness usage line", base)
		}
	}
	formsList := make([]string, 0, len(forms))
	for form := range forms {
		formsList = append(formsList, form)
	}
	sort.Strings(formsList)
	return formsList
}

func harnessFormFlags(codeFlags map[string]map[string]bool, form string) map[string]bool {
	switch {
	case form == "agents set", form == "health", form == "project add", form == "card submit":
		return map[string]bool{}
	case strings.HasPrefix(form, "session "):
		return codeFlags["session"]
	default:
		return codeFlags[form]
	}
}

func TestToolsReferencePinsHarnessSurface(t *testing.T) {
	doc := read(t, "docs/tools.md")
	section := toolsSection(t, "docs/tools.md", doc, "harness")
	usage, codeFlags := harnessSurfaceSource(t)
	forms := harnessFormsFromUsage(t, usage)
	rows := toolsTable(t, "docs/tools.md ## harness", section, "| Command | Arguments | Flags | Purpose |")

	rowFlags := map[string][]string{}
	for _, row := range rows {
		if len(row) != 4 {
			t.Errorf("docs/tools.md harness table row has %d cells, want 4: %v", len(row), row)
			continue
		}
		key := toolsSingleBacktick(t, "docs/tools.md harness command cell", row[0])
		if _, dup := rowFlags[key]; dup {
			t.Errorf("docs/tools.md harness table has duplicate row %q", key)
		}
		rowFlags[key] = toolsFlagsCell(t, "docs/tools.md harness flags for "+key, row[2])
		if strings.TrimSpace(row[1]) == "" || strings.TrimSpace(row[3]) == "" {
			t.Errorf("docs/tools.md harness row %q has empty arguments or purpose", key)
		}
	}

	expected := map[string]bool{"help": true}
	for _, form := range forms {
		expected[form] = true
	}
	for form := range expected {
		if _, ok := rowFlags[form]; !ok {
			t.Errorf("docs/tools.md harness table is missing row %q", form)
		}
	}
	for key := range rowFlags {
		if !expected[key] {
			t.Errorf("docs/tools.md harness table has unexpected row %q", key)
		}
	}

	for key, got := range rowFlags {
		allowed := harnessFormFlags(codeFlags, key)
		for _, flag := range got {
			if _, ok := allowed[flag]; !ok {
				t.Errorf("docs/tools.md harness row %q lists flag %q not accepted by that form", key, flag)
			}
		}
	}
	for key, flags := range codeFlags {
		for flag := range flags {
			found := false
			for form, rowFl := range rowFlags {
				if form != key && !strings.HasPrefix(form, key+" ") {
					continue
				}
				for _, got := range rowFl {
					if got == flag {
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if !found {
				t.Errorf("docs/tools.md harness table never documents %s flag %q", key, flag)
			}
		}
	}
	for key := range usage {
		found := false
		for form := range rowFlags {
			if form == key || strings.HasPrefix(form, key+" ") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("docs/tools.md harness table has no rows for command %q", key)
		}
	}

	allowedAny := map[string]bool{"--addr": true, "-h": true, "--help": true, "--": true}
	for _, flags := range codeFlags {
		for name := range flags {
			allowedAny[name] = true
		}
	}
	for _, tok := range toolsFlagShapedTokens(t, "docs/tools.md ## harness", section) {
		if !allowedAny[tok] {
			t.Errorf("docs/tools.md ## harness backticked flag %q is not accepted by harness", tok)
		}
	}

	flat := toolsCollapsed(section)
	for _, needle := range []string{
		"HARNESS_ADDR",
		"127.0.0.1:8741",
		"HARNESS_PROJECT",
		"HARNESS_BOARD",
		"HARNESS_REQUIREMENTS",
		"HARNESS_CARD",
		"HARNESS_FACTS",
		"`harness help <command>`",
		"no harness config file",
		"requirements JSON",
		"`branch check` returns 0 when the branch rebases cleanly onto origin/main, 1 when it conflicts and 2 when it cannot check",
		"`card check` returns 0 when every gate is met (`ok`), 1 when gates are unmet and 2 when it cannot check",
		"`0` success",
		"`1` command, git or server error",
		"`2` usage error or cannot check",
	} {
		if !strings.Contains(flat, needle) {
			t.Errorf("docs/tools.md ## harness: missing %q", needle)
		}
	}
}

func serverFlagNames(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "cmd/server/main.go", read(t, "cmd/server/main.go"), 0)
	if err != nil {
		t.Fatalf("parse cmd/server/main.go: %v", err)
	}
	names := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Name != "fs" {
			return true
		}
		switch sel.Sel.Name {
		case "String", "Int", "Int64", "Uint", "Float64", "Bool", "Duration", "Var":
			if len(call.Args) > 0 {
				lit, ok := call.Args[0].(*ast.BasicLit)
				if ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						names[s] = true
					}
				}
			}
		}
		return true
	})
	list := make([]string, 0, len(names))
	for name := range names {
		list = append(list, name)
	}
	sort.Strings(list)
	if len(list) == 0 {
		t.Fatal("parsed no flag.FlagSet flags from cmd/server/main.go")
	}
	return list
}

func TestToolsReferencePinsServerSurface(t *testing.T) {
	doc := read(t, "docs/tools.md")
	section := toolsSection(t, "docs/tools.md", doc, "harness-server")
	flags := serverFlagNames(t)
	rows := toolsTable(t, "docs/tools.md ## harness-server", section, "| Flag | Type | Default | Meaning |")

	registered := map[string]bool{}
	for _, name := range flags {
		registered[name] = true
	}
	seen := map[string]int{}
	for _, row := range rows {
		if len(row) != 4 {
			t.Errorf("docs/tools.md server table row has %d cells, want 4: %v", len(row), row)
			continue
		}
		tok := toolsSingleBacktick(t, "docs/tools.md server flag cell", row[0])
		if !strings.HasPrefix(tok, "-") || strings.HasPrefix(tok, "--") {
			t.Errorf("docs/tools.md server flag %q must use a single dash", tok)
			continue
		}
		name := strings.TrimPrefix(tok, "-")
		if !registered[name] {
			t.Errorf("docs/tools.md server table has unknown flag %q", tok)
			continue
		}
		seen[name]++
		for i, cell := range row[1:] {
			if strings.TrimSpace(cell) == "" {
				t.Errorf("docs/tools.md server row %q has empty column %d", tok, i+1)
			}
		}
	}
	for _, name := range flags {
		if seen[name] != 1 {
			t.Errorf("docs/tools.md server table row for -%s appears %d times, want 1", name, seen[name])
		}
	}

	allowedAny := map[string]bool{}
	for _, name := range flags {
		allowedAny["-"+name] = true
		allowedAny["--"+name] = true
	}
	for _, tok := range toolsFlagShapedTokens(t, "docs/tools.md ## harness-server", section) {
		if !allowedAny[tok] {
			t.Errorf("docs/tools.md ## harness-server backticked flag %q is not accepted by harness-server", tok)
		}
	}

	flat := toolsCollapsed(section)
	for _, needle := range []string{
		"no positional arguments",
		"one or two leading dashes",
		"-flag value or -flag=value",
		"SYSTEM_HOME",
		"$SYSTEM_HOME/server.yaml",
		"`models`, `agents` and `session_idle`",
		"override",
		"`0` normal shutdown or accepted restart request",
		"`1` startup or runtime failure",
		"`2` flag or validation failure",
		"`harness-server __restart-updater <spec-path>`",
		"$SYSTEM_HOME/logs/restart.log",
		"exactly one spec path",
		"exits 0 on success or 1 on failure",
	} {
		if !strings.Contains(flat, needle) {
			t.Errorf("docs/tools.md ## harness-server: missing %q", needle)
		}
	}
}

func TestToolsReferenceCoversRunnerUIAndIsLinked(t *testing.T) {
	doc := read(t, "docs/tools.md")

	runner := toolsCollapsed(toolsSection(t, "docs/tools.md", doc, "harness-runner"))
	for _, needle := range []string{
		"takes no flags or positional arguments",
		"no harness config file",
		".pi/skills",
		"Pi owns its own config",
		"`HARNESS_RUNNER_URL`",
		"`HARNESS_RUNNER_TOKEN`",
		"`HARNESS_RUN_ID`",
		"`HARNESS_PI`",
		"`HARNESS_RUNNER_MODE`",
		"default `pi`",
		"`session` selects long-lived project-session mode; unset or any other value selects one-shot mode",
		"`0` normal completion, including a Pi failure reported as a run result and a normal session end",
		"`1` startup, connect or authentication failure, or session connection loss without a normal end",
	} {
		if !strings.Contains(runner, needle) {
			t.Errorf("docs/tools.md ## harness-runner: missing %q", needle)
		}
	}

	ui := toolsCollapsed(toolsSection(t, "docs/tools.md", doc, "harness-ui"))
	for _, needle := range []string{
		"takes no flags or positional arguments",
		"no harness config file",
		"`PORT`",
		"default `8742`",
		"`HARNESS_ADDR`",
		"default `127.0.0.1:8741`",
		"binds `127.0.0.1`",
		"serves the embedded page assets",
		"`/api/*` to `http://$HARNESS_ADDR`",
		"`/ws/*` to `ws://$HARNESS_ADDR`",
		"no application-defined exit code",
		"startup failures exit nonzero from Bun",
	} {
		if !strings.Contains(ui, needle) {
			t.Errorf("docs/tools.md ## harness-ui: missing %q", needle)
		}
	}

	readme := read(t, "docs/README.md")
	readmeRow := false
	for _, line := range strings.Split(readme, "\n") {
		if strings.Contains(line, "**[Executables reference](tools.md)**") {
			readmeRow = true
			if !strings.Contains(line, "| Accepted |") {
				t.Errorf("docs/README.md: Executables reference row status is not Accepted: %s", line)
			}
		}
	}
	if !readmeRow {
		t.Error("docs/README.md: missing Executables reference row linking tools.md")
	}

	cmap := read(t, "docs/codebase-map.md")
	links := toolsSection(t, "docs/codebase-map.md", cmap, "Links")
	if !strings.Contains(links, "[Executables reference](tools.md)") {
		t.Error("docs/codebase-map.md: missing Links entry to tools.md")
	}
	ownerRow := false
	for _, line := range strings.Split(cmap, "\n") {
		if strings.HasPrefix(line, "| `cmd/harness` |") {
			ownerRow = true
			if !strings.Contains(line, "harness help <command>") {
				t.Error("docs/codebase-map.md: cmd/harness owner row does not name harness help <command>")
			}
		}
	}
	if !ownerRow {
		t.Error("docs/codebase-map.md: missing cmd/harness owner row")
	}
}
