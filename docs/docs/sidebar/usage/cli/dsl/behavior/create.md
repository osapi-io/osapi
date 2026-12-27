# Create

Write a new behavior's standard layout in an osapi checkout.

Before you change anything, the result builds, validates and passes every test.
Then change the types, the provider and the examples to what the behavior
manages. Writes nothing when the name is taken. The behavior is directly under
node: its routes are `/api/node/{hostname}/<name>` and its commands
`osapi client node <name>`. To nest it under a parent, add `behavior.Of` or
`behavior.Under` to its definition.
[Your first behavior](../../../../development/your-first-behavior.md) walks
through the rest.

A new behavior is one an operator calls, with an API and commands. Work that two
behaviors share, such as writing a file, becomes an internal behavior that the
two require: add `behavior.Internal` to it then, and `behavior.Requires` to each
user. `osapi dsl behavior validate` fails an internal behavior that no behavior
requires.

`--requires` names the behaviors that the new one is built on. For each, it
writes `behavior.Requires`, the `behavior.Require` in the builder and a field of
the provider. You write each `behavior.Call`: until an example calls a required
behavior, the tests fail the rule `used`.

`--path` is an osapi checkout: a directory with a `go.mod` whose first line is
`module github.com/osapi-io/osapi`, such as a clone of osapi-io/osapi. It
refuses a different directory with `is not an osapi checkout`. A behavior of an
extension is in a module of its own: `osapi extension create --kind behavior`
writes one with the binary alone.

```bash
osapi dsl behavior create [flags]
```

## Examples

```bash
osapi dsl behavior create --name motd --description "The message shown at login"
osapi dsl behavior create --name motd --description "The message shown at login" --path ~/src/osapi
osapi dsl behavior create --name ntpconf --description "The NTP config" --requires managedfile
```

## Result

The command prints:

```ansi
$ osapi dsl behavior create --name motd --description "The message shown at login"
[1;38;2;0;213;255mBehavior:[0m
  [38;2;10;143;176mName:[0m  motd

[1;38;2;255;0;255mFiles (6):[0m
  [38;2;176;48;176mPATH[0m
  internal/behaviors/motd/behavior.go
  internal/behaviors/motd/behavior_public_test.go
  internal/behaviors/motd/linux.go
  internal/behaviors/motd/methods.go
  internal/behaviors/motd/provider.go
  internal/behaviors/all/all.go

[1;38;2;255;209;0mNext (5):[0m
  [38;2;176;143;0mSTEP[0m
  go generate ./internal/behaviors/motd/mocks ./internal/behaviors/all
  change the types, the provider and the examples in internal/behaviors/motd
  go generate ./internal/behaviors/all
  osapi dsl behavior validate
  just test
```

With `--json`, the command prints:

```json
{
  "name": "motd",
  "files": [
    {
      "path": "internal/behaviors/motd/behavior.go"
    },
    {
      "path": "internal/behaviors/motd/behavior_public_test.go"
    },
    {
      "path": "internal/behaviors/motd/linux.go"
    },
    {
      "path": "internal/behaviors/motd/methods.go"
    },
    {
      "path": "internal/behaviors/motd/provider.go"
    },
    {
      "path": "internal/behaviors/all/all.go"
    }
  ],
  "next": [
    {
      "step": "go generate ./internal/behaviors/motd/mocks ./internal/behaviors/all"
    },
    {
      "step": "change the types, the provider and the examples in internal/behaviors/motd"
    },
    {
      "step": "go generate ./internal/behaviors/all"
    },
    {
      "step": "osapi dsl behavior validate"
    },
    {
      "step": "just test"
    }
  ]
}
```

## Flags

| Flag            | Description                                                                                                              | Default |
| --------------- | ------------------------------------------------------------------------------------------------------------------------ | ------- |
| `--description` | What it manages, in one line (required)                                                                                  |         |
| `--name`        | The behavior's name: lowercase letters and digits (required)                                                             |         |
| `--package`     | The Go package and directory, when it is not the name: package is a Go keyword, so --name package --package packages     |         |
| `--path`        | The osapi checkout to write into                                                                                         | `.`     |
| `--requires`    | Behaviors it is built on, such as managedfile: it writes the Requires, the behavior.Require and a provider field of each |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
