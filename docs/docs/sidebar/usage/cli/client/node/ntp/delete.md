# Delete

Remove the NTP servers that osapi set.

Removes the file of the servers, and reloads the sources on the Debian family or
restarts chronyd on SUSE and the RHEL family, so chrony uses its other sources.
When osapi set no servers, it reports changed: false.

```bash
osapi client node ntp delete [flags]
```

## Examples

```bash
# Remove the servers
osapi client node ntp delete --target web-01

# Remove the servers on SUSE
osapi client node ntp delete --target web-01

# Remove the servers on the RHEL family, and keep the confdir line
osapi client node ntp delete --target web-01

# When osapi set no servers
osapi client node ntp delete --target web-01
```

## Result

Remove the servers, on one host:

```ansi
$ osapi client node ntp delete --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp delete --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m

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
      "status": "ok"
    }
  ]
}
```

Remove the servers on SUSE, on one host:

```ansi
$ osapi client node ntp delete --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp delete --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m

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
      "status": "ok"
    }
  ]
}
```

Remove the servers on the RHEL family, and keep the confdir line, on one host:

```ansi
$ osapi client node ntp delete --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp delete --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m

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
      "status": "ok"
    }
  ]
}
```

When osapi set no servers, on one host:

```ansi
$ osapi client node ntp delete --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp delete --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m
  [1mweb-02[0m    [38;2;103;234;147mok[0m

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
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                                                          | On the host                                                                                                                                                                                                                                                                              |
| ---------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Remove the servers                                               | removes `/etc/chrony/sources.d/osapi-ntp.sources`; runs `chronyc reload sources`                                                                                                                                                                                                         |
| Remove the servers on SUSE                                       | removes `/etc/chrony.d/osapi-ntp.conf`; runs `systemctl reset-failed chronyd`; runs `systemctl restart chronyd`                                                                                                                                                                          |
| Remove the servers on the RHEL family, and keep the confdir line | removes `/etc/chrony.d/osapi-ntp.conf`; writes `/etc/chrony.conf`: `pool 2.fedora.pool.ntp.org iburst\nsourcedir /run/chrony-dhcp\n# osapi: read the servers of osapi in /etc/chrony.d.\nconfdir /etc/chrony.d`; runs `systemctl reset-failed chronyd`; runs `systemctl restart chronyd` |

## Permission

It needs the `ntp:write` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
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
