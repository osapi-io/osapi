# Create

Configure a network interface.

Writes a netplan file of the interface's own, such as
/etc/netplan/osapi-osapi0.yaml for osapi0, under a netplan definition that is
the interface's own, and applies it. type is ethernet, the default, or dummy. An
ethernet is an interface the host has, in the netplan section that netplan
status gives for it: one the host does not have is not found. A dummy goes under
dummy-devices, and netplan apply makes it, so the host need not have it.
dummy-devices needs netplan 0.107 or later. dhcp4 and dhcp6 are false unless
given, so the interface has only the addresses given. An interface that a match
defines, such as cloud-init's all for en\*, is refused, because the config would
change each interface the match takes, now and later. On the families with
NetworkManager, the config goes in a profile of osapi of the interface, such as
osapi-osapi0 in /etc/NetworkManager/system-connections/osapi-osapi0.nmconnection
for osapi0, which nmcli connection load reads and nmcli connection up activates:
NetworkManager makes a dummy. A bridge, a bond and a VLAN keep the settings of
their kind. A profile of another type, or a port, is refused. An interface osapi
already configures does not change: update replaces its config. In a container
it reports skipped.

```bash
osapi client node interface create [flags]
```

## Examples

```bash
# A dummy interface with a static address
osapi client node interface create --target web-01 --name osapi0 --type dummy --addresses 198.51.100.5/24

# Each setting
osapi client node interface create --target web-01 --name osapi0 --type dummy --dhcp6 --addresses 2001:db8::5/64 --mtu 9000 --mac-address 52:54:00:aa:bb:cc

# A dummy interface with a static address, which NetworkManager makes
osapi client node interface create --target web-01 --name osapi0 --type dummy --addresses 198.51.100.5/24

# An interface the host has
osapi client node interface create --target web-01 --name eth1 --dhcp4 --wakeonlan

# An interface osapi already configures
osapi client node interface create --target web-01 --name osapi0 --type dummy --addresses 198.51.100.5/24
```

## Result

A dummy interface with a static address, on one host:

```ansi
$ osapi client node interface create --target web-01 --name osapi0 --type dummy --addresses 198.51.100.5/24
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface create --target _all --name osapi0 --type dummy --addresses 198.51.100.5/24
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

Each setting, on one host:

```ansi
$ osapi client node interface create --target web-01 --name osapi0 --type dummy --dhcp6 --addresses 2001:db8::5/64 --mtu 9000 --mac-address 52:54:00:aa:bb:cc
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface create --target _all --name osapi0 --type dummy --dhcp6 --addresses 2001:db8::5/64 --mtu 9000 --mac-address 52:54:00:aa:bb:cc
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

A dummy interface with a static address, which NetworkManager makes, on one
host:

```ansi
$ osapi client node interface create --target web-01 --name osapi0 --type dummy --addresses 198.51.100.5/24
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface create --target _all --name osapi0 --type dummy --addresses 198.51.100.5/24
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

An interface the host has, on one host:

```ansi
$ osapi client node interface create --target web-01 --name eth1 --dhcp4 --wakeonlan
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1meth1[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface create --target _all --name eth1 --dhcp4 --wakeonlan
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1meth1[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1meth1[0m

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
      "name": "eth1",
      "status": "ok"
    }
  ]
}
```

An interface osapi already configures, on one host:

```ansi
$ osapi client node interface create --target web-01 --name osapi0 --type dummy --addresses 198.51.100.5/24
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapi0[0m

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface create --target _all --name osapi0 --type dummy --addresses 198.51.100.5/24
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

| Example                                                             | On the host                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| ------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A dummy interface with a static address                             | writes `/etc/netplan/osapi-osapi0.yaml`: `network:\n  version: 2\n  dummy-devices:\n    osapi0:\n      dhcp4: false\n      dhcp6: false\n      addresses:\n        - 198.51.100.5/24`; runs `netplan generate`; runs `netplan apply`                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Each setting                                                        | writes `/etc/netplan/osapi-osapi0.yaml`: `network:\n  version: 2\n  dummy-devices:\n    osapi0:\n      dhcp4: false\n      dhcp6: true\n      addresses:\n        - 2001:db8::5/64\n      mtu: 9000\n      macaddress: 52:54:00:aa:bb:cc`; runs `netplan generate`; runs `netplan apply`                                                                                                                                                                                                                                                                                                                                                             |
| A dummy interface with a static address, which NetworkManager makes | runs `nmcli connection load /etc/NetworkManager/system-connections/osapi-osapi0.nmconnection`; runs `nmcli connection up id osapi-osapi0`; writes `/etc/NetworkManager/system-connections/osapi-osapi0.nmconnection`: `[connection]\nid=osapi-osapi0\nuuid=b597948c-7825-8d0a-8cc0-fec39be43717\ntype=dummy\ninterface-name=osapi0\nautoconnect-priority=999\n\n[ipv4]\nmethod=manual\naddress1=198.51.100.5/24\n\n[ipv6]\nmethod=ignore\n\n[user]\norg.freedesktop.NetworkManager.origin=osapi\nosapi.base={"type":"dummy","ipv4":{"method":"disabled"},"ipv6":{"method":"ignore"}}\nosapi.config={"type":"dummy","addresses":["198.51.100.5/24"]}` |
| An interface the host has                                           | writes `/etc/netplan/osapi-eth1.yaml`: `network:\n  version: 2\n  ethernets:\n    eth1:\n      dhcp4: true\n      dhcp6: false\n      wakeonlan: true`; runs `netplan generate`; runs `netplan apply`                                                                                                                                                                                                                                                                                                                                                                                                                                                |

The command fails in these cases:

| Call                                                 | Flags                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Fails with                     |
| ---------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------ |
| An interface in a match that takes other interfaces  | `--name enp0s1 --dhcp4`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | also takes enp0s2              |
| An interface in a match that takes it alone, for now | `--name enp0s1 --dhcp4`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | any interface it matches later |
| An interface the host does not have                  | `--name eth9 --dhcp4`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | not found                      |
| A rescue delay under 15s                             | `--name osapi0 --dhcp4 --rescue-after 5s`                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | (rule rescue_after)            |
| An address without a prefix                          | `--name osapi0 --addresses 198.51.100.5`                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | addresses                      |
| More than 16 addresses                               | `--name osapi0 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24` | addresses                      |
| An IPv4 gateway that is not IPv4                     | `--name osapi0 --gateway4 fe80::1`                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | gateway4                       |
| An IPv6 gateway that is not IPv6                     | `--name osapi0 --gateway6 198.51.100.1`                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | gateway6                       |
| A rescue delay that is not a duration                | `--name osapi0 --rescue-after soon`                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | rescue_after                   |
| An MTU below 68                                      | `--name osapi0 --mtu 10`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | mtu                            |
| An MTU above 9000                                    | `--name osapi0 --mtu 9001`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | mtu                            |
| A MAC address netplan does not take                  | `--name osapi0 --mac-address 0000.5e00.5301`                                                                                                                                                                                                                                                                                                                                                                                                                                                                | mac_address                    |
| A name that is not an interface name                 | `--name 'eth0;reboot'`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | name                           |
| A name that is the name of a DNS file                | `--name dns-osapi0`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | (rule interface_name)          |
| A name that is the name of a routes file             | `--name osapi0-routes`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | (rule interface_name)          |
| A type osapi does not know                           | `--name osapi0 --type vlan`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | type                           |

## Permission

It needs the `interface:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag             | Description                                                                                                                           | Default |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--addresses`    | The static addresses, in CIDR notation, such as 192.0.2.5/24                                                                          |         |
| `--dhcp4`        | Take an IPv4 address from DHCP                                                                                                        |         |
| `--dhcp6`        | Take an IPv6 address from DHCP                                                                                                        |         |
| `--gateway4`     | The IPv4 default gateway                                                                                                              |         |
| `--gateway6`     | The IPv6 default gateway                                                                                                              |         |
| `--mac-address`  | The MAC address to set                                                                                                                |         |
| `--mtu`          | The MTU, from 68 to 9000                                                                                                              |         |
| `--name`         | The interface, such as eth0, or a fact such as @fact.interface.primary (required)                                                     |         |
| `--no-wait`      | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host          |         |
| `--rescue-after` | How long the change stays pending before the rescue rolls it back, from 15s to 10m, such as 2m; agent.pending.rescue_after when empty |         |
| `-T, --target`   | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                                     |         |
| `--type`         | The type: ethernet, the default, for an interface the host has, or dummy for a dummy interface that netplan makes (ethernet, dummy)   |         |
| `--wakeonlan`    | Turn on wake-on-LAN                                                                                                                   |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
