# Contributing

Thank you for your contribution to osapi.

## Before you start

- Read the [Code of Conduct](CODE_OF_CONDUCT.md). It applies to all
  communication in this repository.
- **Design pages.** The design pages of this repository are in
  [osapi-io/specs](https://github.com/osapi-io/specs), under
  `components/osapi/`. Read them before you change the behavior. When you change
  the behavior, change the design page in the same work. A design page in this
  repository becomes incorrect when the code changes. No check finds the
  difference.
- **Examine the work that exists.** Look for a pull request or an issue about
  the change. If you find one, use what it says in your work.
- **Keep each release compatible.** From v0.4.0, a release of osapi keeps what
  the last minor release gives its users, because a team builds its platform on
  a release
  ([ADR 0082](https://github.com/osapi-io/specs/blob/main/adr/0082-each-release-is-compatible-with-the-last-minor.md)).
  The rule covers the API, the SDK and the CLI commands with their flags and
  their `--json` output. It also covers the config keys, the cluster file, the
  join string, the NATS subjects and KV keys that components share, and the
  stored state. A form that a change removes or renames keeps working, with a
  warning, for one minor release. The next minor release removes it. A
  controller works with the agents of the last minor release. Stored state moves
  only through a migration. A form that no release has, such as a form that only
  `main` has, changes everywhere in one change, with no deprecated flag and no
  field for old callers. For a change to the API, open an issue first. Then the
  maintainers can discuss it before you do the work.

## The design of osapi

Read these pages in this order:

1. [Architecture][system-architecture]. The processes, where the state is, and
   the behaviors.
2. [Building an endpoint][building-an-endpoint]. The structure of an endpoint
   group, and what osapi makes from its definition.
3. [How a request runs][job-architecture]. Targets, the KV-first job, the
   dispatch in the agent, the statuses and broadcast.

In the same work, change the design page of each part that you change:

| When you change                                          | Change this page                  |
| -------------------------------------------------------- | --------------------------------- |
| `internal/controller/endpoint/`, its generators or rules | `components/osapi/endpoints.md`   |
| `internal/behavior/`, `internal/validation/rule/`        | `components/osapi/behaviors.md`   |
| an endpoint group under `internal/controller/endpoints/` | the page of that group            |
| a permission or a role                                   | `components/osapi/permissions.md` |

A change to a generator or to a rule is a change to the DSL, also when no person
asked for it. Change the page in the same work, and do not wait for a review to
find it.

## Prerequisites

Install the tools with [mise]:

```bash
mise install
```

- **[Go].** osapi is written in Go. The project supports the two latest major
  versions of Go. Use one of them.
- **[Node.js].** The runtime that builds the Docusaurus site and the React UI in
  `ui/`.
- **[Bun].** The JavaScript package manager and script runner for the Docusaurus
  site and the React UI.
- **[uv].** A Python package runner. `just md-fmt` uses it to run [mdformat]. It
  installs nothing into the repository.
- **[just].** The task runner. Use it to build, test and format. Without mise,
  install it with `brew install just`.
- **[NATS CLI].** Command-line tools for NATS. Use them to debug and monitor
  during development. Install them with `brew install nats-io/nats-tools/nats`.

### Coding agents

This repository works with any coding agent that reads `AGENTS.md`. `CLAUDE.md`
points to `AGENTS.md` and to the osapi-io constitution. Prepare your agent as
its documentation tells you. This repository does not need a plugin or an
extension.

Agents read the skills of this repository from `.claude/skills`.
`.agents/skills` is a link to that directory, for agents that read that path.

## Setup

Download the shared justfiles and install the dependencies:

```bash
just fetch
just deps
```

## Project structure

- **`cmd/`.** The root command, the wiring of the CLI, and the Cobra commands
  that no definition makes yet (`node agent`, `controller start`, `nats start`).
  Its tests check only what it composes: the tree of commands, for example that
  each command that runs on hosts has a `--target`, and the wiring, for example
  which commands of the tree read no config file, or that the install reads the
  file system of the process. A function with logic of its own goes in
  `internal/`, with its tests. Thus `.coverignore` leaves out `cmd/`.
- **`internal/cli/command/`.** The command DSL: a definition of a group of local
  commands, which run in the CLI and call no API, and the runtime of each
  generated command. The endpoint and behavior commands use its runtime too.
  `gen/` is the generator of the cobra commands.
- **`internal/cli/commands/`.** The groups of local commands, such as `token`.
  Each group is a directory, and its definition makes its commands, flags, help
  and pages. The `build-a-command` skill has the layout.
- **`internal/controller/`.** `controller.New` makes the controller process: the
  NATS connection, the REST API with each handler, the heartbeat and the
  watchers. A new API handler goes in `handlers.go`.
- **`internal/controller/api/`.** The Echo REST API. The handlers that target a
  node are under `node/{domain}/`. The handlers for the controller only are at
  the top level (`job/`, `health/`). Each domain has its own `gen/` with an
  OpenAPI spec. The combined spec is `internal/controller/api/gen/api.yaml`.
- **`internal/job/`.** The job domain types and the subject routes. `client/`
  holds the high-level operations.
- **`internal/agent/`.** The node agent: the consumer, handler and processor
  pipeline that runs jobs. `agent.Setup` makes the agent, with the provider of
  each area for the platform of the host. A new provider goes in `providers.go`,
  and its registration in `buildRegistry` in `setup.go`.
- **`internal/provider/`.** The implementations of the operations, in groups by
  category, then by domain.
- **`internal/config/`.** The configuration from `osapi.yaml`, read with Viper.
- **`internal/telemetry/`.** Traces, metrics, and the metrics that the agent
  records about itself.
- **`internal/controller/notify/`.** The system that sends notifications about
  conditions.
- **`internal/behaviors/`.** The behaviors. Each behavior is a directory. Its
  definition builds its routes, agent dispatch, commands, spec and docs.
  [Building a behavior][building-a-behavior] gives the layout that each behavior
  follows. A behavior that others require, such as managedfile, is in
  `pkg/sdk/extension/behaviors/<name>/`, so that an extension can require it
  too.
- **`internal/behavior/`.** The framework that defines behaviors, and its tools:
  the host that a provider is built from, the test harnesses, the spec builder
  and the generator. `command/` runs the generated commands, and `server/`
  serves the generated routes.
- **`internal/pki/`.** The keys and signatures of an agent and the controller.
  Both processes use it.
- **`internal/bus/`.** The NATS options, and the buckets and streams that osapi
  makes. Each process that connects to NATS uses it. `server/` runs the embedded
  NATS server and writes its heartbeat.
- **`internal/heartbeat/`.** It writes the registration of the controller or the
  NATS server to the registry KV bucket. The agent has its own heartbeat.
- **`internal/atomicfile/`.** It writes a file so that a reader sees the old
  file or the new file, never a part.
- **`internal/cli/`.** The output of the CLI: the theme, tables, help, errors
  and logs.
- **`internal/skills/`.** The agent skills, in `resources/`, and the code that
  installs them (`osapi skill install`) and serves them (`osapi skill`). Each
  skill is one directory, with its references and its evals.
  [Developing a skill][developing-a-skill] tells how to change, add and measure
  a skill.
- **`pkg/sdk/`.** The Go SDK. A program uses it to access the REST API, and the
  built-in parts of osapi and the parts of an extension are written on its
  extension kit, `pkg/sdk/extension`.
- **`ui/`.** React 19, TypeScript, Vite and Tailwind CSS v4. The build embeds
  the UI in the Go binary.

### Where a package goes

- **`pkg/` is what osapi promises to code outside it:** the SDK. `pkg/` imports
  nothing from `internal/`. `internal/` can import `pkg/`, but `pkg/` cannot
  import `internal/`. `just test` fails if a `pkg/` package imports a package
  under `internal/`. The extension kit, `pkg/sdk/extension`, is the one
  exception: it forwards to the internal DSLs, and its names are its own types.
  `osapi sdk validate` fails if a declaration of the kit names an internal type,
  and `go test ./cmd/` runs it. `pkg/sdk/extension/runtime/` is for generated
  code only, so the check skips it, and it has no promise of compatibility. The
  doc of each of its packages says that it is for generated code only, and
  `osapi sdk validate` fails on a package of the kit in the wrong place. The
  generated code of each built-in and each extension calls its packages, and
  each of them re-exports an internal package, with aliases of internal types.
  `runtime/extensiongen` is the main of the program of the generators, which the
  main.go that `osapi extension generate` writes calls.
- **`internal/` is all the code that makes osapi work:** the agent, the
  controller, the job system, configuration, telemetry and behaviors. No code
  outside this module imports it, so it can change freely.
- **One process, one tree.** `internal/agent/` and `internal/controller/` never
  import each other. Code that both use goes in a top-level package, for example
  `internal/pki/`, `internal/bus/` or `internal/job/`.
- **The rules for each Go package are in [Go patterns](#go-patterns).** In
  osapi, `internal/behavior/command/` and `internal/behavior/server/` are under
  the framework that they belong to. `internal/telemetry/` groups the packages
  of traces, metrics, logs and profiles, such as `metrics`, `tracing`, `httplog`
  and `profiling`.
- **Some old packages do not obey these rules yet.**
  [#717](https://github.com/osapi-io/osapi/issues/717) lists them. Obey the
  rules in a new package.
- **A package that only one tree uses goes in that tree.** An example is
  `internal/behavior/behaviortest`, the fake host that only the tests of
  behaviors use. Do not put such a package at the top level, next to packages
  that are not related.
- **Declare an interface where you use it.** `internal/behavior/host` declares
  `Exec`, the part of the command runner that a provider calls. It does not use
  the type of the agent.
- **Code returns an error. Only `main` ends the process.** A command returns its
  error. `cli.Execute` prints it and returns the exit code, and `main` calls
  `os.Exit` with it. Nothing else calls `os.Exit`.
- **`cmd/` only parses flags and calls `internal/`.** A start command reads its
  flags and the config, calls `controller.New`, `agent.Setup` or `server.New`,
  and gives the result to `serve`. It holds no logic of its own that needs a
  test.
- **Embedded files go in `resources/` of the package that owns them.** The
  package that reads the files also embeds them, with
  `//go:embed resources/...`. Do not put embedded files in `cmd/`, or in a
  package that only passes them to a different package. The current resources:
  - `internal/skills/resources/`: the agent skills. `skills/` has the skills
    that `osapi skill install` installs. `dev-skills/` has the skills that
    `osapi skill` serves to a checkout of osapi.
  - `internal/agent/resources/templates/`: the protected `osapi/` objects that
    the agent puts in the object store.
  - `ui/dist/`: the build of the UI, which `ui` embeds. `ui/dist.keep` is in
    git, so that `ui` builds when `ui/dist/` does not exist.

[Architecture][system-architecture] tells how the processes work together. The
[specifications](https://github.com/osapi-io/specs/tree/main/components/osapi)
describe the package layout, the handler structure and the provider pattern.

`nats-client` and `nats-server` are sibling repositories. `go.mod` pins their
module versions. `go.mod` has no `replace` directive.

## Code style

`just go-fmt` formats the Go code with the formatters that `.golangci.yml`
enables. [golangci-lint] runs them, and it also examines the Go code for
problems. CI makes sure that both pass.

```bash
just go-fmt-check   # Check formatting
just go-fmt         # Auto-fix formatting
just go-vet         # Run linter
just go-dead-check  # Fail on functions that nothing reaches
```

`.golangci.yml` lists the linters and the formatters that run. Read the lists
there. A copy of a list in a page becomes incorrect when the configuration
changes. Formatting does not apply to generated files (`*.gen.go`, `*.pb.go`).

Fix a `revive` finding in the name or the code. When a name must be different in
an API, give it an explicit name, such as a struct tag.

Do not write an em dash, in a page or in a Go comment. The generated docs come
from the comments, so a comment is a page too. The rule also applies to a UI. Do
not write an em dash in a comment of its source, or in the text that a person
reads.

`go-dead-check` runs `deadcode`. It fails on each function that no `main` and no
test reaches, which no linter finds. Remove the function, or call it.

### Documentation

[mdformat] formats the markdown files, through `uvx`. CI makes sure that the
format is correct.

```bash
just md-fmt-check   # Check formatting
just md-fmt         # Auto-fix formatting
```

Write each page in Simplified Technical English, as
[the osapi-io constitution](https://github.com/osapi-io/specs/blob/main/CONSTITUTION.md)
requires.

## Code standards

### Function signatures

If a function has parameters, write its signature on more than one line. Put
each parameter on its own line. Put the last `)` and the return types on their
own line:

```go
func FunctionName(
    param1 type1,
    param2 type2,
) (returnType, error) {
}
```

A test entry point, such as `func TestServerPublicTestSuite(t *testing.T)`, is
the one exception. Write it on one line, as `go test` shows it. Each other
function with parameters has the signature on more than one line.

Write a function that has no parameters on one line:

```go
func Name() string {
}
```

Then a new parameter shows as one added line in a diff, not as a changed
signature.

### File names

Give a file the name of what it holds. Do not use `helpers.go`, `utils.go` or
names of that type. They tell where code is, not what it is. They also collect
code that has no other place.

`types.go` holds only type declarations: structs, interfaces, constants and
aliases. Put a function in a file that has the name of what the function does.

A test file has the name of the production file that it tests: `foo.go` has
`foo_public_test.go` and `foo_test.go`. `export_test.go` is the exception. If a
test file becomes too large to read, split the production file first. Then each
test file keeps its production file. `just go-test-name-check` fails a test file
that has no production file of the same name in its directory.

### Go patterns

- Do not call `panic` in code that is not a test. Return an error, also for a
  registration error or a programming error. `main` reports the error and exits
  with a code that is not zero. A `recover` that stops a panic from a dependency
  is permitted. The `forbidigo` linter fails a `panic` outside a test.
- Read and write files through [avfs], so that a test can use a file system in
  memory. This applies to tools that run at build time too: generators,
  scaffolders and the tools that write docs.
- Use NATS through [nats-client](https://github.com/osapi-io/nats-client). A
  package may import `nats.go` or `jetstream` for their types. A call that
  connects, creates a stream, a KV bucket or an object store, publishes or
  subscribes goes through nats-client. nats-client itself is the exception.
- Wrap errors with `fmt.Errorf("context: %w", err)`. Then the chain names each
  layer. `errors.Is` and `errors.As` can examine the chain.
- Check each error. Return it or wrap it. When an error cannot change the
  result, discard it with `_ =`. Examples are the `Close` or the stderr write of
  a process that stops. Do not discard the error of a parse, a decode, a flag or
  a metric. A discarded error of that kind gives a silent zero value. Do not
  write a `//nolint` comment. Fix each linter finding in the code, or change
  `.golangci.yml` in each repository.
- Declare a value that has a meaning one time, as a constant, and use the
  constant. The `goconst` linter fails a string that a package repeats, outside
  the arguments of a call and outside the tests. The defaults of goconst set the
  limits.
- Return early. Do not put the successful path inside conditions.
- Give an unused parameter the name `_`.
- Put imports in three groups, with a blank line between them: the standard
  library, third-party packages, then local packages. The gci formatter of the
  lint checks the groups and their order.
- A package holds one kind of thing, and its name tells what. Do not make a
  package named `util`, `common`, `helpers` or `shared`.
- The name of a package is the last part of its path. An exported name does not
  repeat it inside a longer name: `atomicfile.Write`, not
  `atomicfile.WriteFileAtomic`. The main type can have the name of the package,
  as `time.Time` does.
- A caller does not need an alias. If two packages that a file imports have the
  same name, rename one of them. Mock packages are the exception. Each is named
  `mocks`, so a test that uses two of them gives one an alias. A clash with a
  package outside the module, or between two names that are both correct, also
  takes an alias.
- A directory can group packages that belong together. Do not put many packages
  under one package.
  [A Go package is one thing](https://github.com/osapi-io/specs/blob/main/CONSTITUTION.md#a-go-package-is-one-thing)
  tells why.
- A read of a store gives "not found" only when the store says that the item is
  absent. Return each other error of the read. If you do not, an outage looks
  like a missing item: a 404, a short list, or a delete that reports success.
- Give the ctx of the caller to each call that can block, such as a request, a
  read of a store or a command. Do not call `context.Background()` in a function
  that has a ctx. Then a stop or a timeout cancels the call. For work that must
  continue after the caller stops, use `context.WithoutCancel(ctx)`, and write a
  comment that tells why.
- A change of more than one file can stop after each write, for example when the
  process stops or the disk is full. Put the writes in an order where each state
  between two writes is valid. If no order is valid, write a record first, and
  let the next run read the record and complete the change.

### NATS access

- No package keeps a JetStream handle. Each method of nats-client makes the span
  and the metric of its call. Thus a direct call is not in a trace, and the
  trace does not show that it is missing.
- Give each method the `ctx` of the work, and the name of the bucket or the
  stream. A bucket goes into a package as its name, not as a handle.
- When nats-client has no method for the call, add the method to nats-client
  with its span and its metric. Do not add a direct call here.
- nats-client returns concrete types. A package declares the interface of the
  methods that it uses, and makes its mocks from that interface.
  [The transport](https://github.com/osapi-io/specs/blob/main/ARCHITECTURE.md#the-transport)
  states the rule.

### Generated code

A generator in osapi writes Go with [jen](https://github.com/dave/jennifer). Do
not use `text/template`, and do not join strings to make Go source. jen builds
each statement and manages the imports. A template is text. It can write code
that does not parse, and the error shows only when somebody runs the output.

The generators that use jen:

- `internal/behavior/gen` writes the routes, the handlers, the CLI commands and
  the tests of each behavior.
- `osapi dsl behavior create` writes the first files of a new behavior, from
  `internal/behavior/scaffold_files.go`.
- `internal/cli/command/gen/commandgen` writes the CLI commands of each local
  group, each endpoint group and each behavior. `internal/cli/command/gen` runs
  it for the local groups.
- `osapi dsl command create` writes the first files of a new local group, from
  `internal/cli/command/scaffold_files.go`, with golden copies in
  `internal/cli/command/testdata/scaffold/`.

Each generator of Go code has one layout. `<domain>/gen/` is the generator
program, the package main that `go generate` runs, such as
`internal/controller/endpoint/gen`. Its library parts are
`<domain>/gen/<what>gen`, named for what each writes, such as `routegen`,
`specgen` and `behaviorgen`. The generated output of a definition is in a `gen/`
directory beside it, such as `internal/behaviors/timezone/gen/`, and each file
starts with the `DO NOT EDIT` header. These are the exceptions:

- `internal/behavior/gen/group` is a second program. It reads the endpoint group
  that the gen package of the first program registers, so it runs in a build of
  its own, after the first.
- A library part that writes no file is named for what it holds: `layout`, the
  house layout of a jen group, and `sdkmodel`, the model of the SDK that its
  writers read.
- A generated part of a public package is a `*.gen.go` file in that package, not
  in a `gen/` directory, because a user imports the path of the package. These
  are the services and the types of `pkg/sdk/client`, the permissions and the
  `Doc` methods of `pkg/sdk/types` (`permissions.gen.go` and `types.gen.go`),
  and the catalog of `pkg/sdk/extension`.
- The examples of the SDK, in `examples/sdk/client`, are programs that a user
  reads and runs from their own path.
- A mock is a `*.gen.go` file in the `mocks` package beside its interface, as
  [Test doubles](#test-doubles) says.

The layout is for Go code. A generated file of the docs site is in the tree of
the site: `internal/cli/gen` writes the palette of the CLI to
`docs/src/palette.gen.ts` and `docs/src/css/palette.gen.css`.
`just docs-generate`, `just cli-docs-generate` and `just sdk-docs-generate`
write the generated pages. The pages of the SDK are in `docs/docs/sidebar/sdk`.

A generator built with jen is hard to read as the code that it writes. Thus the
output of `osapi dsl behavior create` has golden copies in
`internal/behavior/testdata/scaffold/`, and a test compares them. When you
change the scaffold, run the test with `-update`. The diff of the golden files
shows the change to the files that a person gets.

jen puts all the imports in one group. Give its output to goimports, with
`LocalPrefix` set to the module, as these generators do. Then the imports have
the three groups of the repository.

The rule is for the generators of osapi. oapi-codegen writes the server and the
client from an OpenAPI spec, and mockgen writes the test doubles. They are
external tools, and they stay. A generator that writes a different language,
such as the TypeScript permissions of the UI, does not use jen.

### Descriptions as data

Each DSL, the Go SDK, gohai's collectors and the extensions of the binary
describe themselves as data, and the binary prints it: `osapi dsl <dsl>`,
`osapi sdk`, `osapi agent collector` and `osapi extension`, each with `list`,
`get --name`, `spec get` and `validate`. Change the data (a spec term, a check,
a doc comment, an example), never a copy of it. A new part that describes itself
gets the four commands in the same change, and `cmd/root_test.go` fails without
them. A change to a collector goes in gohai first. The rule is in
[Keep the descriptions in sync](https://github.com/osapi-io/specs/blob/main/CONTRIBUTING.md#keep-the-descriptions-in-sync).

### Test doubles

For an interface that this organization defines, generate the double with
`mockgen` and commit it. Do not write a struct by hand for it.

A generated mock is in a `mocks` package next to the code that it mocks. A
`generate.go` file in that package holds the directive:

```go
package mocks

//go:generate go tool go.uber.org/mock/mockgen -source=../types.go -destination=types.gen.go -package=mocks
```

The tool dependencies of the module supply the generator. Thus each checkout
runs the version that `go.mod` records. The names of the generated files end in
`.gen.go`. Commit these files. Do not put mocks in `gen/`. That name is for API
code generation.

If the interface is **unexported**, a sibling package cannot hold the mock. The
mock must import the package to name the types of the interface. The tests of
the package must import the mock. Thus generate the mock into the package. Give
the mock a destination that only tests use. Then the mock library is not a
dependency of code that imports the package:

```go
// generate.go, in the package that declares the interface
package thispackage

//go:generate go tool go.uber.org/mock/mockgen -source=thing.go -destination=thing.gen_test.go -package=thispackage
```

In both cases, the directives are in a `generate.go` that holds no code. The
name of the generated file has `.gen`, so a reader knows not to edit it.

If many tests set the same expectations, write a constructor that returns a
configured mock. Do not write a type by hand for it. The generated mock is still
the type that satisfies the interface.

Write these three doubles by hand, because a generated one gives no advantage:

- A double for a standard library interface: `net.Conn`, `fs.File`, `io.Writer`,
  `slog.Handler`. These interfaces do not change when our code changes.
- A double that has a real implementation of the behavior under test, for
  example signatures from a key pair that the test generates.
- A recorder for a dependency that a goroutine calls, if the test cannot wait
  for that goroutine. A generated mock counts the calls at a time that the test
  cannot control. Write that reason where you define the recorder.

### File headers

Start each `.go` file with the MIT license header. Copy the words of the header
from a Go file in the repository, but not its year. In a file with a build tag,
put `//go:build` on line 1, then a blank line, then the header.

The year in the header of a file is the year that somebody created the file. A
new file gets the current year. Do not change the year after that, also when you
move or change the file. Do not copy the year from a different file or from
`LICENSE`. The files of a repository have different years.

`LICENSE` has the years of the project: the year of the first commit, a hyphen,
and the current year, such as `2025-2026`. When the two years are the same, it
has one year. Change the second year in the first change of each new year.

### Logging

All logs use `log/slog`, the structured logger of Go.

- **Subsystem labels.** When you construct a component that holds a logger, wrap
  the logger with `logger.With(slog.String("subsystem", "..."))`. Then each line
  from that component has the label. Examples: `"agent"`, `"agent.seed"`,
  `"api.schedule"`, `"provider.file"`, `"job.client"`, `"metrics"`,
  `"controller.heartbeat"`.
- **Typed attributes.** Use `slog.String("key", val)`, `slog.Int`, `slog.Bool`
  and `slog.Any`. Do not use positional pairs such as `"key", val`. They
  compile, but they have no type safety.
- **Standard field names.** Use `error` for errors, `hostname` for hosts, `path`
  for file paths, `job_id` for job IDs, `name` for the names of entries and
  `addr` for addresses.
- **Error fields.** Use `slog.String("error", err.Error())` to log the error as
  a string. Use `slog.Any("error", err)` to keep the type of the error.
- **Log levels.** Use `Debug` for the dispatch of an operation, and for an
  operation that the provider skips because there is no change. Use `Info` for
  lifecycle events and state changes. Use `Warn` for a state that is degraded
  but works. Use `Error` for a failure that needs attention.

### Audit and spans

Decide a change's audit entry and spans when you design it, not after it merges.
The [constitution] has the rule.

- **Audit.** A request through the API is audited by the API's middleware. A
  change of state that does not go through the API is not: a local command, such
  as `controller join token create`, and the controller's own work, such as an
  admission by `auto_admit`. Each of those writes its own entry
  (osapi-io/osapi#1425). A local command declares its actions with `.Audits`, or
  why it writes none with `.NoAudit`, and `osapi dsl command validate` refuses a
  change with neither (osapi-io/osapi#1913). A reconciler does the same with
  `Audits` and `NoAudit`, and `osapi dsl reconciler validate` refuses one with
  neither. A write of the API waits for its entry, and the controller refuses
  each write while an entry waits. `TestEachWriteIsAudited` in
  `internal/controller` fails a write route with no entry, and the
  `TestAuditsTested` of `internal/cli/commands/all` and
  `internal/reconcilers/all` fail a declared action that no test expects.

- **Spans.** Start a span for each operation that reads or writes NATS, a vault,
  or a file, or runs a command. The function that starts the span ends it, and
  spancheck fails a span that it does not end:

  ```go
  ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "<area>.<verb>",
  	trace.WithAttributes(attribute.String("osapi.job.id", id)))
  defer span.End()
  ```

  The tracer of `opspan.Tracer` starts no span when the ctx has no span. Thus
  work that no request or job started, such as a timer's pass or a NATS callout,
  starts its span from `otel.Tracer(tracerName)`. Mark the span failed with
  `opspan.Status(span, err)` on each path that returns an error. A `defer` with
  a named error result does this. Name attributes `osapi.<thing>`, such as
  `osapi.agent.machine_id`.

- **No secret.** A span or an audit entry never holds the value of a secret, a
  token or a key: name it by its ID.
  `internal/audit/stream_store_public_test.go` and the redaction guard show how
  a test checks it.

- **Test them.** A test of the change asserts its span, and its audit entry.

### Lifecycle

A component has a lifecycle that does not block. `Start()` returns immediately.
`Stop(ctx)` stops the component before a deadline. The `component` interface in
`cmd/shutdown.go` has these two methods. A start command gives its components to
`serve`. `serve` starts them, waits for the signal, then stops them with one
context that ends after `shutdownTimeout`.

### Filesystem access

Use [avfs]. Use `memfs.New()` for work in memory. Use `failfs.New()` to inject
an error at a specified operation. Do not use `afero`.

The rule covers each file that osapi reads or writes: runtime code, and the
tools that run at build time, such as the generators, the scaffolders and the
tools that write docs. Do not call `os.ReadFile`, `os.WriteFile` or the other
`os` file functions.

Write a file with `atomicfile.Write`, so a stop during the write leaves the old
file or the new one, never half of it. A change of more than one file, such as a
key and its certificate, follows the multi-file rule of
[Go patterns](#go-patterns): a test stops the change after each write, runs it
again, and checks that the result is valid.

## Tests

```bash
just test           # Run all tests (lint + unit + coverage + markdown format)
just go-unit       # Run unit tests only
just go-unit-cov   # Generate coverage report
go test -run TestName -v ./...  # Run a single test
```

The coverage target is 100%. `just test` fails when the total coverage is less
than the target. Thus a change that adds code without tests fails on your
machine and in CI:

```bash
just go-unit-cov-check   # Report coverage and fail below the target
```

`.github/codecov.yml` and the shared `go` justfile module both declare the
target. Change the two together. Put the Codecov settings only in
`.github/codecov.yml`. A `codecov.yml` at the root replaces it, and nothing
fails. The `threshold` of `.github/codecov.yml` absorbs the rounding of Codecov
only. `just go-unit-cov-check` is the exact gate at the target.

`.coverignore` names the code that the total does not count, such as the
generated mocks or the examples. Do not add a file to it to make the total reach
the target. Write a test.

### How CI runs the tests

`just test` runs the checks of `go_quick_checks` and `go_slow_checks`, then the
unit tests and the coverage gate. Each list is the shared checks of the `go`
module, then the checks of this repository, which the justfile names in
`go_extra_quick_checks` and `go_extra_slow_checks`. Add a check of this
repository to an extra list, not to `go_quick_checks` or `go_slow_checks`, so
that a check that the `go` module adds later runs here too. CI runs the same
checks in parallel jobs (`.github/workflows/go.yml`). Thus a check that you add
to a list runs on your machine and in CI. The recipes are in the shared `go`
module of osapi-justfiles, and each Go repository of osapi-io has the same
workflow:

- `just go-ci-checks` prints the lists as a job matrix. The quick checks share
  one job, and each slow check is a job. The `go.yml` of this repository names
  each check, so that no job waits for a plan job, and it groups them (below).
- `just go-unit-plan` divides the packages into shards. It weighs each package
  by its lines of test code, and gives each package to the lightest shard,
  heaviest first. Thus a new package goes into a shard, and you do not change
  the workflow.
- `just go-unit-shard <shard> "<packages>"` runs one shard with the race
  detector. `just go-cover-merge` joins the profiles of the shards, and fails
  below the target.
- golangci-lint keeps its cache between runs. A run with no cache takes about
  two minutes. A run with the cache takes a few seconds.

A package is the smallest part of a shard. Thus the package with the most tests
sets the minimum time of the slowest shard. Today that package is
`pkg/sdk/client`.

A pull request starts few jobs, because each job waits for a runner and sets up
before it does work. The organization has 20 runners for all of its
repositories. In `go.yml`, one job runs `just generate` and the quick checks,
two jobs run the slow checks in groups of about the same time, and one job runs
the FIPS tests and the tests of `internal/dslcheck`. The job `changes` gives the
paths of the pull request to `.github/scripts/changes.sh`. When no path can
change the result of a Go job, the Go jobs skip, and `go-ok` passes.

Each Go job has a build cache of its own, such as `unit-0`.
`.github/actions/setup` restores the newest cache of that name, and
`.github/actions/save` saves it again on `main`, with only the entries that the
job used. The modules have one cache, keyed on `go.sum`. A run on a different
ref, such as a pull request, only restores. Thus `go test` takes the result of
each package whose test binary and inputs did not change since `main`, and a
unit shard runs only the packages that the change can reach. `go test` compares
the size and the mtime of each file of the module that a test opened, so the
setup gives each file of the checkout an mtime from its content. A push to
`main` and a run by hand run each test again (`go clean -testcache`), so that
each result in a cache is a result of `main`. The job `prune` keeps the newest
cache of each name on `main`. There are four unit shards (`go_shard_max`), and
the generated job fails when `go.yml` has a different number.

The checks that need no Go build are steps of one job, `lint` of
`.github/workflows/lint.yml`: the commit messages, the dependency review, the
justfiles, the markdown, the format and the prose of the site, and the build of
the site. The site builds only when a path that it reads changes. Each check
runs also after a check before it fails, and the last step fails the job when a
check failed. The labeler has a job of its own, `triage`, because only it needs
a token that can write to the pull request, and `lint` runs code of third
parties. Branch protection requires two jobs, `go-ok` and `lint`
(`.github/repos.json`). `.github/scripts/changes.sh selftest` checks the paths
of the two filters.

Integration tests run in their own workflow, `.github/workflows/go-int.yml`. It
runs each night on `main`, and by hand with `gh workflow run go-int.yml`. No
pull request runs it. It tests the systems that the lab has:

- The `integration` jobs run the suite on the runner, which is Ubuntu: the runs
  `server`, `cluster`, `privileged`, `services` and `extensions` of
  `test/integration/runs.txt`.
- The `vm` jobs run the run `deployment` against a VM of Ubuntu 24.04, Debian
  13, Fedora 44 and openSUSE Leap 16.0, from pinned cloud images. AppArmor is on
  in the first two, and SELinux enforces in the other two. `just int` of
  osapi-lab runs the same run against the VMs of the lab.
- The job `scenarios` reads the logs of the jobs that run the suite, and fails a
  scenario that passed in none.
- The runs of a script are not runs of the suite: the job `cluster (two hosts)`
  runs `cluster-hosts`, `osapi cluster apply` to two hosts of containers, and
  the job `install-script` runs `install-script`, `install.sh` in a container of
  each supported OS. `just int-run` refuses them.

After the suite, each `vm` job prints the denials of SELinux or AppArmor. The
job fails on a denial that names a type of the SELinux module of osapi, such as
`osapi_agent_t`, or the AppArmor profile `osapi-agent`. Such a denial is an
access that a declaration does not have. Add the access to the declaration that
needs it, so that the two policies get it. A denial of a different program does
not fail the job. `.github/scripts/int-vm.sh selftest` checks the filter on a
sample of each kind.

On the Ubuntu and Debian VMs, only the agent is on the VM. NATS and the
controller are on the runner, as the hub of the lab has them. Thus the scenario
of a netplan change that cuts the agent off from NATS runs there. These two jobs
fail when a netplan scenario does not pass, or when it skips.

### Test file conventions

- Public tests: `*_public_test.go`, in package `<name>_test`. They test the
  exported API. Write this type of test first.
- Internal tests: `*_test.go`, in package `<name>`. Use them only for what the
  exported API cannot reach.
- A test in package `<name>_test` has a name that ends in `_public_test.go`. A
  `*_test.go` file is always an internal test.
- Suite names: `*_public_test.go` has `{Name}PublicTestSuite`, and `*_test.go`
  has `{Name}TestSuite`.
- Use `testify/suite` with table-driven cases.
- Do not write a custom assertion message. Write `s.Equal(want, got)`, not
  `s.Equal(want, got, "expected equal")`. The name of the row tells what failed.
- Each row can fail, and it tests what its name says. A row whose check passes
  for any result, or that keeps a defect as the expected result, is not a test.
- Use example values in a test, a sample, a comment and a page: `example.com`,
  `192.0.2.0/24`, `2001:db8::/32`, and users such as `alice`. Do not copy a
  value from a real host, such as its hostname, its address, its users or the
  names of its applications. The repository is public.
- Write one suite method for each function under test. Success, errors and edge
  cases are rows in one table, not different methods.
- `export_test.go` gives external tests access to unexported symbols, through an
  alias or a setter. Do not use an alias to test again what the test of the
  caller already reaches. Use it for a helper that has its own contract.

### Tests in this repository

In this repository, an external test is a `*_public_test.go` in a `_test`
package next to the code that it tests. The tables have `validateFunc`
callbacks. The integration suite in `test/integration/` is the exception: its
files are `*_test.go` in package `integration_test`. `go-test-name-check` skips
each path that `go_test_name_skip` in the `justfile` names: the integration
suite, and each test that has no production file.

`just test-shape-check` (`internal/testshape`) finds these rules. Each rule has
a name, which an exception uses:

- `method`: a test method whose name is `Test`, the name of a function of the
  package and a suffix, such as `TestGetWithALabel` beside `Get`, when no
  function has the full name. It does not fail the `HTTP` and `RBACHTTP`
  suffixes of the test layers.
- `message`: a testify assertion with a custom message, or its `f` form.
- `table`: a test method of a suite with no table. A method has a table when it
  has a `range`, or gives a slice of cases to a call, as the generated HTTP
  tests do. A method that ranges over a registry or a tree has no input of its
  own, and passes.
- `runner`: a `Test` function that does more than `suite.Run`, after
  `t.Parallel()` or not. `TestMain` is not a test.
- `suite`: a second suite in a test file.
- `entry`: a `Test` function, or `TestMain`, on more than one line. Write a test
  entry point on one line, as `go test` shows it.
- `setter`: a `Set` function of an `export_test.go` that gives back a func that
  puts the value back. Write `SetX(v)` with a matching `ResetX()`, as Test
  helpers says.

A test file states an exception with `//testshape:allow <rule> <reason>`. In the
doc or the body of a function, the exception covers that function. Put an
exception for the whole file before the package clause. The check warns for one
after it, because a blank line can cut the doc of a function off its function.
`internal/testshape/known.txt` holds the breaks that the repository had when
each rule came. osapi-io/osapi#2021 and osapi-io/osapi#2022 remove them. Remove
or change the line of each break that you fix, because the check fails for a
line that does not match.

`just example-address-check` finds the address part of the example values rule.
It fails an address of a private range in a file of the repository: an address
that starts with `10.`, `172.16.` to `172.31.`, or `192.168.`, and an IPv6
address of `fd00::/8`. Use an address from `192.0.2.0/24`, `198.51.100.0/24`,
`203.0.113.0/24` or `2001:db8::/32`. A file that tests a private range on
purpose goes in `example_address_allow` in the justfile.

`just prose-check` (`internal/prose`) fails an em dash, and the word "must" in
capital letters, in a page or in a Go comment. Each Markdown file is a page, a
generated page too. Change the source of a generated page, and generate it
again. The check does not read a Go string or a fenced code block. It also fails
an em dash on each line of the source of the UI, but not in the client that
orval generates in `ui/src/sdk/gen`.

`just hidden-default-check` (`internal/hiddendefault`) fails a default that the
code holds and the config does not: a constant or a variable named `default` or
`fallback` with a value, an `if` that puts a constant in place of a zero number,
and a `cmp.Or` that ends in one. Give the value a config key, with its default
in the owner of its section, or delete it. A value that is not a setting, such
as the default of a flag or a fact of the host, takes
`//hiddendefault:allow <reason>` on the line before it.

### Test layers

- **Unit tests** (`*_test.go`, `*_public_test.go`). They are fast and use mocked
  dependencies. Public suites also have HTTP test methods (`TestXxxHTTP`,
  `TestXxxRBACHTTP`). These methods send raw HTTP through the full Echo
  middleware stack, with mocked backends.
- **Integration tests** (`test/integration/`). They build and start a real
  `osapi` binary and run CLI commands from end to end. A
  `//go:build integration` tag guards them. The harness selects random ports,
  generates a JWT and starts the server. Thus the tests need no external setup.
- **The scale test** (`internal/agent/scale_public_test.go`). It runs simulated
  agents, with the consumer code of the agent, against one NATS server in the
  test process. A `//go:build scale` tag guards it, so CI does not run it.
  `just scale-test 1000` runs it. It logs the consumers of the jobs stream, the
  heap and the goroutines of NATS, and the latency of a job to one host, to
  `_any` and to `_all`.

Each command runs from its definition, so a new command needs no test of its
own. `BehaviorSmokeSuite` runs each example of each behavior on the platform
that the example is for. After a write example, it runs each `behavior.Reads` of
the example and checks that a row of the read answers its want. It runs each
example of a read that names an item, such as a service's get, with the target's
fact in each field that `behavior.Live` marks. It runs each refusal that names
only an input, which must fail on the live target too. `CommandSmokeSuite` runs
each other command, of an endpoint group or a local group:

- Each input of a `Fails` must fail for its input. It runs always, because it
  changes nothing. With `--json`, its error is a usage error with exit 2 that is
  not an error of its words, such as an unknown flag, or a refusal of the API,
  `invalid_request`. A refusal that the CLI does not catch goes to the
  controller, not through the spec proxy.
- Each `Example` must succeed, and its `--json` must print JSON. The `--json`
  output of a read has each field that the output of its method always has: an
  example of a table of the API runs again with `--json` for it, and a local
  read runs one time, with `--json`. The suite puts its own thing in place of
  the value that an example names: the target agent for `web-01`, a job that it
  runs for a job ID, a file or a secret with a name of its own. It removes each
  one at the end, and undoes a drain and a config update of the agent.
- Each `.Check` after an example is a read that shows what the example changed.
  After a read, it shows a field of the answer, such as the state of the agent.
  The suite runs it with `--json` after the example and compares each field that
  it names, again for up to 30 seconds, because an agent reads its config each
  10 seconds. A `.CheckFails` read must fail with its text.

`cliPolicies` in `test/integration/clicases_test.go` has the commands that do
not run as their kind: a process, a command that changes an admission or writes
a checkout, each with its reason and the checks that run it in place of the
suite, and a command that reads the files of a component on its host (`host`).
An API read runs always. An API write, or a local command that the policy marks
as a write, runs with `OSAPI_INTEGRATION_WRITES=1`.
`TestEachCommandOfTheTreeHasACase` walks the tree of `cmd`: each command that
runs is a definition, a command of a behavior, or an entry of `treeCases`, such
as the collector commands of gohai.

A fixture server (`startFixture` in `test/integration/fixture_test.go`) is a
second NATS server and controller of the suite's own, with its own ports, store
and key directories. A scenario that spends an agent runs against it, so the
suite's own agent stays as it is.

A flow of more than one command is a scenario, in
`test/integration/scenarios_test.go`. A scenario is a list of steps, and each
step is data:

- the command and its flags, as the CLI has them, or the start or the stop of a
  fixture's agent;
- the checks of its output: a JSON path, such as `items[state=Ready].hostname`,
  and a relation, such as `==`, `has` or `prefix`;
- the values that it keeps for the later steps, as `{name}`;
- how long it may try again, for a change that an agent applies in its next 10
  seconds.

`ScenarioSuite` runs each scenario as a subtest, and each step as a subtest
under it. A step that fails stops its scenario. The scenarios are the join with
a token and its refusals, the admission changes, the rotation of the agent's
keys and of the controller's key, a sealed secret that a job opens, the agent's
service and the upgrade from the newest release, which run as root on Linux
only, the upgrade of the agent of a deployment's target, a signal to a process
that a command starts, and a reboot. A scenario with `labOnly` runs only against
a deployment such as the lab, because it takes its target down: the reboot never
runs on the CI runner. A scenario with `target` also runs only against a
deployment: each step with `onTarget` runs as root on the target, over
`OSAPI_INTEGRATION_HOST_SHELL`. `fixtureAgent` sets keys of a fixture agent's
config, such as `metrics.enabled: false`. A step with `direct` is a refusal that
breaks the spec, such as an empty body: it goes to the controller, not through
the spec proxy. Do not write a flow as a test method of its own: add a scenario.
The exception is a case that sends a request that the CLI cannot make, such as a
token that is expired or that another key signed: it is a test method that sends
raw HTTP, such as `TestBadTokens` in `authz_allow_test.go`. `TestFlows` in
`ui_test.go` is also a test method: it runs Playwright, which is not a CLI step.
`TestEachStepIsACommand`, in `scenario_test.go`, has no build tag. It fails for
a step whose command or flag does not exist, for an unknown check, for a
placeholder that no step before it keeps, and for `direct` on a step that is not
a cli step on the suite that must fail.

The runs of the lab share one controller, and its key. A rotation of a different
run can move the key before a run reads the switch to its own key. Thus a
scenario with the `writeOp` `CONTROLLER_KEY_ROTATE`, and the example of
`client pki key rotate`, lock `osapi-integration-controller-key.lock` in the
temporary directory while they run. The lock holds only the runs of one host.

The fixture runs where the suite runs. Thus against a deployment such as the
lab, the `host` commands and `SecurityDefaultsSuite` run against a fixture. Each
agent of a fixture has the machine ID of the host, so a test starts one at a
time.

The agent runs only on Linux, and the lab runs the suite on its macOS hub. Thus
the fixture of the `host` commands starts no agent. It makes the agent's keys
with `osapi pki key create --name agent`, because the `pki` commands read only
the keys. A scenario step that starts an agent of a fixture skips the rest of
its scenario, with the reason, when the host is not Linux. Such a scenario
changes the agent that it starts, so it does not use the agent of the
deployment. The Linux runner of CI runs each of these scenarios.

A write example's row that the host skips, such as docker on a host with no
runtime, passes. So `TestWrites` logs, for its target, the rows of each behavior
that ran and the rows that the host skipped: read the log to see what a run
covered.

`AuthorizationSuite` sends each route of the API contract
(`internal/apicontract/testdata/joined.golden`) with no token, which must be
401, and with a token of a built-in role that does not grant the route's
permission, which must be 403 with an `ErrorResponse`. Neither request changes
anything, so each write route runs too. A new route needs no case of its own:
its line in the contract is its case.

`TestEachCommandHasACase`, in the same file, has no build tag, so it runs with
the unit tests. It fails for a command with no example and no refusal, for a
process with no skip, for a policy that names no command, and for an example of
a write with no `.Check`, `.CheckFails` or `.NoCheck`. To make it pass, add an
`Example` or a `Fails` to the definition. If the suite cannot run the command,
add a skip with the reason, and with the open issue that makes it run (`issue`,
such as `osapi-io/osapi#1536`) or the check that runs it in place of the suite
(`elsewhere`, such as a recipe of the justfile). The gate fails a skip with
neither.

The SDK runs the same cases. With `OSAPI_INTEGRATION_CLIENT=sdk`, the spec proxy
sends each request of the CLI through the typed method of `pkg/sdk/client` for
its operation, such as `Hostname.Update` for `PUT /api/node/{hostname}/hostname`
(`test/integration/sdkreplay_test.go`). The CLI only reads the flags and prints
the answer. Thus each example, refusal, check and scenario runs through the SDK,
with no table of its own: the SDK builds the request that reaches the
controller, and the checks read the answer that the SDK decoded. The spec checks
the request of the SDK and the answer of the controller. A body field that the
input of the SDK does not have fails the run, because the SDK cannot send it. CI
runs the suite one time for each client, and `just int` in osapi-lab runs it one
time for each client on each VM.

`TestEachOperationHasAnSDKCall`, in `test/integration/sdkcalls_test.go`, has no
build tag. It fails for an operation of the spec with no typed method, or with a
method whose arguments do not agree with the spec. `TestEachCommandHasAnSDKCall`
fails for a command of the DSL whose operation has no typed method. If the SDK
suite cannot call an operation, add it to `sdkSkips` with the reason and the
open issue that makes it run.

A value of an example that the suite does not know, such as a new kind of ID, is
used as it is, and the example fails. Add the thing that it names to
`fixtures.value` in `test/integration/cli_test.go`.

A test that a definition cannot describe, such as one that compares two calls,
goes in a `{domain}_test.go` suite. Guard each test that makes a change with
`skipWrite(s.T())`.

`just int-run <run>` runs one run of the suite. `test/integration/runs.txt` has
each run, the switches that it sets, and why it runs alone. The Go Integration
workflow and `just int` of osapi-lab run the suite only through it, and give
only where it runs: `OSAPI_INTEGRATION_OSAPIFILE`, `OSAPI_INTEGRATION_TARGET`,
`OSAPI_INTEGRATION_HOST_SHELL` and `OSAPI_INTEGRATION_CLIENT`.

`TestCoverageTestSuite`, in `test/integration/coverage_test.go`, has no build
tag. It fails for:

- a switch that the workflow sets, a switch that no run sets, and a run that no
  step of the workflow runs;
- an operation of the spec that no command and no behavior sends, and that
  `routeCases` does not have with the test that sends it;
- a method of a behavior whose provider of a platform no VM of the `vm` job gets
  with an example, and that `methodCases` does not have for that platform;
- a scenario that no run of CI runs, and, in the job `scenarios` of the
  workflow, a scenario that passes in the log of no job, as by a `skipIf` that
  each host matches, except the scenarios of `scenarioWaits`;
- a check that a case names and that is not there: each case names its checks as
  values, `goTests`, `inScenario`, `inRun` and `recipes`, and the gate finds
  each test, scenario, run and recipe.

These variables change what the suite does:

| Variable                            | Effect                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ----------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `OSAPI_INTEGRATION_CLIENT`          | `sdk` sends each request of the CLI through the typed method of the SDK for its operation. The default is `cli`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `OSAPI_INTEGRATION_EXTENSIONS`      | `1` builds the binary of the suite with `osapi xbuild` and a sample of each kind of extension, and runs `TestExtensionSuite`: an admin approves each module of the sample, and the suite calls each part of the sample, its writes too. The run `extensions` sets it, as root.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `OSAPI_INTEGRATION_HOST_SHELL`      | The command that reaches the target as a user with passwordless `sudo`, such as `ssh -F ../osapi-lab/.lab/ssh/config ubuntu-1`. Against a deployment, the report of verify reads the records of the policy of the agent through it. The suite's own server is on its host, so the suite reads them there                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `OSAPI_INTEGRATION_NATS`            | `cluster` runs the suite's own controller and agent against a cluster of three NATS servers, in place of osapi's NATS server. The suite starts them with `go tool nats-server`, with a CA of its own and the files of `osapi nats auth operator create`, and runs `osapi nats setup` with `nats.replicas: 3`. The controller runs as a process. As root, the agent joins the cluster with `osapi install --agent` and a join string of the cluster, else it runs as a process. A scenario in operator mode, such as the revocation, runs on a cluster of its own, with its controller and its agent on different servers. The tests of osapi's NATS server skip. CI runs it in a row of `go-int.yml`, with the CLI client, the join scenarios and no writes of the host |
| `OSAPI_INTEGRATION_OSAPIFILE`       | An osapi client config. The suite starts nothing, and tests the controller that the file's `controller.client` URL and bearer token name                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `OSAPI_INTEGRATION_PRIVILEGED`      | `1` runs `TestPrivileged`: as root on the host of the suite's own server, it disables and enables behaviors with `osapi agent privileged`, and checks the refusal of the root broker and the groups of the agent's unit. It changes what each other test can do, so CI runs it alone, in the step Privileged of `go-int.yml`, after the suite                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `OSAPI_INTEGRATION_SERVICES`        | `1` runs only the scenarios that install the services of osapi (`rootLinux`): the agent's service, and the upgrade from the newest release to this build. As root, the suite runs its own server as processes, not under its real units, so a scenario can install the units                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `OSAPI_INTEGRATION_TARGET`          | The host that a test sends one host's job to. The default is `_any`. Against several agents, name one host, so a read and its write match                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `OSAPI_INTEGRATION_WRITE_BEHAVIORS` | `1` runs the write examples of each behavior. Before the tests, the suite prepares the target through osapi: the ping parameter, chrony and the dummy interface `osapi0`. As root, `osapi install` wrote the three rescue units, which a netplan change starts. After the tests, it puts back the parameter and removes `osapi0`. CI sets it, and runs the suite as root on its runner, with no other host setup                                                                                                                                                                                                                                                                                                                                                        |
| `OSAPI_INTEGRATION_WRITES`          | `1` runs the write tests: the API writes of `CommandSmokeSuite`, the scenarios that write, and `InFlightSuite`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |

To test the lab from this checkout:

```bash
OSAPI_INTEGRATION_OSAPIFILE=../osapi-lab/.lab/config/cli.yaml \
OSAPI_INTEGRATION_TARGET=ubuntu-1 \
just int-run deployment
```

Each subtest of `BehaviorSmokeSuite` has the name of its behavior. Thus
`GOFLAGS=-run=TestBehaviorSmokeSuite/Test.*/sysctl_` verifies one behavior.

Against the lab, the agents keep their own config. The lab installs each agent
with each behavior enabled, `command` too, so the command tests run there as
root.

### Test helpers

- A test file that holds no tests has the name of what it holds. Do not give it
  a name that tells only that other tests use it. `support`, `fixture` and
  `helper` tell where the code is. `sha256_public_test.go` and
  `test_agent_public_test.go` tell what the files hold. If only one test file
  uses the code, put the code in that file.
- Use `export_test.go` to give the `_test` package access to an unexported
  variable or function. Do not write an internal test or a stub by hand for it.
- The setter form is `SetX(v)`, with a matching `ResetX()`. The setter replaces
  the dependency. The reset puts the original back.
- To reset replaced variables between table-driven sub-tests, use
  `suite.TearDownSubTest()`. Do not use `defer` in the loop.
- Platform stubs: osapi runs on Linux only. A file with `//go:build !linux`
  keeps a package building on a development host that is not Linux. Test that
  each of its stubs returns its error, such as `ErrUnsupported`.

## Building and running

```bash
just build     # Builds the React UI, then the Go binary
```

osapi needs no sample config: each key has a default, from the definition that
owns it. `./osapi config default get` prints the whole config at its defaults.
The defaults put osapi's files under `/etc/osapi` and `/var/lib/osapi`, so a run
on your machine moves them to a directory you can write:

```bash
mkdir -p .osapi && cat > .osapi/dev.yaml <<'YAML'
controller:
  pki: { key_dir: .osapi/pki }
signer: { key_dir: .osapi/signer, socket: .osapi/signer.sock }
agent:
  pki: { key_dir: .osapi/pki }
nats:
  server: { store_dir: .osapi/jetstream }
YAML
export OSAPI_SIGNER_PEER=$USER   # the signer answers the user of the controller
./osapi nats start -f .osapi/dev.yaml &
./osapi controller signer start -f .osapi/dev.yaml &
./osapi controller start -f .osapi/dev.yaml &
./osapi agent start -f .osapi/dev.yaml     # on Linux only
```

Each component is its own process. The signer holds the keys of the controller,
and the controller asks it for each use, so it starts first. The agent runs on
Linux only, so on macOS run only NATS, the signer and the controller.
`sudo osapi install` installs each one as a service on a Linux host with
systemd.

The controller makes its signing key in `.osapi/pki` at its first start, and
`controller token generate` on the same machine signs with it:

```bash
export OSAPI_CONTROLLER_CLIENT_SECURITY_BEARER_TOKEN=$(./osapi controller token generate \
  -f .osapi/dev.yaml --roles admin --subject dev --json | jq -r .token)
```

The environment variable overrides the value in the file. [Configuration] tells
how `OSAPI_` environment variables map to configuration keys.

`just build` builds the UI before the binary, so the binary embeds the UI.
`go build` and `go test` work with no build of the UI. A binary that has no UI
serves a page that tells how to build it.

## Input validation

The `internal/validation` package validates all user input. It wraps
[go-playground/validator]. The OpenAPI specs declare the rules through
`x-oapi-codegen-extra-tags`. At runtime, the handlers call `validation.Struct()`
or `validation.Var()` to apply the rules.

A check of a request is a rule on its field, and the error is on that field. A
rule can look up live state, as `valid_target` and `free_hostname` do. Declare
the schema of such a rule with `rule.RegisterLookup`. Do not write the check in
the dispatch or in the job client. Two checks are not rules:

- A check that only the host can make, such as a path that is a directory, stays
  in the behavior.
- A check of a request that has no form, such as a join, stays in its store.

The fields of the configuration structs in `internal/config/types.go` use the
same `validate` tags. Validation runs at startup, after `viper.Unmarshal()`.
Thus an invalid value stops the process immediately, with a clear error.
`viper.SetDefault()` in `cmd/root.go` sets the defaults, so you can omit most
fields. Use `go_duration` for Go duration strings. Add `required` to a field
that has no sensible default.

- **Required fields** use `validate:"required,..."`.
- **Optional fields** use `validate:"omitempty,..."`.
- **Enum constraints** use `validate:"enum"` on a field whose type is a closed
  set, with `Values()` and `Valid()`, such as `types.ContentType`. The spec gets
  the values from the type. Use `validate:"oneof=a b c"` only on a field with no
  such type. `osapi sdk validate` fails on a `oneof` of a config or a request
  that lists the values of a type of `pkg/sdk/types`.
- **Cross-field validation** uses `required_without` or `excluded_with` for
  fields that exclude each other, such as the `object` and the `content` of a
  service unit.

### Update endpoints with all-optional fields

If all fields of a PUT endpoint are optional (user update, group update,
schedule update), call `validation.AtLeastOneField(request.Body)` after
`validation.Struct()`. This call rejects an empty body with a 400. Without it,
an update can do nothing. Worse, it can apply destructive defaults.

```go
if errMsg, ok := validation.Struct(request.Body); !ok {
    return gen.PutXxx400JSONResponse{Error: &errMsg}, nil
}

if errMsg, ok := validation.AtLeastOneField(request.Body); !ok {
    return gen.PutXxx400JSONResponse{Error: &errMsg}, nil
}
```

### Defense in depth

If `validation.Struct()` cannot fail now because all fields use `omitempty`,
keep the call. Add a comment that tells why. Then the call validates a field
that someone adds later:

```go
// Defense in depth: current fields use omitempty so validation
// always passes, but guards against future field additions.
if errMsg, ok := validation.Struct(request.Body); !ok {
    return gen.PostXxx400JSONResponse{Error: &errMsg}, nil
}
```

This applies to action endpoints (power, docker stop), where an empty body is
valid. Update endpoints are different. They must use `AtLeastOneField`.

## Adding a new API domain

A new area of a host is a behavior: one directory under `internal/behaviors/`.
The definition of the behavior builds the routes, commands, spec, docs and
telemetry. [Your first behavior][your-first-behavior] builds one from the start.

Each hand-written domain that is not a behavior yet must be consistent across
all of its layers. The layers are the provider, the agent processor, the API
handler, the SDK service, the CLI commands, the docs and the tests. **Select an
existing domain. Search for it across the codebase with `find` and `grep`. Your
new domain must be in all the same places.** If something exists for `sysctl`
but not for your domain, it is missing.

### The contract of the API

`internal/apicontract/testdata/joined.golden` is the contract of the full spec:
each tag, operation, parameter, body, response and schema, one line each. A test
fails when the full spec does not agree with it. When you change the API on
purpose, write the file again in the same pull request:

```bash
go test ./internal/apicontract -run TestContractPublicTestSuite/TestJoinedSpec -update
```

The diff of the file shows the change to the API. A change that you did not
make, such as a schema that a generator changed, fails the test.

`internal/apicontract/testdata/release-api.golden` and `release-commands.golden`
are the facts of the last release. Each tag, route, parameter, body, response,
schema, schema property and enum value is a fact, and each command, alias and
flag is a fact. `TestRelease`, in `internal/apicontract`, and
`TestCommandsKeepTheRelease`, in `cmd`, fail when a change removes or changes a
fact of the release. To remove or rename a form, keep the old form for one minor
release, with the release that removes it:

- An operation, a parameter, a schema or a property of the spec gets
  `x-osapi-removed-in: v0.6.0`. The DSLs of a behavior and an endpoint do not
  write this mark yet, and `just generate` writes each spec under `gen/` again.
  Thus, until a DSL writes the mark, keep each route and each field of a
  release.
- A command gets `Deprecated`, and a flag gets `MarkDeprecated`, with a message
  that names the release, such as `removed in v0.6.0; use --target`. Cobra
  writes the message as the warning.

The next minor release can then remove the form. A new fact needs no mark. After
you tag a release, write the two files again on a checkout of the tag, and merge
them to `main`:

```bash
go test ./internal/apicontract -run TestContractPublicTestSuite/TestRelease -release v0.6.0
go test ./cmd -run TestRootTestSuite/TestCommandsKeepTheRelease -release v0.6.0
```

Each operation obeys the conventions of the API, which `components/osapi/api.md`
in osapi-io/specs states. `TestConventions`, in `internal/apicontract`, fails on
an operation that breaks one:

- An operationId is Pascal case, such as `GetJobs`.
- An operation answers when its work is done. Only an operation of a node with
  `no_wait` answers 202, with a `Location` header that names the job.
- A 201 has a `Location` header that names what it created.
- Each error is `{"error": "..."}`. The readiness probe's 503 is the one
  exception.
- A delete of the controller answers 204.
- A list of the controller answers `items` and `total_items`.

The operations of the controller itself, such as the agents and the jobs, move
to definitions in `internal/controller/endpoints/`. `osapi dsl endpoint` lists
them, and `osapi dsl endpoint spec get` lists each part of the DSL.
`TestEndpointParity` holds the spec of each group that moves to its hand-written
spec, until the group moves. The agent group is served, and its commands are
made, from its definition: `go generate ./internal/controller/endpoints/all`
writes its spec, routes, decoders and CLI commands under `gen/`, and
`just generate` joins its spec into the main one. A command prints from the
output type of its method. The tags of each field set how the value prints, and
`osapi dsl command spec get` has each tag. No command writes its own output:
when the type does not have the shape, change the type. A list of the row's own
type prints as a tree. The group's commands need no file in `cmd/`: the group's
one line, `CommandLong` and `SubDoc` give the help of its command and of each
`.Sub` segment. A new group starts from `osapi dsl endpoint create`, and
`just endpoint-scaffold-check` holds what it writes to its tests. The
`build-an-endpoint` skill has the steps. A type whose API name is different from
its Go name gets the `schema` tag, as a field gets `json`.
`osapi dsl endpoint spec get` describes the tag.

### Rules a domain has to follow

These rules apply to all domains. This page states each rule because you need it
to make the change. The page behind each link gives the reason.

- **One endpoint does not both create and update.** `POST` creates, with the
  name in the body. `PUT /{name}` updates, with the name from the path. If one
  endpoint does both, a 404 has no meaning.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/behaviors.md#what-the-definition-decides)
- **A create of a thing that exists is not an error. An update of a thing that
  is absent is an error.** A create is idempotent and an update is not. The
  caller that sends an update has stated that the thing exists.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/providers.md#the-idempotency-rule)
- **A permission that the built-in roles do not include reaches nobody.** The
  permission exists and the handler checks it, but no token can hold it. Nothing
  reports that the endpoint is unreachable. A behavior adds its permissions to
  the roles from its definition. For a hand-written domain, add them to
  `builtinRolePermissions`.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/permissions.md)
- **In the provider, validate again each value that becomes a path, a filename
  or a command argument.** Validation in the handler is not sufficient. The
  system stores the job and runs it later, so the provider is a second caller
  that comes after the handler. GHSA-7fjw-v3g9-326g was the result of this
  error.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/providers.md)
- **Declare each command line that runs as root.** `osapi dsl behavior spec get`
  has the rule, under "Root" and "Privileged".
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/least-privilege.md)
- **Send a secret to a command through stdin, never through an argument.** Use
  `RunPrivilegedCmdWithStdin`. The logs record arguments, and the process table
  shows them. GHSA-6gc6-px2x-q95j was the result of this error.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/exec.md)
- **A value that starts with a dash becomes a flag** if it reaches a command
  without a guard. The provider prevents that before it calls `internal/exec`.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/exec.md)
- **Run every command through `internal/exec`.** If you start a process
  directly, you lose the timeout, the argument logs, the stdin path for secrets
  and the testability. Nothing in the build tells you.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/exec.md)
- **Ten minutes is a maximum, not a default.** `internal/exec` always wraps the
  context of each command. A caller can ask for less time, but it cannot ask for
  more. A job that needs twenty minutes does not get them.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/exec.md)
- **Give each field that holds a secret the type `secret.Value`.** Redaction
  matches on the field name, and the audit redacts each `secret.Value` field of
  a behavior or an endpoint group by its name, with the fixed denylist in
  `sensitiveFields`. The type also keeps the value out of the spans and the
  chain records, and out of a flag. `TestSecretsAreTyped` in `internal/dslcheck`
  fails a `string` input field whose name is on the denylist. A field with a
  secret under a different name, such as `passphrase`, gets nothing without the
  type.
  [Why](https://github.com/osapi-io/specs/blob/main/components/osapi/audit.md)

## UI contributions

The React management dashboard is in `ui/`. The build embeds it in the Go
binary. [UI Development][ui-development] gives the prerequisites, the
development server, the code style and the component conventions.
[UI Architecture][ui-architecture] tells how the binary embeds the UI. It also
gives the component layers and the flow that generates the SDK.

[Prettier] formats the TypeScript and the CSS in `ui/`. [oxlint] examines the
TypeScript for problems. Its type-aware rules run in tsgolint, which reads the
types with TypeScript 7. `just test` checks the format, so CI makes sure that it
is correct.

```bash
just react-fmt-check   # Check UI formatting
just react-fmt         # Auto-fix UI formatting
just react-lint        # Run oxlint
just react-flows       # Run the flow tests against a controller (Linux)
```

The flow tests in `ui/flows` operate the UI in Chromium against a real
controller. [Playwright] runs them. `TestMain` of the integration suite starts
the controller and the agent. `test/integration/ui_test.go` gives Playwright
their URL, a token of the role admin, a token of the role read and the host of
the agent. Its build tag `ui` keeps it out of each run of `runs.txt`. The agent
runs only on Linux. The check `react-flows` of the UI Flows workflow runs the
flow tests on each pull request that changes `ui/` or `test/integration/`.

## Documentation

osapi uses [Docusaurus] for its documentation site. The pages are Markdown files
under `docs/docs/`, wrapped at 80 characters.

```bash
just docs-start     # Start local docs server
just docs-build     # Build docs for production
```

mdformat does not format the Docusaurus site under `docs/`. Prettier formats the
site, through the `docusaurus` module. CI makes sure that this format is correct
too. If you change a file under `docs/`, run `just docs-fmt-check`.

```bash
just docs-fmt-check   # Check formatting of the site
just docs-fmt         # Auto-fix formatting of the site
```

### The CLI reference pages

The CLI reference pages under `docs/docs/sidebar/usage/cli/` are generated from
the cobra commands. Do not edit them. Change the definition that makes the
command, or the command in `cmd/` when no definition makes it, then run
`just cli-docs-generate`:

- Each command under `osapi client` is `<resource> <verb>`, such as
  `agent facts list` or `node log source list`. The verb is `list`, `get`,
  `create`, `update` or `delete`, or an action that a CRUD verb does not say,
  such as `drain`, `exec` or `restart`. A noun is never the verb: list a noun's
  items with `list` under it. A local command has the same shape, such as
  `controller role list`. `TestCommandShape` in `cmd/root_test.go` and
  `osapi dsl command validate` fail on a verb that is not in `command.Verbs` or
  `command.Actions`, in `internal/cli/command/validate.go`. Add an action there
  only for a real action.
- Mark a required flag with `MarkFlagRequired`. `--help` and the page say
  "(required)" from it, so the flag's help does not.
- `Short` is one line, and `Long` tells what the command does in a few
  sentences. `--help` shows both.
- `Example` has one to three command lines, and no output.
- The annotations from `internal/cli/reference` are for the page only:
  `reference.Result` tells when the command returns `changed: true` or `false`
  and when it fails, `reference.Permission` names the permission that it needs,
  and `reference.Notes` has more detail. Put a fact in its annotation, not in
  `Long`. `just test` fails when a page does not agree with its command.
  `output.md` is the one page in that directory that a person writes.
- A behavior command is generated from the behavior definition, with its
  `Short`, `Long`, `Example` and annotations. Change the definition, run
  `go generate ./internal/behaviors/all`, then `just cli-docs-generate`.
- A new command that runs in the CLI and calls no API is a local command. Write
  it with the command DSL, in a group under `internal/cli/commands/`, not as a
  file in `cmd/`. Start a group with `osapi dsl command create`, then run
  `go generate ./internal/cli/commands/all` and `just cli-docs-generate`.
  `osapi dsl command spec get` lists each part of the DSL, and
  `osapi dsl command validate` checks each group. The `build-a-command` skill
  has the steps.

```bash
just cli-docs-generate   # Write the CLI reference pages
```

## Skills

The content of each skill is in the embedded skills,
`internal/skills/resources/`. A file in `.claude/skills/` only points an agent
to `osapi skill get`. Do not put the procedure there. Thus the skills have one
source, and the binary serves it.

**A change updates the skills in the same pull request.** A new or changed
command, flag, DSL option or check changes what a person or an agent can do with
osapi. Thus it changes each embedded skill that tells about it: the skills that
`osapi skill install` installs (`skills/`) and the skills for a checkout of
osapi (`dev-skills/`). Do this also when the feature is not complete. Write in
the skill what is not built yet, so that an agent stops there.
[Developing a skill][developing-a-skill] tells how.

## Before you commit

Run `just ready` before you commit. It corrects what a tool can correct, such as
the format of each file:

```bash
just ready
```

## Branches

Make all changes on a branch. Make the branch from `main`. Give it the name
`type/short-description`, where `type` is the [Conventional Commits] type:

- `feat/add-retry-logic`
- `fix/null-pointer-crash`
- `docs/update-api-reference`
- `refactor/simplify-handler`
- `chore/update-dependencies`

## Commit messages

Use [Conventional Commits] with the 50/72 rule:

- **Subject line.** 50 characters or fewer, in the imperative mood, with no
  period at the end.
- **Body.** Wrap it at 72 characters. Put a blank line between the subject and
  the body.
- **Format.** `type(scope): description`.
- **Types.** `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `ci`,
  `chore`.
- Tell what changed and why, not how.

Write commit messages that help the reader. Keep the number of commits in a pull
request small. Most pull requests have one commit. A large pull request can have
a few. Use squash and rebase to combine commits.

## Submit a pull request

- **Describe your changes.** Tell what changed and why. Then a reviewer does not
  have to read the diff to find the reason.
- **Links to issues and pull requests.** Link to related issues and pull
  requests. Tell how your change is different from that work, or how it adds to
  it.
- **Examples.** Add examples or screenshots that show the effect of your change.
- **Checks.** A pull request merges only when each check that branch protection
  requires passes. `.github/repos.json` names them.
- **Draft pull requests.** If your change is not complete but you want to
  discuss it, open the pull request as a draft. Start the discussion in a
  comment, not in the description. Then you can change the description later and
  keep the discussion.

## AI usage

We write this repository with the help of AI tools. The
[AI Usage Policy](AI_POLICY.md) applies to all contributions. Tell which tool
you used. Make sure that you can explain what your change does without the help
of an AI tool.

## FAQ

> I want to contribute. Where do I start?

All contributions are welcome, from a typo fix to a new feature. You can also
vote or comment on issues, or help answer questions.

> I need help. Where do I ask?

Open a [Discussion] on GitHub.

[avfs]: https://github.com/avfs/avfs
[building-a-behavior]: docs/docs/sidebar/development/behaviors.md
[building-an-endpoint]: docs/docs/sidebar/development/endpoints.md
[bun]: https://bun.sh
[constitution]: https://github.com/osapi-io/specs/blob/main/CONSTITUTION.md#audit-and-telemetry-are-part-of-the-design
[conventional commits]: https://www.conventionalcommits.org
[developing-a-skill]: docs/docs/sidebar/development/skills.md
[discussion]: https://github.com/osapi-io/osapi/discussions
[docusaurus]: https://docusaurus.io
[go]: https://go.dev
[go-playground/validator]: https://github.com/go-playground/validator
[golangci-lint]: https://golangci-lint.run
[job-architecture]: docs/docs/sidebar/architecture/request-flow.md
[just]: https://just.systems
[mdformat]: https://pypi.org/project/mdformat/
[mise]: https://mise.jdx.dev
[nats cli]: https://github.com/nats-io/natscli
[node.js]: https://nodejs.org
[oxlint]: https://oxc.rs/docs/guide/usage/linter
[playwright]: https://playwright.dev
[prettier]: https://prettier.io
[system-architecture]: docs/docs/sidebar/architecture/architecture.md
[ui-architecture]: docs/docs/sidebar/architecture/ui.md
[ui-development]: docs/docs/sidebar/development/ui-development.md
[uv]: https://docs.astral.sh/uv/
[your-first-behavior]: docs/docs/sidebar/development/your-first-behavior.md
