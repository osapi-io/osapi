# Get

Get the uptime of the host.

Reads how long the host has run since it booted, from /proc/uptime. The uptime
is in days, hours and minutes, and in seconds. A read in part, such as a boot
time that the agent cannot read, keeps the uptime and gives the parts that
failed as warnings.

```bash
osapi client node uptime get [flags]
```

## Examples

```bash
# A host up for a day, two hours and five minutes
osapi client node uptime get --target web-01

# A host whose boot time the agent cannot read
osapi client node uptime get --target web-01
```

## Result

A host up for a day, two hours and five minutes, on one host:

```ansi
$ osapi client node uptime get --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mUPTIME                     [0m[38;2;10;143;176mSECONDS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1 day, 2 hours, 5 minutes  93900    -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node uptime get --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mUPTIME                     [0m[38;2;10;143;176mSECONDS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1 day, 2 hours, 5 minutes  93900    -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      1 day, 2 hours, 5 minutes  93900    -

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
      "hostname": "web-01",
      "seconds": 93900,
      "status": "ok",
      "uptime": "1 day, 2 hours, 5 minutes"
    }
  ]
}
```

A host whose boot time the agent cannot read, on one host:

```ansi
$ osapi client node uptime get --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mUPTIME                     [0m[38;2;10;143;176mSECONDS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1 day, 2 hours, 5 minutes  93900    read /proc/stat: read /proc/stat: is a directory

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node uptime get --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mUPTIME                     [0m[38;2;10;143;176mSECONDS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1 day, 2 hours, 5 minutes  93900    read /proc/stat: read /proc/stat: is a directory
  [1mweb-02[0m    [38;2;103;234;147mok[0m      1 day, 2 hours, 5 minutes  93900    read /proc/stat: read /proc/stat: is a directory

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
      "hostname": "web-01",
      "seconds": 93900,
      "status": "ok",
      "uptime": "1 day, 2 hours, 5 minutes",
      "warnings": ["read /proc/stat: read /proc/stat: is a directory"]
    }
  ]
}
```

## Permission

It needs the `uptime:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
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
