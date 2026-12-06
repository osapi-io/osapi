# Enable

Enable behaviors, so that the root broker runs their work.

Run this as root on the host. It adds each behavior to the enabled list. The
broker reads the list at each request, so the change has an effect at once. When
the behaviors that are enabled now read through a group, it adds the group to
the agent's unit and restarts the agent. osapi dsl behavior privileges get tells
what a behavior gets.

```bash
osapi agent privileged enable [flags]
```

## Examples

```bash
osapi agent privileged enable --name sysctl,hostname
```

## Result

The command prints:

```ansi
$ osapi agent privileged enable --name sysctl,hostname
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
