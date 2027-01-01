# Rescue

Roll back a pending change on this host.

The rescue unit of a pending change, osapi-rescue@&lt;job&gt;, runs this as root
with --wait: it waits for the rescue time of the change, and rolls the change
back when the controller did not confirm it. The rollback puts back each file of
the snapshot in /var/lib/osapi/agent/pending and applies the restored config.
With --all it rolls back each pending change, as the boot does. The agent
reports the rollback as the failure of the change's job. An agent host keeps no
audit log, so the controller records the report as the audit entry
pending.rollback. The rescue unit is Type=notify: the command tells systemd that
it is ready after it loaded the job. With --check it runs as the check unit
instead, which validates the new config that the agent asked for, and fails when
the config is refused.

```bash
osapi agent rescue [flags]
```

## Examples

```bash
osapi agent rescue --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
osapi agent rescue --all
osapi agent rescue --wait --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
osapi agent rescue --check --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
```

## Result

The command prints:

```ansi
$ osapi agent rescue --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
[1;38;2;0;213;255mRolled back:[0m
  [38;2;10;143;176mRolled back:[0m  9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
```

With `--json`, the command prints:

```json
{
  "rolled_back": ["9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"]
}
```

The command prints:

```ansi
$ osapi agent rescue --all
[1;38;2;0;213;255mRolled back:[0m
  [38;2;10;143;176mRolled back:[0m  9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
```

With `--json`, the command prints:

```json
{
  "rolled_back": ["9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"]
}
```

The command prints:

```ansi
$ osapi agent rescue --wait --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
[1;38;2;0;213;255mRolled back:[0m
  [38;2;10;143;176mRolled back:[0m  9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
```

With `--json`, the command prints:

```json
{
  "rolled_back": ["9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"]
}
```

The command prints:

```ansi
$ osapi agent rescue --check --job 9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35
[1;38;2;0;213;255mRolled back:[0m
  [38;2;10;143;176mRolled back:[0m
```

With `--json`, the command prints:

```json
{
  "rolled_back": []
}
```

## Flags

| Flag      | Description                                                                                           | Default |
| --------- | ----------------------------------------------------------------------------------------------------- | ------- |
| `--all`   | Roll back each pending change, as the boot does                                                       |         |
| `--check` | Check the new config that the job asked for, as the check unit does, and fail when netplan refuses it |         |
| `--job`   | The job whose pending change to roll back                                                             |         |
| `--wait`  | Wait until the rescue time of the job, then roll it back, as the rescue unit does                     |         |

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

[Output](../output.md) tells how the result is printed, and what `--json` gives.
