# Reset

Remove osapi from each host of a cluster file.

Run this on your computer, with the cluster file of osapi cluster apply. It
connects to each host over SSH, as apply does, and runs osapi uninstall --purge:
the agents first, then the host of the controller, and that of NATS last. Each
host is then new to osapi: its units, its configs and /var/lib/osapi are gone,
but not its users and its groups. It also removes the drop-ins that apply wrote.
It needs no controller. A host with no osapi is skipped. A host with remove:
true that does not answer is unreachable, with the error, and the run continues.
To join an agent of the host to a different controller again, delete its
admission there. Before it removes a host, it gives the audit entry
cluster.reset to the controller of osapi.yaml beside the cluster file, when it
answers. Else the entry stays in osapi-cluster.audit beside the cluster file.
When the reset of a host fails, it gives a second cluster.reset, with the code
500 and the error, in the same way. It needs --yes: no command puts back the
audit log, the keys, the admissions and the Cluster spec that it removes.

```bash
osapi cluster reset [flags]
```

## Examples

```bash
osapi cluster reset --file osapi-cluster.yaml --yes
```

## Result

The command prints:

```ansi
$ osapi cluster reset --file osapi-cluster.yaml --yes
[1;38;2;0;213;255mCluster (2):[0m
  [38;2;10;143;176mADDRESS     [0m[38;2;10;143;176mROLES                    [0m[38;2;10;143;176mSTATE[0m
  192.0.2.11  agent                    removed
  192.0.2.10  nats, controller, agent  removed
```

With `--json`, the command prints:

```json
{
  "hosts": [
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "removed"
    },
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "removed"
    }
  ]
}
```

## Flags

| Flag     | Description                                                                                                                                                                     | Default |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--file` | The cluster file of osapi cluster apply (required)                                                                                                                              |         |
| `--yes`  | Confirm the reset, which removes osapi and all of its state from each host of the file, the audit log and the keys included. Without it, the command changes nothing (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
