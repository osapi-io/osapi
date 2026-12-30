# Approve

Approve a gate of the rollout.

Read the rollout with osapi client cluster rollout get first: the hosts of the
batches before the gate, their errors and the failures. The batch of the gate
starts at once.

```bash
osapi client cluster rollout approve [flags]
```

## Examples

```bash
osapi client cluster rollout approve --id 7-2
```

## Result

The command prints:

```ansi
$ osapi client cluster rollout approve --id 7-2
[38;2;103;234;147m✓[0m 7-2 approved

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "id": "7-2", "result": "approved" }
```

## Permission

It needs the `cluster:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag   | Description                                                                                                                       | Default |
| ------ | --------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--id` | The ID of the gate: the revision of the spec and the number of its batch, as osapi client cluster rollout get gives it (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
