# Install

Install the controller as a service, and start it.

Run this as root on a Linux host, after osapi nats service install. It makes the
osapi-controller user and the osapi-admin group when they are not there, and the
state directory /var/lib/osapi/controller, with the keys in pki. When the NATS
server of this host made its operator, it copies the credentials and the signing
keys that the controller uses into /var/lib/osapi/controller/nats-auth, which
osapi-controller owns: the controller cannot read the directory of NATS. It
writes /etc/osapi/controller.yaml, which names them. The systemd unit runs this
binary as osapi controller start as osapi-controller with no capability. With
NATS on this host, the unit joins the group osapi-nats and may write the
directory of the certificate of NATS, which the controller rotates. Then it
starts the unit, and waits up to a minute for the certificate of the API. Run it
again after the operator of NATS changes, to copy the credentials again.

```bash
osapi controller service install [flags]
```

## Examples

```bash
osapi controller service install
```

## Result

The command prints:

```ansi
$ osapi controller service install
[1;38;2;0;213;255mService:[0m
  [38;2;10;143;176mService:[0m      /etc/systemd/system/osapi-controller.service
  [38;2;10;143;176mConfig:[0m       /etc/osapi/controller.yaml
  [38;2;10;143;176mCredentials:[0m  /var/lib/osapi/controller/nats-auth/controller.creds, /var/lib/osapi/controller/nats-auth/system.creds, /var/lib/osapi/controller/nats-auth/agent-signing.nk, /var/lib/osapi/controller/nats-auth/join-signing.nk, /var/lib/osapi/controller/nats-auth/account.pub, /var/lib/osapi/controller/nats-auth/operator-signing.nk, /var/lib/osapi/controller/nats-auth/account.jwt
  [38;2;10;143;176mReady:[0m        yes
  [38;2;10;143;176mNext:[0m         osapi controller token generate -r admin -u <you>, on this host
```

With `--json`, the command prints:

```json
{
  "service": "/etc/systemd/system/osapi-controller.service",
  "config_file": "/etc/osapi/controller.yaml",
  "credentials": [
    "/var/lib/osapi/controller/nats-auth/controller.creds",
    "/var/lib/osapi/controller/nats-auth/system.creds",
    "/var/lib/osapi/controller/nats-auth/agent-signing.nk",
    "/var/lib/osapi/controller/nats-auth/join-signing.nk",
    "/var/lib/osapi/controller/nats-auth/account.pub",
    "/var/lib/osapi/controller/nats-auth/operator-signing.nk",
    "/var/lib/osapi/controller/nats-auth/account.jwt"
  ],
  "ready": true,
  "next": "osapi controller token generate -r admin -u \u003cyou\u003e, on this host"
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
