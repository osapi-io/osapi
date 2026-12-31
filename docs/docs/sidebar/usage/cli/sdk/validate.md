# Validate

Check the SDK against its rules.

It prints each problem with its name, rule and message, then the fix of each
rule, and exits 1 when a rule fails.

The rules:

- `doc`: Each type, each field of a struct, each service and each method of the
  SDK says what it is, and each package of the extension kit and each of its
  names. Fix: Give the type, the field, the package or the name a doc comment,
  or the schema or the operation of the spec a description, and run just
  generate.
- `values`: Each type for values has at least one value. Fix: Give the type
  constants and list them in its Values.
- `example`: Each method of the client has an example, which examples/sdk/client
  runs, but a method that a program calls, which the spec marks x-osapi-program.
  Fix: Add an Example to the method's definition, and run just generate.
- `client`: Each service that client.Services lists is a field of client.Client,
  and each of its methods is a method of that field. Fix: Run just generate:
  client.Services and the client come from one run.
- `internal`: No exported name of a package of the catalog of the kit declares,
  aliases or uses a type of an internal package of osapi: in a field, a
  parameter, a result or an embedded type. An extension cannot import the type,
  and an alias puts it under the promise of the kit. Fix: Give the kit its own
  type, which holds or forwards to the internal one, as behavior.Behavior does,
  and run just generate. An alias of an internal type goes only in a package
  under runtime/, which is for generated code only.
- `runtime`: Each package of the kit is in the catalog, or is under runtime/ and
  its package doc says that it is for generated code only. The root, which holds
  the catalog, and a mocks package are in neither. The catalog has no package
  under runtime/ and no package whose doc says so. Thus an alias of an internal
  type, which rule internal fails in the catalog, is only under runtime/. Fix:
  Put a package that only generated code calls under pkg/sdk/extension/runtime/,
  and say in its package doc that it is for generated code only. Take a package
  that an author calls out of runtime/, and take those words out of its doc.
  Then run just generate.
- `oneof`: No validate oneof of a request, a config or a struct of the SDK lists
  values of a type of pkg/sdk/types: the type has the values, so they have one
  definition. Fix: Give the field the type, such as types.ExtensionKind, and the
  rule validate:"enum", which reads the values of the type. Keep oneof only for
  values that no type of pkg/sdk/types has.

```bash
osapi sdk validate
```

## Examples

```bash
osapi sdk validate
osapi sdk validate --json
```

## Result

The command prints:

```ansi
$ osapi sdk validate
[1;38;2;0;213;255mValidation:[0m
  [38;2;10;143;176mTypes:[0m     47
  [38;2;10;143;176mServices:[0m  49
  [38;2;10;143;176mPackages:[0m  11
  [38;2;10;143;176mValid:[0m     yes
```

With `--json`, the command prints:

```json
{
  "types": 47,
  "services": 49,
  "packages": 11,
  "valid": true
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
