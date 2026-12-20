# Get

Get a pending change, and what its rescue does.

Reads the snapshot of the job's change. rescue lists what the rescue does when
no confirm comes before rescue_at, in order: each file that it puts back or
removes, then the command that applies the restored config.

```bash
osapi client node pending get [flags]
```

## Examples

```bash
# A change of netconfig
osapi client node pending get --target web-01 --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
```

## Result

A change of netconfig, on one host:

```ansi
$ osapi client node pending get --target web-01 --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mJOB                                   [0m[38;2;10;143;176mBEHAVIOR   [0m[38;2;10;143;176mSUMMARY                             [0m[38;2;10;143;176mSTARTED               [0m[38;2;10;143;176mRESCUE AT             [0m[38;2;10;143;176mSECONDS LEFT  [0m[38;2;10;143;176mRESCUE[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35  netconfig  update /etc/netplan/osapi-dns.yaml  2026-01-01T00:00:00Z  2026-01-01T00:01:30Z  0             remove /etc/netplan/osapi-dns.yaml

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node pending get --target _all --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mJOB                                   [0m[38;2;10;143;176mBEHAVIOR   [0m[38;2;10;143;176mSUMMARY                             [0m[38;2;10;143;176mSTARTED               [0m[38;2;10;143;176mRESCUE AT             [0m[38;2;10;143;176mSECONDS LEFT  [0m[38;2;10;143;176mRESCUE[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35  netconfig  update /etc/netplan/osapi-dns.yaml  2026-01-01T00:00:00Z  2026-01-01T00:01:30Z  0             remove /etc/netplan/osapi-dns.yaml
  [1mweb-02[0m    [38;2;103;234;147mok[0m      9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35  netconfig  update /etc/netplan/osapi-dns.yaml  2026-01-01T00:00:00Z  2026-01-01T00:01:30Z  0             remove /etc/netplan/osapi-dns.yaml

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "behavior": "netconfig",
      "hostname": "web-01",
      "job": "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35",
      "rescue": ["remove /etc/netplan/osapi-dns.yaml"],
      "rescue_at": "2026-01-01T00:01:30Z",
      "seconds_left": 0,
      "started": "2026-01-01T00:00:00Z",
      "status": "ok",
      "summary": "update /etc/netplan/osapi-dns.yaml"
    }
  ]
}
```

The command fails in these cases:

| Call                         | Flags                                        | Fails with        |
| ---------------------------- | -------------------------------------------- | ----------------- |
| A job with no pending change | `--job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35` | no pending change |
| A job that is not a UUID     | `--job not-a-uuid`                           | (rule uuid)       |

## Permission

It needs the `pending:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--job`        | The job that made the change (required)                                                                                      |         |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `-T, --target` | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
