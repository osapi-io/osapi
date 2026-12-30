# List

List the vault types this binary has, with the backend of each.

```bash
osapi dsl vault list
```

## Examples

```bash
osapi dsl vault list
osapi dsl vault list --json
```

## Result

The command prints:

```ansi
$ osapi dsl vault list
[1;38;2;0;213;255mVault types (2):[0m
  [38;2;10;143;176mNAME        [0m[38;2;10;143;176mDOES                                                                             [0m[38;2;10;143;176mSOURCE[0m
  [1macme.store[0m  Each secret as one file of mode 0600 in the directory of its config block.       acme example.com/acme/osapi-store@v0.1.0
  [1mnats[0m        Each value encrypted with AES-256-GCM under the vault key, in the KV bucket of…  built-in
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "name": "acme.store",
      "does": "Each secret as one file of mode 0600 in the directory of its config block.",
      "source": "acme example.com/acme/osapi-store@v0.1.0"
    },
    {
      "name": "nats",
      "does": "Each value encrypted with AES-256-GCM under the vault key, in the KV bucket of nats.secrets"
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

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
