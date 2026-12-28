# List

List the reconcilers.

A reconciler is a background loop of osapi, such as the heartbeat of each agent.
Process names where it runs: the controller, an agent or NATS. Mode leader runs
it only in the controller that holds its lease, which Leader names. Mode each
runs it in each controller, in each agent or in each NATS server. It is the
first command for a loop that has an error: Last Error starts with the host of
the first one that failed.

```bash
osapi client reconciler list
```

## Examples

```bash
osapi client reconciler list
osapi client reconciler list --json
```

## Result

The command prints:

```ansi
$ osapi client reconciler list
[1;38;2;0;213;255mReconcilers (1):[0m
  [38;2;10;143;176mNAME      [0m[38;2;10;143;176mKIND           [0m[38;2;10;143;176mPROCESS     [0m[38;2;10;143;176mMODE    [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mLEADER         [0m[38;2;10;143;176mRUNS ON                                             [0m[38;2;10;143;176mPAUSED  [0m[38;2;10;143;176mQUEUE  [0m[38;2;10;143;176mKEYS  [0m[38;2;10;143;176mREADY  [0m[38;2;10;143;176mLAST RUN  [0m[38;2;10;143;176mLAST ERROR  [0m[38;2;10;143;176mSOURCE[0m
  [1mhostname[0m  AgentHostname  controller  leader  [38;2;103;234;147mhealthy[0m  controller-01  the controller that holds the lease: controller-01  no      0      3     3      30s       none        built-in
  [38;2;10;143;176mStatus counts:[0m  healthy:1

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "total_items": 1,
  "status_counts": {
    "healthy": 1
  },
  "items": [
    {
      "name": "hostname",
      "description": "Renames the record of each admitted machine to the hostname that its signed registration reports.",
      "kind": "AgentHostname",
      "process": "controller",
      "mode": "leader",
      "status": "healthy",
      "leader": "controller-01",
      "runs_on": "the controller that holds the lease: controller-01",
      "paused": false,
      "no_pause": false,
      "queue": 0,
      "keys": 3,
      "ready": 3,
      "last_run": "2026-01-15T09:59:30Z"
    }
  ]
}
```

## Permission

It needs the `reconciler:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
