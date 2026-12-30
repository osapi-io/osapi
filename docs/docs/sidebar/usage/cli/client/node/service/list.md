# List

List the services of the host.

Lists each service of the host, with its state, whether it starts at boot and
its description, through gohai. A service that systemd has not loaded, such as
one that is stopped and disabled, has the state dead. A service that osapi
deployed shows by the name it was deployed with, not its unit's osapi- name, and
is managed.

```bash
osapi client node service list [flags]
```

## Examples

```bash
# A service that osapi deployed reads by its name
osapi client node service list --target web-01

# A host with two services
osapi client node service list --target web-01
```

## Result

A service that osapi deployed reads by its name, on one host:

```ansi
$ osapi client node service list --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no
  [38;2;138;138;138mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead     no       Example app                  yes      service

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service list --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no
  [38;2;138;138;138mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead     no       Example app                  yes      service
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no
  [38;2;138;138;138mweb-02[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead     no       Example app                  yes      service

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
      "description": "OpenBSD Secure Shell server",
      "enabled": true,
      "hostname": "web-01",
      "kind": "service",
      "limits": {},
      "managed": false,
      "name": "ssh",
      "state": "running",
      "status": "ok"
    },
    {
      "behavior": "service",
      "description": "Example app",
      "enabled": false,
      "hostname": "web-01",
      "kind": "service",
      "limits": {},
      "managed": true,
      "name": "app",
      "state": "dead",
      "status": "ok"
    }
  ]
}
```

A host with two services, on one host:

```ansi
$ osapi client node service list --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m        service  running  yes      OpenBSD Secure Shell server  no
  [38;2;138;138;138mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapi-app[0m  service  dead     no       Example app                  no

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service list --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m        service  running  yes      OpenBSD Secure Shell server  no
  [38;2;138;138;138mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapi-app[0m  service  dead     no       Example app                  no
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh[0m        service  running  yes      OpenBSD Secure Shell server  no
  [38;2;138;138;138mweb-02[0m    [38;2;103;234;147mok[0m      [1mosapi-app[0m  service  dead     no       Example app                  no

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
      "description": "OpenBSD Secure Shell server",
      "enabled": true,
      "hostname": "web-01",
      "kind": "service",
      "limits": {},
      "managed": false,
      "name": "ssh",
      "state": "running",
      "status": "ok"
    },
    {
      "description": "Example app",
      "enabled": false,
      "hostname": "web-01",
      "kind": "service",
      "limits": {},
      "managed": false,
      "name": "osapi-app",
      "state": "dead",
      "status": "ok"
    }
  ]
}
```

## Permission

It needs the `service:read` permission.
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
