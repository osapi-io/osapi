# Update

Write the Cluster spec.

The file is the spec, as YAML or JSON. osapi cluster apply writes it after it
installs each host. A different revision is a conflict: read the spec again, and
write it on the new revision. To take a host out of the cluster, give its line
remove: true, and delete the line when osapi client reconciler get --name
cluster shows the note removed.

```bash
osapi client cluster update [flags]
```

## Examples

```bash
osapi client cluster update --file cluster.yaml --revision 3
```

## Result

The command prints:

```ansi
$ osapi client cluster update --file cluster.yaml --revision 3
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mRevision:[0m  4

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "revision": 4
}
```

## Permission

It needs the `cluster:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag         | Description                                                                                       | Default |
| ------------ | ------------------------------------------------------------------------------------------------- | ------- |
| `--file`     | Path to the local file with the spec, as YAML or JSON (required)                                  |         |
| `--revision` | The revision that the writer read, 0 when the controller has no spec. A different revision is 409 |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
