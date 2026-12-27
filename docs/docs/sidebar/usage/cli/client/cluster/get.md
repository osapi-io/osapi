# Get

Get the Cluster spec.

osapi cluster apply writes the spec. Its revision is what an update names.

```bash
osapi client cluster get
```

## Examples

```bash
osapi client cluster get
osapi client cluster get --json
```

## Result

The command prints:

```ansi
$ osapi client cluster get
[1;38;2;0;213;255mCluster spec:[0m
  [38;2;176;48;176mRevision:[0m  3

[1;38;2;255;0;255mSpec:[0m
  [38;2;176;48;176mURL:[0m      https://ops.example.com
  [38;2;176;48;176mVersion:[0m  v0.3.0

[1;38;2;255;209;0mHosts (3):[0m
  [38;2;176;143;0mADDRESS     [0m[38;2;176;143;0mMACHINE ID                        [0m[38;2;176;143;0mROLES                    [0m[38;2;176;143;0mLABELS     [0m[38;2;176;143;0mREMOVE[0m
  192.0.2.10  [38;2;138;138;138meccbc87e4b5ce2fe28308fd9f2a7baf3[0m  nats, controller, agent
  192.0.2.11  [38;2;138;138;138md530664edc1c431eb5ef1e9dfd6617a5[0m  agent                    group:web
  192.0.2.12  [38;2;138;138;138m6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46[0m  agent                               yes

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "revision": 3,
  "spec": {
    "url": "https://ops.example.com",
    "version": "v0.3.0",
    "hosts": [
      {
        "address": "192.0.2.10",
        "machine_id": "eccbc87e4b5ce2fe28308fd9f2a7baf3",
        "roles": ["nats", "controller", "agent"]
      },
      {
        "address": "192.0.2.11",
        "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5",
        "roles": ["agent"],
        "labels": {
          "group": "web"
        }
      },
      {
        "address": "192.0.2.12",
        "machine_id": "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
        "roles": ["agent"],
        "remove": true
      }
    ]
  }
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

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
