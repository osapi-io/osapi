---
name: osapi-extension
description: >-
  Write an osapi extension, a behavior, an endpoint group, a reconciler, a sink
  type of the audit log, a vault type or a gohai collector in a Go module
  outside osapi, test it, build osapi with it, and put the build on the hosts.
  Use when asked to add a behavior, a route, a reconciler, a receiver of the
  audit log or a backend of the secrets to osapi outside its repository, to
  start an extension module,
  to build osapi with an extension, to see or stop an extension in the fleet,
  or when osapi extension validate, osapi extension generate or go test refuses
  an extension.
---

# Write an extension

An extension is a part of osapi in a Go module outside osapi: a behavior, an
endpoint group, a reconciler, a sink type of the audit log, a vault type or a
gohai collector. The `init` of its package registers each part. `osapi xbuild`
builds an osapi binary that has the extension. A part of an extension gets what
a built-in part gets: a route, a command, a permission, a part of the API spec,
audit entries and spans.

Decide first:

- A behavior that many teams need goes into osapi as a built-in, through a pull
  request to osapi. An extension is for a part that only one team needs.
- A fact that each host has goes into gohai as a built-in collector. A collector
  extension is for a fact that only one program needs.
- A workflow across hosts, such as a rolling upgrade of a group, goes into
  osapi-orchestrator. It calls the behaviors of osapi, and it is not an
  extension.
- When a behavior of osapi already does the work, use the osapi skill.
  `osapi dsl behavior list --json` gives each behavior of the binary.

In the module, run osapi as `go tool osapi`. `go.mod` has osapi as a tool, so
`go tool osapi` is the osapi that the module requires, and what it prints agrees
with the code. The osapi binary has the parts and the rules of an extension.
Read them from the binary, with `--json`. Do not copy them into a page or a
skill: a copy is not correct after the next release.

| Command                                         | What it gives                                                   |
| ----------------------------------------------- | --------------------------------------------------------------- |
| `go tool osapi extension spec get --json`       | Each part of an extension, its names, its steps and its checks  |
| `go tool osapi dsl behavior spec get --json`    | Each option, method, example and field tag of a behavior        |
| `go tool osapi dsl endpoint spec get --json`    | Each option, method, error and field tag of an endpoint group   |
| `go tool osapi dsl reconciler spec get --json`  | Each option of a reconciler, its handler, a fix and the checks  |
| `go tool osapi dsl sink spec get --json`        | Each part of a sink type: its config, open, `Env` and `Send`    |
| `go tool osapi dsl vault spec get --json`       | Each part of a vault type: its config, open, `Env` and `Vault`  |
| `go tool osapi sdk get --name <package> --json` | Each name of a package of the extension kit, such as `behavior` |
| `go tool osapi dsl behavior list --json`        | The built-in behaviors, which a behavior can require            |
| `osapi extension create --help`                 | The files that create writes                                    |
| `go tool osapi xbuild --help`                   | How to build an osapi binary with the extension                 |
| `go tool osapi help <command> --json`           | The flags of a command, such as `client extension disable`      |

The last kind of each spec is what osapi does not support yet, such as the deps
of an endpoint group of an extension. When the task needs one of them, stop, and
tell the person what is missing. Do not build around it.

## 1. Start the module

```bash
osapi extension create --name <vendor>.<name> --kind <kind> --module <module path> --json
cd <vendor>-<name> && go tool osapi extension generate --json && go test ./...
```

The name is your organization, a dot, and the part, such as `acme.hello`. The
kind is `behavior`, `endpoint`, `reconciler`, `sink`, `vault` or `collector`.
The test passes with no change. create writes the part, its test, a `tool`
directive that pins osapi, a package that imports the part, and a CI workflow.
Its output has `files`, then `next`, the steps to run next.

The module requires the version of the osapi that runs create. A development
build of osapi has no version that `go get` can fetch: give
`--osapi-version <release>`, or `--osapi-path <checkout>`.

For a collector, gohai writes the module, which pins gohai. In the module,
`go tool gohai extension spec get --json` gives the parts of a collector, and
`go tool gohai skill install` writes the skills of gohai. Do the steps of the
`gohai-extension` skill of gohai to write and test the collector. Then do step 4
of this skill to build osapi with it.

## 2. Write the part

Change the part of the module to yours. First read the part of its kind in
`go tool osapi extension spec get --json`. Then read the spec of its DSL, and
obey it:

- A behavior: `go tool osapi dsl behavior spec get --json`. Give each method
  examples, which are its tests. Declare each program that a method runs as
  root, with the `Root` or the `Privileged` part, and what it writes, with
  `.Writes(...)` or `.WritesNothing()`. The policy of osapi confines each `Root`
  call that is not `RootEquivalent()` in a domain and a profile of its own,
  which it makes from these declarations: the call can write only what it
  declares. Declare each file that a provider reads with `ReadsFiles`: the
  policy of the agent lets it read only the files that the behavior declares,
  and a test does not find a read that it does not declare. Give each field a
  `json` tag and a `doc` tag. Before a provider does generic work, such as a
  write of a file, read the chains part. A behavior can require a behavior of
  the kit, such as `managedfile`, and call it with its types.
- An endpoint group: `go tool osapi dsl endpoint spec get --json`. A group runs
  in the controller, with the credentials of the controller.
- A reconciler: `go tool osapi dsl reconciler spec get --json`. A reconciler of
  an extension runs in the controller.
- A sink type: `go tool osapi dsl sink spec get --json`. Give each field of the
  config struct a `mapstructure` name, a `doc` tag and its `validate` rules.
  Read a secret only with `Env.Secret`, for each batch, and put none in an
  error. An error of `Send` makes osapi try the batch again.
- A vault type: `go tool osapi dsl vault spec get --json`. Its sentence names
  its backend, which the approval shows. Return `vault.ErrNotFound` for a key
  that is not there. Put no value in an error.
- A migration of a state of the module:
  `go tool osapi dsl migration spec get --json`. Name it `<vendor>.<name>`, with
  the next number of the module. Declare its units with `Stops` and each file
  that it reads and writes. The approval names them, and the install runs it in
  a unit of its own domain, which writes only these paths.

## 3. Generate and test it

```bash
go tool osapi extension generate --json
go test ./...
```

generate writes the gen package of each behavior and each endpoint group: its
routes, its spec, its decoders, its commands and their tests. It also writes
`gen/step` of the module: a typed step of osapi-orchestrator for each method of
each behavior with an API, such as `AcmeHelloGet`. A plan calls it as it calls a
built-in step. `gen/step` imports osapi-orchestrator, thus generate then runs
`go mod tidy`, and `go.mod` and `go.sum` change. A reconciler, a sink type and a
vault type have no generated code. Run generate after each change to a behavior
or a group, and commit each gen directory. The CI workflow of the module fails
when a gen directory is not current.

Change the test of the part to yours, with a row for each case:

- A behavior: keep the row that calls `extensiontest.Check`. It runs each rule,
  each example and each refusal on a fake host, with the provider of each
  platform, and gives each problem with its fix.
- An endpoint group: call each method with its input, and check its output. The
  generated tests send a request to each route.
- A reconciler: call `Reconcile` with a request, and check its result.
- A sink type: call `Check` with a config block, and `Open`, then `Send` a batch
  to a fake receiver, and check what it got.
- A vault type: call `Open`, then `Put`, `Get` and `Delete` a key.
- A migration: call `migrationtest.Run` on a fake host, and
  `migrationtest.Check` on the directory of the migrations.

Fix each problem, and run it again until it passes.

## 4. Build osapi with it, and check the build

```bash
go tool osapi xbuild --with <module path>=. -o bin/osapi --json
bin/osapi extension validate --json
bin/osapi extension get --name <vendor>.<name> --json
```

A development build of osapi refuses. Then also give
`--with github.com/osapi-io/osapi=<checkout>`. `validate` checks each part with
the rules of its kind, and exits 1 with each problem and its fix. `get` gives
`privileged`, and `more`, the commands that show the rest of the part.

A sink of `controller.audit.sinks` or a vault of `controller.secrets.vaults`
with `type: <vendor>.<name>` and a `config` block uses the type.
`bin/osapi config validate --json` checks the block.

Then build one binary for each platform of the hosts, from a tag of the module:

```bash
GOOS=linux GOARCH=amd64 go tool osapi xbuild --with <module path>@<version> \
  -o dist/osapi-linux-amd64 --sign --json
```

`--sign` asks the controller of the config of the CLI to sign the SHA-256 and
the module of each extension, with the powers that each extension declares. It
needs `build:sign`, and writes the signature beside the binary as `<path>.sig`.
An agent installs only a release or a build that a key of the fleet signed. The
controller does not sign a build with an extension that a person disabled at
that version.

The controller signs a build only when an admin approved each module at its
version with its `go.sum` hash. The first signature of a new version fails with
the ID of a pending request. An admin reads the declared powers and decides:

```bash
osapi client extension approval get --id <id> --json
osapi client extension approval approve --id <id> --json
osapi client extension approval deny --id <id> --reason "<why>" --json
```

Then run the `xbuild --sign` again. The approval covers the module at the
version with the hash, and the powers that it declares. It does not cover the
code: on a host, the policy of the agent holds the code to its declarations, and
`confined` names the domain and the profile that hold each root call. A relaxed
setting or a root-equivalent call or step lets the code do more than its files
and programs. A module of a directory, `<package>=<dir>`, has no hash, and no
approval covers it: install such a build with `--allow-unsigned`. The
`osapi-operations` skill, `references/fleet.md`, has the approval list.

## 5. Put the build on the hosts

Give the path of the build of each platform in `binaries` of the cluster file,
then run `osapi cluster apply --json`:

```yaml
binaries:
  linux/amd64: ./dist/osapi-linux-amd64
  linux/arm64: ./dist/osapi-linux-arm64
```

When the controller answers, apply asks it to sign each build before the copy. A
module that waits for an approval stops the run with the ID of its request:
approve it, then run apply again. A release does not have the extension, so
apply refuses a platform with no path in `binaries`. Then check the fleet, and
run the part:

```bash
osapi client extension list --json
osapi client agent get --hostname web-01 --json
osapi client node acme.hello get --target web-01 --json
```

`extension list` gives each version of each extension, with its `hosts`. Each
host must have the extension at the version of the controller. `extensions` of
`agent get` has `differs` for each extension that is different on the host. The
controller refuses a target with a host that does not have the extension, and
names each such host. A `privileged` behavior runs its work as root only on a
host whose admin runs
`sudo osapi agent privileged enable --name acme.hello --json`.

## 6. See and stop it in the fleet

```bash
osapi client extension list --json
osapi client extension disable --name <vendor>.<name> --reason "<why>" --json
osapi client extension enable --name <vendor>.<name> --json
```

`disable` is the kill switch. The controller refuses the routes and the jobs of
the extension and stops its reconcilers. The agents do not run its behaviors or
its collector. `--version` disables one module version. The two need
`extension:write`. The code stays in the binary, and its `init` runs at the
start. Thus the switch is not a defence against a malicious extension. To remove
the extension, build a binary without it, and put that binary on the hosts.

## 7. Upgrade osapi

Change the version of osapi in `go.mod`, generate again, then write the skills
and the osapi section again. The `go mod tidy` of generate takes the latest
release of osapi-orchestrator. When that release requires a newer osapi, the
module then requires that osapi too. Then generate again, with that osapi:

```bash
go get github.com/osapi-io/osapi@<version>
go tool osapi extension generate --json && go test ./...
go tool osapi skill install --tool claude --tool codex
```

Run `go tool osapi skill install --tool claude --tool codex --check` in CI. It
fails when the skills do not agree with the osapi of `go.mod`.

## The pages of the commands

Each command has a page on the docs site: its flags, its examples and its JSON.
[references/pages.md](references/pages.md) links the page of each command that
this skill names.
