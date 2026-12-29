# Create

Install a package.

Installs the package, at the version when one is given: with apt-get install on
the Debian family, zypper install on SUSE, and dnf install on Fedora and the
RHEL family. The version is the one that list gives, such as 2.2.1-1.fc42, and a
version below the installed one installs too. A package that is installed, at
that version when one is given, does not change and reports changed: false. The
package that installs has the name that the call gives: zypper takes it as a
name with --name, and an install that leaves no package of that name, such as an
install of a name that a package of another name provides, fails and names both.
zypper and dnf do not wait for a lock that another process holds: the install
then fails at once, and says that the package manager is busy. packages is each
package that the install changed, its dependencies too: its name, its
architecture, and its version before and after, from a read of the package
database before and after the install.

```bash
osapi client node package create [flags]
```

## Examples

```bash
# Install a package
osapi client node package create --target web-01 --name tree

# Install a package on SUSE
osapi client node package create --target web-01 --name tree

# Install a package on the RHEL family
osapi client node package create --target web-01 --name tree
```

## Result

Install a package, on one host:

```ansi
$ osapi client node package create --target web-01 --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package create --target _all --name tree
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
          "new_version": "2.1.1-2"
        }
      ],
      "status": "ok"
    }
  ]
}
```

Install a package on SUSE, on one host:

```ansi
$ osapi client node package create --target web-01 --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package create --target _all --name tree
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
          "new_version": "2.2.1-1.fc42"
        }
      ],
      "status": "ok"
    }
  ]
}
```

Install a package on the RHEL family, on one host:

```ansi
$ osapi client node package create --target web-01 --name tree
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME  [0m[38;2;10;143;176mPACKAGES[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mtree[0m  tree

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node package create --target _all --name tree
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
          "new_version": "2.2.1-1.fc42"
        }
      ],
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                              | On the host                                                                     |
| ------------------------------------ | ------------------------------------------------------------------------------- |
| Install a package                    | runs `apt-get install -y -o DPkg::Lock::Timeout=300 --allow-downgrades -- tree` |
| Install a package on SUSE            | runs `zypper --non-interactive install --oldpackage --name -- tree`             |
| Install a package on the RHEL family | runs `dnf -y install tree`                                                      |

The command fails in these cases:

| Call                                                | Flags                                                                                                                                                                                                                                                                                    | Fails with                                    | Not live                                      |
| --------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------- | --------------------------------------------- |
| A name that is an option                            | `--name -oAPT::Get=x`                                                                                                                                                                                                                                                                    | not a valid package name                      |                                               |
| A name longer than 255 characters                   | `--name aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`                | not a valid package name                      |                                               |
| A name that only a package of another name provides | `--name awk`                                                                                                                                                                                                                                                                             | apt-get installed mawk, not the package "awk" | it installs a package on the runner           |
| Another process holds the lock of zypper            | `--name tree`                                                                                                                                                                                                                                                                            | zypper is busy                                | no other process holds the lock on the runner |
| A version that is an option                         | `--name tree --version -x`                                                                                                                                                                                                                                                               | not a valid package version                   |                                               |
| A version longer than 255 characters                | `--name tree --version 1111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111` | not a valid package version                   |                                               |

## Permission

It needs the `package:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--name`       | The package to install, such as curl (required)                                                                              |         |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `-T, --target` | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |
| `--version`    | The version to install, such as 8.5.0-2ubuntu10; the newest when empty                                                       |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
