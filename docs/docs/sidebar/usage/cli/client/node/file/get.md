# Get

Show whether a deployed file holds what osapi wrote.

Compares the file on the host with the record that osapi keeps of what it
deployed: in-sync when they agree, drifted when something changed the file,
missing when no file is at the path, and unmanaged when a file is there that
osapi did not deploy or undeployed. A deployed path that is a directory is
refused.

```bash
osapi client node file get [flags]
```

## Examples

```bash
# A deployed file
osapi client node file get --target web-01 --path /etc/osapi-file-example.conf

# A file that osapi did not deploy
osapi client node file get --target web-01 --path /etc/osapi-file-example.conf

# A path with no file
osapi client node file get --target web-01 --path /etc/osapi-file-example.conf

# A file that osapi undeployed
osapi client node file get --target web-01 --path /etc/osapi-file-example.conf
```

## Result

A deployed file, on one host:

```ansi
$ osapi client node file get --target web-01 --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  in-sync  0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node file get --target _all --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  in-sync  0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  in-sync  0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60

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
      "hostname": "web-01",
      "path": "/etc/osapi-file-example.conf",
      "sha256": "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60",
      "state": "in-sync",
      "status": "ok"
    }
  ]
}
```

A file that osapi did not deploy, on one host:

```ansi
$ osapi client node file get --target web-01 --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE      [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  unmanaged

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node file get --target _all --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE      [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  unmanaged
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  unmanaged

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
      "hostname": "web-01",
      "path": "/etc/osapi-file-example.conf",
      "state": "unmanaged",
      "status": "ok"
    }
  ]
}
```

A path with no file, on one host:

```ansi
$ osapi client node file get --target web-01 --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  missing

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node file get --target _all --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  missing
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  missing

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
      "hostname": "web-01",
      "path": "/etc/osapi-file-example.conf",
      "state": "missing",
      "status": "ok"
    }
  ]
}
```

A file that osapi undeployed, on one host:

```ansi
$ osapi client node file get --target web-01 --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  missing

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node file get --target _all --path /etc/osapi-file-example.conf
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mPATH                          [0m[38;2;10;143;176mSTATE    [0m[38;2;10;143;176mSHA256[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  missing
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /etc/osapi-file-example.conf  missing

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
      "hostname": "web-01",
      "path": "/etc/osapi-file-example.conf",
      "state": "missing",
      "status": "ok"
    }
  ]
}
```

The command fails in these cases:

| Call            | Flags                     | Fails with |
| --------------- | ------------------------- | ---------- |
| A relative path | `--path etc/example.conf` | clean_path |

## Permission

It needs the `file:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--path`       | Absolute path of the file on the host (required)                                                                             |         |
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
