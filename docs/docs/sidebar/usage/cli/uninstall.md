# Uninstall

Stop and remove osapi on this host.

Run this as root on the host. It stops and removes the units of the agent, the
controller and NATS, and the range of ping that the install set. With --purge it
also removes the configs and all of /var/lib/osapi: the keys, the store of NATS,
the key of the default vault, the state of the broker and the local state of the
install. Then the host is new to osapi. To join an agent again, delete its
admission with osapi client admission delete. It does not remove the users and
the groups. Before it stops a unit, it writes the audit entry osapi.uninstall,
with the user that ran it and the hostname, to the audit log of the controller
of this host. A host with no controller has no audit log, and the log of the
command has a warning. When the removal fails, it writes a second
osapi.uninstall, with the code 500 and the error.

```bash
osapi uninstall [flags]
```

## Examples

```bash
osapi uninstall --purge
```

## Result

The command prints:

```ansi
$ osapi uninstall --purge
[1;38;2;0;213;255mUninstall:[0m
  [38;2;10;143;176mChanged:[0m  yes

[1;38;2;255;0;255mSteps (3):[0m
  [38;2;176;48;176mBEHAVIOR  [0m[38;2;176;48;176mMETHOD  [0m[38;2;176;48;176mITEM        [0m[38;2;176;48;176mCHANGED[0m
  service   [1mdelete[0m  agent       yes
  service   [1mdelete[0m  controller  yes
  service   [1mdelete[0m  nats        yes
```

With `--json`, the command prints:

```json
{
  "changed": true,
  "steps": [
    {
      "behavior": "service",
      "method": "delete",
      "item": "agent",
      "changed": true
    },
    {
      "behavior": "service",
      "method": "delete",
      "item": "controller",
      "changed": true
    },
    {
      "behavior": "service",
      "method": "delete",
      "item": "nats",
      "changed": true
    }
  ]
}
```

## Flags

| Flag      | Description                                             | Default |
| --------- | ------------------------------------------------------- | ------- |
| `--purge` | Also remove the configs and the state of each component |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](output.md) tells how the result is printed, and what `--json` gives.
