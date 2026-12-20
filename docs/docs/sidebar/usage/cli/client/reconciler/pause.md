# Pause

Pause a reconciler.

Use it to fix a host by hand while the reconciler does not change it back.
Resume it after. A loop that the process does not work without, such as a
heartbeat, and a loop of an agent or of NATS do not pause.

```bash
osapi client reconciler pause [flags]
```

## Examples

```bash
osapi client reconciler pause --name hostname
```

## Result

The command prints:

```ansi
$ osapi client reconciler pause --name hostname
[38;2;103;234;147m✓[0m hostname paused

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "hostname", "result": "paused" }
```

## Permission

It needs the `reconciler:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag     | Description                                                  | Default |
| -------- | ------------------------------------------------------------ | ------- |
| `--name` | The reconciler, from osapi client reconciler list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
