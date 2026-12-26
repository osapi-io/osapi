# Validate

Check every collector against the rules, and print the fix of each problem.

It exits 1 when a collector breaks a rule.

The rules:

- `name`: Each collector has a name of lowercase letters, digits and
  underscores, and no two collectors have one name. Fix: Name the collector for
  the facts it returns, such as kernel_modules, in its Name method.
- `category`: Each collector's category is one of the categories of
  pkg/gohai/collector. Fix: Return one of the collector.Category constants from
  Category, or add the category there and to docs/collectors/README.md.
- `facts`: Each collector has a field of gohai.Facts whose JSON name is its
  name, so the schema and the docs have its facts. Fix: Add the field to Facts
  in pkg/gohai/facts.go, then run just generate, which writes the collector
  list, Facts.set and the schema.
- `dependency`: Each dependency of a collector is another registered collector.
  Fix: Name a collector that gohai collector list shows, or remove the
  dependency.
- `privilege`: Each collector says what it reads that only root can read, and
  what a run that is not root gives, or that it reads nothing that only root can
  read. Fix: Return collector.NoPrivilege() or collector.NeedsPrivilege(needs,
  without, status) from Privilege. Run the collector as a user that is not root
  to find what it lacks.

```bash
osapi agent collector validate
```

## Examples

```bash
osapi agent collector validate
osapi agent collector validate --json
```

## Global flags

| Flag               | Description                                                                                                             | Default                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                                                            |                         |
| `-j, --json`       | Enable JSON output                                                                                                      |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults                                        | `/etc/osapi/osapi.yaml` |
| `--sysctl-dir`     | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir) | `/etc/sysctl.d`         |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
