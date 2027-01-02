# Status

Deprecated: run osapi client cluster migration list, which this runs.

Deprecated, and v0.6.0 removes it: run osapi client cluster migration list. It
warns, then reads GET /api/cluster/migration, as the new command does, and
prints the answer in the shape that this command had. With agent:read, it also
lists each agent that the Cluster spec does not name, with its hostname as the
address. A host of the spec with no agent has a note, except for a token with a
scope, which sees only the agents of its scope. It needs no cluster file and no
SSH, and ignores --file. It needs the controller of the CLI config and a token
with cluster:read. The migrations are those of the build of the controller, not
of this CLI: osapi cluster apply --dry-run plans a newer build over SSH.

```bash
osapi cluster migration status [flags]
```

## Examples

```bash
osapi cluster migration status
osapi cluster migration status --json
```

## Result

The command prints:

```ansi
$ osapi cluster migration status
[1;38;2;0;213;255mMigrations (2):[0m
  [38;2;10;143;176mADDRESS     [0m[38;2;10;143;176mMIGRATIONS  [0m[38;2;10;143;176mHOST[0m
  192.0.2.10  5           ops-01
  192.0.2.11  5           web-01
```

With `--json`, the command prints:

```json
{
  "hosts": [
    {
      "address": "192.0.2.10",
      "migrations": [
        {
          "number": 5,
          "name": "move-audit-log",
          "module": "github.com/osapi-io/osapi",
          "doc": "Move the audit log of the controller to its own directory",
          "stops": ["osapi-controller"],
          "state": "ran",
          "time": "2026-12-30T10:00:00Z",
          "build": "v0.7.0"
        }
      ],
      "host": "ops-01"
    },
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
          "why": "the install did not run it yet"
        }
      ],
      "host": "web-01"
    }
  ]
}
```

## Flags

| Flag     | Description                                                            | Default |
| -------- | ---------------------------------------------------------------------- | ------- |
| `--file` | Ignored: the command reads the API. v0.6.0 removes it with the command |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
