# Install

Install the skills of this binary into a repository.

The command writes the skills in this binary for each `--tool`, and the osapi
section of `AGENTS.md`, which names the commands and the skills. For claude, it
also writes a section in `CLAUDE.md` that imports `AGENTS.md`, unless
`CLAUDE.md` already imports it. It does not change text outside the osapi
sections.

Run it again after you upgrade osapi. It writes the skills again to agree with
the binary. It removes the files that an older version installed. Thus the agent
does not read a skill about operations that the binary does not have now.

With `--check`, it changes no file. It lists each file that is not current, and
exits 1 when there is one: run it in CI after each upgrade of osapi.

It prints each file and its status, then the steps to run next.

```bash
osapi skill install [flags]
```

## Examples

```bash
osapi skill install
osapi skill install --tool claude --tool codex
osapi skill install --path ./ops-repo --json
osapi skill install --tool claude,codex --check
```

## Result

The command prints:

```ansi
$ osapi skill install
[1;38;2;0;213;255mSkills:[0m
  [38;2;10;143;176mVersion:[0m  v1.4.0
  [38;2;10;143;176mTools:[0m    claude
  [38;2;10;143;176mCheck:[0m    no
  [38;2;10;143;176mChanged:[0m  6

[1;38;2;255;0;255mFiles (6):[0m
  [38;2;176;48;176mFILE                                                  [0m[38;2;176;48;176mSTATUS[0m
  .claude/skills/osapi/SKILL.md                         created
  .claude/skills/osapi/references/behaviors.md          created
  .claude/skills/osapi-operations/SKILL.md              created
  .claude/skills/osapi-operations/references/config.md  created
  AGENTS.md                                             created
  CLAUDE.md                                             updated

[1;38;2;255;209;0mNext (2):[0m
  [38;2;176;143;0mSTEP[0m
  commit the files that changed
  osapi skill install --tool claude --check, in CI after each upgrade of osapi
```

With `--json`, the command prints:

```json
{
  "version": "v1.4.0",
  "tools": ["claude"],
  "check": false,
  "changed": 6,
  "files": [
    {
      "path": ".claude/skills/osapi/SKILL.md",
      "status": "created"
    },
    {
      "path": ".claude/skills/osapi/references/behaviors.md",
      "status": "created"
    },
    {
      "path": ".claude/skills/osapi-operations/SKILL.md",
      "status": "created"
    },
    {
      "path": ".claude/skills/osapi-operations/references/config.md",
      "status": "created"
    },
    {
      "path": "AGENTS.md",
      "status": "created"
    },
    {
      "path": "CLAUDE.md",
      "status": "updated"
    }
  ],
  "next": [
    {
      "step": "commit the files that changed"
    },
    {
      "step": "osapi skill install --tool claude --check, in CI after each upgrade of osapi"
    }
  ]
}
```

## Flags

| Flag      | Description                                                                              | Default |
| --------- | ---------------------------------------------------------------------------------------- | ------- |
| `--check` | Change no file: list each file that is not current, and exit 1 when there is one         |         |
| `--path`  | The repository to install into; the current directory without it                         | `.`     |
| `--tool`  | Agent tool to install for: claude, codex (repeatable); claude without it (claude, codex) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
