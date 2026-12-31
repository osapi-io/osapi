# List

List the migrations this build has, in the order that the install runs them.

```bash
osapi dsl migration list
```

## Examples

```bash
osapi dsl migration list
osapi dsl migration list --json
```

## Result

The command prints:

```ansi
$ osapi dsl migration list
[1;38;2;0;213;255mMigrations (2):[0m
  [38;2;10;143;176mNUMBER  [0m[38;2;10;143;176mNAME             [0m[38;2;10;143;176mMODULE                       [0m[38;2;10;143;176mSINCE   [0m[38;2;10;143;176mDOES[0m
  5       [1mmove-audit-log[0m   github.com/osapi-io/osapi    [38;2;138;138;138mv0.7.0[0m  Move the audit log of the controller to its own directory
  1       [1macme.move-store[0m  github.com/acme/osapi-store  [38;2;138;138;138mv1.2.0[0m  Move the store of Acme to its own directory
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "number": 5,
      "name": "move-audit-log",
      "module": "github.com/osapi-io/osapi",
      "since": "v0.7.0",
      "does": "Move the audit log of the controller to its own directory"
    },
    {
      "number": 1,
      "name": "acme.move-store",
      "module": "github.com/acme/osapi-store",
      "since": "v1.2.0",
      "does": "Move the store of Acme to its own directory"
    }
  ]
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
