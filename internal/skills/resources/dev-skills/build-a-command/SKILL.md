---
name: build-a-command
description: >-
  Build or change a group of local commands, the typed definition under
  internal/cli/commands/<group>/ of osapi commands that run in the CLI process
  and call no API, such as osapi controller token generate. Use when asked to add or change
  a local command, to move a hand-written command under cmd/ to the command DSL,
  when osapi dsl command validate, TestRefusals or TestCommandShape fails, or to
  decide whether a command is a local command, an endpoint or a behavior. Not
  for a command that calls the API: the build-an-endpoint and build-a-behavior
  skills cover those.
---

# Build a command

A local command runs in the CLI process. It calls no API. Examples are
`osapi controller token generate` and `osapi controller role list`. A group of
local commands is one directory, `internal/cli/commands/<group>/`, plus one
import in `internal/cli/commands/all`. The DSL is in `internal/cli/command`.

This skill gives a procedure and decisions. It is not a catalog. The binary
tells you about the DSL:

- `dsl command spec get` tells each part of the DSL, what it does and when to
  use it.
- `dsl command validate --help` tells each rule, with its fix. Each failure also
  ends with its fix.
- `dsl command list` tells each command of the binary, and the layer that made
  it. `dsl command get --name <group>` tells the commands, the flags and the
  refused inputs of a group.

Ask these tools. Do not use your memory. If a tool and this skill do not agree,
the tool is correct.

The DSL makes the cobra command, the flags, the help, the page and the checks of
each method. The method is a typed function. If the work needs a part that
`dsl command spec get` does not list, stop and say so. That is a platform
change, and a person decides it. Do not add code around it.

The design is `components/osapi/commands.md` in osapi-io/specs. Read it first.

## Local command, endpoint or behavior

| The command                                                                          | It is                                                                                   |
| ------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------- |
| Runs on the machine of the person, with no API: the config, a file, a token          | A local command: this skill                                                             |
| Calls the API for work on the controller: the registry, the job queue, the audit log | An endpoint: use the build-an-endpoint skill                                            |
| Calls the API for work on a host                                                     | A behavior: use the build-a-behavior skill                                              |
| Runs for a long time and stops on a signal, such as `controller start`               | A local command, made with `command.Process`: this skill. "The rules to keep" tells how |

## Find what you need

| Question                                                                                                                      | Ask                                                        |
| ----------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| Each part of the DSL, what it does and when to use it                                                                         | `go run . dsl command spec get`                            |
| What a `Deps` can take, such as `avfs.VFS` or an interface, and how a test replaces each: memfs, fstest.MapFS, a mockgen mock | `go run . dsl command spec get`, under "What a Deps takes" |
| Each rule a definition must pass, with its fix                                                                                | `go run . dsl command validate --help`                     |
| Each command of the binary, and the layer that made it                                                                        | `go run . dsl command list`                                |
| The commands, flags and refused inputs of a group                                                                             | `go run . dsl command get --name <group>`                  |
| Whether a definition breaks a rule                                                                                            | `go run . dsl command validate`                            |
| A complete group                                                                                                              | `internal/cli/commands/token`                              |

## Types, not strings

A value of a closed set has a type, never a string:

- **The type of `pkg/sdk/types`**, when it has one.
  `go run . dsl command spec get` lists each under "Types for values", and
  `go run . sdk get --name <Type>` shows its values. The permissions
  (`types.Perm...`), the roles (`types.Role...`), the verbs (`types.Verb...`)
  and the targets (`types.TargetAll`, `types.TargetAny`) are constants there
  too.
- **A named type of the package**, in its `types.go`, with `Values()` and
  `Valid()`, for a closed set that only this package has.
- The field takes the rule `validate:"enum"`. `validate` refuses `oneof`.

Use the constant, never its string: `types.ContentRaw`, not `"raw"`.
`internal/dslcheck` fails on a string literal where a typed value goes, and on a
string in the API of a DSL that `internal/dslcheck/testdata/strings.txt` does
not list with its reason.

## Build a new group

1. Write it:
   `go run . dsl command create --name <group> --description "<one line>" --under <word>`,
   then `go generate ./internal/cli/commands/all`. `--under` is the word of the
   root where the group runs: `controller`, `agent` or `nats` for the process or
   the files of that component, or `dsl` for a command for authors. The group
   has a list and a get, an empty `Deps`, its types and the tests of its
   methods. It builds, validates and passes its tests before you change it.
2. Change it in this order: `types.go`, `deps.go`, `methods.go`, then
   `<group>.go`. Decide each method with the user first. "Decide first" below
   has the questions.
3. When `Deps` gets its first field, give it with `command.Provide` in
   `cmd/commands.go`, as the token group does. Add a `mocks/` package for the
   tests. While `Deps` is empty, the CLI needs no wiring.
4. Run `go generate ./internal/cli/commands/all` and
   `mise exec -- just cli-docs-generate`.
5. When the group is not under `dsl`, name it in a skill that a user installs.
   Use a reference of `osapi-operations` or `osapi` in
   `internal/skills/resources/skills/`, with its `--json` use. Put it in the
   reference of its subject, such as `references/config.md` for a command of the
   config. Without it, `TestSkillsTeachEachGroup` in `cmd/root_test.go` fails
   with `no skill that a user installs names it`. Then run `go test ./cmd/`. A
   group under `dsl` is for authors, and the test does not require it.

## Move a hand-written command

1. Before you change the command, save its help:
   `go run . <command> --help --json`.
2. Write the definition. Each flag of the old command is a field of the input,
   with its json name, its `short` tag, its `doc` and its `validate` tag. A
   check in the old command, such as a list of the roles that are allowed, is a
   validate rule now. Do not write the check in the handler; declare the rule.
3. Move the logic into `methods.go`, one function for each method. Each thing
   that the logic reads from the process, such as the config or a client, goes
   into `Deps` as an interface. Delete the output code: the output type prints
   the output. Tag the fields of the output type until it prints as the old
   command did. Tell the user each difference.
4. Delete the hand-written files from `cmd/`, and run
   `go generate ./internal/cli/commands/all`.
5. Compare the help with the saved help: the same flags, types, defaults and
   required flags. Tell the user each difference. Run
   `mise exec -- just cli-docs-generate`, and read the diff of each page.

## The rules to keep

- A command goes where it runs and what it touches. Its first word is one of
  `command.RootGroups`, each with its purpose: `controller`, `agent` or `nats`
  for the process or the files of that component on this host, `pki` for the
  keys and the TLS certificates of osapi on this host, `config` for the config
  that each component reads, `skill` for the skills in the binary, `sdk` for the
  Go SDK in the binary, `cluster` for the hosts of a cluster file over SSH,
  `snapshot` for a copy of the stores of osapi in NATS, `dsl` for the
  definitions of osapi, `extension` for an extension module of osapi, and
  `client` for a call to the API. A local command calls no API, so it is never
  under `client`. Only `install`, `uninstall`, `version` and `xbuild` are
  commands of the root. `osapi dsl command spec get` has the rules under
  "Root(word) and RootGroups", and `osapi dsl command validate` refuses a group
  that breaks them, under the rule `root`. A new word under `osapi` is a
  decision of the owner: ask, and do not add one.
- Each value is a flag. A command takes no positional argument.
- A value that is a secret, such as a token, has the type `secret.Value`
  (`internal/secret`), not `string`. Its flag takes `-` to read the value from
  standard input, or a reference, and refuses a value, which the shell history
  keeps. The handler reads it with `Reveal`. `TestSecretsAreTyped` in
  `internal/dslcheck` fails a `string` input whose name is on the audit
  denylist, such as `token`.
- The last word of each command is a verb or an action. A noun goes before the
  verb with `.Sub`, such as `dsl behavior method get`. Give the noun's command
  its help with `command.SubDoc("method", "...")`; validate fails a Sub without
  one.
- A command that stands alone, such as `osapi version`, is the method of a group
  with `command.Flat()`: the group adds no word, so the method is under the
  group's parent, the root or the words of `Under`. A command of the root is a
  leaf of `command.RootGroups`. Any other command is a verb or an action. Add a
  word to `command.Actions` only for a real action, never for a noun.
- Give each rule of each input field a `.Fails` input that breaks it: the input
  with the other fields valid and one value wrong. A required field needs one
  too, with the field empty. `TestRefusals` runs each one, and expects a usage
  error. You write the bad value, because a generator cannot know one for a
  custom rule.
- A rule that the standard tags cannot say is a custom rule. Declare it with
  `rule.Declare`, with its check and its message.
- `--json` prints the output of the method. Do not make a second shape for it.
- Give each method that prints a body a `.Prints(sample)` after the example that
  it shows: a value of its output type, in `samples.go` of the group, with each
  time in UTC. The CLI page shows the sample as the CLI prints it, and as JSON
  for `--json`. validate fails a method with no `.Prints`. A method with no body
  needs none: its page shows its one line for each example. A process needs a
  `.Logs(lines...)` after its example in place of `.Prints`: the lines that it
  writes at the info level when it starts, each a `command.LogLine`, copied from
  a real start. The CLI page shows them as the log handler writes them in a
  terminal, and as JSON for `--json`. validate fails a process with no `.Logs`.
- Give each example of a command that changes state, a `write` in `cliPolicies`,
  a `.Check` after it: a read command, its flags, and the fields of its `--json`
  output with their values. `.CheckFails` is a read that must fail after a
  delete, and `{out.<path>}` is a field of the example's own output. The
  integration gate fails a write example with no check, unless the method gives
  `.NoCheck(why)`.
- Declare how each command that changes something audits.
  `.Audits("key.rotate")` names each action that the handler writes with
  `audit.RecordLocal`. Give the group's `Deps` an `Audit` field, which
  `cmd/commands.go` gives as `localAudit`. `.NoAudit(why)` is only for a change
  that is not a state of osapi, such as a file of a checkout. A read
  (`command.ReadVerbs`) and a process declare neither. validate fails a change
  with neither, under the rule `audit`. `command.Run` fails a handler that
  records an action that its method does not declare, and a method with
  `.Audits` whose `Deps` gives no `Audit` recorder. Test each action with a
  mockgen Writer of `internal/audit/mocks`:
  `w.EXPECT().Write(gomock.Any(), audittest.Action("key.rotate"))` and
  `d.Audit = w.Write`. `TestAuditsTested` fails an action that no test of the
  package expects in this way.
- A command that runs until a signal, such as `nats start`, is
  `command.Process("start").Setup(fn)`. `internal/cli/commands/controllercmd` is
  a complete one:
  `command.Process("start").Flag("controller.api.port").Setup(Start)`. `fn` gets
  the command's context and the deps, makes each component and starts nothing,
  and returns `command.Running{Components, Cleanup}`. `command.Serve` starts
  them, waits until the context ends, then stops them with
  `context.WithoutCancel` and `command.ShutdownTimeout`. Never make a context of
  your own.
- A process's flags are config keys: `.Flag("agent.max_jobs")` makes
  `--agent-max-jobs`, with the key's type, default and doc. Give a key a default
  in `config.Defaults`, never in the flag. A setup that stops a part of its own
  after its components, such as the tracer of `controller start`, adds that stop
  with `command.Then`.
- A group that goes `Under` a command written by hand, such as `nats`, needs
  that command given to `AttachLocal` in `cmd/commands.go`. Without it, the
  definition makes a second command of that name, and a test fails.
- A check whose answer is its report, such as `config validate`, returns its
  output with `command.Fail()` when the check fails: the report prints, then the
  command exits 1, so a script or CI fails on it.
- The output type prints the output. Give each field the tags that it needs:
  `render`, `label`, `none`, `empty`, `prefix` and `table:"-"`, and a heading
  with `_ struct{} \`title:"..."\``. `osapi dsl command spec get\` has each tag.
- A list of long text, which a table cell cuts, is `table:"blocks"`: each item
  is its first field, then a paragraph for each other field (`label:"-"` for one
  with no label). A list whose items hold a list is `table:"sections"`: each
  item is a section headed by its first field.
- A method is its `Sub` and its name, so a group can have `get` and `spec get`.
  A noun gets a verb under it with `Sub`; a word goes into `command.Actions`
  only when no CRUD verb says what the command does.
- If the output type cannot print the output, change the output type first. A
  method that does a different thing with each value, such as a matrix, is two
  methods: a list and a get. A tree is a list of the row's own type. No command
  writes its own output, and the DSL has no way to.

## Decide first

Ask the user when the request does not tell you. Give your recommendation with
each question.

| Ask                                     | Answer becomes                                                                                                                         |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Does it call the API?                   | This skill, or build-an-endpoint or build-a-behavior                                                                                   |
| Is it a new command, or one that moves? | A move keeps the name, the flags and the output; tell the user each difference                                                         |
| Where does it go in the tree?           | Under the word of `command.RootGroups` where it runs, with `Under` and a `command.Parent` constant, such as `command.ParentController` |
| What does it read from the machine?     | A field of `Deps` for each: the config, the file system, a clock                                                                       |
| What does a person read at a shell?     | The tags of the output type, and its shape                                                                                             |

## Check it

```bash
go run . dsl command validate
go generate ./internal/cli/commands/all
mise exec -- just cli-docs-generate
go test ./internal/cli/... ./cmd/
mise exec -- just test
```

| Failure names                                                                                   | It means                                                                                                                                                     |
| ----------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `dsl command validate`, or `TestAllPublicTestSuite/TestValidate` in `internal/cli/commands/all` | A rule of the definition. The problem names the rule and ends with its fix                                                                                   |
| `TestRefusals`                                                                                  | A `.Fails` input does not give a usage error: it breaks no rule, or it breaks a rule of another field                                                        |
| `TestCommandShape`                                                                              | The last word of a command is not a verb or an action                                                                                                        |
| `go-generate-check`                                                                             | A `gen/` file is stale: run `go generate ./internal/cli/commands/all`                                                                                        |
| `cli-docs-gen-check`                                                                            | A CLI page is stale: run `mise exec -- just cli-docs-generate`                                                                                               |
| `is not given: add command.Provide` when a command runs                                         | The group's `Deps` has a field, and `cmd/commands.go` does not give it                                                                                       |
| `command-scaffold-check`                                                                        | A group that `dsl command create` writes no longer passes its tests: change `internal/cli/command/scaffold_files.go`, and run its golden test with `-update` |
| `the spec has no term for`                                                                      | A new option of the DSL has no entry in `internal/cli/command/spec.go`. Add one                                                                              |

Never edit a path that `dsl command spec get` lists under "Generated, never
edited". Change the definition and generate. Do not write CLI docs for a local
command.

When the change touches what the DSLs share, such as the spec and checks tables,
typed values and `command.KnownTags`, the permissions that the role rule reads,
`filegen.Writer` or the generated DSL pages, read the build-a-dsl skill first:
`osapi skill get --name build-a-dsl`.
