# Get

Print the SELinux module that osapi install loads, or the AppArmor profiles of
osapi.

It prints the module in CIL, as install writes it. semodule -i loads it with no
compiler. With --kind apparmor, it prints the profile of the agent and the
profile of each call and step, which apparmor_parser loads.

```bash
osapi agent policy get [flags]
```

## Examples

```bash
osapi agent policy get
osapi agent policy get --kind apparmor
```

## Result

The command prints:

```ansi
$ osapi agent policy get
;; The SELinux module of osapi, written by osapi from its behaviors.
;; Print it with: osapi agent policy get

;; systemd makes the mount point of each path that a unit of the root
;; broker binds into its empty /etc, and mounts on it.
(optional osapi_mount_net_conf_t_file (allow init_t net_conf_t (file (create getattr setattr open read mounton))))
```

With `--json`, the command prints:

```json
{
  "kind": "selinux",
  "name": "osapi",
  "policy": ";; The SELinux module of osapi, written by osapi from its behaviors.\n;; Print it with: osapi agent policy get\n\n;; systemd makes the mount point of each path that a unit of the root\n;; broker binds into its empty /etc, and mounts on it.\n(optional osapi_mount_net_conf_t_file (allow init_t net_conf_t (file (create getattr setattr open read mounton))))\n"
}
```

The command prints:

```ansi
$ osapi agent policy get --kind apparmor
# The AppArmor profile of the osapi agent, written by osapi from its
# behaviors. Print it with: osapi agent policy get --kind apparmor

abi <abi/3.0>,

include <tunables/global>

profile osapi-agent flags=(attach_disconnected) {
  include <abstractions/base>

  /etc/os-release{,/**} r,
}
```

With `--json`, the command prints:

```json
{
  "kind": "apparmor",
  "name": "osapi-agent",
  "policy": "# The AppArmor profile of the osapi agent, written by osapi from its\n# behaviors. Print it with: osapi agent policy get --kind apparmor\n\nabi \u003cabi/3.0\u003e,\n\ninclude \u003ctunables/global\u003e\n\nprofile osapi-agent flags=(attach_disconnected) {\n  include \u003cabstractions/base\u003e\n\n  /etc/os-release{,/**} r,\n}\n"
}
```

## Flags

| Flag     | Description                                                                                                                                   | Default   |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------- | --------- |
| `--kind` | The policy: selinux, the module that osapi install loads on Fedora, RHEL and SUSE, or apparmor, the profile of the agent on Debian and Ubuntu | `selinux` |

## Global flags

| Flag                        | Description                                                                                                                                                                                                                                                                                                                                                                     | Default                                                                                   |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `-d, --debug`               | Enable or disable debug mode                                                                                                                                                                                                                                                                                                                                                    |                                                                                           |
| `--directory-writes`        | The write allowlist of directory: the trees, as path.Match patterns that end in /\*\*, of each path that a request writes or removes. The steps of directory, the sandbox of their unit and their AppArmor profile hold the default, so a list here can only be shorter (behaviors.directory.writes)                                                                            | `[/etc/**,/opt/**,/srv/**,/usr/local/etc/**,/usr/local/share/**,/var/lib/**,/var/www/**]` |
| `--file-writes`             | The write allowlist of file: the trees, as path.Match patterns that end in /\*\*, of each path that a request writes or removes. The steps of file, the sandbox of their unit and their AppArmor profile hold the default, so a list here can only be shorter (behaviors.file.writes)                                                                                           | `[/etc/**,/opt/**,/srv/**,/usr/local/etc/**,/usr/local/share/**,/var/lib/**,/var/www/**]` |
| `-j, --json`                | Enable JSON output                                                                                                                                                                                                                                                                                                                                                              |                                                                                           |
| `--managedfile-free-disk`   | The free disk, in bytes, that the agent keeps when it stages a file, and that the copy step keeps when it copies one: the agent gives it to the step (behaviors.managedfile.free_disk)                                                                                                                                                                                          |                                                                                           |
| `--managedfile-max-size`    | The largest file that the agent writes, in bytes (behaviors.managedfile.max_size)                                                                                                                                                                                                                                                                                               |                                                                                           |
| `--managedfile-max-staged`  | The most staged files at one time. A write that needs one more fails (behaviors.managedfile.max_staged)                                                                                                                                                                                                                                                                         | `4`                                                                                       |
| `--managedfile-staging`     | The directory in /var/lib/osapi/agent where the agent puts a file that is larger than 48 KiB, for the copy step to copy as root. Mount a larger disk there to stage larger files. The install writes it into the unit of the root broker, which names it to the copy step, and the agent does not start when the broker names another directory (behaviors.managedfile.staging) | `/var/lib/osapi/agent/staging`                                                            |
| `--managedfile-stale-after` | The age (Go duration) after which the agent removes a staged file: when it starts, and before it stages a file (behaviors.managedfile.stale_after)                                                                                                                                                                                                                              | `1h`                                                                                      |
| `-f, --osapi-file`          | Path to config file; without one at the default path, osapi runs on the defaults                                                                                                                                                                                                                                                                                                | `/etc/osapi/osapi.yaml`                                                                   |
| `--service-journal-lines`   | How many of the newest lines of the journal of the unit the error of a service that did not stay up has (behaviors.service.journal_lines)                                                                                                                                                                                                                                       | `10`                                                                                      |
| `--service-settle`          | How long a start or a restart of a service watches it after systemctl returns (Go duration). A service that fails in that time fails the action, with its state and the newest lines of its journal. 0s turns the watch off (behaviors.service.settle)                                                                                                                          | `2s`                                                                                      |
| `--sysctl-dir`              | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir)                                                                                                                                                                                                                                                         | `/etc/sysctl.d`                                                                           |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
