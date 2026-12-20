# Get

Show a directory, with its mode, owner and group.

Reads the directory at the path as root: whether it is there, its mode in octal
with the setgid bit, and its owner and group by name. A path that is there and
is not a directory is refused.

```bash
osapi client node directory get [flags]
```

## Examples

```bash
# A directory
osapi client node directory get --target web-01 --path /var/lib/osapi-directory-example

# A path with no directory
osapi client node directory get --target web-01 --path /var/lib/osapi-directory-example
```

## Result

A directory, on one host:

```ansi
$ osapi client node directory get --target web-01 --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                              [0m[38;2;10;143;176mEXISTS  [0m[38;2;10;143;176mMODE  [0m[38;2;10;143;176mOWNER  [0m[38;2;10;143;176mGROUP[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example  yes     2750  root   root

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory get --target _all --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                              [0m[38;2;10;143;176mEXISTS  [0m[38;2;10;143;176mMODE  [0m[38;2;10;143;176mOWNER  [0m[38;2;10;143;176mGROUP[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example  yes     2750  root   root
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example  yes     2750  root   root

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
      "exists": true,
      "group": "root",
      "hostname": "web-01",
      "mode": "2750",
      "owner": "root",
      "path": "/var/lib/osapi-directory-example",
      "status": "ok"
    }
  ]
}
```

A path with no directory, on one host:

```ansi
$ osapi client node directory get --target web-01 --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                              [0m[38;2;10;143;176mEXISTS  [0m[38;2;10;143;176mMODE  [0m[38;2;10;143;176mOWNER  [0m[38;2;10;143;176mGROUP[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example  no

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node directory get --target _all --path /var/lib/osapi-directory-example
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                              [0m[38;2;10;143;176mEXISTS  [0m[38;2;10;143;176mMODE  [0m[38;2;10;143;176mOWNER  [0m[38;2;10;143;176mGROUP[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example  no
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /var/lib/osapi-directory-example  no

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
      "exists": false,
      "group": "",
      "hostname": "web-01",
      "mode": "",
      "owner": "",
      "path": "/var/lib/osapi-directory-example",
      "status": "ok"
    }
  ]
}
```

The command fails in these cases:

| Call            | Flags              | Fails with |
| --------------- | ------------------ | ---------- |
| A relative path | `--path var/lib/x` | clean_path |

## Permission

It needs the `directory:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--path`       | Absolute path of the directory (required)                                                                                    |         |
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
