# Deny

Deny a module of an extension.

The controller refuses a build with the module at the version, and the fleet
disables its extensions at the version, as osapi client extension disable does.
osapi client extension enable takes the denial off, and the next signature asks
again.

```bash
osapi client extension approval deny [flags]
```

## Examples

```bash
osapi client extension approval deny --id 3f2a9c1d0b7e4a56 --reason "it reads the keys of the agent"
```

## Result

The command prints:

```ansi
$ osapi client extension approval deny --id 3f2a9c1d0b7e4a56 --reason "it reads the keys of the agent"
[38;2;103;234;147m✓[0m 3f2a9c1d0b7e4a56 denied

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "id": "3f2a9c1d0b7e4a56", "result": "denied" }
```

## Permission

It needs the `extension:approve` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag       | Description                                                                                                           | Default |
| ---------- | --------------------------------------------------------------------------------------------------------------------- | ------- |
| `--id`     | The ID of the entry, as osapi client extension approval list and the answer of a signature give it (required)         |         |
| `--reason` | Why the module is denied, which the entry, the refusal of a signature and the deny list of the agents show (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
