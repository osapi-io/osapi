# List

List the timeline of the fleet, or of one thing.

The list shows what happened, newest first: the events of the agents, the failed
jobs, the errors of the reconcilers and the changes of the system. --agent,
--machine, --job, --reconciler, --certificate, --component or --secret shows the
timeline of one thing, with each change of it in the audit log. --kind and
--host narrow it. The command reads each page, and prints each page as it reads
it. With --json, each page is one JSON document.

```bash
osapi client timeline list [flags]
```

## Examples

```bash
osapi client timeline list
osapi client timeline list --kind agent --host web-01
osapi client timeline list --reconciler cluster
osapi client timeline list --component controller
osapi client timeline list --secret default/registry-token
osapi client timeline list --job 550e8400-e29b-41d4-a716-446655440000 --json
```

## Result

The command prints:

```ansi
$ osapi client timeline list
[1;38;2;0;213;255mTimeline (3):[0m
  [38;2;10;143;176mAGE  [0m[38;2;10;143;176mKIND   [0m[38;2;10;143;176mHOST    [0m[38;2;10;143;176mREASON           [0m[38;2;10;143;176mMESSAGE                                                                    [0m[38;2;10;143;176mBY[0m
  [38;2;138;138;138m1m[0m   agent  web-01  drain            Drain initiated                                                            user ops@example.com
  [38;2;138;138;138m18m[0m  job    _all    [38;5;222mpartial_failure[0m  node.package.update: apt-get: unable to lock the administration directory  agent web-02
  [38;2;138;138;138m30m[0m  audit  -       cert.switch      Switched a certificate tls                                                 system controller
  [38;2;10;143;176mNext:[0m  1768469400000000000.48213

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "time": "2026-01-15T09:58:12Z",
      "kind": "agent",
      "host": "web-01",
      "reason": "drain",
      "message": "Drain initiated",
      "actor": {
        "kind": "user",
        "name": "ops@example.com"
      },
      "object": "4c1f9e2a7b3d4e5f8a9b0c1d2e3f4a5b"
    },
    {
      "time": "2026-01-15T09:41:03Z",
      "kind": "job",
      "host": "_all",
      "reason": "partial_failure",
      "message": "node.package.update: apt-get: unable to lock the administration directory",
      "actor": {
        "kind": "agent",
        "name": "web-02"
      },
      "object": "7c9e6679-7425-40de-944b-e07fc1f90ae7"
    },
    {
      "time": "2026-01-15T09:30:00Z",
      "kind": "audit",
      "reason": "cert.switch",
      "message": "Switched a certificate tls",
      "actor": {
        "kind": "system",
        "name": "controller"
      },
      "object": "a3f7c2d1-5b8e-4f6a-9c0d-1e2f3a4b5c6d"
    }
  ],
  "next": "1768469400000000000.48213"
}
```

## Permission

It needs the `timeline:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag            | Description                                                                                                                                            | Default |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ | ------- |
| `--after`       | The next of the page before: the page has the events older than it. Empty for the first page                                                           |         |
| `--agent`       | Only the timeline of one agent, by its hostname: its events, and the changes of it in the audit log                                                    |         |
| `--certificate` | Only the timeline of one certificate, by its name: the changes of it in the audit log                                                                  |         |
| `--component`   | Only the timeline of one process of osapi, controller or nats: the changes of its keys and its certificates in the audit log (controller, nats, agent) |         |
| `--host`        | Only the events of one host                                                                                                                            |         |
| `--job`         | Only the timeline of one job, by its ID: its status events, and the request that made it and the changes of it                                         |         |
| `--kind`        | Only the events of one kind: agent, job, reconciler or audit (agent, job, reconciler, audit)                                                           |         |
| `--limit`       | The most events of the page (1-500)                                                                                                                    | `100`   |
| `--machine`     | Only the timeline of one machine, by its machine ID: the events of its agent, and its admission in the audit log                                       |         |
| `--reconciler`  | Only the timeline of one reconciler, by its name: each of its results, and the changes of it and by it in the audit log                                |         |
| `--secret`      | Only the timeline of one key of a vault, as &lt;vault&gt;/&lt;key&gt;: the changes of it in the audit log                                              |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
