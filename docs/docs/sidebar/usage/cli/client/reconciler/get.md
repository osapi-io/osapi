# Get

Get a reconciler.

The results have each key that the reconciler reconciled: done, requeue, error,
which runs again after a backoff, or ended, which runs again only when the key
changes. A reconciler in mode each has the status and the results of each host
that runs it.

```bash
osapi client reconciler get [flags]
```

## Examples

```bash
osapi client reconciler get --name hostname
osapi client reconciler get --name hostname --json
osapi client reconciler get --name revocation
osapi client reconciler get --name cluster
osapi client reconciler get --name nats-heartbeat
```

## Result

The command prints:

```ansi
$ osapi client reconciler get --name hostname
[1;38;2;0;213;255mReconciler:[0m
  [38;2;176;48;176mName:[0m         hostname
  [38;2;176;48;176mDescription:[0m  Renames the record of each admitted machine to the hostname that its signed registration reports.
  [38;2;176;48;176mKind:[0m         AgentHostname
  [38;2;176;48;176mProcess:[0m      controller
  [38;2;176;48;176mMode:[0m         leader
  [38;2;176;48;176mStatus:[0m       [38;2;103;234;147mhealthy[0m
  [38;2;176;48;176mLeader:[0m       controller-01
  [38;2;176;48;176mRuns on:[0m      the controller that holds the lease: controller-01
  [38;2;176;48;176mPaused:[0m       no
  [38;2;176;48;176mNo pause:[0m     no
  [38;2;176;48;176mQueue:[0m        0
  [38;2;176;48;176mKeys:[0m         2
  [38;2;176;48;176mReady:[0m        1
  [38;2;176;48;176mLast run:[0m     30s

[1;38;2;255;0;255magents.web-01:[0m
  [38;2;176;143;0mHost:[0m      controller-01
  [38;2;176;143;0mOutcome:[0m   [38;2;103;234;147mdone[0m
  [38;2;176;143;0mNote:[0m      none
  [38;2;176;143;0mRevision:[0m  none
  [38;2;176;143;0mError:[0m     none
  [38;2;176;143;0mRetries:[0m   0
  [38;2;176;143;0mTime:[0m      30s

[1;38;2;255;209;0magents.web-02:[0m
  [38;2;176;143;0mHost:[0m      controller-01
  [38;2;176;143;0mOutcome:[0m   [38;2;239;68;68mended[0m
  [38;2;176;143;0mNote:[0m      none
  [38;2;176;143;0mRevision:[0m  none
  [38;2;176;143;0mError:[0m     the reconcile cannot succeed: follow the hostname of 8f14e45f: the hostname is held
  [38;2;176;143;0mRetries:[0m   0
  [38;2;176;143;0mTime:[0m      30s

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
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
  "keys": 2,
  "ready": 1,
  "last_run": "2026-01-15T09:59:30Z",
  "results": [
    {
      "key": "agents.web-01",
      "host": "controller-01",
      "outcome": "done",
      "retries": 0,
      "time": "2026-01-15T09:59:30Z"
    },
    {
      "key": "agents.web-02",
      "host": "controller-01",
      "outcome": "ended",
      "error": "the reconcile cannot succeed: follow the hostname of 8f14e45f: the hostname is held",
      "retries": 0,
      "time": "2026-01-15T09:59:30Z"
    }
  ]
}
```

The command prints:

```ansi
$ osapi client reconciler get --name revocation
[1;38;2;0;213;255mReconciler:[0m
  [38;2;10;143;176mName:[0m         revocation
  [38;2;10;143;176mDescription:[0m  Sends the revoked NATS users of the agents to the NATS server each minute, so a server that started again has them.
  [38;2;10;143;176mKind:[0m         NATSRevocation
  [38;2;10;143;176mProcess:[0m      controller
  [38;2;10;143;176mMode:[0m         each
  [38;2;10;143;176mStatus:[0m       [38;2;239;68;68merror[0m
  [38;2;10;143;176mLeader:[0m       each
  [38;2;10;143;176mRuns on:[0m      each controller: controller-01, controller-02
  [38;2;10;143;176mPaused:[0m       no
  [38;2;10;143;176mNo pause:[0m     no
  [38;2;10;143;176mQueue:[0m        0
  [38;2;10;143;176mKeys:[0m         1
  [38;2;10;143;176mReady:[0m        0
  [38;2;10;143;176mLast run:[0m     30s
  [38;2;10;143;176mLast error:[0m   controller-02: read the account: file does not exist

[1;38;2;255;0;255mHosts (2):[0m
  [38;2;176;48;176mHOST           [0m[38;2;176;48;176mQUEUE  [0m[38;2;176;48;176mKEYS  [0m[38;2;176;48;176mREADY  [0m[38;2;176;48;176mLAST RUN  [0m[38;2;176;48;176mLAST ERROR[0m
  controller-01  0      1     1      30s
  controller-02  0      1     0      30s       read the account: file does not exist

[1;38;2;255;209;0mtick:[0m
  [38;2;58;143;20mHost:[0m      controller-01
  [38;2;58;143;20mOutcome:[0m   [38;2;103;234;147mdone[0m
  [38;2;58;143;20mNote:[0m      none
  [38;2;58;143;20mRevision:[0m  none
  [38;2;58;143;20mError:[0m     none
  [38;2;58;143;20mRetries:[0m   0
  [38;2;58;143;20mTime:[0m      30s

[1;38;2;69;174;23mtick:[0m
  [38;2;58;143;20mHost:[0m      controller-02
  [38;2;58;143;20mOutcome:[0m   [38;2;239;68;68merror[0m
  [38;2;58;143;20mNote:[0m      none
  [38;2;58;143;20mRevision:[0m  none
  [38;2;58;143;20mError:[0m     read the account: file does not exist
  [38;2;58;143;20mRetries:[0m   3
  [38;2;58;143;20mTime:[0m      30s

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "name": "revocation",
  "description": "Sends the revoked NATS users of the agents to the NATS server each minute, so a server that started again has them.",
  "kind": "NATSRevocation",
  "process": "controller",
  "mode": "each",
  "status": "error",
  "leader": "each",
  "runs_on": "each controller: controller-01, controller-02",
  "paused": false,
  "no_pause": false,
  "queue": 0,
  "keys": 1,
  "last_run": "2026-01-15T09:59:30Z",
  "last_error": "controller-02: read the account: file does not exist",
  "hosts": [
    {
      "host": "controller-01",
      "queue": 0,
      "keys": 1,
      "ready": 1,
      "last_run": "2026-01-15T09:59:30Z"
    },
    {
      "host": "controller-02",
      "queue": 0,
      "keys": 1,
      "last_run": "2026-01-15T09:59:30Z",
      "last_error": "read the account: file does not exist"
    }
  ],
  "results": [
    {
      "key": "tick",
      "host": "controller-01",
      "outcome": "done",
      "retries": 0,
      "time": "2026-01-15T09:59:30Z"
    },
    {
      "key": "tick",
      "host": "controller-02",
      "outcome": "error",
      "error": "read the account: file does not exist",
      "retries": 3,
      "time": "2026-01-15T09:59:30Z"
    }
  ]
}
```

The command prints:

```ansi
$ osapi client reconciler get --name cluster
[1;38;2;0;213;255mReconciler:[0m
  [38;2;176;48;176mName:[0m         cluster
  [38;2;176;48;176mDescription:[0m  Makes each host of the Cluster spec run the components, the version and the enabled list that the spec gives it, and removes osapi from a host with remove.
  [38;2;176;48;176mKind:[0m         Cluster
  [38;2;176;48;176mProcess:[0m      controller
  [38;2;176;48;176mMode:[0m         leader
  [38;2;176;48;176mStatus:[0m       [38;2;103;234;147mhealthy[0m
  [38;2;176;48;176mLeader:[0m       controller-01
  [38;2;176;48;176mRuns on:[0m      the controller that holds the lease: controller-01
  [38;2;176;48;176mPaused:[0m       no
  [38;2;176;48;176mNo pause:[0m     no
  [38;2;176;48;176mQueue:[0m        0
  [38;2;176;48;176mKeys:[0m         2
  [38;2;176;48;176mReady:[0m        0
  [38;2;176;48;176mLast run:[0m     30s

[1;38;2;255;0;255m6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46:[0m
  [38;2;176;143;0mHost:[0m      controller-01
  [38;2;176;143;0mOutcome:[0m   [38;5;222mrequeue[0m
  [38;2;176;143;0mNote:[0m      pending removal
  [38;2;176;143;0mRevision:[0m  3
  [38;2;176;143;0mError:[0m     none
  [38;2;176;143;0mRetries:[0m   0
  [38;2;176;143;0mTime:[0m      30s

[1;38;2;255;209;0md530664edc1c431eb5ef1e9dfd6617a5:[0m
  [38;2;176;143;0mHost:[0m      controller-01
  [38;2;176;143;0mOutcome:[0m   [38;2;103;234;147mdone[0m
  [38;2;176;143;0mNote:[0m      removed
  [38;2;176;143;0mRevision:[0m  3
  [38;2;176;143;0mError:[0m     none
  [38;2;176;143;0mRetries:[0m   0
  [38;2;176;143;0mTime:[0m      30s

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "name": "cluster",
  "description": "Makes each host of the Cluster spec run the components, the version and the enabled list that the spec gives it, and removes osapi from a host with remove.",
  "kind": "Cluster",
  "process": "controller",
  "mode": "leader",
  "status": "healthy",
  "leader": "controller-01",
  "runs_on": "the controller that holds the lease: controller-01",
  "paused": false,
  "no_pause": false,
  "queue": 0,
  "keys": 2,
  "last_run": "2026-01-15T09:59:30Z",
  "results": [
    {
      "key": "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
      "host": "controller-01",
      "outcome": "requeue",
      "note": "pending removal",
      "revision": 3,
      "retries": 0,
      "time": "2026-01-15T09:59:30Z"
    },
    {
      "key": "d530664edc1c431eb5ef1e9dfd6617a5",
      "host": "controller-01",
      "outcome": "done",
      "note": "removed",
      "revision": 3,
      "retries": 0,
      "time": "2026-01-15T09:59:30Z"
    }
  ]
}
```

The command prints:

```ansi
$ osapi client reconciler get --name nats-heartbeat
[1;38;2;0;213;255mReconciler:[0m
  [38;2;10;143;176mName:[0m         nats-heartbeat
  [38;2;10;143;176mDescription:[0m  Writes the registration of the NATS server to the registry.
  [38;2;10;143;176mKind:[0m         NATSRegistration
  [38;2;10;143;176mProcess:[0m      nats
  [38;2;10;143;176mMode:[0m         each
  [38;2;10;143;176mStatus:[0m       [38;2;103;234;147mhealthy[0m
  [38;2;10;143;176mLeader:[0m       each
  [38;2;10;143;176mRuns on:[0m      each NATS server: controller-01
  [38;2;10;143;176mPaused:[0m       no
  [38;2;10;143;176mNo pause:[0m     yes
  [38;2;10;143;176mQueue:[0m        0
  [38;2;10;143;176mKeys:[0m         0
  [38;2;10;143;176mReady:[0m        0
  [38;2;10;143;176mLast run:[0m     30s

[1;38;2;255;0;255mHosts (1):[0m
  [38;2;176;48;176mHOST           [0m[38;2;176;48;176mQUEUE  [0m[38;2;176;48;176mKEYS  [0m[38;2;176;48;176mREADY  [0m[38;2;176;48;176mLAST RUN[0m
  controller-01  0      0     0      30s

[1;38;2;255;209;0mtick:[0m
  [38;2;176;143;0mHost:[0m      controller-01
  [38;2;176;143;0mOutcome:[0m   [38;2;103;234;147mdone[0m
  [38;2;176;143;0mNote:[0m      none
  [38;2;176;143;0mRevision:[0m  none
  [38;2;176;143;0mError:[0m     none
  [38;2;176;143;0mRetries:[0m   0
  [38;2;176;143;0mTime:[0m      30s

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "name": "nats-heartbeat",
  "description": "Writes the registration of the NATS server to the registry.",
  "kind": "NATSRegistration",
  "process": "nats",
  "mode": "each",
  "status": "healthy",
  "leader": "each",
  "runs_on": "each NATS server: controller-01",
  "paused": false,
  "no_pause": true,
  "queue": 0,
  "keys": 0,
  "last_run": "2026-01-15T09:59:30Z",
  "hosts": [
    {
      "host": "controller-01",
      "queue": 0,
      "keys": 0,
      "last_run": "2026-01-15T09:59:30Z"
    }
  ],
  "results": [
    {
      "key": "tick",
      "host": "controller-01",
      "outcome": "done",
      "retries": 0,
      "time": "2026-01-15T09:59:30Z"
    }
  ]
}
```

## Permission

It needs the `reconciler:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag     | Description                                                  | Default |
| -------- | ------------------------------------------------------------ | ------- |
| `--name` | The reconciler, from osapi client reconciler list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
