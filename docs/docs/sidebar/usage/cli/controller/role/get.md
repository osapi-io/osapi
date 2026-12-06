# Get

Show a role and each permission it grants.

A custom role that names a permission that no built-in role but admin grants,
such as a write that reaches root, shows it as a privileged grant. The
controller writes an audit entry for such a role when it starts.

```bash
osapi controller role get [flags]
```

## Examples

```bash
osapi controller role get --name dns-ops
osapi controller role get --name admin
```

## Result

The command prints:

```ansi
$ osapi controller role get --name dns-ops
[1;38;2;0;213;255mRole:[0m
  [38;2;10;143;176mName:[0m               dns-ops
  [38;2;10;143;176mSource:[0m             config
  [38;2;10;143;176mPermissions:[0m        dns:read, dns:write
  [38;2;10;143;176mPrivileged grants:[0m  dns:write
```

With `--json`, the command prints:

```json
{
  "name": "dns-ops",
  "source": "config",
  "permissions": ["dns:read", "dns:write"],
  "privileged": ["dns:write"]
}
```

## Flags

| Flag     | Description                                                        | Default |
| -------- | ------------------------------------------------------------------ | ------- |
| `--name` | The role, such as admin, or a custom role of the config (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
