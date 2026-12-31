# Get

Print each part of a collector, what it does and when to use it.

Each part, by kind: how it is written, what it does, and when to use it. The
last kind is what gohai does not support yet: stop there, and tell the person.
--json has the kinds, each with its terms.

```bash
osapi agent collector spec get
```

## Examples

```bash
osapi agent collector spec get
osapi agent collector spec get --json
```

## Global flags

| Flag                      | Description                                                                                                                                                                                                                                                                                          | Default                                                                                   |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `-d, --debug`             | Enable or disable debug mode                                                                                                                                                                                                                                                                         |                                                                                           |
| `--directory-writes`      | The write allowlist of directory: the trees, as path.Match patterns that end in /\*\*, of each path that a request writes or removes. The steps of directory, the sandbox of their unit and their AppArmor profile hold the default, so a list here can only be shorter (behaviors.directory.writes) | `[/etc/**,/opt/**,/srv/**,/usr/local/etc/**,/usr/local/share/**,/var/lib/**,/var/www/**]` |
| `--file-writes`           | The write allowlist of file: the trees, as path.Match patterns that end in /\*\*, of each path that a request writes or removes. The steps of file, the sandbox of their unit and their AppArmor profile hold the default, so a list here can only be shorter (behaviors.file.writes)                | `[/etc/**,/opt/**,/srv/**,/usr/local/etc/**,/usr/local/share/**,/var/lib/**,/var/www/**]` |
| `-j, --json`              | Enable JSON output                                                                                                                                                                                                                                                                                   |                                                                                           |
| `-f, --osapi-file`        | Path to config file; without one at the default path, osapi runs on the defaults                                                                                                                                                                                                                     | `/etc/osapi/osapi.yaml`                                                                   |
| `--service-journal-lines` | How many of the newest lines of the journal of the unit the error of a service that did not stay up has (behaviors.service.journal_lines)                                                                                                                                                            | `10`                                                                                      |
| `--service-settle`        | How long a start or a restart of a service watches it after systemctl returns (Go duration). A service that fails in that time fails the action, with its state and the newest lines of its journal. 0s turns the watch off (behaviors.service.settle)                                               | `2s`                                                                                      |
| `--sysctl-dir`            | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir)                                                                                                                                                                              | `/etc/sysctl.d`                                                                           |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
