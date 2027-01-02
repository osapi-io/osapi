# Get

Deprecated: run osapi client cluster migration get, which this runs.

Deprecated, and v0.6.0 removes it: run osapi client cluster migration get. It
warns, then reads GET /api/cluster/migration/&#123;name&#125;, as the new
command does, and prints the answer in the shape that this command had. It lists
only the hosts where the migration did not run. It needs no cluster file and no
SSH, and ignores --file and --allow-unsigned. It needs the controller of the CLI
config and a token with install:read and cluster:read. A migration that only
this CLI has, and not the build of the controller, is a 404: osapi cluster apply
--dry-run plans a newer build over SSH.

```bash
osapi cluster migration get [flags]
```

## Examples

```bash
osapi cluster migration get --name move-audit-log
osapi cluster migration get --name move-audit-log --json
```

## Result

The command prints:

```ansi
$ osapi cluster migration get --name move-audit-log
[1;38;2;0;213;255mMigration:[0m
  [38;2;10;143;176mName:[0m  move-audit-log

[1;38;2;255;0;255mHosts (1):[0m
  [38;2;176;48;176mADDRESS     [0m[38;2;176;48;176mMIGRATIONS  [0m[38;2;176;48;176mHOST[0m
  192.0.2.11  5           web-01
```

With `--json`, the command prints:

```json
{
  "name": "move-audit-log",
  "hosts": [
    {
      "address": "192.0.2.11",
      "migrations": [
        {
          "number": 5,
          "name": "move-audit-log",
          "module": "github.com/osapi-io/osapi",
          "doc": "Move the audit log of the controller to its own directory",
          "stops": ["osapi-controller"],
          "state": "pending",
          "why": "the install did not run it yet",
          "changes": [
            "/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log"
          ]
        }
      ],
      "host": "web-01"
    }
  ]
}
```

## Flags

| Flag               | Description                                                                     | Default |
| ------------------ | ------------------------------------------------------------------------------- | ------- |
| `--allow-unsigned` | Ignored: the agent plans with its own build. v0.6.0 removes it with the command |         |
| `--file`           | Ignored: the command reads the API. v0.6.0 removes it with the command          |         |
| `--name`           | The migration, from osapi dsl migration list (required)                         |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
