# Package management

osapi reads, installs and removes the packages of each Linux host. It is two
behaviors:

- [package](../../reference/behaviors/software/package/package.md): the
  installed packages.
- [package updates](../../reference/behaviors/software/package/updates/updates.md):
  the updates that the package index has, and the refresh of the index.

## How it works

### List and get

gohai reads the installed packages on every platform: `dpkg-query` on the Debian
family, and `rpm` on the other Linux families. Each package has its name,
version, architecture, package database, summary and installed size. Get reads
one package from the same list. A package that is not installed is not found.

### Install and remove

The package manager of the family installs and removes a package as root:

| Family          | Install                                      | Remove                               |
| --------------- | -------------------------------------------- | ------------------------------------ |
| Debian          | `apt-get install -y -- <name>`               | `apt-get remove -y -- <name>`        |
| SUSE            | `zypper --non-interactive install --name --` | `zypper --non-interactive remove --` |
| Fedora and RHEL | `dnf -y install <name>`                      | `dnf -y remove <name>`               |

Install takes an optional `version`, in the form that list gives, such as
`--version 2.2.1-1.fc42`. With no version, it installs the newest that the index
has. apt-get and zypper take `name=version`, and dnf takes `name-version`. A
package that is installed does not install again, and a package that is not
installed does not remove: each reports `changed: false`. A package that is
installed at a different version than the requested version installs that
version, also when that version is lower. Thus apt-get gets `--allow-downgrades`
and zypper gets `--oldpackage` on each install. dnf installs a lower version
with no option. Install does not refresh the index first. Run the index refresh
for the newest version. When apt-get cannot find or download the package, the
error says to refresh the index with `osapi client node package updates update`,
then to try again.

The package that install installs has the name that the call gives. zypper
installs by capability, so it gets `--name`, and takes the argument as the name
of a package. apt-get and dnf can install a package of another name that
provides the name. Thus install reads the packages again after the package
manager runs. When no package has the name, install fails with an error that
names the package that the package manager installed and the requested name.

Remove refuses a package that the host needs for its services or its network,
with or without an architecture: `systemd`, `netplan.io`, `network-manager` and
`NetworkManager`. A host without one of them is out of reach of osapi.

dnf takes no `--` after its command. The name and the version cannot start with
`-`, so dnf cannot read either as an option.

### The lock of the package manager

One package manager runs at a time on a host. apt-get waits up to 300 seconds
for the lock of dpkg (`-o DPkg::Lock::Timeout=300`). zypper and dnf have no
option that waits, so a write on SUSE, Fedora or RHEL fails at once when another
process holds the lock, such as a timer that refreshes the index. The error
names the package manager and says that it is busy: zypper exits 7, and dnf
prints `Failed to obtain rpm transaction lock`. osapi does not retry, because
the call of the API is synchronous: a wait longer than
`controller.api.job_timeout` gives the caller a `timeout` row and the ID of the
job while the install continues. `osapi client job get --id` follows it. Run the
call again when the other process is done. This applies to install, remove and
the refresh of the index.

### The package index

The index is not a fact about the host. It is what the repositories have, so the
package manager of the host reads it, not gohai. The updates behavior runs on
each Linux family that osapi supports:

| Family          | List                       | Update                    |
| --------------- | -------------------------- | ------------------------- |
| Debian          | `apt list --upgradable`    | `apt-get update`          |
| SUSE            | `zypper list-updates`      | `zypper refresh`          |
| Fedora and RHEL | `dnf repoquery --upgrades` | `dnf makecache --refresh` |

Its commands are under the packages, `osapi client node package updates`, at
`/api/node/{hostname}/package/updates`, and they need `package:read` and
`package:write`. The route of the updates comes before the route of one package.
Thus `get` cannot read a package with the name `updates`.

- The list gives each package with its installed version and the version that
  the index has. It reads the index that the host has, and does not refresh it:
  the agent is not root. zypper runs with `--no-refresh`, and dnf with `-C`, the
  cache of the system. dnf has no installed version in its list of upgrades, so
  the list reads the installed packages too and joins them by name and
  architecture.
- The update gets the index again, as root. It reports `changed: true` when the
  metadata of a repository changed: a Release file under `/var/lib/apt/lists`,
  or a `repomd.xml` under `/var/cache/zypp/raw` or `/var/cache/libdnf5`. It
  reports `changed: false` when each repository was unchanged. Each package
  manager prints the same lines when nothing changed, so its output does not
  tell.

## Permissions and platforms

The generated page of each behavior gives the permission, the platforms and the
route of each method:
[package](../../reference/behaviors/software/package/package.md),
[package updates](../../reference/behaviors/software/package/updates/updates.md).
The pages come from the definitions, so they stay true when a method changes,
and this page does not copy them.
[Authentication](../../operate/secure/authentication.md) tells which permissions
each role has.

## CLI usage

```bash
# List all installed packages on a host
osapi client node package list --target web-01

# Get one package
osapi client node package get --target web-01 --name nginx

# Install a package
osapi client node package create --target web-01 --name nginx

# Remove a package
osapi client node package delete --target web-01 --name nginx

# Refresh the package index
osapi client node package updates update --target web-01

# List available updates
osapi client node package updates list --target web-01

# Broadcast install to all hosts
osapi client node package create --target _all --name htop
```

All commands accept `--json` to give the raw JSON output.

## Broadcast support

All package operations accept broadcast targets. Use `--target _all` to run on
all registered agents. Use a label selector, for example `--target group:web`,
to target a part of the fleet.

Responses always include per-host results:

```
  Job ID: 550e8400-e29b-41d4-a716-446655440000

  HOSTNAME  NAME    VERSION      STATUS      SIZE
  web-01    nginx   1.24.0-2     installed   1.2 MB
  web-02    nginx   1.24.0-2     installed   1.2 MB
```

Skipped and failed hosts appear with their error in the output.

## Related

- [CLI Reference](../../usage/cli/client/node/package/package.mdx): package
  commands
- [Platform Detection](../../sdk/library/platform-detection.md): OS family
  detection
- [Configuration](../../operate/plan.md#the-config-file): full configuration
  reference
