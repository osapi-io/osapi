# Get

Get the DNS resolvers of an interface.

Reads the servers and the search domains of the interface: resolvectl on Linux,
with resolv.conf on a host that has no resolvers per interface, such as a
container, and scutil on macOS.

```bash
osapi client node dns get [flags]
```

## Examples

```bash
# An interface with servers and a domain
osapi client node dns get --target web-01 --interface-name osapi0

# A container with no resolvers per interface
osapi client node dns get --target web-01 --interface-name osapi0

# A Mac
osapi client node dns get --target web-01 --interface-name en0
```

## Result

An interface with servers and a domain, on one host:

```ansi
$ osapi client node dns get --target web-01 --interface-name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSERVERS           [0m[38;2;10;143;176mSEARCH DOMAINS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1.1.1.1, 8.8.8.8  example.com     -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node dns get --target _all --interface-name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSERVERS           [0m[38;2;10;143;176mSEARCH DOMAINS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1.1.1.1, 8.8.8.8  example.com     -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      1.1.1.1, 8.8.8.8  example.com     -

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1mmac-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "hostname": "web-01",
      "search_domains": ["example.com"],
      "servers": ["1.1.1.1", "8.8.8.8"],
      "status": "ok"
    }
  ]
}
```

A container with no resolvers per interface, on one host:

```ansi
$ osapi client node dns get --target web-01 --interface-name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSERVERS   [0m[38;2;10;143;176mSEARCH DOMAINS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      10.0.0.2  svc.local       -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node dns get --target _all --interface-name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSERVERS   [0m[38;2;10;143;176mSEARCH DOMAINS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      10.0.0.2  svc.local       -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      10.0.0.2  svc.local       -

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1mmac-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "hostname": "web-01",
      "search_domains": ["svc.local"],
      "servers": ["10.0.0.2"],
      "status": "ok"
    }
  ]
}
```

A Mac, on one host:

```ansi
$ osapi client node dns get --target web-01 --interface-name en0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSERVERS  [0m[38;2;10;143;176mSEARCH DOMAINS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1.1.1.1                  -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node dns get --target _all --interface-name en0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSERVERS  [0m[38;2;10;143;176mSEARCH DOMAINS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      1.1.1.1                  -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      1.1.1.1                  -

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1mmac-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "hostname": "web-01",
      "search_domains": [],
      "servers": ["1.1.1.1"],
      "status": "ok"
    }
  ]
}
```

The command fails in these cases:

| Call                                       | Flags                              | Fails with    |
| ------------------------------------------ | ---------------------------------- | ------------- |
| An interface the host does not have        | `--interface-name eth9`            | not found     |
| An interface name that is not alphanumeric | `--interface-name 'osapi0;reboot'` | InterfaceName |

## Permission

It needs the `dns:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag               | Description                                                                       | Default |
| ------------------ | --------------------------------------------------------------------------------- | ------- |
| `--interface-name` | The interface, such as eth0, or a fact such as @fact.interface.primary (required) |         |
| `-T, --target`     | Target: _all, _any, hostname, or label (group:web.dev)                            | `_all`  |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
