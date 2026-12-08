# Run

Run a reconciler now.

With no --key, each key that the reconciler saw goes in its queue. The command
returns at once: get shows the results.

```bash
osapi client reconciler run [flags]
```

## Examples

```bash
osapi client reconciler run --name hostname
osapi client reconciler run --name hostname --key agents.web-01
```

## Result

The command prints:

```ansi
$ osapi client reconciler run --name hostname
[38;2;103;234;147m✓[0m hostname queued

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "hostname", "result": "queued" }
```

The command prints:

```ansi
$ osapi client reconciler run --name hostname --key agents.web-01
[38;2;103;234;147m✓[0m hostname queued

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "hostname", "result": "queued" }
```

## Permission

It needs the `reconciler:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag     | Description                                                                                   | Default |
| -------- | --------------------------------------------------------------------------------------------- | ------- |
| `--key`  | The key to put in the queue, such as agents.web-01. Empty is each key that the reconciler saw |         |
| `--name` | The reconciler, from osapi client reconciler list (required)                                  |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
