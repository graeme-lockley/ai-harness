// Package onboarding proposes a harness setup for a repository in a disposable workspace.
package onboarding

import _ "embed"

//go:embed skill/SKILL.md
var skill string

// Skill returns the harness-owned onboarding skill embedded in the server binary.
func Skill() string { return skill }
