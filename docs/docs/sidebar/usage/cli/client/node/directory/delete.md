# Delete

Remove a directory.

Removes the directory at the path. Without recursive, a directory that holds
something is refused. With recursive, it removes each entry first, by its own
path: a link in the directory is removed, not the file that it names. A path
with no directory reports changed: false. A path of osapi, such as /etc/osapi,
and a directory of the system, such as /etc or /var/lib, are refused. Each
directory under /bin, /boot, /dev, /lib, /lib32, /lib64, /proc, /sbin, /sys,
/usr, /etc/NetworkManager, /etc/netplan, /etc/systemd, /var/lib/apt,
/var/lib/dpkg, /var/lib/rpm, /var/lib/systemd is refused too. With recursive, a
tree that has a different mount in it, such as a bind mount, is refused before
anything is removed.

```bash
osapi client node directory delete [flags]
```

## Examples

```bash
# Remove an empty directory
osapi client node directory delete --target web-01 --path /var/lib/osapi-directory-example

# Remove a directory and what it holds
osapi client node directory delete --target web-01 --path /var/lib/osapi-directory-example --recursive

# A path with no directory
osapi client node directory delete --target web-01 --path /var/lib/osapi-directory-example
```

## Result

Remove an empty directory, on one host:

```ansi
$ osapi client node directory delete --target web-01 --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory delete --target _all --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example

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
      "path": "/var/lib/osapi-directory-example",
      "status": "ok"
    }
  ]
}
```

Remove a directory and what it holds, on one host:

```ansi
$ osapi client node directory delete --target web-01 --path /var/lib/osapi-directory-example --recursive
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory delete --target _all --path /var/lib/osapi-directory-example --recursive
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example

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
      "path": "/var/lib/osapi-directory-example",
      "status": "ok"
    }
  ]
}
```

A path with no directory, on one host:

```ansi
$ osapi client node directory delete --target web-01 --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory delete --target _all --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example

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
      "path": "/var/lib/osapi-directory-example",
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                              | On the host                                |
| ------------------------------------ | ------------------------------------------ |
| Remove an empty directory            | removes `/var/lib/osapi-directory-example` |
| Remove a directory and what it holds | removes `/var/lib/osapi-directory-example` |

The command fails in these cases:

| Call                                | Flags                 | Fails with       |
| ----------------------------------- | --------------------- | ---------------- |
| A relative path                     | `--path var/lib/x`    | clean_path       |
| A path of osapi                     | `--path /etc/osapi`   | not_osapi_path   |
| A path outside the write allowlist  | `--path /mnt/example` | directory_writes |
| A directory of the system           | `--path /etc`         | not_system_dir   |
| A directory in a tree of the system | `--path /etc/netplan` | not_system_tree  |

## Permission

It needs the `directory:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--path`       | Absolute path of the directory (required)                                                                                    |         |
| `--recursive`  | Also remove what the directory holds; without it, only an empty directory is removed                                         |         |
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
