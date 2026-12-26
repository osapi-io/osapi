# List

List the fact keys.

Lists each fact key that an input can refer to as @fact.&lt;key&gt;, with its
description and its type: the built-in keys, then the keys of each gohai
extension in the binary.

```bash
osapi client agent facts list
```

## Examples

```bash
osapi client agent facts list
osapi client agent facts list --json
```

## Result

The command prints:

```ansi
$ osapi client agent facts list
[1;38;2;0;213;255mFact keys (4):[0m
  [38;2;10;143;176mKEY                [0m[38;2;10;143;176mDESCRIPTION                                                         [0m[38;2;10;143;176mTYPE                      [0m[38;2;10;143;176mREFERENCE  [0m[38;2;10;143;176mFIELDS[0m
  hostname           Agent hostname                                                      [1mstring[0m                    yes
  interface.primary  Primary network interface name                                      [1mstring[0m                    yes
  interfaces         Network interfaces, each with its Name, IPv4, IPv6, MAC and Family  [1m[]facts.NetworkInterface[0m  no         family:.Family, ipv4:.IPv4, ipv6:.IPv6, mac:.MAC, name:.Name
  acme.raid.disks    The field disks of the fact of the gohai extension acme.raid.       [1m[]string[0m                  no

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "key": "hostname",
      "description": "Agent hostname",
      "type": "string",
      "builtin": true,
      "reference": true
    },
    {
      "key": "interface.primary",
      "description": "Primary network interface name",
      "type": "string",
      "builtin": true,
      "reference": true
    },
    {
      "key": "interfaces",
      "description": "Network interfaces, each with its Name, IPv4, IPv6, MAC and Family",
      "type": "[]facts.NetworkInterface",
      "builtin": true,
      "reference": false,
      "fields": {
        "family": ".Family",
        "ipv4": ".IPv4",
        "ipv6": ".IPv6",
        "mac": ".MAC",
        "name": ".Name"
      }
    },
    {
      "key": "acme.raid.disks",
      "description": "The field disks of the fact of the gohai extension acme.raid.",
      "type": "[]string",
      "reference": false
    }
  ],
  "total_items": 4
}
```

## Permission

It needs the `agent:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
