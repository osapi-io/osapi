# Validate

Check every extension of this binary against the rules of its kind.

It checks each behavior, endpoint group and reconciler of an extension with the
rules of osapi dsl behavior, endpoint and reconciler validate, each sink type,
vault type and migration with the rules of its kind, and each collector with the
rules of gohai extension validate. It prints each problem with its extension,
its kind and its rule, then the fix of each rule, and exits 1 when a rule fails.

```bash
osapi extension validate
```

## Examples

```bash
osapi extension validate
osapi extension validate --json
```

## Result

The command prints:

```ansi
$ osapi extension validate
[1;38;2;0;213;255mValidation:[0m
  [38;2;10;143;176mExtensions:[0m  4
  [38;2;10;143;176mValid:[0m       yes
```

With `--json`, the command prints:

```json
{
  "extensions": 4,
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
