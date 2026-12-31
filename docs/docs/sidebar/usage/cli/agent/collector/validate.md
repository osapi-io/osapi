# Validate

Check every collector against the rules, and print the fix of each problem.

It exits 1 when a collector breaks a rule.

The rules:

- `name`: Each collector has a name of lowercase letters, digits and
  underscores, and no two collectors have one name. Fix: Name the collector for
  the facts it returns, such as kernel_modules, in the name of its
  collector.New.
- `category`: Each collector's category is one of the categories of
  pkg/gohai/collector. Fix: Give one of the collector.Category constants to its
  collector.New, or add the category there and to docs/collectors/README.md.
- `facts`: Each collector has a field of gohai.Facts whose JSON name is its
  name, so the schema and the docs have its facts. Fix: Add the field to Facts
  in pkg/gohai/facts.go, then run just generate, which writes the collector
  list, Facts.set, Facts.Fact and the schema.
- `dependency`: Each dependency of a collector is another registered collector.
  Fix: Name a collector that gohai collector list shows, or remove the
  dependency.
- `privilege`: Each collector says what it reads that only root can read, and
  what a run that is not root gives, or that it reads nothing that only root can
  read. Fix: Give collector.Unprivileged() or collector.Privileged(needs,
  without, status) to its collector.New. Run the collector as a user that is not
  root to find what it lacks.
- `doc`: Each field that gohai collector get lists has a doc tag that says what
  it holds, as the field of an extension has. Fix: Give the field a doc tag,
  such as doc:"The short hostname.", then run just docs-generate, which writes
  the table of fields of its page in docs/collectors from the tags.

```bash
osapi agent collector validate
```

## Examples

```bash
osapi agent collector validate
osapi agent collector validate --json
```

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
