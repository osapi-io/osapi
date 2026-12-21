# List

List the events of the fleet.

The list shows what happened, newest first: the events of the agents, the failed
jobs, the errors of the reconcilers and the changes of the system. --kind and
--host narrow it. The command reads each page, and prints each page as it reads
it. With --json, each page is one JSON document.

```bash
osapi client event list [flags]
```

## Examples

```bash
osapi client event list
osapi client event list --kind agent --host web-01
osapi client event list --kind agent --host web-01 --json
```

## Result

The command prints:

```ansi
$ osapi client event list
[1;38;2;0;213;255mEvents (3):[0m
  [38;2;10;143;176mAGE  [0m[38;2;10;143;176mKIND    [0m[38;2;10;143;176mHOST    [0m[38;2;10;143;176mREASON           [0m[38;2;10;143;176mMESSAGE[0m
  [38;2;138;138;138m1m[0m   agent   web-01  drain            Drain initiated
  [38;2;138;138;138m18m[0m  job     _all    [38;5;222mpartial_failure[0m  node.package.update: apt-get: unable to lock the administration directory
  [38;2;138;138;138m30m[0m  system  -       cert.switch      controller tls
  [38;2;10;143;176mNext:[0m  1768469400000000000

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
      "object": "4c1f9e2a7b3d4e5f8a9b0c1d2e3f4a5b"
    },
    {
      "time": "2026-01-15T09:41:03Z",
      "kind": "job",
      "host": "_all",
      "reason": "partial_failure",
      "message": "node.package.update: apt-get: unable to lock the administration directory",
      "object": "7c9e6679-7425-40de-944b-e07fc1f90ae7"
    },
    {
      "time": "2026-01-15T09:30:00Z",
      "kind": "system",
      "reason": "cert.switch",
      "message": "controller tls",
      "object": "a3f7c2d1-5b8e-4f6a-9c0d-1e2f3a4b5c6d"
    }
  ],
  "next": "1768469400000000000"
}
```

## Permission

It needs the `agent:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag      | Description                                                                                    | Default |
| --------- | ---------------------------------------------------------------------------------------------- | ------- |
| `--after` | The next of the page before: the page has the events older than it. Empty for the first page   |         |
| `--host`  | Only the events of one host                                                                    |         |
| `--kind`  | Only the events of one kind: agent, job, reconciler or system (agent, job, reconciler, system) |         |
| `--limit` | The most events of the page (1-500)                                                            | `100`   |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
