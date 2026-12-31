# Status

Show the state of each migration of this build on each host, by module.

Run this on your computer, with the cluster file of osapi cluster apply. It
connects to each host over SSH, as apply does, and reads the ledger of the
migrations of the host, /var/lib/osapi/migrations.json. Each migration of this
build has its state on the host: ran, pending, or failed with the error. A
pending migration after a failed one waits for it. It changes no host. osapi
cluster migration get shows what one pending migration changes.

```bash
osapi cluster migration status [flags]
```

## Examples

```bash
osapi cluster migration status --file osapi-cluster.yaml
osapi cluster migration status --file osapi-cluster.yaml --json
```

## Result

The command prints:

```ansi
$ osapi cluster migration status --file osapi-cluster.yaml
[1;38;2;0;213;255mMigrations (2):[0m
  [38;2;10;143;176mADDRESS     [0m[38;2;10;143;176mMIGRATIONS[0m
  192.0.2.10  5
  192.0.2.11  5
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
      ]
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
      ]
    }
  ]
}
```

## Flags

| Flag     | Description                                                                                            | Default |
| -------- | ------------------------------------------------------------------------------------------------------ | ------- |
| `--file` | The cluster file, as YAML. The default is osapi-cluster.yaml in the directory of the osapi config file |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
