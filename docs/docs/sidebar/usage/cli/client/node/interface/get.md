# Get

Get a network interface of the host.

Reads the interface as list does.

```bash
osapi client node interface get [flags]
```

## Examples

```bash
# An interface with a DHCP address
osapi client node interface get --target web-01 --name eth0
```

## Result

An interface with a DHCP address, on one host:

```ansi
$ osapi client node interface get --target web-01 --name eth0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mMAC                [0m[38;2;10;143;176mMTU   [0m[38;2;10;143;176mIPV4       [0m[38;2;10;143;176mIPV6         [0m[38;2;10;143;176mADDRESSES                                                 [0m[38;2;10;143;176mDHCP4  [0m[38;2;10;143;176mPRIMARY  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1meth0[0m  up     52:54:00:12:34:56  1500  192.0.2.5  2001:db8::5  192.0.2.5/24, 2001:db8::5/64, fe80::5054:ff:fe12:3456/64  yes    yes      -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node interface get --target _all --name eth0
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mMAC                [0m[38;2;10;143;176mMTU   [0m[38;2;10;143;176mIPV4       [0m[38;2;10;143;176mIPV6         [0m[38;2;10;143;176mADDRESSES                                                 [0m[38;2;10;143;176mDHCP4  [0m[38;2;10;143;176mPRIMARY  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1meth0[0m  up     52:54:00:12:34:56  1500  192.0.2.5  2001:db8::5  192.0.2.5/24, 2001:db8::5/64, fe80::5054:ff:fe12:3456/64  yes    yes      -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1meth0[0m  up     52:54:00:12:34:56  1500  192.0.2.5  2001:db8::5  192.0.2.5/24, 2001:db8::5/64, fe80::5054:ff:fe12:3456/64  yes    yes      -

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
      "addresses": [
        "192.0.2.5/24",
        "2001:db8::5/64",
        "fe80::5054:ff:fe12:3456/64"
      ],
      "dhcp4": true,
      "hostname": "web-01",
      "ipv4": "192.0.2.5",
      "ipv6": "2001:db8::5",
      "mac": "52:54:00:12:34:56",
      "mtu": 1500,
      "name": "eth0",
      "primary": true,
      "state": "up",
      "status": "ok"
    }
  ]
}
```

The command fails in these cases:

| Call                                 | Flags                      | Fails with |
| ------------------------------------ | -------------------------- | ---------- |
| An interface the host does not have  | `--name eth9`              | not found  |
| A name that is not an interface name | `--name 'eth0;reboot'`     | name       |
| A fact the agent does not know       | `--name @fact.nonexistent` | name       |

## Permission

It needs the `interface:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--name`       | The interface, such as eth0, or a fact such as @fact.interface.primary (required)                                            |         |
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
