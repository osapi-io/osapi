# Export

Show each audit log entry, a page at a time.

The command reads each page, and prints each page as it reads it. With --json,
each page is one JSON document. The arguments of command exec, the command line
of command shell and the command of docker exec and docker create are only their
length and their SHA-256. To save the pages, send the JSON to a file: osapi
client audit export --json &gt; audit.json

```bash
osapi client audit export [flags]
```

## Examples

```bash
osapi client audit export
osapi client audit export --json
osapi client audit export --limit 100
```

## Result

The command prints:

```ansi
$ osapi client audit export
[1;38;2;0;213;255mAudit export (2):[0m
  [38;2;10;143;176mID                                    [0m[38;2;10;143;176mTIMESTAMP            [0m[38;2;10;143;176mUSER             [0m[38;2;10;143;176mACTOR  [0m[38;2;10;143;176mWHAT           [0m[38;2;10;143;176mMETHOD  [0m[38;2;10;143;176mPATH                                         [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mRESULT  [0m[38;2;10;143;176mDURATION  [0m[38;2;10;143;176mOPERATION     [0m[38;2;10;143;176mTRACE ID[0m
  [38;2;138;138;138m550e8400-e29b-41d4-a716-446655440000[0m  [38;2;138;138;138m2026-01-15 09:58:12[0m  ops@example.com  user   Update sysctl  [1mPUT[0m     /api/node/web-01/sysctl/net.ipv4.ip_forward  200     [38;2;103;234;147mok[0m      184ms     UpdateSysctl  [38;2;138;138;138m26e448c9dbe1c4a8...[0m
  [38;2;138;138;138m6ba7b810-9dad-11d1-80b4-00c04fd430c8[0m  [38;2;138;138;138m2026-01-15 09:41:03[0m  ci@example.com   user   Get agents     [1mGET[0m     /api/agent                                   200     [38;2;103;234;147mok[0m      12ms      GetAgents     [38;2;138;138;138m[0m

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "id": "550e8400-e29b-41d4-a716-446655440000",
      "timestamp": "2026-01-15T09:58:12Z",
      "user": "ops@example.com",
      "actor": "user",
      "what": "Update sysctl",
      "roles": ["admin"],
      "method": "PUT",
      "path": "/api/node/web-01/sysctl/net.ipv4.ip_forward",
      "response_code": 200,
      "result": "ok",
      "duration_ms": 184,
      "source_ip": "192.0.2.5",
      "operation_id": "UpdateSysctl",
      "trace_id": "26e448c9dbe1c4a8d216a98c675079c9",
      "job_id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
      "steps": [
        {
          "hostname": "web-01",
          "steps": [
            {
              "behavior": "managedfile",
              "method": "update",
              "changed": true,
              "duration_ms": 31
            }
          ]
        }
      ],
      "chain": ["web-01: managedfile update (changed)"],
      "hosts": {
        "changed": 1
      }
    },
    {
      "id": "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
      "timestamp": "2026-01-15T09:41:03Z",
      "user": "ci@example.com",
      "actor": "user",
      "what": "Get agents",
      "roles": ["read"],
      "method": "GET",
      "path": "/api/agent",
      "response_code": 200,
      "result": "ok",
      "duration_ms": 12,
      "source_ip": "192.0.2.9",
      "operation_id": "GetAgents"
    }
  ]
}
```

## Permission

It needs the `audit:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag      | Description                                                                              | Default |
| --------- | ---------------------------------------------------------------------------------------- | ------- |
| `--after` | The next of the page before: the page has the entries after it. Empty for the first page |         |
| `--limit` | The most entries of the page                                                             | `1000`  |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
