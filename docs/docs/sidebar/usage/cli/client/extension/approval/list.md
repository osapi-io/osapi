# List

List the approval list of the extensions.

Each module that a signature of a build asked for, pending, approved or denied,
and each extension that osapi client extension disable denied. A pending entry
waits for osapi client extension approval approve or deny. get shows the powers
that each extension of an entry declares.

```bash
osapi client extension approval list [flags]
```

## Examples

```bash
osapi client extension approval list
osapi client extension approval list --state pending --json
```

## Result

The command prints:

```ansi
$ osapi client extension approval list
[1;38;2;0;213;255mApprovals (3):[0m
  [38;2;10;143;176mID                [0m[38;2;10;143;176mSTATE     [0m[38;2;10;143;176mMODULE                        [0m[38;2;10;143;176mMODULE VERSION  [0m[38;2;10;143;176mEXTENSIONS                           [0m[38;2;10;143;176mREQUESTED BY  [0m[38;2;10;143;176mREQUESTED  [0m[38;2;10;143;176mDECIDED BY  [0m[38;2;10;143;176mDECIDED[0m
  [38;2;138;138;138m3f2a9c1d0b7e4a56[0m  pending   github.com/acme/osapi-backup  v0.5.0          acme.backup, acme.relay, acme.store  alice         2h 0m
  [38;2;138;138;138ma81c0f3e9d2b4c67[0m  approved  github.com/acme/gohai-raid    v1.2.0          acme.raid                            alice         5d 1h      bob         5d 0h
  [38;2;138;138;138m752c9bf7f5fa52d3[0m  denied                                  v0.4.0          acme.backup                                                   alice       1h 0m
  [38;2;10;143;176mState counts:[0m  approved:1, denied:1, pending:1

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "total_items": 3,
  "state_counts": {
    "approved": 1,
    "denied": 1,
    "pending": 1
  },
  "items": [
    {
      "id": "3f2a9c1d0b7e4a56",
      "state": "pending",
      "module": "github.com/acme/osapi-backup",
      "module_version": "v0.5.0",
      "sum": "h1:Lr5Eq0M7Yf4rT3m6bQ2s8uV1wX9yZ0aB4cD6eF8gH1i=",
      "parts": [
        {
          "name": "acme.backup",
          "kind": "behavior",
          "module": "github.com/acme/osapi-backup",
          "powers": {
            "reads_files": ["/etc/backup.conf"],
            "runs": ["tar"],
            "runs_as_root": ["mount"],
            "capabilities": ["CAP_SYS_ADMIN"],
            "relaxes": ["PrivateDevices"],
            "privileged_steps": ["snapshot"],
            "root_equivalent": ["snapshot"],
            "confined": [
              "mount: osapi_call_acme_backup_mount_t, osapi-call-acme.backup-mount"
            ],
            "routes": ["POST /api/node/{hostname}/acme.backup/run"],
            "permissions": ["acme.backup:execute"]
          }
        },
        {
          "name": "acme.relay",
          "kind": "sink",
          "module": "github.com/acme/osapi-backup",
          "powers": {
            "sends_audit_log": ["acme.relay"]
          }
        },
        {
          "name": "acme.store",
          "kind": "vault",
          "module": "github.com/acme/osapi-backup",
          "powers": {
            "stores_secrets": ["acme.store: Each secret in the store of Acme."]
          }
        }
      ],
      "requested_by": "alice",
      "requested_at": "2026-01-15T08:00:00Z"
    },
    {
      "id": "a81c0f3e9d2b4c67",
      "state": "approved",
      "module": "github.com/acme/gohai-raid",
      "module_version": "v1.2.0",
      "sum": "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
      "parts": [
        {
          "name": "acme.raid",
          "kind": "collector",
          "module": "github.com/acme/gohai-raid",
          "powers": {
            "reads_files": ["/proc/mdstat"]
          }
        }
      ],
      "requested_by": "alice",
      "requested_at": "2026-01-10T09:00:00Z",
      "decided_by": "bob",
      "decided_at": "2026-01-10T10:00:00Z"
    },
    {
      "id": "752c9bf7f5fa52d3",
      "state": "denied",
      "module_version": "v0.4.0",
      "parts": [
        {
          "name": "acme.backup",
          "powers": {}
        }
      ],
      "decided_by": "alice",
      "decided_at": "2026-01-15T09:00:00Z",
      "reason": "it deletes the wrong backups"
    }
  ]
}
```

## Permission

It needs the `extension:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag      | Description                                                                             | Default |
| --------- | --------------------------------------------------------------------------------------- | ------- |
| `--state` | Only the entries in this state: pending, approved or denied (pending, approved, denied) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
