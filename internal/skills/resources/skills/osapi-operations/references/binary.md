# The binary

## Its build

```bash
osapi version --json
```

The output has the build of this binary: `version`, `commit`, `tree_state`,
`build_date`, `go_version` and `platform`. It also has `extensions`, with an
item for each extension that the binary has. An item has `name`, `kind`,
`module`, `module_version`, `sum` and `sum_status`, as in
`osapi extension list --json`. A release has no extension, so `extensions` is
`[]`.

[`osapi version`](https://osapi-io.github.io/osapi/sidebar/usage/cli/version)
has the table and the JSON.

## A build with extensions

```bash
osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 -o ./dist/osapi --json
GOOS=linux GOARCH=arm64 osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 \
  -o ./dist/osapi-linux-arm64 --json
osapi xbuild --with github.com/acme/gohai-raid=../gohai-raid \
  --with github.com/osapi-io/osapi=. --json   # in a checkout of osapi
osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 --sign --json  # and the controller signs it
```

`osapi xbuild` builds an osapi binary with each extension of `--with` compiled
in, such as a gohai extension. It runs the go command, so the computer needs Go
on `PATH`. `--with` takes `<package>`, `<package>@<version>` or
`<package>=<dir>`. The binary builds from the version of this osapi, and has the
UI of that release. xbuild checks the UI against `checksums.txt` of the release
and its attestation, as `osapi cluster apply` checks a release, and stops when a
check fails. A development build of osapi refuses: give
`--with github.com/osapi-io/osapi=<dir>` for a checkout. Then the binary has the
`ui/dist` of the checkout, and no UI when it has none.

The output has `path`, `sha256`, `platform`, `with`, `ui`, `ui_from` and `next`,
the steps after the build. `ui` is false for a binary with no UI. The build
information of the binary keeps each `--with`. `--sign` asks the controller of
the config of the CLI to sign the SHA-256 and the module of each extension,
which needs `build:sign`, and writes the signature beside the binary as
`<path>.sig`. The output then has `key`, the number of the build key, and
`signature`, the file. Run `<path> version --json` to see `extensions`. Give the
`path` of each platform of the hosts in `binaries` of the cluster file:
`osapi cluster apply` refuses a platform with no path when the binary that runs
it has extensions.

[`osapi xbuild`](https://osapi-io.github.io/osapi/sidebar/usage/cli/xbuild) has
the flags and the JSON.

## The extensions of a binary

```bash
osapi extension list --json                   # each extension: name, kind, module, version, sum, status
osapi extension get --name acme.hello --json  # one extension: privileged, the fact of a collector
osapi extension spec get --json               # the parts of an extension, and what is not built
osapi extension validate --json               # each problem of each extension, with its fix
```

An extension is a behavior, an endpoint group or a reconciler of osapi, or a
collector of gohai, that a build of `osapi xbuild` compiles in. Its name is
`<vendor>.<name>`, such as `acme.hello`, and no built-in name has a dot. The dot
stays in its route, its permission, its command and its setting:
`/api/node/{hostname}/acme.hello`, `acme.hello:read` and
`behaviors.acme.hello.<key>`. A behavior of an extension is on the API, as a
built-in is.

Each part of an extension has `source`: its vendor and its `module@version`,
such as `acme github.com/acme/osapi-backup@v0.4.0`. Each behavior and each group
of `endpoints` of `osapi client catalog get --json` has it, and so does each
reconciler of `osapi client reconciler list --json` and
`osapi client reconciler get --json`. The SOURCE column of
`osapi dsl behavior list`, `osapi dsl reconciler list` and
`osapi client reconciler list` shows it, or `built-in` for a part of osapi. A
built-in has no `source` in `--json`.

These commands read the extensions of the binary that runs them. An item of
`list` has `name`, `kind`, `module`, `module_version`, `sum` and `sum_status`.
`kind` is `behavior`, `endpoint`, `reconciler` or `collector`. `sum` is the
`go.sum` hash of the module, `h1:...`, from the build information of the binary.
`sum_status` is `verified` when the public log of the Go checksum database has
the hash, `private` when it does not or cannot be reached, and `devel` for a
module with no hash, such as one that a `replace` points to a directory. A
module of `GONOSUMDB` or `GOPRIVATE` is `private` with no lookup. `get` adds
`privileged`, which is `true` when the extension needs the privileges of root,
the `fields` and the `reads` of the fact of a collector, and `more`, the
commands that show the rest of a part of osapi. `validate` checks each part with
the rules of its kind, and exits 1 when one breaks a rule.

[`osapi extension list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/extension/list),
[`osapi extension get`](https://osapi-io.github.io/osapi/sidebar/usage/cli/extension/get),
[`osapi extension spec get`](https://osapi-io.github.io/osapi/sidebar/usage/cli/extension/spec/get)
and
[`osapi extension validate`](https://osapi-io.github.io/osapi/sidebar/usage/cli/extension/validate)
have the tables and the JSON.

## The code of an extension

The `osapi-extension` skill has each step, from `osapi extension create` to a
host that runs the part.
[Add an osapi behavior extension](https://osapi-io.github.io/osapi/sidebar/operate/add-a-behavior-extension)
has the steps of a behavior, with their output. These commands are the first
steps:

```bash
osapi extension create --name acme.hello --kind behavior --json  # a new module
go tool osapi extension generate --json                # in the module of the extension
osapi extension generate --dir ../osapi-hello --json
```

`osapi extension create` writes a module with one part of the kind: `behavior`,
`endpoint`, `reconciler` or `collector`. The module has the definition of the
part and its test, a `tool` directive that pins osapi, a package that imports
the part, and a CI workflow. Then the command runs `go mod tidy`. The module
requires the version of this osapi. A development build of osapi has no version
that `go get` can fetch: give `--osapi-path` for a checkout, or
`--osapi-version`. gohai writes the module of a collector, which pins gohai. The
output has `files` and `next`, the steps after the command.
[`osapi extension create`](https://osapi-io.github.io/osapi/sidebar/usage/cli/extension/create)
has the flags and the JSON.

`osapi extension generate` runs the generators of osapi on the behaviors and the
endpoint groups of an extension module, as osapi runs them on its own. It writes
the gen package of each part: the endpoint group of a behavior, its spec, its
routes, its decoders, its commands and their tests. It also writes `gen/step` of
the module: a typed step of osapi-orchestrator for each method of each behavior
with an API, such as `AcmeHelloGet`. A plan calls it as it calls a built-in
step. Then the command runs `go mod tidy`, because `gen/step` imports
osapi-orchestrator. Thus `go.mod` and `go.sum` change. The module pins osapi
with a `tool` directive, and the generators build from the osapi that the module
requires. The command runs the go command, so the computer needs Go on `PATH`.

The output has `module`, `dir`, `osapi`, `parts`, `generated` and `next`.
`osapi` is the version of osapi that the generators built from, or the directory
of a `replace`. `parts` has the `kind` and the `name` of each behavior, endpoint
group and reconciler that the module registers. `generated` has each gen
package, and `gen/step`. After the command, run `go test ./...`, commit each gen
directory, `go.mod` and `go.sum`, and build a binary with
`osapi xbuild --with <module>=<dir>`.

The command refuses a module that registers no part. A module whose parts have
no generated code, such as one with only a reconciler, has nothing to generate:
`generated` is `[]`, and `next` has only the step of `osapi xbuild`.

[`osapi extension generate`](https://osapi-io.github.io/osapi/sidebar/usage/cli/extension/generate)
has the flags and the JSON.

## Its skills in a repository

```bash
osapi skill install --tool claude,codex --json           # write the skills and the osapi section of AGENTS.md
osapi skill install --tool claude,codex --check --json   # change no file, and exit 1 when a file is not current
```

`files` has each file and its `status`: `created`, `updated`, `unchanged` or
`removed`. With `--check`, the status is what an install would do, and the
command exits 1 when `changed` is more than 0. `next` has the steps after the
command. After an install, commit the files, and run the check in CI. After a
check that found a file that is not current, run the install. Run the check
after each upgrade of osapi.

[`osapi skill install`](https://osapi-io.github.io/osapi/sidebar/usage/cli/skill/install)
has the flags and the JSON.
