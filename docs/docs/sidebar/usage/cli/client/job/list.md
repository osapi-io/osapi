# List

List jobs.

Retrieve jobs, optionally filtered by status. writes=true lists only the jobs
that change a host, the jobs on the modify queue. A token with a target scope
gets only the jobs whose target is in its scope. The counts include only the
jobs that the list keeps. Each item has the hosts that the job expects and the
hosts that are done, such as 2 of 3. The arguments of command exec, the command
line of command shell and the command of docker exec and docker create are only
their length and their SHA-256.

```bash
osapi client job list [flags]
```

## Examples

```bash
osapi client job list
osapi client job list --status completed --limit 3
osapi client job list --writes --json
```

## Result

The command prints:

```ansi
$ osapi client job list
[1;38;2;0;213;255mJobs (2):[0m
  [38;2;10;143;176mJOB ID                                [0m[38;2;10;143;176mSTATUS     [0m[38;2;10;143;176mCREATED              [0m[38;2;10;143;176mTARGET  [0m[38;2;10;143;176mOPERATION         [0m[38;2;10;143;176mDONE  [0m[38;2;10;143;176mEXPECTED  [0m[38;2;10;143;176mCHAIN[0m
  [38;2;138;138;138m550e8400-e29b-41d4-a716-446655440000[0m  [38;2;103;234;147mcompleted[0m  [38;2;138;138;138m2026-01-15 09:58:12[0m  web-01  sysctl · update   1     1         web-01: managedfile update (changed)
  [38;2;138;138;138m7c9e6679-7425-40de-944b-e07fc1f90ae7[0m  [38;2;239;68;68mfailed[0m     [38;2;138;138;138m2026-01-15 09:41:03[0m  _all    package · update  2     3
  [38;2;10;143;176mStatus counts:[0m  completed:1, failed:1

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "total_items": 2,
  "status_counts": {
    "completed": 1,
    "failed": 1
  },
  "items": [
    {
      "id": "550e8400-e29b-41d4-a716-446655440000",
      "status": "completed",
      "created": "2026-01-15T09:58:12Z",
      "target": "web-01",
      "operation": {
        "type": "behavior.sysctl.update",
        "words": "sysctl · update",
        "data": {
          "key": "net.ipv4.ip_forward",
          "value": "1"
        }
      },
      "hosts_done": 1,
      "hosts_expected": 1,
      "hostname": "web-01",
      "updated_at": "2026-01-15T09:58:13Z",
      "changed": true,
      "responses": [
        {
          "hostname": "web-01",
          "status": "completed",
          "changed": true,
          "data": {
            "changed": true,
            "key": "net.ipv4.ip_forward"
          },
          "steps": [
            {
              "behavior": "managedfile",
              "method": "update",
              "changed": true,
              "duration_ms": 1
            }
          ]
        }
      ],
      "chain": ["web-01: managedfile update (changed)"],
      "agent_states": [
        {
          "hostname": "web-01",
          "status": "completed",
          "duration": "184ms"
        }
      ],
      "timeline": [
        {
          "timestamp": "2026-01-15T09:58:12Z",
          "event": "submitted",
          "message": "job created"
        },
        {
          "timestamp": "2026-01-15T09:58:12Z",
          "event": "acknowledged",
          "hostname": "web-01"
        },
        {
          "timestamp": "2026-01-15T09:58:13Z",
          "event": "completed",
          "hostname": "web-01"
        }
      ]
    },
    {
      "id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
      "status": "failed",
      "created": "2026-01-15T09:41:03Z",
      "target": "_all",
      "operation": {
        "type": "behavior.package.update",
        "words": "package · update"
      },
      "hosts_done": 2,
      "hosts_expected": 3,
      "error": "apt-get: unable to lock the administration directory"
    }
  ]
}
```

## Permission

It needs the `job:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag       | Description                                                                                           | Default |
| ---------- | ----------------------------------------------------------------------------------------------------- | ------- |
| `--limit`  | Maximum number of jobs per page (1-100)                                                               | `10`    |
| `--offset` | Number of jobs to skip for pagination                                                                 |         |
| `--status` | Filter jobs by status (submitted, processing, completed, failed, partial_failure, skipped, not_found) |         |
| `--writes` | Only the jobs that change a host: the jobs on the modify queue                                        |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
