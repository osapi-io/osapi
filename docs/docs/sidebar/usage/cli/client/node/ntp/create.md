# Create

Set the NTP servers that chrony uses.

Writes a server line for each server. On the Debian family, it writes
/etc/chrony/sources.d/osapi-ntp.sources and reloads the sources with chronyc
reload sources. On SUSE and the RHEL family, it writes
/etc/chrony.d/osapi-ntp.conf and restarts chronyd, because chrony reads that
directory only at its start. systemctl reset-failed chronyd runs before the
restart, so that a few changes in a row do not reach the start limit of chronyd.
The stock config of openSUSE reads /etc/chrony.d. The stock config of the RHEL
family does not, so the write adds the line confdir /etc/chrony.d to
/etc/chrony.conf one time. The config keeps its mode, its owner and its SELinux
label, and the line stays after a delete. A file that has the same servers does
not change, and reports changed: false.

```bash
osapi client node ntp create [flags]
```

## Examples

```bash
# Set two servers
osapi client node ntp create --target web-01 --servers 0.pool.ntp.org --servers 1.pool.ntp.org

# Set a server on SUSE
osapi client node ntp create --target web-01 --servers 0.pool.ntp.org

# Set a server on the RHEL family, whose stock config gets the confdir line
osapi client node ntp create --target web-01 --servers 0.pool.ntp.org

# Set a server on the RHEL family, whose config reads /etc/chrony.d already
osapi client node ntp create --target web-01 --servers 0.pool.ntp.org

# The servers that the host has
osapi client node ntp create --target web-01 --servers 0.pool.ntp.org
```

## Result

Set two servers, on one host:

```ansi
$ osapi client node ntp create --target web-01 --servers 0.pool.ntp.org --servers 1.pool.ntp.org
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp create --target _all --servers 0.pool.ntp.org --servers 1.pool.ntp.org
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

Set a server on SUSE, on one host:

```ansi
$ osapi client node ntp create --target web-01 --servers 0.pool.ntp.org
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp create --target _all --servers 0.pool.ntp.org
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

Set a server on the RHEL family, whose stock config gets the confdir line, on
one host:

```ansi
$ osapi client node ntp create --target web-01 --servers 0.pool.ntp.org
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp create --target _all --servers 0.pool.ntp.org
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

Set a server on the RHEL family, whose config reads /etc/chrony.d already, on
one host:

```ansi
$ osapi client node ntp create --target web-01 --servers 0.pool.ntp.org
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp create --target _all --servers 0.pool.ntp.org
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

The servers that the host has, on one host:

```ansi
$ osapi client node ntp create --target web-01 --servers 0.pool.ntp.org
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node ntp create --target _all --servers 0.pool.ntp.org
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

| Example                                                                   | On the host                                                                                                                                                                                                                                                                                                             |
| ------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Set two servers                                                           | writes `/etc/chrony/sources.d/osapi-ntp.sources`: `server 0.pool.ntp.org iburst\nserver 1.pool.ntp.org iburst`; runs `chronyc reload sources`                                                                                                                                                                           |
| Set a server on SUSE                                                      | writes `/etc/chrony.d/osapi-ntp.conf`: `server 0.pool.ntp.org iburst`; runs `systemctl reset-failed chronyd`; runs `systemctl restart chronyd`                                                                                                                                                                          |
| Set a server on the RHEL family, whose stock config gets the confdir line | writes `/etc/chrony.d/osapi-ntp.conf`: `server 0.pool.ntp.org iburst`; writes `/etc/chrony.conf`: `pool 2.fedora.pool.ntp.org iburst\nsourcedir /run/chrony-dhcp\n# osapi: read the servers of osapi in /etc/chrony.d.\nconfdir /etc/chrony.d`; runs `systemctl reset-failed chronyd`; runs `systemctl restart chronyd` |
| Set a server on the RHEL family, whose config reads /etc/chrony.d already | writes `/etc/chrony.d/osapi-ntp.conf`: `server 0.pool.ntp.org iburst`; writes `/etc/chrony.conf`: `pool 2.fedora.pool.ntp.org iburst\nsourcedir /run/chrony-dhcp\nconfdir /etc/chrony.d /usr/etc/chrony.d`; runs `systemctl reset-failed chronyd`; runs `systemctl restart chronyd`                                     |

The command fails in these cases:

| Call                                             | Flags                                                                                                                                                                                                                                                                                                                                                                                                                                      | Fails with                                                                                      |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------- |
| A config of SUSE in /usr that reads no directory | `--servers 0.pool.ntp.org`                                                                                                                                                                                                                                                                                                                                                                                                                 | /usr/etc/chrony.conf does not read /etc/chrony.d, and osapi does not change a config under /usr |
| A host with no chrony config                     | `--servers 0.pool.ntp.org`                                                                                                                                                                                                                                                                                                                                                                                                                 | the host has no chrony config                                                                   |
| A chrony config that the agent cannot read       | `--servers 0.pool.ntp.org`                                                                                                                                                                                                                                                                                                                                                                                                                 | read /etc/chrony.conf                                                                           |
| No servers                                       |                                                                                                                                                                                                                                                                                                                                                                                                                                            | required                                                                                        |
| An empty list of servers                         |                                                                                                                                                                                                                                                                                                                                                                                                                                            | min                                                                                             |
| A server with a directive after it               | `--servers $'"0.pool.ntp.org iburst\nallow all"'`                                                                                                                                                                                                                                                                                                                                                                                          | is not a hostname or an IP address                                                              |
| More than 16 servers                             | `--servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org --servers 0.pool.ntp.org` | max                                                                                             |

## Permission

It needs the `ntp:write` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--servers`    | The NTP servers, hostnames or IP addresses (required)                                                                        |         |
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
