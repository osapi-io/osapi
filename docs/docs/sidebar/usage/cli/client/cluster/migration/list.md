# List

List the state of each migration on each host.

Each migration of the build of the controller, by module and by number, has its
state on each host: ran, pending, or failed with the error. A pending migration
after a failed one waits for it. The state comes from the ledger that the agent
of each host sends with its registration. Thus it needs no cluster file and no
SSH. osapi client cluster migration get shows what one pending migration
changes.

```bash
osapi client cluster migration list
```

## Examples

```bash
osapi client cluster migration list
osapi client cluster migration list --json
```

## Result

The command prints:

```ansi
$ osapi client cluster migration list
[1;38;2;0;213;255mops-01:[0m
  [38;2;10;143;176mAddress:[0m     192.0.2.10
  [38;2;10;143;176mMachine ID:[0m  eccbc87e4b5ce2fe28308fd9f2a7baf3
  [38;2;10;143;176mAgent:[0m       yes

[1;38;2;255;0;255mMigrations (1):[0m
  [38;2;176;48;176mNUMBER  [0m[38;2;176;48;176mNAME            [0m[38;2;176;48;176mMODULE                     [0m[38;2;176;48;176mDOC                                                        [0m[38;2;176;48;176mSTOPS             [0m[38;2;176;48;176mSTATE  [0m[38;2;176;48;176mTIME                  [0m[38;2;176;48;176mBUILD[0m
  5       [1mmove-audit-log[0m  github.com/osapi-io/osapi  Move the audit log of the controller to its own directory  osapi-controller  ran    2026-12-30T10:00:00Z  v0.7.0

[1;38;2;255;209;0mweb-01:[0m
  [38;2;176;143;0mAddress:[0m     192.0.2.11
  [38;2;176;143;0mMachine ID:[0m  d530664edc1c431eb5ef1e9dfd6617a5
  [38;2;176;143;0mAgent:[0m       yes

[1;38;2;69;174;23mMigrations (1):[0m
  [38;2;58;143;20mNUMBER  [0m[38;2;58;143;20mNAME            [0m[38;2;58;143;20mMODULE                     [0m[38;2;58;143;20mDOC                                                        [0m[38;2;58;143;20mSTOPS             [0m[38;2;58;143;20mSTATE    [0m[38;2;58;143;20mWHY[0m
  5       [1mmove-audit-log[0m  github.com/osapi-io/osapi  Move the audit log of the controller to its own directory  osapi-controller  pending  the install did not run it yet

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "host": "ops-01",
      "address": "192.0.2.10",
      "machine_id": "eccbc87e4b5ce2fe28308fd9f2a7baf3",
      "agent": true,
      "migrations": [
        {
          "number": 5,
          "name": "move-audit-log",
          "module": "github.com/osapi-io/osapi",
          "doc": "Move the audit log of the controller to its own directory",
          "stops": ["osapi-controller"],
          "state": "ran",
          "time": "2026-12-30T10:00:00Z",
          "build": "v0.7.0"
        }
      ]
    },
    {
      "host": "web-01",
      "address": "192.0.2.11",
      "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5",
      "agent": true,
      "migrations": [
        {
          "number": 5,
          "name": "move-audit-log",
          "module": "github.com/osapi-io/osapi",
          "doc": "Move the audit log of the controller to its own directory",
          "stops": ["osapi-controller"],
          "state": "pending",
          "why": "the install did not run it yet"
        }
      ]
    }
  ],
  "total_items": 2
}
```

## Permission

It needs the `cluster:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Notes

A token with a scope sees only the agents of its scope, and no host of the
Cluster spec that has no agent. The agents that the spec does not name need
agent:read too, as osapi client agent list does.

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
