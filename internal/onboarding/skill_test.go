package onboarding

import (
	"strings"
	"testing"
)

func TestSkill_EmbeddedAndStatesSafetyRules(t *testing.T) {
	text := Skill()
	if text == "" {
		t.Fatal("embedded skill is empty")
	}
	flat := strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"Do **not** execute repository scripts",
		"Static inspection only",
		"`go.mod`, `package.json`, `pyproject.toml`, `Cargo.toml`, `Makefile`",
		"`.github/workflows/*`",
		"`action.yml` or `action.yaml`",
		"record the exact",
		"Never invent a command",
		"Never copy secret values, tokens, passwords, API keys",
		"Never silently overwrite an existing `.ai-harness/` file",
		"manifest `notes` array",
		"`.ai-harness/harness.yaml`",
		"`.ai-harness/boards/<id>.board.yaml`",
		"`.ai-harness/templates/story.md`",
		"`.ai-harness/prompts/*.md`",
		"`.ai-harness/gates/*.sh`",
		"must never assume the target repository has this repository's `.pi/skills`",
		"POSIX `sh`/`bash` scripts that pass `bash -n`; never execute them",
		"Honour operator preferences",
		"Every command override must appear",
		"write it last",
		"no extra fields",
	} {
		if !strings.Contains(flat, strings.Join(strings.Fields(want), " ")) {
			t.Errorf("embedded onboarding skill missing %q", want)
		}
	}
}
