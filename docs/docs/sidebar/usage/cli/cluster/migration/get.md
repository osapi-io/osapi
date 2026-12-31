# Get

Show what one migration of this build changes on each host where it is pending.

Run this on your computer, with the cluster file of osapi cluster apply. It
writes a copy of this build, which only root can write, to /run/osapi-plan on
each host, after the check of a build that apply does, runs its install
--dry-run, and removes the copy. Thus the plan comes from this build, which has
the new migrations. It changes no host.

```bash
osapi cluster migration get [flags]
```

## Examples

```bash
osapi cluster migration get --file osapi-cluster.yaml --name move-audit-log
osapi cluster migration get --file osapi-cluster.yaml --name move-audit-log --json
```

## Result

The command prints:

```ansi
$ osapi cluster migration get --file osapi-cluster.yaml --name move-audit-log
[1;38;2;0;213;255mMigration:[0m
  [38;2;10;143;176mName:[0m  move-audit-log

[1;38;2;255;0;255mHosts (2):[0m
  [38;2;176;48;176mADDRESS     [0m[38;2;176;48;176mMIGRATIONS[0m
  192.0.2.10  none
  192.0.2.11  5
```

With `--json`, the command prints:

```json
{
  "name": "move-audit-log",
  "hosts": [
    {
      "address": "192.0.2.10",
      "migrations": []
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
          "why": "the install did not run it yet",
          "changes": [
            "/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log"
          ]
        }
      ]
    }
  ]
}
```

## Flags

| Flag               | Description                                                                                                  | Default |
| ------------------ | ------------------------------------------------------------------------------------------------------------ | ------- |
| `--allow-unsigned` | Run the plan of a build with no signature of the fleet on a host that has another osapi: a development build |         |
| `--file`           | The cluster file, as YAML. The default is osapi-cluster.yaml in the directory of the osapi config file       |         |
| `--name`           | The migration, from osapi dsl migration list (required)                                                      |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
