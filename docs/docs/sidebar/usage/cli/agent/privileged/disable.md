# Disable

Disable behaviors, so that the root broker refuses their work.

Run this as root on the host. It removes each behavior from the enabled list. A
behavior that a different enabled behavior uses stays granted.

```bash
osapi agent privileged disable [flags]
```

## Examples

```bash
osapi agent privileged disable --name sysctl
```

## Result

The command prints:

```ansi
$ osapi agent privileged disable --name sysctl
[1;38;2;0;213;255mPrivileged:[0m
  [38;2;10;143;176mEnabled:[0m  hostname
  [38;2;10;143;176mGranted:[0m  hostname
```

With `--json`, the command prints:

```json
{
  "enabled": ["hostname"],
  "granted": ["hostname"]
}
```

## Flags

| Flag     | Description                                            | Default |
| -------- | ------------------------------------------------------ | ------- |
| `--name` | The behaviors, from osapi dsl behavior list (required) |         |

## Global flags

| Flag               | Description                                                                                                             | Default                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                                                            |                         |
| `-j, --json`       | Enable JSON output                                                                                                      |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults                                        | `/etc/osapi/osapi.yaml` |
| `--sysctl-dir`     | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir) | `/etc/sysctl.d`         |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
