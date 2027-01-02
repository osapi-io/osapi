# Get

Get what one migration changes on each host where it is pending.

The agent of each host where the migration did not run reads its plan, with the
build of the agent, as osapi install --dry-run does. It changes no host. To
preview a build that the fleet does not run yet, osapi cluster apply --dry-run
plans it over SSH.

```bash
osapi client cluster migration get [flags]
```

## Examples

```bash
osapi client cluster migration get --name move-audit-log
osapi client cluster migration get --name move-audit-log --json
```

## Result

The command prints:

```ansi
$ osapi client cluster migration get --name move-audit-log
[1;38;2;0;213;255mMigration:[0m
  [38;2;176;48;176mName:[0m  move-audit-log

[1;38;2;255;0;255mweb-01:[0m
  [38;2;176;48;176mAddress:[0m     192.0.2.11
  [38;2;176;48;176mMachine ID:[0m  d530664edc1c431eb5ef1e9dfd6617a5
  [38;2;176;48;176mAgent:[0m       yes

[1;38;2;255;209;0mMigrations (1):[0m
  [38;2;176;143;0mNUMBER  [0m[38;2;176;143;0mNAME            [0m[38;2;176;143;0mMODULE                     [0m[38;2;176;143;0mDOC                                                        [0m[38;2;176;143;0mSTOPS             [0m[38;2;176;143;0mSTATE    [0m[38;2;176;143;0mWHY                             [0m[38;2;176;143;0mCHANGES[0m
  5       [1mmove-audit-log[0m  github.com/osapi-io/osapi  Move the audit log of the controller to its own directory  osapi-controller  pending  the install did not run it yet  /var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "name": "move-audit-log",
  "hosts": [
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
          "why": "the install did not run it yet",
          "changes": [
            "/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log"
          ]
        }
      ]
    }
  ]
}
```

## Permission

It needs the `install:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Notes

It needs install:read, the permission of install get, and cluster:read, because
the plan names the hosts of the Cluster spec. A token with no cluster:read gets
a 403. A token with a scope sees only the agents of its scope, and an agent that
the spec does not name shows only to a token with agent:read. It reads at most
16 hosts at a time, for at most 5 minutes, less than the CLI waits: a host that
it did not read in time has a note. Only a migration of the build of the
controller has a plan: a different name is a 404. A host whose build does not
have the migration has a note, such as in a rollout before the upgrade of the
host. An agent that is pending, or whose registration does not verify, gets no
job, and its note says why. A read that fails gives its error as the note.

## Flags

| Flag     | Description                                                                                        | Default |
| -------- | -------------------------------------------------------------------------------------------------- | ------- |
| `--name` | The name of the migration, as osapi dsl migration list gives it, such as move-audit-log (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
