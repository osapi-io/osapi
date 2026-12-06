# Uninstall

Stop the controller's service and remove it.

Run this as root on the host. It stops the service and removes its unit. With
--purge it also removes /etc/osapi/controller.yaml and
/var/lib/osapi/controller, with the keys of the controller, the key of the
default vault and its copy of the NATS credentials. Without the vault key, no
value of the vault decrypts.

```bash
osapi controller service uninstall [flags]
```

## Examples

```bash
osapi controller service uninstall --purge
```

## Result

The command prints:

```ansi
$ osapi controller service uninstall --purge
[1;38;2;0;213;255mRemoved:[0m
  [38;2;10;143;176mRemoved:[0m  /etc/systemd/system/osapi-controller.service, /etc/osapi/controller.yaml, /var/lib/osapi/controller
```

With `--json`, the command prints:

```json
{
  "removed": [
    "/etc/systemd/system/osapi-controller.service",
    "/etc/osapi/controller.yaml",
    "/var/lib/osapi/controller"
  ]
}
```

## Flags

| Flag      | Description                                                                                | Default |
| --------- | ------------------------------------------------------------------------------------------ | ------- |
| `--purge` | Also remove the config file and /var/lib/osapi/controller, with the keys and the vault key |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
