# Validate

Check every migration and retired migration against the rules.

It prints each problem with its migration, rule and message, then the fix of
each rule, and exits 1 when a rule fails.

The rules:

- `number`: The number is 1 or more, and no other migration or retired migration
  of the module has it. Fix: Give the migration the next number of its module:
  just migration-new &lt;name&gt; in osapi writes it.
- `name`: The name is lower case letters, digits and hyphens, and starts with a
  letter. A migration of osapi has a name with no dot. A migration of an
  extension is &lt;vendor&gt;.&lt;name&gt;. No other migration or retired
  migration has the name. Fix: Name the migration of an extension
  &lt;vendor&gt;.&lt;name&gt;, such as acme.move-store.
- `since`: Since is the release that adds the migration, such as v0.7.0. Fix:
  Give Define the release that adds the migration, such as "v0.7.0".
- `doc`: Define has what the migration does, in one sentence. Fix: Give Define a
  sentence, such as "Move the store of Acme to its own directory".
- `funcs`: Define has the plan, which changes nothing, and the apply. Fix: Give
  Define its plan and its apply, such as the two of migration.Move.
- `paths`: Each path given to Reads and Writes is "\*" or an absolute path.Match
  pattern. The unit of a migration of an extension can write only below them.
  Fix: Use a path such as "/var/lib/acme/old.db" or "/var/lib/acme/store/\*".
- `test`: Each migration has its own file, named by its number, such as
  0005_move_audit_log.go, and a test beside it, 0005_move_audit_log_test.go.
  migrationtest.Check checks it in the test of the package. Fix: Add the test,
  which runs migrationtest.Run on the migration.

```bash
osapi dsl migration validate
```

## Examples

```bash
osapi dsl migration validate
osapi dsl migration validate --json
```

## Result

The command prints:

```ansi
$ osapi dsl migration validate
[1;38;2;0;213;255mValidation:[0m
  [38;2;10;143;176mMigrations:[0m  2
  [38;2;10;143;176mRetired:[0m     0
  [38;2;10;143;176mValid:[0m       yes
```

With `--json`, the command prints:

```json
{
  "migrations": 2,
  "retired": 0,
  "valid": true
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
