# Uninstall

Stop the NATS server's service and remove it.

Run this as root on the host. It stops the service and removes its unit. With
--purge it also removes /etc/osapi/nats.yaml and /var/lib/osapi/nats, with the
store and each key and credential that the server made: then the controller and
each agent need new ones.

```bash
osapi nats service uninstall [flags]
```

## Examples

```bash
osapi nats service uninstall --purge
```

## Result

The command prints:

```ansi
$ osapi nats service uninstall --purge
[1;38;2;0;213;255mRemoved:[0m
  [38;2;10;143;176mRemoved:[0m  /etc/systemd/system/osapi-nats.service, /etc/osapi/nats.yaml, /var/lib/osapi/nats
```

With `--json`, the command prints:

```json
{
  "removed": [
    "/etc/systemd/system/osapi-nats.service",
    "/etc/osapi/nats.yaml",
    "/var/lib/osapi/nats"
  ]
}
```

## Flags

| Flag      | Description                                                                      | Default |
| --------- | -------------------------------------------------------------------------------- | ------- |
| `--purge` | Also remove the config file and /var/lib/osapi/nats, with the store and the keys |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
