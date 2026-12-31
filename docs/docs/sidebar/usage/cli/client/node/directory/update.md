# Update

Make a directory, or give it its mode, owner and group.

Makes the directory, with the parents that are not there, or keeps the one that
is there. Then it gives it the owner, the group and the mode of the input. The
mode can have the setgid bit, such as 2770: each new file in the directory then
gets its group. A setuid or sticky bit is refused. A directory that has the mode
and the owner already does not change and reports changed: false. A path that is
there and is not a directory, and a link, are refused. A path of osapi, such as
/etc/osapi, a directory of the system, such as /run, and a directory above a
path of osapi, such as /usr/local/bin, are refused too: a new mode or owner
there can stop osapi or the host. A directory below one, such as /etc/app, is
valid. A path outside the write allowlist, behaviors.directory.writes, is
refused: by default /etc, /opt, /srv, /usr/local/etc, /usr/local/share, /var/lib
and /var/www.

```bash
osapi client node directory update [flags]
```

## Examples

```bash
# Make a directory with the setgid bit
osapi client node directory update --target web-01 --path /var/lib/osapi-directory-example --mode 2750 --owner root --group root

# A directory that has its mode and owner
osapi client node directory update --target web-01 --path /var/lib/osapi-directory-example --mode 2750 --owner root --group root

# A new mode
osapi client node directory update --target web-01 --path /var/lib/osapi-directory-example --mode 0700
```

## Result

Make a directory with the setgid bit, on one host:

```ansi
$ osapi client node directory update --target web-01 --path /var/lib/osapi-directory-example --mode 2750 --owner root --group root
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory update --target _all --path /var/lib/osapi-directory-example --mode 2750 --owner root --group root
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

A directory that has its mode and owner, on one host:

```ansi
$ osapi client node directory update --target web-01 --path /var/lib/osapi-directory-example --mode 2750 --owner root --group root
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory update --target _all --path /var/lib/osapi-directory-example --mode 2750 --owner root --group root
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

A new mode, on one host:

```ansi
$ osapi client node directory update --target web-01 --path /var/lib/osapi-directory-example --mode 0700
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mPATH[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  /var/lib/osapi-directory-example

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory update --target _all --path /var/lib/osapi-directory-example --mode 0700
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

With the default settings, each example does this on the host:

| Example                              | On the host                                                             |
| ------------------------------------ | ----------------------------------------------------------------------- |
| Make a directory with the setgid bit | makes the directory `/var/lib/osapi-directory-example` with mode `2750` |
| A new mode                           | makes the directory `/var/lib/osapi-directory-example` with mode `0700` |

The command fails in these cases:

| Call                               | Flags                                                            | Fails with       |
| ---------------------------------- | ---------------------------------------------------------------- | ---------------- |
| A relative path                    | `--path var/lib/x --mode 0755`                                   | clean_path       |
| A path of osapi                    | `--path /var/lib/osapi --mode 0755`                              | not_osapi_path   |
| A directory of the system          | `--path /srv --mode 0700`                                        | not_system_dir   |
| A path outside the write allowlist | `--path /mnt/example --mode 0755`                                | directory_writes |
| A mode that is not octal           | `--path /var/lib/osapi-directory-example --mode rwx`             | file_mode        |
| A setuid bit                       | `--path /var/lib/osapi-directory-example --mode 4755`            | dir_mode         |
| A sticky bit                       | `--path /var/lib/osapi-directory-example --mode 1777`            | dir_mode         |
| A path that is not clean           | `--path /var/lib/../x --mode 0755`                               | clean_path       |
| An owner that is not a user name   | `--path /var/lib/osapi-directory-example --mode 0755 --owner -x` | account_name     |
| A group that is not a group name   | `--path /var/lib/osapi-directory-example --mode 0755 --group -x` | account_name     |

## Permission

It needs the `directory:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--group`      | Group that owns the directory; root for a new one, and left as it is when empty                                              |         |
| `--mode`       | Permissions in octal, such as 0755 or 2770; the setgid bit (2000) is the only special bit that a directory takes (required)  |         |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--owner`      | User that owns the directory; root for a new one, and left as it is when empty                                               |         |
| `--path`       | Absolute path of the directory; the parents that are not there are made with 0755 (required)                                 |         |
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
