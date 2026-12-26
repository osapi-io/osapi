# Create

Make a key that is not on this host.

It makes the key with the name: the signing key of the controller, the two keys
of the agent, or a random AES-256 key for a vault. The signing key of the
controller and a vault key have mode 0640, so the group of their directory,
osapi-admin, reads them. The private keys of the agent have mode 0600. It
refuses a key that is there, because a new key in its place is a rotation: the
values of a vault do not decrypt with it, and an admission does not match it.
The controller and the agent make their keys at their first start, so run this
to make a key before then. It refuses the JetStream key: NATS makes it at its
first start, when nats.server.jetstream.key_file names a file that does not
exist. Keep a copy of a JetStream or a vault key apart from the backup of what
it encrypts.

```bash
osapi pki key create [flags]
```

## Examples

```bash
osapi pki key create --name vault:default
```

## Result

The command prints:

```ansi
$ osapi pki key create --name vault:default
[1;38;2;0;213;255mCreated:[0m

[1;38;2;255;0;255mKey:[0m
  [38;2;176;48;176mName:[0m       vault:default
  [38;2;176;48;176mKind:[0m       encryption
  [38;2;176;48;176mComponent:[0m  vault
  [38;2;176;48;176mState:[0m      ok
  [38;2;176;48;176mFile:[0m       /var/lib/osapi/controller/secrets.key
  [38;2;176;48;176mAlgorithm:[0m  AES-256-GCM
  [38;2;176;48;176mApproved:[0m   yes
  [38;2;176;48;176mKey ID:[0m     b8e14a2c9d3f6071
  [38;2;176;48;176mKeys:[0m       1

[1;38;2;255;209;0mNext (1):[0m
  [38;2;176;143;0mSTEP[0m
  keep a copy of the key apart from the backup of the values that it encrypts
```

With `--json`, the command prints:

```json
{
  "key": {
    "name": "vault:default",
    "kind": "encryption",
    "component": "vault",
    "state": "ok",
    "file": "/var/lib/osapi/controller/secrets.key",
    "algorithm": "AES-256-GCM",
    "approved": true,
    "key_id": "b8e14a2c9d3f6071",
    "keys": 1
  },
  "next": [
    {
      "step": "keep a copy of the key apart from the backup of the values that it encrypts"
    }
  ]
}
```

## Flags

| Flag     | Description                                                                          | Default |
| -------- | ------------------------------------------------------------------------------------ | ------- |
| `--name` | The name of the key, as list shows it, such as jetstream or vault:default (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
