# Validate

Check every vault type against the rules of a definition.

It prints each problem with its type, rule and message, then the fix of each
rule, and exits 1 when a rule fails.

The rules:

- `name`: The name is lower case letters, digits and hyphens, and starts with a
  letter. The name of the type of an extension is &lt;vendor&gt;.&lt;name&gt;: a
  vendor of lower case letters and digits, a dot, and such a name. A built-in
  name has no dot. Fix: Name the type &lt;vendor&gt;.&lt;name&gt;, such as
  acme.store.
- `doc`: Define has one sentence that names the backend of the type, which the
  approval of its extension shows. Fix: Give Define a sentence, such as "Each
  secret in the store of Acme."
- `open`: Define has the function that opens one vault of the type. Fix: Give
  Define its open: func(ctx context.Context, cfg Config, env vault.Env)
  (vault.Vault, error).
- `config`: The config of the type is a struct. Each exported field has a
  mapstructure name and a doc tag, so osapi dsl vault get and the docs describe
  the key. Fix: Give Define a struct as its config, and give each field a
  mapstructure name and a doc tag, such as
  `mapstructure:"address" doc:"The address of the store."`.

```bash
osapi dsl vault validate
```

## Examples

```bash
osapi dsl vault validate
osapi dsl vault validate --json
```

## Result

The command prints:

```ansi
$ osapi dsl vault validate
[1;38;2;0;213;255mValidation:[0m
  [38;2;10;143;176mTypes:[0m  1
  [38;2;10;143;176mValid:[0m  yes
```

With `--json`, the command prints:

```json
{
  "types": 1,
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
