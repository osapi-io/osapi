# Get

Get the rollout of the Cluster spec.

Each batch of the plan, in order, with its gates and the state of each host. A
batch starts when each host of the batch before it is done, failed or held, and
each of its gates is open. A pending gate waits for osapi client cluster rollout
approve or deny. osapi client cluster rollout resume retries the failed and the
held hosts.

```bash
osapi client cluster rollout get
```

## Examples

```bash
osapi client cluster rollout get
osapi client cluster rollout get --json
```

## Result

The command prints:

```ansi
$ osapi client cluster rollout get
[1;38;2;0;213;255mRollout:[0m
  [38;2;176;48;176mRevision:[0m      7
  [38;2;176;48;176mState:[0m         [38;5;222mwaiting[0m
  [38;2;176;48;176mFailures:[0m      0
  [38;2;176;48;176mMax failures:[0m  1
  [38;2;176;48;176mGate:[0m          7-2
  [38;2;176;48;176mHosts:[0m         done:1, waiting:2

[1;38;2;255;0;255m1:[0m
  [38;2;176;48;176mState:[0m    [38;2;103;234;147mdone[0m
  [38;2;176;48;176mStarted:[0m  2026-12-29 09:00:00
  [38;2;176;48;176mEnded:[0m    not yet

[1;38;2;255;209;0mGates (1):[0m
  [38;2;176;143;0mID   [0m[38;2;176;143;0mKIND      [0m[38;2;176;143;0mSTATE     [0m[38;2;176;143;0mDECIDED BY  [0m[38;2;176;143;0mAT[0m
  [38;2;138;138;138m7-1[0m  approval  [38;2;103;234;147mapproved[0m  alice       2026-12-29 09:00:00

[1;38;2;69;174;23mHosts (1):[0m
  [38;2;58;143;20mADDRESS     [0m[38;2;58;143;20mHOSTNAME  [0m[38;2;58;143;20mSTATE  [0m[38;2;58;143;20mENDED                [0m[38;2;58;143;20mSTEP  [0m[38;2;58;143;20mFROM  [0m[38;2;58;143;20mTO  [0m[38;2;58;143;20mSTARTED  [0m[38;2;58;143;20mJOBS[0m
  192.0.2.11  [1mweb-01[0m    [38;2;103;234;147mdone[0m   2026-12-29 09:01:00  -     -     -   not yet  -

[1;38;2;107;92;255m2:[0m
  [38;2;89;76;216mState:[0m    [38;5;222mpending[0m
  [38;2;89;76;216mStarted:[0m  not yet
  [38;2;89;76;216mEnded:[0m    not yet

[1;38;2;0;213;255mGates (1):[0m
  [38;2;10;143;176mID   [0m[38;2;10;143;176mKIND      [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mAT[0m
  [38;2;138;138;138m7-2[0m  approval  [38;5;222mpending[0m  2026-12-29 09:01:00

[1;38;2;255;0;255mHosts (2):[0m
  [38;2;176;48;176mADDRESS     [0m[38;2;176;48;176mHOSTNAME  [0m[38;2;176;48;176mSTATE    [0m[38;2;176;48;176mSTEP  [0m[38;2;176;48;176mFROM  [0m[38;2;176;48;176mTO  [0m[38;2;176;48;176mSTARTED  [0m[38;2;176;48;176mJOBS[0m
  192.0.2.12  [1mweb-02[0m    [38;5;222mwaiting[0m  -     -     -   not yet  -
  192.0.2.13  [1mweb-03[0m    [38;5;222mwaiting[0m  -     -     -   not yet  -

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "revision": 7,
  "state": "waiting",
  "failures": 0,
  "max_failures": 1,
  "gate": "7-2",
  "state_counts": {
    "done": 1,
    "waiting": 2
  },
  "batches": [
    {
      "number": 1,
      "state": "done",
      "started": "2026-12-29T09:00:00Z",
      "gates": [
        {
          "id": "7-1",
          "kind": "approval",
          "state": "approved",
          "by": "alice",
          "at": "2026-12-29T09:00:00Z"
        }
      ],
      "hosts": [
        {
          "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5",
          "address": "192.0.2.11",
          "hostname": "web-01",
          "state": "done",
          "at": "2026-12-29T09:01:00Z",
          "jobs": null
        }
      ]
    },
    {
      "number": 2,
      "state": "pending",
      "gates": [
        {
          "id": "7-2",
          "kind": "approval",
          "state": "pending",
          "at": "2026-12-29T09:01:00Z"
        }
      ],
      "hosts": [
        {
          "machine_id": "0cc175b9c0f1b6a831c399e269772661",
          "address": "192.0.2.12",
          "hostname": "web-02",
          "state": "waiting",
          "jobs": null
        },
        {
          "machine_id": "92eb5ffee6ae2fec3ad71c777531578f",
          "address": "192.0.2.13",
          "hostname": "web-03",
          "state": "waiting",
          "jobs": null
        }
      ]
    }
  ]
}
```

## Permission

It needs the `cluster:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
