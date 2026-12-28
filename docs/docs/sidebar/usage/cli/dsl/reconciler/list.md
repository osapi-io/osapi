# List

List the reconcilers this binary has.

```bash
osapi dsl reconciler list
```

## Examples

```bash
osapi dsl reconciler list
osapi dsl reconciler list --json
```

## Result

The command prints:

```ansi
$ osapi dsl reconciler list
[1;38;2;0;213;255mReconcilers (1):[0m
  [38;2;10;143;176mNAME      [0m[38;2;10;143;176mKIND           [0m[38;2;10;143;176mPROCESS     [0m[38;2;10;143;176mMODE    [0m[38;2;10;143;176mSOURCES                  [0m[38;2;10;143;176mSOURCE[0m
  [1mhostname[0m  AgentHostname  controller  leader  watch registry agents.>  built-in
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "name": "hostname",
      "kind": "AgentHostname",
      "process": "controller",
      "mode": "leader",
      "sources": ["watch registry agents.\u003e"]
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
