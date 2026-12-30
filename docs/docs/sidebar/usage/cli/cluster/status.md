# Status

Show the state of each host of the Cluster spec, and its rollout.

Run this on your computer. It reads the Cluster spec from the controller of the
config of the CLI, as osapi client does. It prints the count of the hosts of the
spec in each state at its revision: done, waiting, running, late, failed or
held. It lists only the hosts that need attention, with the reason. Each host is
in hosts of --json. For a spec with a plan, it also prints the rollout: its
state, the gate that waits for an admin, the failures, and the command that the
rollout waits for.

With --watch, it shows the live view of osapi cluster apply until each host is
done, or the rollout is done or stopped. Use it to see a rollout again after
apply ended, such as at a gate that waits for an approval: the view continues
when an admin approves the gate. On a terminal the view updates in place. Off a
terminal, or with NO_COLOR, it prints one line for each event. With --json it
prints one JSON object for each event, then the result. It exits 1 when the
rollout stopped, or when the Cluster reconciler cannot get a late host done:
each late host is ended at the revision, or the reconciler is paused.

It changes nothing. Each read has the audit entry of its request on the
controller.

```bash
osapi cluster status [flags]
```

## Examples

```bash
# The state of each host once
osapi cluster status

# The live view, which a gate that waits for an admin does not end
osapi cluster status --watch
```

## Result

The state of each host once:

```ansi
$ osapi cluster status
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mRevision:[0m  3
  [38;2;10;143;176mHosts:[0m     done:1, late:1

[1;38;2;255;0;255mHosts that need attention (1):[0m
  [38;2;176;48;176mADDRESS     [0m[38;2;176;48;176mROLES  [0m[38;2;176;48;176mSTATE  [0m[38;2;176;48;176mERROR[0m
  192.0.2.11  agent  late   the registry has no admitted agent for it
```

With `--json`, the command prints:

```json
{
  "revision": 3,
  "state_counts": {
    "done": 1,
    "late": 1
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "done"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "late",
      "error": "the registry has no admitted agent for it"
    }
  ],
  "attention": [
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "late",
      "error": "the registry has no admitted agent for it"
    }
  ]
}
```

The live view, which a gate that waits for an admin does not end:

```ansi
$ osapi cluster status --watch
[1;38;2;0;213;255mCluster:[0m
  [38;2;176;48;176mRevision:[0m  7
  [38;2;176;48;176mHosts:[0m     done:2, waiting:1

[1;38;2;255;0;255mRollout:[0m
  [38;2;176;48;176mRevision:[0m      7
  [38;2;176;48;176mState:[0m         [38;5;222mwaiting[0m
  [38;2;176;48;176mGate:[0m          7-2
  [38;2;176;48;176mFailures:[0m      0
  [38;2;176;48;176mMax failures:[0m  1
  [38;2;176;48;176mNext:[0m          osapi client cluster rollout approve --id 7-2
```

With `--json`, the command prints:

```json
{
  "revision": 7,
  "state_counts": {
    "done": 2,
    "waiting": 1
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "done"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "done"
    },
    {
      "address": "192.0.2.12",
      "roles": ["agent"],
      "state": "waiting"
    }
  ],
  "rollout": {
    "revision": 7,
    "state": "waiting",
    "gate": "7-2",
    "failures": 0,
    "max_failures": 1,
    "next": "osapi client cluster rollout approve --id 7-2"
  }
}
```

## Flags

| Flag         | Description                                                                                                                                                                                                                                                                        | Default |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--interval` | How often --watch reads the Cluster spec, the results of the hosts and the rollout, as a Go duration such as 2s                                                                                                                                                                    | `2s`    |
| `--watch`    | Show the live view of the hosts and of the rollout until each host of the spec is done at its revision, or the rollout is done or stopped. A gate that waits for an admin does not end it. It exits 1 when the rollout stopped, or when the reconciler cannot get a late host done |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
