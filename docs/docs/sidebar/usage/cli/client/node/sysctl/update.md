# Update

Set a kernel parameter, manage it, and apply it.

The same as create, addressed by the parameter: osapi manages the parameter from
then on whether it did before or not. Setting the value it already has reports
changed: false. A parameter that the kernel does not have, and that osapi does
not manage, is not found: create it.

```bash
osapi client node sysctl update [flags]
```

## Examples

```bash
# Lower swappiness
osapi client node sysctl update --target web-01 --key vm.swappiness --value 10

# A parameter osapi did not manage
osapi client node sysctl update --target web-01 --key vm.swappiness --value 10

# A network parameter that can cut the host off, with allow_disruptive
osapi client node sysctl update --target web-01 --key net.ipv4.conf.all.rp_filter --value 2 --allow-disruptive
```

## Result

Lower swappiness, on one host:

```ansi
$ osapi client node sysctl update --target web-01 --key vm.swappiness --value 10
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mKEY[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  vm.swappiness

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node sysctl update --target _all --key vm.swappiness --value 10
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mKEY[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  vm.swappiness
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  vm.swappiness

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
      "key": "vm.swappiness",
      "status": "ok"
    }
  ]
}
```

A parameter osapi did not manage, on one host:

```ansi
$ osapi client node sysctl update --target web-01 --key vm.swappiness --value 10
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mKEY[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  vm.swappiness

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node sysctl update --target _all --key vm.swappiness --value 10
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mKEY[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  vm.swappiness
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  vm.swappiness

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
      "key": "vm.swappiness",
      "status": "ok"
    }
  ]
}
```

A network parameter that can cut the host off, with allow_disruptive, on one
host:

```ansi
$ osapi client node sysctl update --target web-01 --key net.ipv4.conf.all.rp_filter --value 2 --allow-disruptive
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mKEY[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  net.ipv4.conf.all.rp_filter

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node sysctl update --target _all --key net.ipv4.conf.all.rp_filter --value 2 --allow-disruptive
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mKEY[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  net.ipv4.conf.all.rp_filter
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  net.ipv4.conf.all.rp_filter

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
      "key": "net.ipv4.conf.all.rp_filter",
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                                                              | On the host                                                                                                                                         |
| -------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| Lower swappiness                                                     | writes `/etc/sysctl.d/osapi-vm.swappiness.conf`: `vm.swappiness = 10`; runs `sysctl -e -w vm.swappiness=10`                                         |
| A parameter osapi did not manage                                     | writes `/etc/sysctl.d/osapi-vm.swappiness.conf`: `# Before: 60\nvm.swappiness = 10`; runs `sysctl -e -w vm.swappiness=10`                           |
| A network parameter that can cut the host off, with allow_disruptive | writes `/etc/sysctl.d/osapi-net.ipv4.conf.all.rp_filter.conf`: `net.ipv4.conf.all.rp_filter = 2`; runs `sysctl -e -w net.ipv4.conf.all.rp_filter=2` |

The command fails in these cases:

| Call                                                    | Flags                                                                                                                                               | Fails with              |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| No key                                                  | `--value 10`                                                                                                                                        | key must not be empty   |
| A key that is not a parameter name                      | `--key 'vm.swappiness;reboot' --value 1`                                                                                                            | invalid sysctl key      |
| A key holding a value                                   | `--key vm.swappiness=1 --value 1`                                                                                                                   | invalid sysctl key      |
| No value                                                | `--key vm.swappiness`                                                                                                                               | value must not be empty |
| A key over 128 characters                               | `--key aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --value 1` | max                     |
| A parameter that makes the kernel run a program as root | `--key kernel.core_pattern --value core`                                                                                                            | sysctl_settable         |
| A network parameter that can cut the host off           | `--key net.ipv4.conf.all.rp_filter --value 1`                                                                                                       | sysctl_network          |
| A value on two lines                                    | `--key vm.swappiness --value $'10\nkernel.panic = 0'`                                                                                               | sysctl_value            |

## Permission

It needs the `sysctl:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag                 | Description                                                                                                                  | Default |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--allow-disruptive` | Also set a network parameter that can cut the host off from osapi, such as net.ipv6.conf.all.forwarding                      |         |
| `--key`              | Parameter name, such as net.ipv4.ip_forward (required)                                                                       |         |
| `--no-wait`          | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `-T, --target`       | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |
| `--value`            | Value to set (required)                                                                                                      |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
