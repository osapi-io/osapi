# Resume

Resume the rollout of the Cluster spec.

Retries only the failed and the held hosts of the stored plan, and puts a denied
gate back to pending. Fix the cause that the error of each failed host names,
and start the agent of each held host, first.

```bash
osapi client cluster rollout resume [flags]
```

## Examples

```bash
osapi client cluster rollout resume --revision 7
```

## Result

The command prints:

```ansi
$ osapi client cluster rollout resume --revision 7
[38;2;103;234;147m✓[0m 0 resumed

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "result": "resumed", "revision": "0" }
```

## Permission

It needs the `cluster:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag         | Description                                                                                                                            | Default |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--revision` | The revision of the rollout that the caller read, as osapi client cluster rollout get gives it. A different revision is 409 (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
