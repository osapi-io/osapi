# Get

Describe one vault type: each key of its config block.

It prints each key of the config block of a vault of the type, under
controller.secrets.vaults\[].config: its name, its type, whether it is required,
its default, its validate rules and its doc. The keys come from the struct of
the type, as osapi config get describes a key of osapi.

```bash
osapi dsl vault get [flags]
```

## Examples

```bash
osapi dsl vault get --name nats
osapi dsl vault get --name nats --json
```

## Result

The command prints:

```ansi
$ osapi dsl vault get --name nats
[1;38;2;0;213;255mVault type:[0m
  [38;2;10;143;176mName:[0m    nats
  [38;2;10;143;176mDoes:[0m    Each value encrypted with AES-256-GCM under the vault key, in the KV bucket of nats.secrets
  [38;2;10;143;176mSource:[0m  built-in

[1;38;2;255;0;255mKeys (0):[0m
  [38;2;138;138;138mNone.[0m
```

With `--json`, the command prints:

```json
{
  "name": "nats",
  "does": "Each value encrypted with AES-256-GCM under the vault key, in the KV bucket of nats.secrets",
  "keys": []
}
```

## Flags

| Flag     | Description                                          | Default |
| -------- | ---------------------------------------------------- | ------- |
| `--name` | The vault type, from osapi dsl vault list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
