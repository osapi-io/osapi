# Create

Add a static route to an interface.

Adds the route to the interface's netplan file, such as
/etc/netplan/osapi-osapi0-routes.yaml for osapi0, under a netplan definition
that is the interface's own, and applies it. A route osapi already has, the
same, does not change; one to the same destination by another gateway or metric
is refused: update changes it. A default route is refused: the interface
behavior sets the gateway. A gateway that is in no network of the interface is
refused, because the host adds no route through it: give the interface an
address in that network first. An interface the host does not have is not found.
An interface that a match defines, such as cloud-init's all for en\*, is
refused, because the route would go on each interface the match takes. On the
families with NetworkManager, the route goes in the profile of osapi of the
interface, such as osapi-osapi0 in
/etc/NetworkManager/system-connections/osapi-osapi0.nmconnection for osapi0, as
an item of ipv4.routes or ipv6.routes. In a container it reports skipped.

```bash
osapi client node interface route create [flags]
```

## Examples

```bash
# A route
osapi client node interface route create --target web-01 --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1

# A second route, with a metric
osapi client node interface route create --target web-01 --name osapi0 --destination 2001:db8:1::/48 --via 2001:db8::1 --metric 200

# A route, in the profile of NetworkManager
osapi client node interface route create --target web-01 --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1

# A route osapi already has
osapi client node interface route create --target web-01 --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1
```

## Result

A route, on one host:

```ansi
$ osapi client node interface route create --target web-01 --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  203.0.113.0/24

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface route create --target _all --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  203.0.113.0/24
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  203.0.113.0/24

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
      "destination": "203.0.113.0/24",
      "hostname": "web-01",
      "status": "ok"
    }
  ]
}
```

A second route, with a metric, on one host:

```ansi
$ osapi client node interface route create --target web-01 --name osapi0 --destination 2001:db8:1::/48 --via 2001:db8::1 --metric 200
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  2001:db8:1::/48

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface route create --target _all --name osapi0 --destination 2001:db8:1::/48 --via 2001:db8::1 --metric 200
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  2001:db8:1::/48
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  2001:db8:1::/48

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
      "destination": "2001:db8:1::/48",
      "hostname": "web-01",
      "status": "ok"
    }
  ]
}
```

A route, in the profile of NetworkManager, on one host:

```ansi
$ osapi client node interface route create --target web-01 --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  203.0.113.0/24

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface route create --target _all --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  203.0.113.0/24
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  203.0.113.0/24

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
      "destination": "203.0.113.0/24",
      "hostname": "web-01",
      "status": "ok"
    }
  ]
}
```

A route osapi already has, on one host:

```ansi
$ osapi client node interface route create --target web-01 --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      203.0.113.0/24

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface route create --target _all --name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDESTINATION[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      203.0.113.0/24
  [1mweb-02[0m    [38;2;103;234;147mok[0m      203.0.113.0/24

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
      "destination": "203.0.113.0/24",
      "hostname": "web-01",
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                                   | On the host                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A route                                   | runs `netplan generate`; runs `netplan apply`; writes `/etc/netplan/osapi-osapi0-routes.yaml`: `network:\n  version: 2\n  ethernets:\n    osapi0:\n      routes:\n        - to: 203.0.113.0/24\n          via: 198.51.100.1`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| A second route, with a metric             | runs `netplan generate`; runs `netplan apply`; writes `/etc/netplan/osapi-osapi0-routes.yaml`: `network:\n  version: 2\n  ethernets:\n    osapi0:\n      routes:\n        - to: 203.0.113.0/24\n          via: 198.51.100.1\n        - to: 2001:db8:1::/48\n          via: 2001:db8::1\n          metric: 200`                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| A route, in the profile of NetworkManager | runs `nmcli connection load /etc/NetworkManager/system-connections/osapi-osapi0.nmconnection`; runs `nmcli connection up id osapi-osapi0`; writes `/etc/NetworkManager/system-connections/osapi-osapi0.nmconnection`: `[connection]\nid=osapi-osapi0\nuuid=b597948c-7825-8d0a-8cc0-fec39be43717\ntype=dummy\ninterface-name=osapi0\nautoconnect-priority=999\n\n[ipv4]\nmethod=manual\naddress1=198.51.100.5/24\nroute1=203.0.113.0/24,198.51.100.1\n\n[ipv6]\nmethod=ignore\n\n[user]\norg.freedesktop.NetworkManager.origin=osapi\nosapi.base={"type":"dummy","ipv4":{"method":"disabled"},"ipv6":{"method":"ignore"}}\nosapi.config={"type":"dummy","addresses":["198.51.100.5/24"]}\nosapi.routes=[{"destination":"203.0.113.0/24","via":"198.51.100.1"}]` |

The command fails in these cases:

| Call                                                 | Flags                                                                               | Fails with                                |
| ---------------------------------------------------- | ----------------------------------------------------------------------------------- | ----------------------------------------- |
| A default route                                      | `--name osapi0 --destination 0.0.0.0/0 --via 198.51.100.1`                          | (rule not_default_route)                  |
| A gateway of the other family                        | `--name osapi0 --destination 203.0.113.0/24 --via 2001:db8::1`                      | not an address of the family              |
| A gateway that the interface cannot reach            | `--name osapi0 --destination 203.0.113.0/24 --via 192.0.2.1`                        | osapi0 cannot reach the gateway 192.0.2.1 |
| Another route to a destination osapi has             | `--name osapi0 --destination 203.0.113.0/24 --via 198.51.100.2`                     | update changes it                         |
| An interface in a match that takes other interfaces  | `--name enp0s1 --destination 203.0.113.0/24 --via 198.51.100.1`                     | also takes enp0s2                         |
| An interface in a match that takes it alone, for now | `--name enp0s1 --destination 203.0.113.0/24 --via 198.51.100.1`                     | any interface it matches later            |
| An interface the host does not have                  | `--name eth9 --destination 203.0.113.0/24 --via 198.51.100.1`                       | not found                                 |
| A rescue delay under 15s                             | `--name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1 --rescue-after 5s`   | (rule rescue_after)                       |
| A destination that is not CIDR                       | `--name osapi0 --destination 192.0.2.0 --via 198.51.100.1`                          | destination                               |
| A gateway that is not an address                     | `--name osapi0 --destination 203.0.113.0/24 --via gateway`                          | via                                       |
| A metric below 0                                     | `--name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1 --metric -1`         | metric                                    |
| A metric over 4294967295                             | `--name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1 --metric 4294967296` | metric                                    |
| A name that is not an interface name                 | `--name 'eth0;reboot' --destination 203.0.113.0/24 --via 198.51.100.1`              | name                                      |
| A name that is the name of a DNS file                | `--name dns-osapi0 --destination 203.0.113.0/24 --via 198.51.100.1`                 | (rule interface_name)                     |
| A rescue delay that is not a duration                | `--name osapi0 --destination 203.0.113.0/24 --via 198.51.100.1 --rescue-after soon` | rescue_after                              |

## Permission

It needs the `interface:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag             | Description                                                                                                                           | Default |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--destination`  | Where the route goes, in CIDR notation, such as 203.0.113.0/24; not a default route (required)                                        |         |
| `--metric`       | The metric, from 0 to 4294967295; none when it is 0                                                                                   |         |
| `--name`         | The interface, such as eth0, or a fact such as @fact.interface.primary (required)                                                     |         |
| `--no-wait`      | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host          |         |
| `--rescue-after` | How long the change stays pending before the rescue rolls it back, from 15s to 10m, such as 2m; agent.pending.rescue_after when empty |         |
| `-T, --target`   | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                                     |         |
| `--via`          | The gateway, an address of the destination's family, such as 192.0.2.1 (required)                                                     |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../../output.md) tells how the result is printed, and what
`--json` gives.
