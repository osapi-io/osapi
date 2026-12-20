# Update

Change the config osapi has of a network interface.

Writes the interface's netplan file over the one osapi has, as create writes it,
and applies it. Without type dummy, the config goes in the section that netplan
status gives, which is dummy-devices for a dummy, so a dummy stays a dummy. On
the families with NetworkManager, writes the config part of the profile of osapi
of the interface, and loads and activates it. An interface osapi does not
configure is not found: create configures it.

```bash
osapi client node interface update [flags]
```

## Examples

```bash
# Move an interface to DHCP
osapi client node interface update --target web-01 --name osapi0 --type dummy --dhcp4

# Change the address of an interface, in its profile of NetworkManager
osapi client node interface update --target web-01 --name osapi0 --type dummy --addresses 198.51.100.6/24
```

## Result

Move an interface to DHCP, on one host:

```ansi
$ osapi client node interface update --target web-01 --name osapi0 --type dummy --dhcp4
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface update --target _all --name osapi0 --type dummy --dhcp4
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

Change the address of an interface, in its profile of NetworkManager, on one
host:

```ansi
$ osapi client node interface update --target web-01 --name osapi0 --type dummy --addresses 198.51.100.6/24
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapi0[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface update --target _all --name osapi0 --type dummy --addresses 198.51.100.6/24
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

With the default settings, each example does this on the host:

| Example                                                              | On the host                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| -------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Move an interface to DHCP                                            | runs `netplan generate`; runs `netplan apply`; writes `/etc/netplan/osapi-osapi0.yaml`: `network:\n  version: 2\n  dummy-devices:\n    osapi0:\n      dhcp4: true\n      dhcp6: false`                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| Change the address of an interface, in its profile of NetworkManager | runs `nmcli connection load /etc/NetworkManager/system-connections/osapi-osapi0.nmconnection`; runs `nmcli connection up id osapi-osapi0`; writes `/etc/NetworkManager/system-connections/osapi-osapi0.nmconnection`: `[connection]\nid=osapi-osapi0\nuuid=b597948c-7825-8d0a-8cc0-fec39be43717\ntype=dummy\ninterface-name=osapi0\nautoconnect-priority=999\n\n[ipv4]\nmethod=manual\naddress1=198.51.100.6/24\n\n[ipv6]\nmethod=ignore\n\n[user]\norg.freedesktop.NetworkManager.origin=osapi\nosapi.base={"type":"dummy","ipv4":{"method":"disabled"},"ipv6":{"method":"ignore"}}\nosapi.config={"type":"dummy","addresses":["198.51.100.6/24"]}` |

The command fails in these cases:

| Call                                     | Flags                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Fails with            |
| ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------- |
| An interface osapi does not configure    | `--name osapi0 --dhcp4`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | not found             |
| A rescue delay over 10m                  | `--name osapi0 --dhcp4 --rescue-after 11m`                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | (rule rescue_after)   |
| An address without a prefix              | `--name osapi0 --addresses 198.51.100.5`                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | addresses             |
| More than 16 addresses                   | `--name osapi0 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24 --addresses 198.51.100.5/24` | addresses             |
| An IPv4 gateway that is not IPv4         | `--name osapi0 --gateway4 fe80::1`                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | gateway4              |
| An IPv6 gateway that is not IPv6         | `--name osapi0 --gateway6 198.51.100.1`                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | gateway6              |
| A rescue delay that is not a duration    | `--name osapi0 --rescue-after soon`                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | rescue_after          |
| An MTU below 68                          | `--name osapi0 --mtu 10`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | mtu                   |
| An MTU above 9000                        | `--name osapi0 --mtu 9001`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | mtu                   |
| A MAC address netplan does not take      | `--name osapi0 --mac-address 0000.5e00.5301`                                                                                                                                                                                                                                                                                                                                                                                                                                                                | mac_address           |
| A name that is not an interface name     | `--name 'eth0;reboot'`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | name                  |
| A name that is the name of a DNS file    | `--name dns-osapi0`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | (rule interface_name) |
| A name that is the name of a routes file | `--name osapi0-routes`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | (rule interface_name) |
| A type osapi does not know               | `--name osapi0 --type vlan`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | type                  |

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
