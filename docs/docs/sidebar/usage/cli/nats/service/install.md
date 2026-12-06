# Install

Install the NATS server as a service, and start it.

Run this as root on a Linux host, before osapi controller service install. It
makes the osapi-nats user and the osapi-admin group when they are not there. It
writes /etc/osapi/nats.yaml, which osapi-nats owns, and the state directory
/var/lib/osapi/nats, with the store in jetstream and the keys in pki. The
certificate of the server is in pki/tls, with the group osapi-nats and mode
2770: the controller rotates it. Then it writes the systemd unit, which runs
this binary as osapi nats start as osapi-nats with no capability, starts it, and
waits up to a minute for the certificate. At its first start the server makes
the operator and the credentials of each role in pki/nats-auth.

```bash
osapi nats service install [flags]
```

## Examples

```bash
osapi nats service install
```

## Result

The command prints:

```ansi
$ osapi nats service install
[1;38;2;0;213;255mService:[0m
  [38;2;10;143;176mService:[0m  /etc/systemd/system/osapi-nats.service
  [38;2;10;143;176mConfig:[0m   /etc/osapi/nats.yaml
  [38;2;10;143;176mReady:[0m    yes
  [38;2;10;143;176mNext:[0m     osapi controller service install, on this host
```

With `--json`, the command prints:

```json
{
  "service": "/etc/systemd/system/osapi-nats.service",
  "config_file": "/etc/osapi/nats.yaml",
  "ready": true,
  "next": "osapi controller service install, on this host"
}
```

## Flags

| Flag      | Description                       | Default |
| --------- | --------------------------------- | ------- |
| `--force` | Replace a config file that exists |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
