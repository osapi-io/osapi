# Get

Describe one migration: its units, the files it reads and writes.

It prints the number, the module, the release that adds it, what it does, the
units that it stops, and the files that it reads and writes. The approval of an
extension names the same.

```bash
osapi dsl migration get [flags]
```

## Examples

```bash
osapi dsl migration get --name move-audit-log
osapi dsl migration get --name move-audit-log --json
```

## Result

The command prints:

```ansi
$ osapi dsl migration get --name move-audit-log
[1;38;2;0;213;255mMigration:[0m
  [38;2;10;143;176mNumber:[0m  5
  [38;2;10;143;176mName:[0m    move-audit-log
  [38;2;10;143;176mModule:[0m  github.com/osapi-io/osapi
  [38;2;10;143;176mSince:[0m   v0.7.0
  [38;2;10;143;176mDoes:[0m    Move the audit log of the controller to its own directory
  [38;2;10;143;176mSource:[0m  built-in
  [38;2;10;143;176mStops:[0m   osapi-controller
  [38;2;10;143;176mReads:[0m   /var/lib/osapi/audit.log
  [38;2;10;143;176mWrites:[0m  /var/lib/osapi/audit/*
```

With `--json`, the command prints:

```json
{
  "number": 5,
  "name": "move-audit-log",
  "module": "github.com/osapi-io/osapi",
  "since": "v0.7.0",
  "does": "Move the audit log of the controller to its own directory",
  "stops": ["osapi-controller"],
  "reads": ["/var/lib/osapi/audit.log"],
  "writes": ["/var/lib/osapi/audit/*"]
}
```

## Flags

| Flag     | Description                                             | Default |
| -------- | ------------------------------------------------------- | ------- |
| `--name` | The migration, from osapi dsl migration list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
