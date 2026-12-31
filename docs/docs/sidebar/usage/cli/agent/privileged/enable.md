# Enable

Enable behaviors, so that the root broker runs their work.

Run this as root on the host. It adds each behavior to the enabled list. The
broker reads the list at each request, so the change has an effect at once. When
the behaviors that are enabled now read through a group, it adds the group to
the agent's unit and restarts the agent. osapi dsl behavior privileges get tells
what a behavior gets.

```bash
osapi agent privileged enable [flags]
```

## Examples

```bash
osapi agent privileged enable --name sysctl,hostname
```

## Result

The command prints:

```ansi
$ osapi agent privileged enable --name sysctl,hostname
[1;38;2;0;213;255mPrivileged (3):[0m
  [38;2;10;143;176mNAME         [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mGRANTED[0m
  [1mhostname[0m     yes      yes
  [1mmanagedfile[0m  no       yes
  [1msysctl[0m       yes      yes
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "name": "hostname",
      "enabled": true,
      "granted": true
    },
    {
      "name": "managedfile",
      "enabled": false,
      "granted": true
    },
    {
      "name": "sysctl",
      "enabled": true,
      "granted": true
    }
  ]
}
```

## Flags

| Flag     | Description                                            | Default |
| -------- | ------------------------------------------------------ | ------- |
| `--name` | The behaviors, from osapi dsl behavior list (required) |         |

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
