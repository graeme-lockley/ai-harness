---
name: harness-onboarding
description: >-
  Inspect an untrusted repository statically and propose a self-contained
  .ai-harness setup scaffold without executing repository code or copying secrets.
---

# Harness onboarding

You are running once in a disposable setup workspace containing a clone of the target
repository in `repo/`. Your job is to propose a self-contained `.ai-harness/` scaffold and a
structured manifest. The proposal is reviewed by the operator before anything is committed,
pushed or registered. Never commit, push, create branches, register a project or write outside
the temporary setup workspace.

## Inspect only — never execute repository code

Static inspection only. Do **not** execute repository scripts, task runners, package installs,
builds, tests, formatters, linters or GitHub workflows. Do not run `make`, `npm`, `bun`, `go`,
`cargo`, `pytest`, shell scripts from the repository or any command inferred from it. Read
files to infer commands instead. The only commands you may run are ordinary read-only file
inspection tools.

## What to read

Read the repository's manifests and layout, including when present:

- ecosystem manifests and lockfiles: `go.mod`, `package.json`, `pyproject.toml`, `Cargo.toml`, `Makefile`, lockfiles;
- test, lint, build and format configuration (`pytest.ini`, `tox.ini`, `eslint`/`prettier`
  config, `tsconfig.json`, `rustfmt.toml`, `golangci-lint` config, CI task files);
- `.github/workflows/*` for the commands the project itself runs in CI;
- a root `action.yml` or `action.yaml` when the repository is itself a GitHub Action;
- documentation, `AGENTS.md` and contributing guides for conventions and local commands.

Infer a command only from explicit static evidence in those files, and record the exact
evidence (file path and quoted line or snippet) for every inferred command.

Never invent a command or guess one that the repository does not document or configure.

## Never copy secrets

Never copy secret values, tokens, passwords, API keys or environment dumps from workflow
files, configuration or anywhere else into generated files, manifest notes or logs. Do not
quote workflow `env` values, credential-looking literals or private keys. Refer to a secret by
its key name only when needed.

## Preserve existing harness files

Never silently overwrite an existing `.ai-harness/` file whose content you would change. Name
every pre-existing `.ai-harness/` path whose content differs from your proposal verbatim in the
manifest `notes` array so the proposal reports the conflict. Do not delete or rename tracked
files outside `.ai-harness/`.

## Generate a self-contained scaffold

Write only regular UTF-8 files under `.ai-harness/` (plus the manifest described below). Use
forward-slash relative paths. Do not create symlinks. Generate a self-contained harness
scaffold adapted to the detected stack:

- `.ai-harness/harness.yaml` with valid `integration` and board list;
- `.ai-harness/boards/<id>.board.yaml` following this harness's delivery-column structure
  (`plan`, human release, `deps`, `branch`, `build` + QC, `rebase`, `review`, `pr`, `land`),
  adapted to the detected stack and with valid columns, prompts and gates;
- `.ai-harness/templates/story.md` with valid sections, fields and checklist boxes;
- `.ai-harness/prompts/*.md` for the board's agent columns; prompts must be self-contained and
  must never assume the target repository has this repository's `.pi/skills`;
- `.ai-harness/gates/*.sh` POSIX `sh`/`bash` scripts that pass `bash -n`; never execute them;
- optional project README under `.ai-harness/README.md`.

The board and gate scripts must use only commands supported by the evidence you recorded.

## Honour operator preferences

The prompt carries operator preferences: a `board` id (default `build`), an `integration`
philosophy (`branch` or `main`) and optional command overrides for `test`, `build`, `lint` and
`format`. Honour them in the generated harness and manifest. Every command override must appear
unchanged in the manifest with non-empty evidence.

## Manifest — write it last

Write the structured manifest last, at the path named in the prompt
(`repo/.harness/setup-proposal.json`). It is strict JSON, at most 64 KiB, with no extra fields:

```json
{
  "board": "build",
  "integration": "branch",
  "commands": [
    {"name": "test", "command": "go test ./...", "evidence": "Makefile: test target"}
  ],
  "notes": []
}
```

`board` and `integration` must match the generated `.ai-harness/harness.yaml`. Command names
are unique and limited to `test`, `build`, `lint` and `format`; `command` and `evidence` must
be non-empty trimmed text. List every changed pre-existing `.ai-harness/` path in `notes`.
