# Delete

Drop the config osapi has of a network interface.

Removes the interface's netplan file and applies what is left. netplan apply
leaves the link of a dummy, so delete then deletes the link with ip link delete.
On the families with NetworkManager, drops the config part from the profile of
osapi of the interface. A profile with no other part goes, and NetworkManager
removes the dummy that it made. An interface osapi does not configure does not
change.

```bash
osapi client node interface delete [flags]
```

## Examples

```bash
# A dummy interface osapi configures
osapi client node interface delete --target web-01 --name osapi0

# A dummy interface osapi configures, in its profile of NetworkManager
osapi client node interface delete --target web-01 --name osapi0

# An interface osapi does not configure
osapi client node interface delete --target web-01 --name osapi0
```

## Result

A dummy interface osapi configures, on one host:

```ansi
$ osapi client node interface delete --target web-01 --name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface delete --target _all --name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "name": "osapi0",
      "status": "ok"
    }
  ]
}
```

A dummy interface osapi configures, in its profile of NetworkManager, on one
host:

```ansi
$ osapi client node interface delete --target web-01 --name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface delete --target _all --name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "name": "osapi0",
      "status": "ok"
    }
  ]
}
```

An interface osapi does not configure, on one host:

```ansi
$ osapi client node interface delete --target web-01 --name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapi0[0m

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface delete --target _all --name osapi0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapi0[0m
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mosapi0[0m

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
      "changed": false,
      "hostname": "web-01",
      "name": "osapi0",
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                                                              | On the host                                                                                                                                                               |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A dummy interface osapi configures                                   | removes `/etc/netplan/osapi-osapi0.yaml`; runs `netplan apply`; runs `ip link delete osapi0`                                                                              |
| A dummy interface osapi configures, in its profile of NetworkManager | removes `/etc/NetworkManager/system-connections/osapi-osapi0.nmconnection`; runs `nmcli connection load /etc/NetworkManager/system-connections/osapi-osapi0.nmconnection` |

The command fails in these cases:

| Call                                  | Flags                               | Fails with          |
| ------------------------------------- | ----------------------------------- | ------------------- |
| A name that is not an interface name  | `--name 'eth0;reboot'`              | name                |
| A rescue delay that is not a duration | `--name osapi0 --rescue-after soon` | rescue_after        |
| A rescue delay under 15s              | `--name osapi0 --rescue-after 5s`   | (rule rescue_after) |

## Permission

It needs the `interface:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag             | Description                                                                                                                           | Default |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--name`         | The interface, such as eth0, or a fact such as @fact.interface.primary (required)                                                     |         |
| `--no-wait`      | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host          |         |
| `--rescue-after` | How long the change stays pending before the rescue rolls it back, from 15s to 10m, such as 2m; agent.pending.rescue_after when empty |         |
| `-T, --target`   | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                                     |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
