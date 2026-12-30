---
sidebar_position: 8
---

# Developing a skill

A skill tells an agent how to do one kind of work with osapi. The osapi binary
embeds each skill. The binary is the only source of a skill.

## Where the skills are

The skills are in `internal/skills/resources/`. Each skill is one directory:

```
internal/skills/resources/
  skills/                  the skills that osapi skill install installs
    osapi/
    osapi-extension/
    osapi-operations/
    osapi-sdk/
  dev-skills/              the skills for a person who changes osapi
    build-a-behavior/
      SKILL.md             the frontmatter and the procedure
      references/          files that the procedure sends the agent to
      evals/               the requests that measure the skill, and run.sh
    break-a-behavior/      attacks the root declarations of a behavior
    build-a-command/
    build-a-dsl/           what the three DSLs share, and how to add a DSL
    build-a-reconciler/
    build-a-sink/
    build-a-vault/
    build-an-endpoint/
```

`internal/skills` embeds all of `resources/`. It also has the code that installs
the skills (`osapi skill install`) and serves them (`osapi skill`).

- `osapi skill install` writes each skill in `skills/` into a repository. With
  `--check`, it writes nothing, and exits 1 when a file is not current.
- `osapi skill list` lists each skill. `osapi skill get --name <skill>` prints
  its `SKILL.md`, and `--reference <file>` prints one of its other files.

The name of each skill in `skills/` starts with `osapi`, because
`gohai skill install` writes its skills into the same directory. A skill of
osapi with the same name as a skill of gohai replaces that skill, and nothing
tells the user. `TestNamesStartWithOsapi` in `internal/skills` fails when the
name of a skill does not start with `osapi`.

A skill in `dev-skills/` is only for a checkout of osapi. `osapi skill install`
does not install it. The checkout has a short pointer at
`.claude/skills/<skill>/SKILL.md`. The pointer has the frontmatter of the skill,
so that agents find it. Its body tells the agent to run
`go run . skill get --name <skill>` and obey the output.

## When a skill changes

The embedded skills are how a person and an agent learn osapi. Thus a change to
osapi that adds or changes a command, a flag, a DSL option or a check updates
each skill that tells about it, in the same pull request. That includes the
skills that `osapi skill install` installs, not only the skills in
`dev-skills/`. Do not wait until a feature is complete. Write in the skill what
is not built yet, so that an agent stops there and does not build around it.

A skill in `skills/` links the docs page of each command that it names, in its
`references/pages.md`, as the skills of gohai do. `TestSkillsLinkTheirCommands`
in `cmd/` fails a skill that names a command in code and does not link its page.

## Change a skill

1. Edit the files under `internal/skills/resources/`. Do not edit the pointer in
   `.claude/skills/`, except when the frontmatter of the skill changes.
2. Keep `SKILL.md` a router. Its common tasks come first: a table of each task
   and its command with `--json`, which the agent runs with no discovery. The
   cost check measures the paths of `internal/skills/eval/budget.yaml`. Put the
   details in `references/`. The agent loads a reference only when a step sends
   it there.
3. Write in Simplified Technical English, as each page of osapi-io is written.
4. Run the tests of the package:

   ```bash
   mise exec -- go test -cover ./internal/skills/
   ```

   A test fails on a `SKILL.md` that has no `name` and `description`
   frontmatter, or whose `name` is not the name of its directory.

## Add a skill

1. Make a directory in `skills/` or in `dev-skills/`. Its name is the name of
   the skill.
2. Write `SKILL.md`. It starts with YAML frontmatter that has `name` and
   `description`. The tool of the agent uses the description to decide when to
   load the skill.
3. For a skill in `dev-skills/`, add the pointer in `.claude/skills/<skill>/`.
4. Run the tests of the package.

`just md-fmt` formats `internal/skills/resources/` too. It runs mdformat with
the `mdformat-frontmatter` plugin, which keeps the frontmatter of a `SKILL.md`.
Without the plugin, mdformat changes the frontmatter into a heading, and then
agents do not find the skill. Thus run `just md-fmt`, not mdformat alone.

## Measure a skill

`TestSkillsKeepTheirBudget` in `cmd/` measures what each skill in `skills/`
costs an agent: the bytes of its `SKILL.md` and of its references, and the steps
and the bytes of the path of each common task.
`internal/skills/eval/budget.yaml` has the budget of each skill and the path of
each task. Its comment tells the kinds of step. The test fails with the numbers
of each part that costs more than its budget. A change that makes a skill cost
more changes its budget in the same pull request, and the description tells why.
Run it with `-v` for the numbers:

```bash
mise exec -- go test -v -run 'TestRootTestSuite/TestSkillsKeepTheirBudget' ./cmd/
```

`just skill-trigger-eval` measures if the description of each skill in `skills/`
loads it. It installs the skills of the build in a temporary directory, and runs
each prompt of `internal/skills/eval/prompts.yaml` there in one `claude -p`
session, with only the Skill tool and no settings file of the user. Each skill
has prompts that must load it, and prompts that must not. The report gives each
prompt with the skills that loaded, the pass rate of each skill, and the cost.
Each session is a call of a model that you pay for, and its result can change
between two runs. Thus CI never runs it. `-budget` is the most that one session
can cost, in US dollars, and `-model` is the model of the sessions:

```bash
mise exec -- just skill-trigger-eval
mise exec -- just skill-trigger-eval -model opus -budget 0.50
```

The evals of a dev skill are in its `evals/` directory. Each eval is a request
that `run.sh` gives to a new agent session, in a scratch copy of the checkout.
Commands check the result. Nobody reads the result to check it.

```bash
internal/skills/resources/dev-skills/build-a-behavior/evals/run.sh        # each eval
internal/skills/resources/dev-skills/build-a-behavior/evals/run.sh motd   # one
```

When an eval fails, fix the skill or the CLI. Do not fix the output of the
session. Then run the eval again. The `README.md` of the evals lists each eval
and what it proves.
