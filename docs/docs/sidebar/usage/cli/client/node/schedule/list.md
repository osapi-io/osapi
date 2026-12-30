# List

List the schedules that osapi deployed.

Lists each timer unit, such as /etc/systemd/system/osapi-backup.timer, that a
schedule deployed, with its object, its calendar and its user. A unit that osapi
did not deploy, or that the service behavior deployed, is not listed.

```bash
osapi client node schedule list [flags]
```

## Examples

```bash
# A schedule that osapi deployed
osapi client node schedule list --target web-01

# A host where osapi deployed none
osapi client node schedule list --target web-01
```

## Result

A schedule that osapi deployed, on one host:

```ansi
$ osapi client node schedule list --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mOBJECT         [0m[38;2;10;143;176mSCHEDULE        [0m[38;2;10;143;176mUSER  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapitest[0m  osapitest.cmd  *-*-* 02:00:00  root

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule list --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mOBJECT         [0m[38;2;10;143;176mSCHEDULE        [0m[38;2;10;143;176mUSER  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapitest[0m  osapitest.cmd  *-*-* 02:00:00  root
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mosapitest[0m  osapitest.cmd  *-*-* 02:00:00  root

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
      "limits": {},
      "name": "osapitest",
      "object": "osapitest.cmd",
      "schedule": "*-*-* 02:00:00",
      "status": "ok",
      "user": "root"
    }
  ]
}
```

A host where osapi deployed none, on one host:

```ansi
$ osapi client node schedule list --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;138;138;138mNone.[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule list --target _all
[1;38;2;0;213;255mResults:[0m

  1 host: [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": []
}
```

## Permission

It needs the `schedule:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--limit`      | The most items for each host; 100 when it is not set                                                                         | `100`   |
| `--match`      | Only the items whose name matches this pattern, such as nginx\*                                                              |         |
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
