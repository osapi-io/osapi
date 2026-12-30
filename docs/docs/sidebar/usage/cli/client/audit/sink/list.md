# List

List the sinks of the audit log.

The list shows each sink of controller.audit.sinks: its type, where it sends,
the seq of the last entry that it took, the entries that it did not take yet,
and its last delivery and its last error. A sink with a backlog of
controller.audit.behind or more sets the condition AuditSinkBehind of the
controller.

```bash
osapi client audit sink list
```

## Examples

```bash
osapi client audit sink list
osapi client audit sink list --json
```

## Result

The command prints:

```ansi
$ osapi client audit sink list
[1;38;2;0;213;255mAudit sinks (2):[0m
  [38;2;10;143;176mNAME  [0m[38;2;10;143;176mTYPE     [0m[38;2;10;143;176mDESTINATION                     [0m[38;2;10;143;176mRECONCILER       [0m[38;2;10;143;176mPOSITION  [0m[38;2;10;143;176mBACKLOG  [0m[38;2;10;143;176mDELIVERED AT         [0m[38;2;10;143;176mERROR                                                   [0m[38;2;10;143;176mERROR AT[0m
  [1msiem[0m  [1mwebhook[0m  https://siem.example.com/osapi  audit-sink-siem  1287      0        2026-01-15 09:58:13
  [1mlogs[0m  [1msyslog[0m   syslog.example.com:6514         audit-sink-logs  1040      247      2026-01-15 09:41:02  connect to syslog.example.com:6514: connection refused  2026-01-15 09:58:10

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "name": "siem",
      "type": "webhook",
      "destination": "https://siem.example.com/osapi",
      "reconciler": "audit-sink-siem",
      "position": 1287,
      "backlog": 0,
      "delivered_at": "2026-01-15T09:58:13Z"
    },
    {
      "name": "logs",
      "type": "syslog",
      "destination": "syslog.example.com:6514",
      "reconciler": "audit-sink-logs",
      "position": 1040,
      "backlog": 247,
      "delivered_at": "2026-01-15T09:41:02Z",
      "error": "connect to syslog.example.com:6514: connection refused",
      "error_at": "2026-01-15T09:58:10Z"
    }
  ],
  "total_items": 2
}
```

## Permission

It needs the `audit:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
