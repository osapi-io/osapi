# List

List the packages installed on the host.

Lists each installed package with its version: dpkg on the Debian family, and
rpm on the other Linux families. A read in part keeps each package that it read
and gives each the parts that failed as warnings; a read with no package fails.

```bash
osapi client node package list [flags]
```

## Examples

```bash
# A Debian host
osapi client node package list --target web-01

# A Fedora host
osapi client node package list --target web-01

# A SUSE host
osapi client node package list --target web-01
```

## Result

A Debian host, on one host:

```ansi
$ osapi client node package list --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mVERSION          [0m[38;2;10;143;176mARCHITECTURE  [0m[38;2;10;143;176mMANAGER  [0m[38;2;10;143;176mDESCRIPTION                                              [0m[38;2;10;143;176mSIZE      [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.5.0-2ubuntu10  amd64         dpkg     command line tool for transferring data with URL syntax  500.0 KB  -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package list --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mVERSION          [0m[38;2;10;143;176mARCHITECTURE  [0m[38;2;10;143;176mMANAGER  [0m[38;2;10;143;176mDESCRIPTION                                              [0m[38;2;10;143;176mSIZE      [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.5.0-2ubuntu10  amd64         dpkg     command line tool for transferring data with URL syntax  500.0 KB  -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.5.0-2ubuntu10  amd64         dpkg     command line tool for transferring data with URL syntax  500.0 KB  -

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
      "architecture": "amd64",
      "description": "command line tool for transferring data with URL syntax",
      "hostname": "web-01",
      "manager": "dpkg",
      "name": "curl",
      "size": 512000,
      "status": "ok",
      "version": "8.5.0-2ubuntu10"
    }
  ]
}
```

A Fedora host, on one host:

```ansi
$ osapi client node package list --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mVERSION       [0m[38;2;10;143;176mARCHITECTURE  [0m[38;2;10;143;176mMANAGER  [0m[38;2;10;143;176mDESCRIPTION                                      [0m[38;2;10;143;176mSIZE      [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.6.0-7.fc40  x86_64        rpm      A utility for getting files from remote servers  771.5 KB  -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package list --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mVERSION       [0m[38;2;10;143;176mARCHITECTURE  [0m[38;2;10;143;176mMANAGER  [0m[38;2;10;143;176mDESCRIPTION                                      [0m[38;2;10;143;176mSIZE      [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.6.0-7.fc40  x86_64        rpm      A utility for getting files from remote servers  771.5 KB  -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.6.0-7.fc40  x86_64        rpm      A utility for getting files from remote servers  771.5 KB  -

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
      "architecture": "x86_64",
      "description": "A utility for getting files from remote servers",
      "hostname": "web-01",
      "manager": "rpm",
      "name": "curl",
      "size": 790000,
      "status": "ok",
      "version": "8.6.0-7.fc40"
    }
  ]
}
```

A SUSE host, on one host:

```ansi
$ osapi client node package list --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mVERSION            [0m[38;2;10;143;176mARCHITECTURE  [0m[38;2;10;143;176mMANAGER  [0m[38;2;10;143;176mDESCRIPTION                             [0m[38;2;10;143;176mSIZE      [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.14.1-160000.9.1  aarch64       rpm      A Tool for Transferring Data from URLs  439.5 KB  -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package list --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mVERSION            [0m[38;2;10;143;176mARCHITECTURE  [0m[38;2;10;143;176mMANAGER  [0m[38;2;10;143;176mDESCRIPTION                             [0m[38;2;10;143;176mSIZE      [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.14.1-160000.9.1  aarch64       rpm      A Tool for Transferring Data from URLs  439.5 KB  -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mcurl[0m  8.14.1-160000.9.1  aarch64       rpm      A Tool for Transferring Data from URLs  439.5 KB  -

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
      "architecture": "aarch64",
      "description": "A Tool for Transferring Data from URLs",
      "hostname": "web-01",
      "manager": "rpm",
      "name": "curl",
      "size": 450000,
      "status": "ok",
      "version": "8.14.1-160000.9.1"
    }
  ]
}
```

## Permission

It needs the `package:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--limit`      | The most items for each host; 100 when it is not set                                                                         |         |
| `--match`      | Only the items whose name matches this pattern, such as nginx\*                                                              |         |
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
