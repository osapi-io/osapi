# Delete

Delete the Cluster spec.

It removes nothing from a host: each host keeps osapi and its config, and the
Cluster reconciler no longer changes it. A different revision is a conflict:
read the spec again. The next osapi cluster apply writes a new spec. To take
osapi off a host, give its line remove: true in the spec instead.

```bash
osapi client cluster delete [flags]
```

## Examples

```bash
osapi client cluster delete --revision 3
```

## Result

The command prints:

```ansi
$ osapi client cluster delete --revision 3
[38;2;103;234;147m✓[0m cluster deleted

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "cluster", "result": "deleted" }
```

## Permission

It needs the `cluster:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag         | Description                                                               | Default |
| ------------ | ------------------------------------------------------------------------- | ------- |
| `--revision` | The revision that the caller read. A different revision is 409 (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
