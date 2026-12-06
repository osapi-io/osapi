# List

List the enabled behaviors, and each behavior that they grant.

```bash
osapi agent privileged list
```

## Examples

```bash
osapi agent privileged list
osapi agent privileged list --json
```

## Result

The command prints:

```ansi
$ osapi agent privileged list
[1;38;2;0;213;255mPrivileged:[0m
  [38;2;10;143;176mEnabled:[0m  hostname, sysctl
  [38;2;10;143;176mGranted:[0m  hostname, sysctl
```

With `--json`, the command prints:

```json
{
  "enabled": ["hostname", "sysctl"],
  "granted": ["hostname", "sysctl"]
}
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
