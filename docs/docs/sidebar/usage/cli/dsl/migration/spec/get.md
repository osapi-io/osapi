# Get

Print the migration DSL: Define, Move, Stops, the ledger and the checks.

Print each part of the migration DSL, what it makes osapi do and when to use it.
The list comes from this binary. Thus it agrees with the build that you run.
Read it before you write a migration, then check the result with
`osapi dsl migration validate`.

```bash
osapi dsl migration spec get
```

## Examples

```bash
osapi dsl migration spec get
osapi dsl migration spec get --json
```

## Result

The command prints:

```ansi
$ osapi dsl migration spec get
[1;38;2;0;213;255mDefinition:[0m
  [1mRegister(Define(number, name, since, doc, plan, apply, options...))[0m
    Declares a migration of a release: a numbered step that moves a state of
    a host from where one build keeps it to where the next build keeps it.
    [38;2;138;138;138mUse: One time, in the file of the migration, named by its number, such[0m
    [38;2;138;138;138mas 0005_move_audit_log.go: var Migration =[0m
    [38;2;138;138;138mmigration.Register(migration.Define(...)) of[0m
    [38;2;138;138;138mpkg/sdk/extension/migration.[0m

  [1mplan, apply func(ctx, migration.Host) ([]migration.Change, error)[0m
    plan tells each change that the migration would make on the host, and
    changes nothing. apply makes the change, and gives each change that it
    made. A second apply changes nothing.
    [38;2;138;138;138mUse: For each migration. osapi install --dry-run shows the plan of each[0m
    [38;2;138;138;138mpending migration.[0m

  [1mMove(migration.File{From, To, Owner, Group, Mode})[0m
    Is the plan and the apply of a move of a file: a copy to a temporary
    file in the new directory, a sync, a rename into place, the owner and
    the group, then the removal of the old file. Two files with a different
    content stop it, and it changes neither.
    [38;2;138;138;138mUse: To move a file of a state to a new place. A rename across[0m
    [38;2;138;138;138mdirectories can fail across a mount, so the move copies.[0m

  [1mRetire(number, name)[0m
    Keeps the number and the name of a migration that a change deleted, so
    no new migration of the module uses them again.
    [38;2;138;138;138mUse: In the change that deletes a migration, two minor releases after[0m
    [38;2;138;138;138mthe one that added it.[0m
```

With `--json`, the command prints:

```json
{
  "kinds": [
    {
      "kind": "definition",
      "title": "Definition",
      "terms": [
        {
          "kind": "definition",
          "name": "Register(Define(number, name, since, doc, plan, apply, options...))",
          "does": "Declares a migration of a release: a numbered step that moves a state of a host from where one build keeps it to where the next build keeps it.",
          "when": "One time, in the file of the migration, named by its number, such as 0005_move_audit_log.go: var Migration = migration.Register(migration.Define(...)) of pkg/sdk/extension/migration."
        },
        {
          "kind": "definition",
          "name": "plan, apply func(ctx, migration.Host) ([]migration.Change, error)",
          "does": "plan tells each change that the migration would make on the host, and changes nothing. apply makes the change, and gives each change that it made. A second apply changes nothing.",
          "when": "For each migration. osapi install --dry-run shows the plan of each pending migration."
        },
        {
          "kind": "definition",
          "name": "Move(migration.File{From, To, Owner, Group, Mode})",
          "does": "Is the plan and the apply of a move of a file: a copy to a temporary file in the new directory, a sync, a rename into place, the owner and the group, then the removal of the old file. Two files with a different content stop it, and it changes neither.",
          "when": "To move a file of a state to a new place. A rename across directories can fail across a mount, so the move copies."
        },
        {
          "kind": "definition",
          "name": "Retire(number, name)",
          "does": "Keeps the number and the name of a migration that a change deleted, so no new migration of the module uses them again.",
          "when": "In the change that deletes a migration, two minor releases after the one that added it."
        }
      ]
    }
  ]
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
