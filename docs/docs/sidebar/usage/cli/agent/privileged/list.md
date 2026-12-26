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
[1;38;2;0;213;255mPrivileged (3):[0m
  [38;2;10;143;176mNAME         [0m[38;2;10;143;176mENABLED  [0m[38;2;10;143;176mGRANTED[0m
  [1mhostname[0m     yes      yes
  [1mmanagedfile[0m  no       yes
  [1msysctl[0m       yes      yes
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "name": "hostname",
      "enabled": true,
      "granted": true
    },
    {
      "name": "managedfile",
      "enabled": false,
      "granted": true
    },
    {
      "name": "sysctl",
      "enabled": true,
      "granted": true
    }
  ]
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
