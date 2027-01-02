# Restore

Write the stores of osapi in NATS again from a snapshot.

Run it on a host of the controller, with the config of the controller:
`sudo osapi -f /etc/osapi/controller.yaml snapshot restore --file <file>`. Start
osapi on the cluster first, so that it makes each store.

It reads a file of osapi snapshot save, and writes each message again to its
store, in order. A key of a KV bucket gets its value of the snapshot. A store
keeps its other messages. Thus the audit log has its new entries and the entries
of the snapshot. A sink of the audit log can send the entries of the snapshot
again.

It reads the whole file before it writes. It refuses:

- a snapshot of a newer release of osapi
- a store that is not there
- a store or a subject that is not of osapi in the config
- a line that is not a message, such as the last line of a copy that stopped
- a message out of the order of the stores

```bash
osapi snapshot restore [flags]
```

## Examples

```bash
osapi snapshot restore --file osapi.snapshot
```

## Result

The command prints:

```ansi
$ osapi snapshot restore --file osapi.snapshot
[1;38;2;0;213;255mSnapshot:[0m
  [38;2;10;143;176mFile:[0m     osapi.snapshot
  [38;2;10;143;176mRelease:[0m  v0.5.0

[1;38;2;255;0;255mStores (11):[0m
  [38;2;176;48;176mNAME                       [0m[38;2;176;48;176mMESSAGES[0m
  [1mosapi-AUDIT[0m                4210
  [1mKV_osapi-job-queue[0m         812
  [1mKV_osapi-agent-registry[0m    3
  [1mKV_osapi-agent-facts[0m       3
  [1mKV_osapi-agent-state[0m       41
  [1mKV_osapi-file-state[0m        6
  [1mKV_osapi-agent-enrollment[0m  3
  [1mKV_osapi-secrets[0m           2
  [1mKV_osapi-reconcile[0m         57
  [1mKV_osapi-cluster[0m           4
  [1mOBJ_osapi-file-objects[0m     9
```

With `--json`, the command prints:

```json
{
  "file": "osapi.snapshot",
  "release": "v0.5.0",
  "stores": [
    {
      "name": "osapi-AUDIT",
      "messages": 4210
    },
    {
      "name": "KV_osapi-job-queue",
      "messages": 812
    },
    {
      "name": "KV_osapi-agent-registry",
      "messages": 3
    },
    {
      "name": "KV_osapi-agent-facts",
      "messages": 3
    },
    {
      "name": "KV_osapi-agent-state",
      "messages": 41
    },
    {
      "name": "KV_osapi-file-state",
      "messages": 6
    },
    {
      "name": "KV_osapi-agent-enrollment",
      "messages": 3
    },
    {
      "name": "KV_osapi-secrets",
      "messages": 2
    },
    {
      "name": "KV_osapi-reconcile",
      "messages": 57
    },
    {
      "name": "KV_osapi-cluster",
      "messages": 4
    },
    {
      "name": "OBJ_osapi-file-objects",
      "messages": 9
    }
  ]
}
```

## Flags

| Flag     | Description                                        | Default |
| -------- | -------------------------------------------------- | ------- |
| `--file` | The file that osapi snapshot save wrote (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
