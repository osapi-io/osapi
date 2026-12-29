# Delete

Remove a package.

Removes the package: with apt-get remove on the Debian family, zypper remove on
SUSE, and dnf remove on Fedora and the RHEL family. A package that is not
installed does not change and reports changed: false. A package that the host
needs for its services or its network is refused: NetworkManager, netplan.io,
network-manager, systemd. packages is each package that the removal changed, its
dependencies too, as for an install.

```bash
osapi client node package delete [flags]
```

## Examples

```bash
# Remove a package
osapi client node package delete --target web-01 --name tree

# Remove a package on SUSE
osapi client node package delete --target web-01 --name tree

# Remove a package on the RHEL family
osapi client node package delete --target web-01 --name tree

# A package that is not installed
osapi client node package delete --target web-01 --name tree
```

## Result

Remove a package, on one host:

```ansi
$ osapi client node package delete --target web-01 --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package delete --target _all --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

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
      "name": "tree",
      "packages": [
        {
          "architecture": "amd64",
          "name": "tree",
          "old_version": "2.1.1-2"
        }
      ],
      "status": "ok"
    }
  ]
}
```

Remove a package on SUSE, on one host:

```ansi
$ osapi client node package delete --target web-01 --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package delete --target _all --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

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
      "name": "tree",
      "packages": [
        {
          "architecture": "aarch64",
          "name": "tree",
          "old_version": "2.2.1-1.fc42"
        }
      ],
      "status": "ok"
    }
  ]
}
```

Remove a package on the RHEL family, on one host:

```ansi
$ osapi client node package delete --target web-01 --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package delete --target _all --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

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
      "name": "tree",
      "packages": [
        {
          "architecture": "aarch64",
          "name": "tree",
          "old_version": "2.2.1-1.fc42"
        }
      ],
      "status": "ok"
    }
  ]
}
```

A package that is not installed, on one host:

```ansi
$ osapi client node package delete --target web-01 --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mtree[0m

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package delete --target _all --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mtree[0m
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mtree[0m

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
      "name": "tree",
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                             | On the host                                                 |
| ----------------------------------- | ----------------------------------------------------------- |
| Remove a package                    | runs `apt-get remove -y -o DPkg::Lock::Timeout=300 -- tree` |
| Remove a package on SUSE            | runs `zypper --non-interactive remove -- tree`              |
| Remove a package on the RHEL family | runs `dnf -y remove tree`                                   |

The command fails in these cases:

| Call                                                       | Flags                                                                                                                                                                                                                                                                     | Fails with               |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| The network config of Ubuntu                               | `--name netplan.io`                                                                                                                                                                                                                                                       | (rule removable_package) |
| NetworkManager on Fedora and SUSE, with its architecture   | `--name NetworkManager.x86_64`                                                                                                                                                                                                                                            | (rule removable_package) |
| NetworkManager on the Debian family, with its architecture | `--name network-manager:arm64`                                                                                                                                                                                                                                            | (rule removable_package) |
| The service manager                                        | `--name systemd`                                                                                                                                                                                                                                                          | (rule removable_package) |
| A name that is an option                                   | `--name -oAPT::Get=x`                                                                                                                                                                                                                                                     | not a valid package name |
| A name longer than 255 characters                          | `--name aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa` | not a valid package name |

## Permission

It needs the `package:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--name`       | The package to remove, such as curl (required)                                                                               |         |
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
