# Save

Save the stores of osapi in NATS to a file.

Run it on a host of the controller, with the config of the controller:
`sudo osapi -f /etc/osapi/controller.yaml snapshot save --file <file>`. It
connects as the controller does, with `controller.nats`.

It copies each message of each store of osapi to the file, in order. The stores
are the audit log, each KV bucket and the Object Store of the files. The file
records the release of this osapi.

It does not copy these keys, because they are stale after a restore, and a
controller or an agent writes them again:

- the leases, the run requests, the markers and the records of dead letters of
  the reconcile bucket
- the markers of a pending change and of a cut job in the jobs bucket

It does not copy the jobs stream and its dead letters. A job message that a
restore writes runs its job again.

The file has mode 0600. It holds the audit log and the admissions. Keep it off
the hosts of NATS. It holds no key file of a host. Keep the key files of the
hosts of NATS and of the controller in a different backup: a restore needs them.

```bash
osapi snapshot save [flags]
```

## Examples

```bash
osapi snapshot save --file osapi.snapshot
```

## Result

The command prints:

```ansi
$ osapi snapshot save --file osapi.snapshot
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

| Flag     | Description                                                                             | Default |
| -------- | --------------------------------------------------------------------------------------- | ------- |
| `--file` | The file to write, with mode 0600. It holds the audit log and the admissions (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
