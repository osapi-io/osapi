# Get

Describe one reconciler: what it owns, its sources, its mode and its
permissions.

```bash
osapi dsl reconciler get [flags]
```

## Examples

```bash
osapi dsl reconciler get --name hostname
osapi dsl reconciler get --name hostname --json
```

## Result

The command prints:

```ansi
$ osapi dsl reconciler get --name hostname
[1;38;2;0;213;255mReconciler:[0m
  [38;2;10;143;176mName:[0m       hostname
  [38;2;10;143;176mDoes:[0m       Renames the record of each admitted machine to the hostname that its signed registration reports.
  [38;2;10;143;176mKind:[0m       AgentHostname
  [38;2;10;143;176mProcess:[0m    controller
  [38;2;10;143;176mMode:[0m       leader
  [38;2;10;143;176mWorkers:[0m    controller.reconcilers.workers
  [38;2;10;143;176mResync:[0m     controller.reconcilers.resync
  [38;2;10;143;176mDeadline:[0m   none
  [38;2;10;143;176mNo pause:[0m   no
  [38;2;10;143;176mSources:[0m    watch registry agents.>
  [38;2;10;143;176mAllows:[0m     none
  [38;2;10;143;176mAudits:[0m     agent.rename
  [38;2;10;143;176mPrincipal:[0m  reconciler:hostname
```

With `--json`, the command prints:

```json
{
  "name": "hostname",
  "does": "Renames the record of each admitted machine to the hostname that its signed registration reports.",
  "kind": "AgentHostname",
  "process": "controller",
  "mode": "leader",
  "workers": "controller.reconcilers.workers",
  "resync": "controller.reconcilers.resync",
  "no_pause": false,
  "sources": ["watch registry agents.\u003e"],
  "allows": [],
  "audits": ["agent.rename"],
  "principal": "reconciler:hostname"
}
```

## Flags

| Flag     | Description                                               | Default |
| -------- | --------------------------------------------------------- | ------- |
| `--name` | The reconciler, from osapi dsl reconciler list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
