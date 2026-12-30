# Get

Get one service.

Reads one service from the same list, by its name with .service or without it,
or a socket unit by its name with .socket. A service that osapi deployed reads
by the name it was deployed with, such as app, as its writes take it, or by its
unit's name, osapi-app. A service that systemd has not loaded is in the list
too, with the state dead and its description. A service that the host does not
have is not found.

```bash
osapi client node service get [flags]
```

## Examples

```bash
# A running service
osapi client node service get --target web-01 --name ssh

# A name with .service
osapi client node service get --target web-01 --name ssh.service

# A service that osapi deployed, by the name it was deployed with
osapi client node service get --target web-01 --name app

# A service that osapi deployed, by its unit's name
osapi client node service get --target web-01 --name osapi-app

# A service that systemd has not loaded
osapi client node service get --target web-01 --name app

# A socket unit, by its name with .socket
osapi client node service get --target web-01 --name ssh.socket
```

## Result

A running service, on one host:

```ansi
$ osapi client node service get --target web-01 --name ssh
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service get --target _all --name ssh
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no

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
    }
  ]
}
```

A name with .service, on one host:

```ansi
$ osapi client node service get --target web-01 --name ssh.service
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service get --target _all --name ssh.service
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh[0m   service  running  yes      OpenBSD Secure Shell server  no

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
    }
  ]
}
```

A service that osapi deployed, by the name it was deployed with, on one host:

```ansi
$ osapi client node service get --target web-01 --name app
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service get --target _all --name app
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service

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

A service that osapi deployed, by its unit's name, on one host:

```ansi
$ osapi client node service get --target web-01 --name osapi-app
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service get --target _all --name osapi-app
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service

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

A service that systemd has not loaded, on one host:

```ansi
$ osapi client node service get --target web-01 --name app
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service get --target _all --name app
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND     [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION  [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mapp[0m   service  dead   no       Example app  yes      service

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

A socket unit, by its name with .socket, on one host:

```ansi
$ osapi client node service get --target web-01 --name ssh.socket
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND    [0m[38;2;10;143;176mSTATE      [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                         [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   socket  listening  no       OpenBSD Secure Shell server socket  no

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node service get --target _all --name ssh.socket
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mKIND    [0m[38;2;10;143;176mSTATE      [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mDESCRIPTION                         [0m[38;2;10;143;176mMANAGED  [0m[38;2;10;143;176mBEHAVIOR  [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh[0m   socket  listening  no       OpenBSD Secure Shell server socket  no
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh[0m   socket  listening  no       OpenBSD Secure Shell server socket  no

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
      "description": "OpenBSD Secure Shell server socket",
      "enabled": false,
      "hostname": "web-01",
      "kind": "socket",
      "limits": {},
      "managed": false,
      "name": "ssh",
      "state": "listening",
      "status": "ok"
    }
  ]
}
```

The command fails in these cases:

| Call                                  | Flags           | Fails with |
| ------------------------------------- | --------------- | ---------- |
| A service that the host does not have | `--name nosuch` | not found  |
| A name with a space                   | `--name 'a b'`  | name       |

## Permission

It needs the `service:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--name`       | The service, such as nginx, with .service or without it (required)                                                           |         |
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
