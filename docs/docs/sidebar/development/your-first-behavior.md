---
sidebar_position: 6
---

# Your first behavior

In this tutorial, you build a behavior that reads and sets the message of the
day of a host, `/etc/motd`. At the end, it has an API route, CLI commands, a
docs page, telemetry, a setting and tests at each layer. You write the types,
the provider and some examples. osapi builds the rest from the definition, the
tests too.

[Building a behavior](behaviors.md) is the reference for everything used here.
This page is the walk through it.

## What we will build

A `motd` behavior with two methods:

| Method   | Does                         | Served at                       |
| -------- | ---------------------------- | ------------------------------- |
| `get`    | reads the message of the day | `GET /api/node/{hostname}/motd` |
| `update` | replaces it                  | `PUT /api/node/{hostname}/motd` |

and one setting, `behaviors.motd.path`, the file it manages.

## Before we start

You need a checkout of osapi with its tools, as [Contributing](contributing.md)
tells. A checkout is a clone of `osapi-io/osapi`. `dsl behavior create` writes
only into a directory whose `go.mod` is the module `github.com/osapi-io/osapi`.
osapi has no extensions yet, so the binary alone cannot build a behavior.

`osapi` on this page is the installed binary. It reads the DSL and the behaviors
that it has. `go run .` is the build of the checkout, which has `motd`. Thus
each step that writes, generates, checks or tests `motd` runs in the checkout,
with `go run .`, `go generate` or `just`.

In a new checkout, run these once:

```bash
mise trust
mise exec -- just fetch   # the shared recipes, in .just/remote
mise exec -- just deps    # the Go tools, and the packages of docs/ and ui/
mise exec -- just test
```

With an agent, the full tutorial is one request. The `build-a-behavior` skill in
this repository has these steps, and each coding agent in a checkout loads it:

```text
Build a motd behavior that reads and sets /etc/motd.
```

The agent runs the commands below and checks its own work with the same tests.
Reading on is how you review what it wrote.

## Check what exists

Before you write anything, ask the binary what it has:

```bash
osapi dsl behavior list
```

The list comes from the registry of the binary, so it is always current. If a
behavior similar to `motd` is there, extend it. Do not add a second one.

## Create it

The agent does not run as root, and its unit keeps `/etc` read-only. Thus the
agent cannot write `/etc/motd` itself. Root writes it, in a privileged step that
the behavior declares. The `managedfile` behavior writes a file and keeps a
record of it. It declares a `write` and a `remove` step, which root runs. So
`motd` requires `managedfile`:

```bash
go run . dsl behavior create --name motd --description "The message shown at login" --requires managedfile
```

That writes `internal/behaviors/motd/` and registers it with one import in
`internal/behaviors/all`. Nothing else outside the directory changes, now or
later.

```text
internal/behaviors/motd/
  behavior.go    behavior_public_test.go   the definition; validates it and runs the examples
  methods.go     methods_public_test.go    get and update, on a mocked provider
  provider.go                              the Provider interface
  linux.go       linux_public_test.go      the provider on Linux: keeps a value in a file
  settings.go                              behaviors.motd.path and its default
  types.go                                 the input and output types
  mocks/                                   the provider's double, generated
```

It is already a working behavior: a value kept in a file under
`/var/lib/osapi/agent`, which the agent writes as itself. Generate the mock and
the `gen/` directory:

```bash
go generate ./internal/behaviors/motd/mocks ./internal/behaviors/all
go run . dsl behavior validate
```

Now `gen/` has a handler for each method (`api_get.go` and `api_update.go`), the
route table in `api.go`, the commands in `cli.go`, the spec in `api.yaml`, and a
test next to each Go file. One test fails until the provider calls
`managedfile`: the examples fail the rule `used` for a behavior that it requires
and never calls.

The rest of the tutorial turns that value into the message of the day, which
root writes.

## Point the setting at /etc/motd

Settings are the fixed configuration of the agent. Each one gets a default, an
environment variable and an `agent start` flag:

```go title="internal/behaviors/motd/settings.go"
const defaultPath = "/etc/motd"

type Settings struct {
    Path string `mapstructure:"path" doc:"The file motd manages." validate:"required,startswith=/"`
}

var defaults = Settings{Path: defaultPath}
```

A value that changes with each call never goes here. It is the input of the
method.

## The types

The tags of the input and output types hold all of the contract. Each input
field becomes a flag and a request field. Each output field becomes a column and
a JSON field. The `value` of the scaffold already fits, so you only describe it:

```go title="internal/behaviors/motd/types.go"
type UpdateInput struct {
    Value string `json:"value" validate:"required" doc:"The message, shown at login" telemetry:"attr"`
}

type Entry struct {
    Value string `json:"value" doc:"The message"`
}

type Result struct {
    Changed bool `json:"changed" doc:"Whether the host changed"`
}
```

Notice `changed` on the write's output. Every write reports whether it changed
the host, which is what makes running it twice safe to reason about.

## The provider

The provider does the work. It reads the file itself, because each user can read
`/etc/motd`. It writes the file through `managedfile`, whose steps root runs:

```go title="internal/behaviors/motd/linux.go"
type linux struct {
    fs    avfs.VFS
    path  string
    files managedfile.Provider
}

func newLinux(
    h behavior.Host,
) (Provider, error) {
    files := managedfile.Through(
        behavior.Require[managedfile.Provider](h, managedfile.Behavior),
        h,
        Name,
    )
    if files == nil {
        return nil, behavior.ErrUnsupported
    }

    return &linux{fs: h.FS, path: behavior.Settings[Settings](h).Path, files: files}, nil
}

func (d *linux) Get(
    _ context.Context,
) (string, error) {
    data, err := d.fs.ReadFile(d.path)
    if errors.Is(err, fs.ErrNotExist) {
        return "", nil
    }

    return string(data), err
}

func (d *linux) Set(
    ctx context.Context,
    value string,
) (bool, error) {
    result, err := behavior.Call(
        ctx,
        managedfile.Behavior,
        managedfile.Update,
        d.files,
        managedfile.UpdateInput{Path: d.path, Content: value, Mode: "0644"},
    )
    if err != nil {
        return false, fmt.Errorf("motd update: %w", err)
    }

    return result.Changed, nil
}
```

`behavior.Require` gives the provider of `managedfile` on this host.
`managedfile.Through` makes it write through the steps of the behavior that
`Name` names, `motd`. `behavior.Call` calls the `update` method of
`managedfile`, so the trace shows the call as its own step, and its input is
validated. `managedfile` compares the file with the content first. Thus the same
message a second time changes nothing and says so. `behavior.Host` is what the
agent hands every provider: the platform, the filesystem, a command runner, the
file state store and the behavior's settings.

The definition declares the steps, and which paths they write. Root runs only
what it declares, and only on those paths:

```go title="internal/behaviors/motd/behavior.go"
const Name = "motd"

var Behavior = behavior.Register(behavior.Define(
    Name, "The message shown at login",
    behavior.Node,
    behavior.API,
    behavior.Area(types.AreaConfig),
    behavior.CLI,
    behavior.Config(defaults),
    behavior.Requires(managedfile.Behavior),
    behavior.Platform(behavior.PlatformLinux, newLinux),
    behavior.Options(managedfile.Steps(false, defaultPath)...),
    behavior.Writes(defaultPath),
    // the methods, below
))
```

`managedfile.Steps(false, defaultPath)` declares the steps `motd write` and
`motd remove`, held to `/etc/motd`. `false` says that a write to this path does
not give root to the caller. A behavior whose path could, such as a unit file,
says `true`. `go run . dsl behavior privileges get --name motd` shows the steps,
their paths and the capabilities of each.

The scaffold's own provider writes with `atomicfile.Write` as the agent. That
works only for a file that the agent owns, under `/var/lib/osapi/agent`. Each
file that the agent does not own goes through a step.

A provider declares each program that it runs. Use
`behavior.Root("program", args...)` for a program that it runs as root, with the
exact shape of its arguments. The root broker runs only a command line that the
shape matches. The call declares the files that the program writes itself with
`.Writes(paths...)`, or `.WritesNothing()` for a program that asks a daemon to
write, such as `systemctl`. Use `behavior.Runs("program")` for a program that it
runs as the agent's user. The tests fail when a program runs without its
declaration. `osapi dsl behavior spec get` has each of them, under "Root",
"Privileged", "Writes" and "UsesSteps".

## The examples

The examples are what the docs pages show, and they are also the provider's
tests. Each one says what the host looks like first and what the call changes:

```go title="internal/behaviors/motd/behavior.go"
behavior.Read("get", Get).
    Describe("Get the message of the day").
    Example("Before anything is set", GetInput{}, Entry{}).
    Example("The message", GetInput{}, Entry{Value: "Authorized use only."},
        behavior.After(UpdateInput{Value: "Authorized use only."}),
    ),
behavior.Write("update", Update).
    Describe("Replace the message of the day").
    AdminOnly().
    Explain("Writes the message to behaviors.motd.path, as root. Setting the "+
        "message that it already has reports changed: false.").
    Example("A new message", UpdateInput{Value: "Back at 5pm."}, Result{Changed: true},
        behavior.Wrote(defaultPath, "Back at 5pm."),
        behavior.Reads(GetInput{}, Entry{Value: "Back at 5pm."}),
    ),
```

`After` runs a different method first, here `update`, so that `get` has
something to read. `Wrote` says that the file has exactly that text after the
call. `Reads` says what `get` reads after the write. The integration test runs
it on a real host, so a write that reports `changed` but does nothing fails.
`validate` refuses a write example with no `Reads`, `ReadsNone` or `NoReadBack`.
`AdminOnly` makes `motd:write` a permission that only the `admin` role grants,
because root does the write. A provider that runs commands names them with
`Ran`. A provider that reads the output of a command gives it with `Prints`.
Declare what a method refuses in the same way, with
`.Fails("No message", UpdateInput{}, "value must not be empty")`, when the
provider checks for it.

## The provider's test

`linux_public_test.go` tests what an example cannot show, such as an error of
`managedfile`. The mock of a required behavior is the mock of its provider, from
`pkg/sdk/extension/behaviors/managedfile/mocks`. It has the methods of
`managedfile.Provider`, such as `Write` and `Read`, not the methods of the
behavior, such as `update`. `behavior.Call` maps one to the other:

```go title="internal/behaviors/motd/linux_public_test.go"
type LinuxPublicTestSuite struct {
    suite.Suite

    fs       avfs.VFS
    files    *managedfilemocks.MockProvider
    provider motd.Provider
}

func (s *LinuxPublicTestSuite) SetupSubTest() {
    ctrl := gomock.NewController(s.T())
    s.fs = memfs.New()
    s.files = managedfilemocks.NewMockProvider(ctrl)
    p, err := behavior.Provider(motd.Behavior, behavior.Host{
        Platform: behavior.PlatformLinux,
        FS:       s.fs,
        Settings: motd.Settings{Path: "/etc/motd"},
        Required: map[string]any{managedfile.Behavior.Name(): s.files},
    })
    s.Require().NoError(err)
    s.provider = p.(motd.Provider)
}
```

Each case of `TestSet` gives `s.files.EXPECT().Write(...)` its answer: a change,
no change, or an error.

## Generate and confirm

```bash
go generate ./internal/behaviors/all
go run . dsl behavior validate
go run . dsl behavior get --name motd
go run . config get --key behaviors.motd.path
```

`validate` checks the definition against every rule the platform relies on.
`get` shows the routes, permissions, platforms, types, the setting and the
telemetry, exactly as the binary registered them. `config get` shows the
setting's default, its environment variable `OSAPI_BEHAVIORS_MOTD_PATH` and its
`agent start` flag `--motd-path`.

## The tests we did not write

```bash
just test
```

You wrote one test, of the provider. `methods_public_test.go` from the scaffold
calls each method on a mock provider. `behavior_public_test.go` validates the
definition. It has one line, `extensiontest.Check(s.T(), motd.Behavior)`, that
runs the examples and refusals through the methods and the provider. osapi
generates the rest from the definition:

| What                   | Checks                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ---------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The provider, on Linux | Each example on a fake host gives its output and its effects; `update` run twice reports `changed: false`; a failing call never panics                                                                                                                                                                                                                                                                                                               |
| The API                | `gen/api_public_test.go`, one suite for every method: each example through the real handler, the response matching the spec, broadcast, 401, 403, 500, and a missing `value` is a 400                                                                                                                                                                                                                                                                |
| The CLI                | `gen/cli_public_test.go`: each example's flags, given to the generated command, send the example's input                                                                                                                                                                                                                                                                                                                                             |
| The live server        | `go test -tags integration` runs `get` against a real agent, and the writes too with `OSAPI_INTEGRATION_WRITE_BEHAVIORS=1`; CI's `Integration` step runs them as root, with `OSAPI_INTEGRATION_WRITE_BEHAVIORS=1`, on its throwaway Linux runner, each from its item deleted; a behavior with no `delete` gets its item back afterwards, through `get` and `update`. A write example sets its starting state with `After`, which a live host can run |

To see them for `motd` alone:

```bash
go test ./internal/behaviors/motd/... -v
```

Write a provider test only for what an example cannot show, such as an error or
a parser's edge cases.

## Run it

Start osapi with a token, as [Getting Started](../intro.md) shows, then:

```bash
osapi client node motd update --target web-01 --value "Back at 5pm."
osapi client node motd get --target web-01
osapi client node motd update --target web-01 --value "Back at 5pm."
```

Notice the second `update` reports no change: the host already has that message.

Then verify the behavior on this host. `osapi dsl behavior verify` runs each
read and each write example of `motd` on the agent of this host, and removes
what each example made. It reports each example that failed, or that the policy
of the agent recorded, with the declaration that its evidence points to. Run it
with the binary that you started osapi with, because that build has `motd`:

```bash
osapi dsl behavior verify --name motd --json
```

[`osapi dsl behavior verify`](../usage/cli/dsl/behavior/verify.md) tells more.

## What we built

One directory, one import line, and a behavior with:

- `GET` and `PUT` routes, permission checks granted to the built-in roles,
  broadcast targeting and the `{job_id, results[]}` envelope
- `osapi client node motd get` and `update`, with typed flags
- an OpenAPI spec, under API
- a docs page under Behaviors, with each example rendered as the CLI prints it
  and what it changes on the host
- a provider the agent builds on each Linux family, which root runs only through
  the two steps that it declares
- a span and three metrics on every call
- a setting with a default, an environment variable, a flag and validation
- provider, API, CLI and integration tests, from the examples.

Next: [Building a behavior](behaviors.md) has every option and tag, and
[Behaviors](../reference/behaviors/behaviors.mdx) shows the ones osapi ships.
