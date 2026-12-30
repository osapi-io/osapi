# Get

Get an entry of the approval list, with its declared powers.

Read the powers before an approval: the files, the programs, the capabilities,
the relaxed settings of the sandbox, the groups, the privileged steps, the
root-equivalent calls and steps, the routes and the permissions that each
extension of the module declares. These include the steps, the calls, the groups
and the settings that a part gets from the behaviors that it requires. On a
host, the policy of the agent lets the code of a part do only these things, and
the approval does not vouch for the code. A relaxed setting or a root-equivalent
call or step lets it do more than its files and programs.

```bash
osapi client extension approval get [flags]
```

## Examples

```bash
osapi client extension approval get --id 3f2a9c1d0b7e4a56
```

## Result

The command prints:

```ansi
$ osapi client extension approval get --id 3f2a9c1d0b7e4a56
[1;38;2;0;213;255mExtension:[0m
  [38;2;176;48;176mID:[0m              3f2a9c1d0b7e4a56
  [38;2;176;48;176mState:[0m           pending
  [38;2;176;48;176mModule:[0m          github.com/acme/osapi-backup
  [38;2;176;48;176mModule version:[0m  v0.5.0
  [38;2;176;48;176mSum:[0m             h1:Lr5Eq0M7Yf4rT3m6bQ2s8uV1wX9yZ0aB4cD6eF8gH1i=
  [38;2;176;48;176mRequested by:[0m    alice
  [38;2;176;48;176mRequested:[0m       2h 0m

[1;38;2;255;0;255macme.backup:[0m
  [38;2;176;143;0mKind:[0m    behavior
  [38;2;176;143;0mModule:[0m  github.com/acme/osapi-backup

[1;38;2;255;209;0mPowers:[0m
  [38;2;58;143;20mReads files:[0m       /etc/backup.conf
  [38;2;58;143;20mRuns:[0m              tar
  [38;2;58;143;20mRuns as root:[0m      mount
  [38;2;58;143;20mCapabilities:[0m      CAP_SYS_ADMIN
  [38;2;58;143;20mRelaxes:[0m           PrivateDevices
  [38;2;58;143;20mPrivileged steps:[0m  snapshot
  [38;2;58;143;20mRoot equivalent:[0m   snapshot
  [38;2;58;143;20mConfined:[0m          mount: osapi_call_acme_backup_mount_t, osapi-call-acme.backup-mount
  [38;2;58;143;20mRoutes:[0m            POST /api/node/{hostname}/acme.backup/run
  [38;2;58;143;20mPermissions:[0m       acme.backup:execute

[1;38;2;69;174;23macme.relay:[0m
  [38;2;89;76;216mKind:[0m    sink
  [38;2;89;76;216mModule:[0m  github.com/acme/osapi-backup

[1;38;2;107;92;255mPowers:[0m
  [38;2;10;143;176mSends audit log:[0m  acme.relay

[1;38;2;0;213;255macme.store:[0m
  [38;2;176;48;176mKind:[0m    vault
  [38;2;176;48;176mModule:[0m  github.com/acme/osapi-backup

[1;38;2;255;0;255mPowers:[0m
  [38;2;176;48;176mStores secrets:[0m  acme.store: Each secret in the store of Acme.

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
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
}
```

## Permission

It needs the `extension:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag   | Description                                                                                                   | Default |
| ------ | ------------------------------------------------------------------------------------------------------------- | ------- |
| `--id` | The ID of the entry, as osapi client extension approval list and the answer of a signature give it (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
